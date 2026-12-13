package proxy

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/den/nix-cache-discovery/internal/registry"
	"github.com/den/nix-cache-discovery/internal/store"
)

const (
	PeerHeader = "X-Nix-Cache-Discovery-Peer"
	HopsHeader = "X-Nix-Cache-Discovery-Hops"
	maxBody    = 1 << 20
)

var signString = store.Sign

type Proxier struct {
	Registry                 *registry.Registry
	StoreDir                 string
	SecretKey                string
	SelfID                   string
	Fallbacks                []string
	TrustedKeys              []string
	VerifyFallbackSignatures bool
	Logger                   *slog.Logger
	PositiveTTL              time.Duration
	NegativeTTL              time.Duration
	Timeout                  time.Duration
	Retries                  int
	WaitTimeout              time.Duration
	PollInterval             time.Duration

	client       *http.Client
	streamClient *http.Client

	mu      sync.Mutex
	cache   map[string]cacheEntry
	misses  map[string]time.Time
	sources map[string]sourceEntry
}

type cacheEntry struct {
	body        []byte
	source      string
	origin      string
	narPath     string
	compression string
	expires     time.Time
}

type upstreamNar struct {
	path        string
	compression string
}

func New(peers *registry.Registry, storeDir, secretKey, selfID string, fallbacks, trustedKeys []string, verifyFallbackSignatures bool, timeout time.Duration, retries int, scheme string, logger *slog.Logger) *Proxier {
	transport := http.DefaultTransport.(*http.Transport).Clone()

	if scheme == "https" {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}

	streamTransport := transport.Clone()
	streamTransport.ResponseHeaderTimeout = timeout

	return &Proxier{
		Registry:                 peers,
		StoreDir:                 storeDir,
		SecretKey:                secretKey,
		SelfID:                   selfID,
		Fallbacks:                fallbacks,
		TrustedKeys:              trustedKeys,
		VerifyFallbackSignatures: verifyFallbackSignatures,
		Logger:                   logger,
		PositiveTTL:              10 * time.Minute,
		NegativeTTL:              15 * time.Second,
		Timeout:                  timeout,
		Retries:                  retries,
		WaitTimeout:              2 * time.Minute,
		PollInterval:             2 * time.Second,
		client:                   &http.Client{Transport: transport, Timeout: timeout},
		streamClient:             &http.Client{Transport: streamTransport},
		cache:                    make(map[string]cacheEntry),
		misses:                   make(map[string]time.Time),
	}
}

func (proxier *Proxier) Narinfo(ctx context.Context, hashPart string, hops int) ([]byte, bool, error) {
	deadline := time.Now().Add(proxier.WaitTimeout)

	for {
		body, found, err := proxier.narinfoOnce(ctx, hashPart, hops)

		if found || err == nil || !isTransient(err) || time.Now().After(deadline) {
			return body, found, err
		}

		proxier.Logger.Debug("waiting for a cache source", "hash", hashPart, "error", err)

		if err := sleepContext(ctx, proxier.PollInterval); err != nil {
			return nil, false, err
		}
	}
}

func (proxier *Proxier) narinfoOnce(ctx context.Context, hashPart string, hops int) ([]byte, bool, error) {
	if entry, ok := proxier.cached(hashPart); ok {
		proxier.recordSource(hashPart, entry.source)
		return entry.body, true, nil
	}

	if proxier.recentlyMissed(hashPart) {
		return nil, false, nil
	}

	peers := proxier.Registry.Order(time.Now())

	var (
		transientErr error
		transient    bool
	)

	// Ask every healthy peer once, best score first, and stop at the first
	// source that has the path.
	for _, peer := range peers {
		body, found, err := proxier.fetchPeerNarinfo(ctx, peer.URL, hashPart, hops)

		if found {
			body, nar := normalize(body)

			if err := validate(body, hashPart); err != nil {
				proxier.Logger.Warn("discarding invalid peer narinfo", "peer", peer.URL, "error", err)
				continue
			}

			if proxier.SecretKey != "" {
				signed, err := proxier.sign(body)

				if err != nil {
					proxier.Logger.Warn("cannot re-sign peer narinfo", "peer", peer.URL, "error", err)
					continue
				}

				body = signed
			}

			proxier.remember(hashPart, body, peerSource(peer), peer.URL, nar)
			proxier.recordSource(hashPart, peerSource(peer))
			return body, true, nil
		}

		if err != nil {
			proxier.Logger.Debug("peer narinfo miss", "peer", peer.URL, "hash", hashPart, "error", err)

			if isTransient(err) {
				transientErr = err
				transient = true
			}
		}
	}

	// Retry only after every healthy peer was asked. With one source this
	// keeps the old same-source retry behavior.
	if transient {
		for attempt := 0; attempt < proxier.Retries && len(peers) > 0; attempt++ {
			peer := peers[attempt%len(peers)]

			body, found, err := proxier.fetchPeerNarinfo(ctx, peer.URL, hashPart, hops)

			if found {
				body, nar := normalize(body)

				if err := validate(body, hashPart); err != nil {
					proxier.Logger.Warn("discarding invalid peer narinfo", "peer", peer.URL, "error", err)
					continue
				}

				if proxier.SecretKey != "" {
					signed, err := proxier.sign(body)

					if err != nil {
						proxier.Logger.Warn("cannot re-sign peer narinfo", "peer", peer.URL, "error", err)
						continue
					}

					body = signed
				}

				proxier.remember(hashPart, body, peerSource(peer), peer.URL, nar)
				proxier.recordSource(hashPart, peerSource(peer))
				return body, true, nil
			}

			if err != nil && isTransient(err) {
				transientErr = err
			}
		}
	}

	for _, fallback := range proxier.Fallbacks {
		body, err := proxier.fetchNarinfo(ctx, fallback, hashPart, hops)

		if err != nil {
			proxier.Logger.Debug("fallback narinfo miss", "fallback", fallback, "hash", hashPart, "error", err)

			if isTransient(err) {
				transientErr = err
			}

			continue
		}

		body, nar := normalize(body)

		if err := validate(body, hashPart); err != nil {
			proxier.Logger.Warn("discarding invalid fallback narinfo", "fallback", fallback, "error", err)
			continue
		}

		if proxier.VerifyFallbackSignatures {
			if err := verifyNarinfo(body, proxier.StoreDir, proxier.TrustedKeys); err != nil {
				proxier.Logger.Warn("fallback narinfo failed signature verification", "fallback", fallback, "error", err)
				continue
			}
		}

		if proxier.SecretKey != "" {
			signed, err := proxier.sign(body)

			if err != nil {
				proxier.Logger.Warn("cannot re-sign fallback narinfo", "fallback", fallback, "error", err)
				continue
			}

			body = signed
		}

		proxier.remember(hashPart, body, fallbackSource(fallback), fallback, nar)
		proxier.recordSource(hashPart, fallbackSource(fallback))
		return body, true, nil
	}

	if transientErr != nil {
		return nil, false, transientErr
	}

	proxier.rememberMiss(hashPart)
	return nil, false, nil
}

// fetchPeerNarinfo asks one peer for a narinfo and records the health and
// speed of the answer. A 404 means the peer does not have the path and is not
// a failure.
func (proxier *Proxier) fetchPeerNarinfo(ctx context.Context, source, hashPart string, hops int) ([]byte, bool, error) {
	started := time.Now()
	body, err := proxier.fetchNarinfoOnce(ctx, source, hashPart, hops)
	latency := time.Since(started)

	if err != nil {
		if errors.Is(err, errNotFound) {
			proxier.Registry.RecordSuccess(source, latency, 0, 0)
			return nil, false, nil
		}

		if isTransient(err) {
			proxier.Registry.RecordFailure(source)
		} else {
			proxier.Registry.RecordSuccess(source, latency, 0, 0)
		}

		return nil, false, err
	}

	proxier.Registry.RecordSuccess(source, latency, int64(len(body)), 0)

	return body, true, nil
}

func (proxier *Proxier) Nar(ctx context.Context, w http.ResponseWriter, path string, hops int) (bool, error) {
	deadline := time.Now().Add(proxier.WaitTimeout)

	for {
		found, err := proxier.narOnce(ctx, w, path, hops)

		if found || err == nil || !isTransient(err) || time.Now().After(deadline) {
			return found, err
		}

		proxier.Logger.Debug("waiting for a cache source", "path", path, "error", err)

		if err := sleepContext(ctx, proxier.PollInterval); err != nil {
			return false, err
		}
	}
}

func (proxier *Proxier) narOnce(ctx context.Context, w http.ResponseWriter, path string, hops int) (bool, error) {
	interior := strings.TrimPrefix(path, "/nar/")
	hashPart := NarHashPart(interior)
	compression := compressionFromPath(path)

	// A compressed client path can only come from an older narinfo. Peers on
	// older builds may answer it with an uncompressed local dump, so skip them
	// and stream the exact bytes from a fallback instead.
	if compression != "none" {
		return proxier.narCompressed(ctx, w, path, hops)
	}

	var transientErr error

	var permanentErr error

	peers := proxier.Registry.Order(time.Now())

	// Peers that have the path serve it uncompressed, which is what the
	// client's rewritten narinfo expects.
	for _, peer := range peers {
		streamed, bytes, latency, elapsed, err := proxier.streamNar(ctx, w, peer.URL, upstreamNar{path: path, compression: "none"}, hops)

		if streamed {
			if hashPart != "" {
				proxier.recordSource(hashPart, peerSource(peer))
			}

			proxier.Registry.RecordSuccess(peer.URL, latency, bytes, elapsed)
			return true, nil
		}

		if err != nil {
			proxier.Logger.Debug("nar request failed", "source", peer.URL, "error", err)

			if isTransient(err) {
				proxier.Registry.RecordFailure(peer.URL)
				transientErr = err

				continue
			}

			if errors.Is(err, errInvalidNar) {
				permanentErr = err
			}
		}

		proxier.Registry.RecordSuccess(peer.URL, latency, 0, 0)
	}

	// Fallbacks are asked for the exact nar they advertise. NCD decompresses
	// it, so the client always sees an uncompressed stream.
	for _, fallback := range proxier.Fallbacks {
		nar, ok := proxier.fallbackNar(ctx, fallback, hashPart, hops)

		if !ok {
			continue
		}

		streamed, _, _, _, err := proxier.streamNar(ctx, w, fallback, nar, hops)

		if streamed {
			if hashPart != "" {
				proxier.recordSource(hashPart, fallbackSource(fallback))
			}

			return true, nil
		}

		if err != nil {
			proxier.Logger.Debug("nar request failed", "source", fallback, "error", err)

			if isTransient(err) {
				transientErr = err
			} else if errors.Is(err, errInvalidNar) {
				permanentErr = err
			}
		}
	}

	if permanentErr != nil {
		return false, permanentErr
	}

	return false, transientErr
}

// narCompressed serves a legacy compressed nar request. The bytes are passed
// through unchanged so they match the client's original narinfo.
func (proxier *Proxier) narCompressed(ctx context.Context, w http.ResponseWriter, path string, hops int) (bool, error) {
	var transientErr error

	for _, fallback := range proxier.Fallbacks {
		streamed, _, _, _, err := proxier.streamNarRaw(ctx, w, fallback, upstreamNar{
			path:        upstreamNarPath(true, path),
			compression: compressionFromPath(path),
		}, hops)

		if streamed {
			return true, nil
		}

		if err != nil {
			proxier.Logger.Debug("nar request failed", "source", fallback, "error", err)

			if isTransient(err) {
				transientErr = err
			}
		}
	}

	return false, transientErr
}

// fallbackNar returns the nar path and compression a fallback advertises for a
// path. It prefers the cached narinfo when that narinfo came from this
// fallback, so the nar is fetched from the same source that described it.
func (proxier *Proxier) fallbackNar(ctx context.Context, fallback, hashPart string, hops int) (upstreamNar, bool) {
	if hashPart == "" {
		return upstreamNar{}, false
	}

	if entry, ok := proxier.cached(hashPart); ok && entry.origin == fallback && entry.narPath != "" {
		return upstreamNar{path: entry.narPath, compression: entry.compression}, true
	}

	body, err := proxier.fetchNarinfo(ctx, fallback, hashPart, hops)

	if err != nil {
		proxier.Logger.Debug("fallback narinfo miss", "fallback", fallback, "hash", hashPart, "error", err)
		return upstreamNar{}, false
	}

	body, nar := normalize(body)

	if err := validate(body, hashPart); err != nil {
		proxier.Logger.Warn("discarding invalid fallback narinfo", "fallback", fallback, "error", err)
		return upstreamNar{}, false
	}

	if proxier.VerifyFallbackSignatures {
		if err := verifyNarinfo(body, proxier.StoreDir, proxier.TrustedKeys); err != nil {
			proxier.Logger.Warn("fallback narinfo failed signature verification", "fallback", fallback, "error", err)
			return upstreamNar{}, false
		}
	}

	if proxier.SecretKey != "" {
		signed, err := proxier.sign(body)

		if err != nil {
			return upstreamNar{}, false
		}

		body = signed
	}

	proxier.remember(hashPart, body, fallbackSource(fallback), fallback, nar)
	proxier.recordSource(hashPart, fallbackSource(fallback))

	return nar, true
}

// upstreamNarPath drops the store path hash from a nar request before it is
// forwarded to a fallback, which only knows the nar hash form.
func upstreamNarPath(stripStoreHash bool, path string) string {
	if !stripStoreHash {
		return path
	}

	interior := strings.TrimPrefix(path, "/nar/")

	if len(interior) > 33 && interior[32] == '-' {
		return "/nar/" + interior[33:]
	}

	return path
}

// NarHashPart returns the store path hash of a nar request. A client that
// cached the narinfo only asks for the nar, so recording the source here keeps
// the source map complete.
func NarHashPart(interior string) string {
	interior = strings.TrimSuffix(interior, ".nar.zst")
	interior = strings.TrimSuffix(interior, ".nar.xz")
	interior = strings.TrimSuffix(interior, ".nar.bz2")
	interior = strings.TrimSuffix(interior, ".nar")

	switch {
	case len(interior) == 32:
		return interior
	case len(interior) > 32 && interior[32] == '-':
		return interior[:32]
	default:
		return ""
	}
}

type countingWriter struct {
	writer io.Writer
	bytes  int64
}

func (writer *countingWriter) Write(data []byte) (int, error) {
	written, err := writer.writer.Write(data)
	writer.bytes += int64(written)

	return written, err
}

// streamNar streams one nar from one source as an uncompressed NAR. The
// upstream stream is decompressed when needed and the first bytes are checked
// before any response header is written, so a bad source can be replaced by
// the next one.
func (proxier *Proxier) streamNar(ctx context.Context, w http.ResponseWriter, source string, nar upstreamNar, hops int) (bool, int64, time.Duration, time.Duration, error) {
	started := time.Now()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, narURL(source, nar), nil)

	if err != nil {
		return false, 0, 0, 0, err
	}

	request.Header.Set(PeerHeader, proxier.SelfID)
	request.Header.Set(HopsHeader, strconv.Itoa(hops+1))

	response, err := proxier.streamClient.Do(request)

	if err != nil {
		return false, 0, time.Since(started), 0, err
	}

	defer response.Body.Close()

	latency := time.Since(started)

	if response.StatusCode != http.StatusOK {
		return false, 0, latency, 0, statusError{code: response.StatusCode}
	}

	decompression, err := openDecompressor(nar.compression, response.Body)

	if err != nil {
		return false, 0, latency, 0, err
	}

	defer decompression.Close()

	buffered := bufio.NewReader(decompression.reader)
	prefix, err := buffered.Peek(narMagicOffset + len(narMagic))

	if err != nil {
		return false, 0, latency, 0, fmt.Errorf("%w: %v", errInvalidNar, err)
	}

	if binary.LittleEndian.Uint64(prefix[:narMagicOffset]) != uint64(len(narMagic)) ||
		string(prefix[narMagicOffset:narMagicOffset+len(narMagic)]) != narMagic {
		return false, 0, latency, 0, errInvalidNar
	}

	if nar.compression == "none" || nar.compression == "" {
		if length := response.Header.Get("Content-Length"); length != "" {
			w.Header().Set("Content-Length", length)
		}
	}

	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(http.StatusOK)

	counter := &countingWriter{writer: w}

	if _, err := io.Copy(counter, buffered); err != nil {
		proxier.Logger.Warn("nar stream interrupted", "source", source, "error", err)
	}

	return true, counter.bytes, latency, time.Since(started), nil
}

// streamNarRaw streams a legacy compressed nar unchanged. The bytes must keep
// the compression the client's narinfo declared.
func (proxier *Proxier) streamNarRaw(ctx context.Context, w http.ResponseWriter, source string, nar upstreamNar, hops int) (bool, int64, time.Duration, time.Duration, error) {
	started := time.Now()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, narURL(source, nar), nil)

	if err != nil {
		return false, 0, 0, 0, err
	}

	request.Header.Set(PeerHeader, proxier.SelfID)
	request.Header.Set(HopsHeader, strconv.Itoa(hops+1))

	response, err := proxier.streamClient.Do(request)

	if err != nil {
		return false, 0, time.Since(started), 0, err
	}

	defer response.Body.Close()

	latency := time.Since(started)

	if response.StatusCode != http.StatusOK {
		return false, 0, latency, 0, statusError{code: response.StatusCode}
	}

	buffered := bufio.NewReader(response.Body)
	prefix, err := buffered.Peek(6)

	if err != nil || !validCompressedMagic(nar.compression, prefix) {
		return false, 0, latency, 0, errors.New("nar compression does not match the request")
	}

	if length := response.Header.Get("Content-Length"); length != "" {
		w.Header().Set("Content-Length", length)
	}

	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(http.StatusOK)

	counter := &countingWriter{writer: w}

	if _, err := io.Copy(counter, buffered); err != nil {
		proxier.Logger.Warn("nar stream interrupted", "source", source, "error", err)
	}

	return true, counter.bytes, latency, time.Since(started), nil
}

func narURL(source string, nar upstreamNar) string {
	if strings.Contains(nar.path, "://") {
		return nar.path
	}

	return strings.TrimSuffix(source, "/") + "/" + strings.TrimPrefix(nar.path, "/")
}

func validCompressedMagic(compression string, prefix []byte) bool {
	switch compression {
	case "zstd":
		return len(prefix) >= 4 && prefix[0] == 0x28 && prefix[1] == 0xb5 && prefix[2] == 0x2f && prefix[3] == 0xfd
	case "xz":
		return len(prefix) >= 6 && prefix[0] == 0xfd && prefix[1] == 0x37 && prefix[2] == 0x7a && prefix[3] == 0x58 && prefix[4] == 0x5a && prefix[5] == 0x00
	case "bzip2":
		return len(prefix) >= 3 && prefix[0] == 'B' && prefix[1] == 'Z' && prefix[2] == 'h'
	default:
		return true
	}
}

func (proxier *Proxier) fetchNarinfo(ctx context.Context, source, hashPart string, hops int) ([]byte, error) {
	var lastErr error

	for attempt := 0; attempt <= proxier.Retries; attempt++ {
		if attempt > 0 {
			if err := sleepContext(ctx, retryBackoff(attempt)); err != nil {
				return nil, err
			}
		}

		body, err := proxier.fetchNarinfoOnce(ctx, source, hashPart, hops)

		if err == nil {
			return body, nil
		}

		lastErr = err

		if !isTransient(err) || ctx.Err() != nil {
			return nil, err
		}
	}

	return nil, lastErr
}

func (proxier *Proxier) fetchNarinfoOnce(ctx context.Context, source, hashPart string, hops int) ([]byte, error) {
	timeout, cancel := context.WithTimeout(ctx, proxier.Timeout)
	defer cancel()

	request, err := http.NewRequestWithContext(timeout, http.MethodGet, source+"/"+hashPart+".narinfo", nil)

	if err != nil {
		return nil, err
	}

	request.Header.Set(PeerHeader, proxier.SelfID)
	request.Header.Set(HopsHeader, strconv.Itoa(hops+1))

	response, err := proxier.client.Do(request)

	if err != nil {
		return nil, err
	}

	defer response.Body.Close()

	if response.StatusCode == http.StatusNotFound {
		return nil, errNotFound
	}

	if response.StatusCode != http.StatusOK {
		return nil, statusError{code: response.StatusCode}
	}

	return io.ReadAll(io.LimitReader(response.Body, maxBody))
}

type statusError struct {
	code int
}

func (err statusError) Error() string {
	return fmt.Sprintf("source returned status %d", err.code)
}

var (
	errNotFound   = errors.New("not found")
	errInvalidNar = errors.New("nar does not start with the nix archive magic")
)

func isTransient(err error) bool {
	if errors.Is(err, errNotFound) || errors.Is(err, errInvalidNar) {
		return false
	}

	var status statusError

	if errors.As(err, &status) {
		return status.code >= 500 || status.code == http.StatusTooManyRequests
	}

	return true
}

func retryBackoff(attempt int) time.Duration {
	return time.Duration(attempt) * time.Second
}

func sleepContext(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func validate(body []byte, hashPart string) error {
	fields, err := parseNarinfo(body)

	if err != nil {
		return err
	}

	base := fields.StorePath

	if slash := strings.LastIndexByte(base, '/'); slash >= 0 {
		base = base[slash+1:]
	}

	if !strings.HasPrefix(base, hashPart+"-") {
		return fmt.Errorf("narinfo path %q does not match requested hash %q", fields.StorePath, hashPart)
	}

	if !strings.HasPrefix(fields.NarHash, "sha256:") || len(fields.NarHash) != len("sha256:")+52 {
		return fmt.Errorf("unexpected NarHash %q", fields.NarHash)
	}

	if _, err := strconv.ParseUint(fields.NarSize, 10, 64); err != nil {
		return fmt.Errorf("invalid NarSize %q", fields.NarSize)
	}

	return nil
}

func verifyNarinfo(body []byte, storeDir string, trustedKeys []string) error {
	fields, err := parseNarinfo(body)

	if err != nil {
		return err
	}

	references := make([]string, len(fields.References))

	for index, name := range fields.References {
		references[index] = storeDir + "/" + name
	}

	fingerprint := fmt.Sprintf(
		"1;%s;%s;%s;%s",
		fields.StorePath,
		fields.NarHash,
		fields.NarSize,
		strings.Join(references, ","),
	)

	for _, signature := range fields.Signatures {
		name, encoded, ok := strings.Cut(signature, ":")

		if !ok {
			continue
		}

		raw, err := base64.StdEncoding.DecodeString(encoded)

		if err != nil || len(raw) != ed25519.SignatureSize {
			continue
		}

		for _, key := range trustedKeys {
			keyName, keyData, ok := strings.Cut(key, ":")

			if !ok || keyName != name {
				continue
			}

			public, err := base64.StdEncoding.DecodeString(keyData)

			if err != nil || len(public) != ed25519.PublicKeySize {
				continue
			}

			if ed25519.Verify(ed25519.PublicKey(public), []byte(fingerprint), raw) {
				return nil
			}
		}
	}

	return errors.New("narinfo has no valid signature from a trusted key")
}

type narinfoFields struct {
	StorePath  string
	NarHash    string
	NarSize    string
	References []string
	Signatures []string
}

func parseNarinfo(body []byte) (narinfoFields, error) {
	var fields narinfoFields

	for _, line := range strings.Split(strings.TrimSuffix(string(body), "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, "StorePath: "):
			fields.StorePath = strings.TrimPrefix(line, "StorePath: ")
		case strings.HasPrefix(line, "NarHash: "):
			fields.NarHash = strings.TrimPrefix(line, "NarHash: ")
		case strings.HasPrefix(line, "NarSize: "):
			fields.NarSize = strings.TrimPrefix(line, "NarSize: ")
		case strings.HasPrefix(line, "References: "):
			fields.References = strings.Fields(strings.TrimPrefix(line, "References: "))
		case strings.HasPrefix(line, "Sig: "):
			fields.Signatures = append(fields.Signatures, strings.TrimPrefix(line, "Sig: "))
		}
	}

	if fields.StorePath == "" {
		return fields, errors.New("narinfo is missing StorePath")
	}

	return fields, nil
}

// normalize rewrites a narinfo so every client sees an uncompressed nar, and
// returns the nar path and compression the upstream source actually uses.
func normalize(body []byte) ([]byte, upstreamNar) {
	lines := strings.Split(strings.TrimSuffix(string(body), "\n"), "\n")
	storeHash := narinfoStoreHash(lines)
	narHash := narinfoNarHash(lines)
	upstream := upstreamNar{}

	normalizedURL := ""

	if storeHash != "" && narHash != "" {
		normalizedURL = "nar/" + storeHash + "-" + narHash + ".nar"
	}

	result := make([]string, 0, len(lines))

	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "URL: "):
			value := strings.TrimPrefix(line, "URL: ")

			if question := strings.IndexByte(value, '?'); question >= 0 {
				value = value[:question]
			}

			upstream.path = value

			if upstream.compression == "" {
				upstream.compression = compressionFromPath(value)
			}

			if normalizedURL != "" {
				result = append(result, "URL: "+normalizedURL)
			} else {
				result = append(result, line)
			}
		case strings.HasPrefix(line, "Compression: "):
			upstream.compression = strings.TrimSpace(strings.TrimPrefix(line, "Compression: "))
			result = append(result, "Compression: none")
		case strings.HasPrefix(line, "FileHash: "):
		case strings.HasPrefix(line, "FileSize: "):
		default:
			result = append(result, line)
		}
	}

	if upstream.compression == "" {
		upstream.compression = "none"
	}

	return []byte(strings.Join(result, "\n") + "\n"), upstream
}

func narinfoNarHash(lines []string) string {
	for _, line := range lines {
		if !strings.HasPrefix(line, "NarHash: ") {
			continue
		}

		value := strings.TrimSpace(strings.TrimPrefix(line, "NarHash: "))

		if strings.HasPrefix(value, "sha256:") {
			return strings.TrimPrefix(value, "sha256:")
		}

		return ""
	}

	return ""
}

func narinfoStoreHash(lines []string) string {
	for _, line := range lines {
		if !strings.HasPrefix(line, "StorePath: ") {
			continue
		}

		base := strings.TrimPrefix(line, "StorePath: ")

		if slash := strings.LastIndexByte(base, '/'); slash >= 0 {
			base = base[slash+1:]
		}

		if len(base) > 32 && base[32] == '-' {
			return base[:32]
		}

		return ""
	}

	return ""
}

func (proxier *Proxier) sign(body []byte) ([]byte, error) {
	lines := strings.Split(strings.TrimSuffix(string(body), "\n"), "\n")
	kept := make([]string, 0, len(lines))

	var (
		storePath  string
		narHash    string
		narSize    uint64
		references []string
	)

	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "Sig: "):
			continue
		case strings.HasPrefix(line, "StorePath: "):
			storePath = strings.TrimPrefix(line, "StorePath: ")
		case strings.HasPrefix(line, "NarHash: "):
			narHash = strings.TrimPrefix(line, "NarHash: ")
		case strings.HasPrefix(line, "NarSize: "):
			narSize, _ = strconv.ParseUint(strings.TrimPrefix(line, "NarSize: "), 10, 64)
		case strings.HasPrefix(line, "References: "):
			for _, name := range strings.Fields(strings.TrimPrefix(line, "References: ")) {
				references = append(references, proxier.StoreDir+"/"+name)
			}
		}

		kept = append(kept, line)
	}

	if storePath == "" || narHash == "" {
		return nil, errors.New("peer narinfo is missing StorePath or NarHash")
	}

	fingerprint := fmt.Sprintf("1;%s;%s;%d;%s", storePath, narHash, narSize, strings.Join(references, ","))

	signature, err := signString(proxier.SecretKey, fingerprint)

	if err != nil {
		return nil, err
	}

	kept = append(kept, "Sig: "+signature)

	return []byte(strings.Join(kept, "\n") + "\n"), nil
}

func (proxier *Proxier) cached(hashPart string) (cacheEntry, bool) {
	proxier.mu.Lock()
	defer proxier.mu.Unlock()

	entry, ok := proxier.cache[hashPart]

	if !ok || time.Now().After(entry.expires) {
		delete(proxier.cache, hashPart)
		return cacheEntry{}, false
	}

	return entry, true
}

func (proxier *Proxier) remember(hashPart string, body []byte, source, origin string, nar upstreamNar) {
	proxier.mu.Lock()
	defer proxier.mu.Unlock()

	proxier.cache[hashPart] = cacheEntry{
		body:        body,
		source:      source,
		origin:      origin,
		narPath:     nar.path,
		compression: nar.compression,
		expires:     time.Now().Add(proxier.PositiveTTL),
	}
}

func (proxier *Proxier) recentlyMissed(hashPart string) bool {
	proxier.mu.Lock()
	defer proxier.mu.Unlock()

	seen, ok := proxier.misses[hashPart]

	if !ok {
		return false
	}

	if time.Now().After(seen.Add(proxier.NegativeTTL)) {
		delete(proxier.misses, hashPart)
		return false
	}

	return true
}

func (proxier *Proxier) rememberMiss(hashPart string) {
	proxier.mu.Lock()
	defer proxier.mu.Unlock()

	proxier.misses[hashPart] = time.Now()
}
