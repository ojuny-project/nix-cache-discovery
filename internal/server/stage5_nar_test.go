package server

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/den/nix-cache-discovery/internal/store"
)

const narMagic = "nix-archive-1"

// stage5NarFixture builds the start of a real uncompressed NAR: the magic
// string with its 8-byte little-endian length and padding, then an open paren,
// then the payload.
func stage5NarFixture(payload string) []byte {
	var buffer bytes.Buffer

	writeNarString := func(value string) {
		_ = binary.Write(&buffer, binary.LittleEndian, uint64(len(value)))
		buffer.WriteString(value)

		for padding := (8 - len(value)%8) % 8; padding > 0; padding-- {
			buffer.WriteByte(0)
		}
	}

	writeNarString(narMagic)
	writeNarString("(")
	buffer.WriteString(payload)

	return buffer.Bytes()
}

type stage5Stream struct {
	reader  *bytes.Reader
	waitErr error
	readErr error
	closed  *atomic.Bool
}

func (stream *stage5Stream) Read(buffer []byte) (int, error) {
	if stream.reader != nil && stream.reader.Len() > 0 {
		if len(buffer) > 32768 {
			buffer = buffer[:32768]
		}
		return stream.reader.Read(buffer)
	}
	if stream.readErr != nil {
		return 0, stream.readErr
	}
	return 0, io.EOF
}

func (stream *stage5Stream) Close() error {
	if stream.closed != nil {
		stream.closed.Store(true)
	}
	return nil
}

func (stream *stage5Stream) Wait() error {
	return stream.waitErr
}

func stage5NewStream(body string, waitErr error) *stage5Stream {
	return &stage5Stream{reader: bytes.NewReader([]byte(body)), waitErr: waitErr}
}

func stage5StubDumpPath(t *testing.T, stream narStream, err error, seen *atomic.Value) {
	t.Helper()

	original := dumpPath
	t.Cleanup(func() { dumpPath = original })
	dumpPath = func(hashPart string) (narStream, error) {
		if seen != nil {
			seen.Store(hashPart)
		}
		return stream, err
	}
}

func stage5StubDumpLog(t *testing.T, data []byte, err error, seen *atomic.Value) {
	t.Helper()

	original := dumpLog
	t.Cleanup(func() { dumpLog = original })
	dumpLog = func(name string) ([]byte, error) {
		if seen != nil {
			seen.Store(name)
		}
		return data, err
	}
}

// INVENTORY: server.10.1
func TestStage5_server_10_1(t *testing.T) {
	var seen atomic.Value
	stage5StubDumpPath(t, stage5NewStream("NAR", nil), nil, &seen)
	stage5StubQuery(t,
		func(string) (string, error) { return "/nix/store/" + stage5Hash + "-hello", nil },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, nil },
	)
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/nar/"+stage5Hash+".nar")
	if response.Code != http.StatusOK || response.Body.String() != "NAR" {
		t.Fatalf("status = %d, body = %q", response.Code, response.Body.String())
	}
	if got := seen.Load(); got != stage5Hash {
		t.Fatalf("hash = %v", got)
	}
}

// INVENTORY: server.10.2
func TestStage5_server_10_2(t *testing.T) {
	var seen atomic.Value
	stage5StubDumpPath(t, stage5NewStream("NAR", nil), nil, &seen)
	stage5StubQuery(t,
		func(string) (string, error) { return "/nix/store/" + stage5Hash + "-hello", nil },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, nil },
	)
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/nar/"+stage5Hash+"-hello.nar")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
	if got := seen.Load(); got != stage5Hash {
		t.Fatalf("hash = %v", got)
	}
}

// INVENTORY: server.10.3
func TestStage5_server_10_3(t *testing.T) {
	var localHits atomic.Int32
	stage5StubDumpPath(t, stage5NewStream("NAR", nil), nil, nil)
	stage5StubQuery(t,
		func(string) (string, error) { localHits.Add(1); return "", store.ErrNotFound },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, store.ErrNotFound },
	)
	fallback := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) { w.Write(stage5NarFixture("proxied")) })
	server := stage5Server(t, Options{Proxier: stage5NewProxier(t, nil, []string{fallback.URL})})
	response := stage5Request(t, server, http.MethodGet, "/nar/short.nar")
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "No such path.") || localHits.Load() != 0 {
		t.Fatalf("status = %d, body = %q, local hits = %d", response.Code, response.Body.String(), localHits.Load())
	}
}

// INVENTORY: server.10.4
func TestStage5_server_10_4(t *testing.T) {
	var localHits atomic.Int32
	stage5StubQuery(t,
		func(string) (string, error) { localHits.Add(1); return "", store.ErrNotFound },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, store.ErrNotFound },
	)
	fallback := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) { w.Write(stage5NarFixture("proxied")) })
	server := stage5Server(t, Options{Proxier: stage5NewProxier(t, nil, []string{fallback.URL})})
	interior := strings.Repeat("a", 85)
	response := stage5Request(t, server, http.MethodGet, "/nar/"+interior+".nar")
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "No such path.") || localHits.Load() != 0 {
		t.Fatalf("status = %d, body = %q, local hits = %d", response.Code, response.Body.String(), localHits.Load())
	}
}

// INVENTORY: server.10.5
func TestStage5_server_10_5(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/nar/"+strings.Repeat("e", 32)+".nar")
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "Invalid path.") {
		t.Fatalf("status = %d, body = %q", response.Code, response.Body.String())
	}
}

// INVENTORY: server.10.6
func TestStage5_server_10_6(t *testing.T) {
	stage5StubQuery(t,
		func(string) (string, error) { return "", errors.New("store failure") },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, errors.New("store failure") },
	)
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/nar/"+stage5Hash+".nar")
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: server.10.7
func TestStage5_server_10_7(t *testing.T) {
	var peerHits atomic.Int32
	peer := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) { peerHits.Add(1) })
	stage5StubDumpPath(t, stage5NewStream("local", nil), nil, nil)
	stage5StubQuery(t,
		func(string) (string, error) { return "/nix/store/" + stage5Hash + "-hello", nil },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, nil },
	)
	server := stage5Server(t, Options{Proxier: stage5NewProxier(t, []string{peer.URL}, nil)})
	response := stage5Request(t, server, http.MethodGet, "/nar/"+stage5Hash+".nar")
	if response.Body.String() != "local" || peerHits.Load() != 0 {
		t.Fatalf("body = %q, peer hits = %d", response.Body.String(), peerHits.Load())
	}
}

// INVENTORY: server.10.8
func TestStage5_server_10_8(t *testing.T) {
	var seen atomic.Value
	stage5StubDumpPath(t, stage5NewStream("NAR", nil), nil, &seen)
	stage5StubQuery(t,
		func(string) (string, error) { return "/nix/store/" + stage5Hash + "-hello", nil },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, nil },
	)
	stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/nar/"+stage5Hash+".nar")
	if got := seen.Load(); got != stage5Hash {
		t.Fatalf("hash = %v", got)
	}
}

// A compressed nar request cannot be answered from the local store: the store
// only produces an uncompressed stream. Serving it under a .nar.zst URL makes
// the client fail with "input compression not recognized".
func TestStage5_server_10_9(t *testing.T) {
	var seen atomic.Value
	stage5StubDumpPath(t, stage5NewStream("local", nil), nil, &seen)
	stage5StubQuery(t,
		func(string) (string, error) { return "/nix/store/" + stage5Hash + "-hello", nil },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, nil },
	)
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/nar/"+stage5Hash+"-hello.nar.zst")
	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d, body = %q", response.Code, response.Body.String())
	}
	if seen.Load() != nil {
		t.Fatal("the local store was dumped for a compressed nar request")
	}
}

// The compressed request must reach the fallback, which streams the bytes the
// client's narinfo describes.
func TestStage5_server_10_10(t *testing.T) {
	var seen atomic.Value
	stage5StubDumpPath(t, stage5NewStream("local", nil), nil, &seen)
	stage5StubQuery(t,
		func(string) (string, error) { return "/nix/store/" + stage5Hash + "-hello", nil },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, nil },
	)
	var requested atomic.Value
	fallback := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) {
		requested.Store(r.URL.Path)
		w.Write([]byte{0x28, 0xb5, 0x2f, 0xfd})
		io.WriteString(w, "compressed-body")
	})
	server := stage5Server(t, Options{Proxier: stage5NewProxier(t, nil, []string{fallback.URL})})
	response := stage5Request(t, server, http.MethodGet, "/nar/"+stage5Hash+"-hello.nar.zst")
	if response.Body.String() != string([]byte{0x28, 0xb5, 0x2f, 0xfd})+"compressed-body" {
		t.Fatalf("body = %q", response.Body.String())
	}
	if seen.Load() != nil {
		t.Fatal("the local store was dumped for a compressed nar request")
	}
	if got := requested.Load(); got != "/nar/hello.nar.zst" {
		t.Fatalf("fallback path = %v", got)
	}
}

// INVENTORY: server.11.2
func TestStage5_server_11_2(t *testing.T) {
	for _, suffix := range []string{".nar.xz", ".nar.zst", ".nar.bz2"} {
		if !validNarPath("/nar/" + stage5Hash + "-hello" + suffix) {
			t.Fatalf("suffix %q was rejected", suffix)
		}
	}
}

// INVENTORY: server.11.4
func TestStage5_server_11_4(t *testing.T) {
	if validNarPath("/nar/a\\b.nar") {
		t.Fatal("a backslash was accepted")
	}
}

// INVENTORY: server.11.6
func TestStage5_server_11_6(t *testing.T) {
	for _, name := range []string{"/nar/a_b.nar", "/nar/a+b.nar"} {
		if validNarPath(name) {
			t.Fatalf("%q was accepted", name)
		}
	}
}

// INVENTORY: server.11.7
func TestStage5_server_11_7(t *testing.T) {
	if validNarPath("/nar/") {
		t.Fatal("an empty name was accepted")
	}
}

// INVENTORY: server.11.8
func TestStage5_server_11_8(t *testing.T) {
	logger, buffer := stage5Logger()
	server := stage5Server(t, Options{Logger: logger})
	response := stage5Request(t, server, http.MethodGet, "/nar/abc.txt")
	if response.Code != http.StatusBadRequest || !strings.Contains(buffer.String(), "invalid nar path") {
		t.Fatalf("status = %d, log = %q", response.Code, buffer.String())
	}
}

type stage5Writer struct {
	header  http.Header
	body    bytes.Buffer
	flushes int
	failAt  int
	failed  bool
}

func (writer *stage5Writer) Header() http.Header {
	if writer.header == nil {
		writer.header = make(http.Header)
	}
	return writer.header
}

func (writer *stage5Writer) WriteHeader(int) {}

func (writer *stage5Writer) Write(data []byte) (int, error) {
	if writer.failAt > 0 && writer.body.Len()+len(data) >= writer.failAt {
		writer.failed = true
		return 0, errors.New("client went away")
	}
	return writer.body.Write(data)
}

func (writer *stage5Writer) Flush() {}

func (writer *stage5Writer) probeFlush() {}

// INVENTORY: server.12.1
func TestStage5_server_12_1(t *testing.T) {
	stage5StubDumpPath(t, stage5NewStream("NAR", nil), nil, nil)
	stage5StubQuery(t,
		func(string) (string, error) { return "/nix/store/" + stage5Hash + "-hello", nil },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, nil },
	)
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/nar/"+stage5Hash+".nar")
	if response.Header().Get("Content-Type") != "text/plain" {
		t.Fatalf("Content-Type = %q", response.Header().Get("Content-Type"))
	}
}

type stage5FlushWriter struct {
	header  http.Header
	body    bytes.Buffer
	flushes int
}

func (writer *stage5FlushWriter) Header() http.Header {
	if writer.header == nil {
		writer.header = make(http.Header)
	}
	return writer.header
}

func (writer *stage5FlushWriter) WriteHeader(int) {}

func (writer *stage5FlushWriter) Write(data []byte) (int, error) {
	return writer.body.Write(data)
}

func (writer *stage5FlushWriter) Flush() {
	writer.flushes++
}

// INVENTORY: server.12.2
func TestStage5_server_12_2(t *testing.T) {
	stage5StubDumpPath(t, stage5NewStream(strings.Repeat("x", 200000), nil), nil, nil)
	stage5StubQuery(t,
		func(string) (string, error) { return "/nix/store/" + stage5Hash + "-hello", nil },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, nil },
	)
	writer := &stage5FlushWriter{}
	request := httptest.NewRequest(http.MethodGet, "/nar/"+stage5Hash+".nar", nil)
	request.RemoteAddr = "127.0.0.1:40001"
	stage5Server(t, Options{}).Handler().ServeHTTP(writer, request)
	if writer.body.Len() != 200000 {
		t.Fatalf("body length = %d", writer.body.Len())
	}
	if writer.flushes < 4 {
		t.Fatalf("flushes = %d", writer.flushes)
	}
}

// INVENTORY: server.12.3
func TestStage5_server_12_3(t *testing.T) {
	var closed atomic.Bool
	stream := stage5NewStream("NAR", nil)
	stream.closed = &closed
	stage5StubDumpPath(t, stream, nil, nil)
	stage5StubQuery(t,
		func(string) (string, error) { return "/nix/store/" + stage5Hash + "-hello", nil },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, nil },
	)
	stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/nar/"+stage5Hash+".nar")
	if !closed.Load() {
		t.Fatal("the stream was not closed")
	}
}

// INVENTORY: server.12.4
func TestStage5_server_12_4(t *testing.T) {
	stage5StubDumpPath(t, nil, errors.New("cannot dump"), nil)
	stage5StubQuery(t,
		func(string) (string, error) { return "/nix/store/" + stage5Hash + "-hello", nil },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, nil },
	)
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/nar/"+stage5Hash+".nar")
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "Cache unavailable.") {
		t.Fatalf("status = %d, body = %q", response.Code, response.Body.String())
	}
}

// INVENTORY: server.12.5
func TestStage5_server_12_5(t *testing.T) {
	logger, buffer := stage5Logger()
	stream := stage5NewStream("data", errors.New("dump failed"))
	stage5StubDumpPath(t, stream, nil, nil)
	stage5StubQuery(t,
		func(string) (string, error) { return "/nix/store/" + stage5Hash + "-hello", nil },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, nil },
	)
	response := stage5Request(t, stage5Server(t, Options{Logger: logger}), http.MethodGet, "/nar/"+stage5Hash+".nar")
	if response.Body.String() != "data" || !strings.Contains(buffer.String(), "nar dump failed") {
		t.Fatalf("body = %q, log = %q", response.Body.String(), buffer.String())
	}
}

// INVENTORY: server.12.6
func TestStage5_server_12_6(t *testing.T) {
	logger, buffer := stage5Logger()
	stage5StubDumpPath(t, stage5NewStream(strings.Repeat("x", 200000), nil), nil, nil)
	stage5StubQuery(t,
		func(string) (string, error) { return "/nix/store/" + stage5Hash + "-hello", nil },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, nil },
	)
	writer := &stage5Writer{failAt: 10000}
	request := httptest.NewRequest(http.MethodGet, "/nar/"+stage5Hash+".nar", nil)
	request.RemoteAddr = "127.0.0.1:40001"
	stage5Server(t, Options{Logger: logger}).Handler().ServeHTTP(writer, request)
	if !writer.failed || !strings.Contains(buffer.String(), "client went away during nar stream") {
		t.Fatalf("failed = %v, log = %q", writer.failed, buffer.String())
	}
}

type stage5ErrorStream struct {
	sent bool
}

func (stream *stage5ErrorStream) Read(buffer []byte) (int, error) {
	if !stream.sent {
		stream.sent = true
		return copy(buffer, "partial"), nil
	}
	return 0, errors.New("read failure")
}

func (stream *stage5ErrorStream) Close() error { return nil }
func (stream *stage5ErrorStream) Wait() error  { return nil }

// INVENTORY: server.12.7
func TestStage5_server_12_7(t *testing.T) {
	logger, buffer := stage5Logger()
	stage5StubDumpPath(t, &stage5ErrorStream{}, nil, nil)
	stage5StubQuery(t,
		func(string) (string, error) { return "/nix/store/" + stage5Hash + "-hello", nil },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, nil },
	)
	response := stage5Request(t, stage5Server(t, Options{Logger: logger}), http.MethodGet, "/nar/"+stage5Hash+".nar")
	if response.Body.String() != "partial" || !strings.Contains(buffer.String(), "nar stream interrupted") {
		t.Fatalf("body = %q, log = %q", response.Body.String(), buffer.String())
	}
}

// INVENTORY: server.13.1
func TestStage5_server_13_1(t *testing.T) {
	stage5StubQuery(t,
		func(string) (string, error) { return "", store.ErrNotFound },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, store.ErrNotFound },
	)
	fallback := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".narinfo") {
			io.WriteString(w, "StorePath: /nix/store/"+stage5Hash+"-hello\nNarHash: sha256:1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf\nNarSize: 1\nURL: nar/"+stage5Hash+".nar\n")
			return
		}
		w.Write(stage5NarFixture("proxied"))
	})
	server := stage5Server(t, Options{Proxier: stage5NewProxier(t, nil, []string{fallback.URL})})
	response := stage5Request(t, server, http.MethodGet, "/nar/"+stage5Hash+".nar")
	if !bytes.Equal(response.Body.Bytes(), stage5NarFixture("proxied")) {
		t.Fatalf("body = %q", response.Body.String())
	}
}

// INVENTORY: server.13.2
func TestStage5_server_13_2(t *testing.T) {
	stage5StubQuery(t,
		func(string) (string, error) { return "", store.ErrNotFound },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, store.ErrNotFound },
	)
	peer := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
	server := stage5Server(t, Options{Proxier: stage5NewProxier(t, []string{peer.URL}, nil)})
	response := stage5Request(t, server, http.MethodGet, "/nar/"+stage5Hash+".nar")
	if response.Code != http.StatusNotFound || response.Header().Get("Retry-After") != "" {
		t.Fatalf("status = %d, Retry-After = %q", response.Code, response.Header().Get("Retry-After"))
	}
}

// INVENTORY: server.13.3
func TestStage5_server_13_3(t *testing.T) {
	stage5StubQuery(t,
		func(string) (string, error) { return "", store.ErrNotFound },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, store.ErrNotFound },
	)
	peer := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotFound) })
	server := stage5Server(t, Options{Proxier: stage5NewProxier(t, []string{peer.URL}, nil)})
	response := stage5Request(t, server, http.MethodGet, "/nar/"+stage5Hash+".nar")
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "No such path.") {
		t.Fatalf("status = %d, body = %q", response.Code, response.Body.String())
	}
}

// INVENTORY: server.13.4
func TestStage5_server_13_4(t *testing.T) {
	var hits atomic.Int32
	peer := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) { hits.Add(1) })
	stage5StubQuery(t,
		func(string) (string, error) { return "", store.ErrNotFound },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, store.ErrNotFound },
	)
	server := stage5Server(t, Options{Proxier: stage5NewProxier(t, []string{peer.URL}, nil)})
	request := httptest.NewRequest(http.MethodGet, "/nar/"+stage5Hash+".nar", nil)
	request.RemoteAddr = "127.0.0.1:40001"
	request.Header.Set("X-Nix-Cache-Discovery-Hops", "2")
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusNotFound || hits.Load() != 0 {
		t.Fatalf("status = %d, hits = %d", response.Code, hits.Load())
	}
}

// INVENTORY: server.13.5
func TestStage5_server_13_5(t *testing.T) {
	logger, buffer := stage5Logger()
	stage5StubQuery(t,
		func(string) (string, error) { return "", store.ErrNotFound },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, store.ErrNotFound },
	)
	peer := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
	proxier := stage5NewProxier(t, []string{peer.URL}, nil)
	proxier.WaitTimeout = 0
	server := stage5Server(t, Options{Logger: logger, Proxier: proxier})
	stage5Request(t, server, http.MethodGet, "/nar/"+stage5Hash+".nar")
	if !strings.Contains(buffer.String(), "cache source unavailable") {
		t.Fatalf("log = %q", buffer.String())
	}
}

// INVENTORY: server.13.6
func TestStage5_server_13_6(t *testing.T) {
	var peerHits atomic.Int32
	peer := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) {
		peerHits.Add(1)
		io.WriteString(w, "proxied")
	})
	stage5StubDumpPath(t, stage5NewStream("local", nil), nil, nil)
	stage5StubQuery(t,
		func(string) (string, error) { return "/nix/store/" + stage5Hash + "-hello", nil },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, nil },
	)
	server := stage5Server(t, Options{Proxier: stage5NewProxier(t, []string{peer.URL}, nil)})
	response := stage5Request(t, server, http.MethodGet, "/nar/"+stage5Hash+".nar")
	if response.Body.String() != "local" || peerHits.Load() != 0 {
		t.Fatalf("body = %q, peer hits = %d", response.Body.String(), peerHits.Load())
	}
}

// INVENTORY: server.13.7
func TestStage5_server_13_7(t *testing.T) {
	stage5StubQuery(t,
		func(string) (string, error) { return "", store.ErrNotFound },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, store.ErrNotFound },
	)
	peer := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) { w.Write(stage5NarFixture("unmodified-body")) })
	server := stage5Server(t, Options{Proxier: stage5NewProxier(t, []string{peer.URL}, nil)})
	response := stage5Request(t, server, http.MethodGet, "/nar/"+stage5Hash+".nar")
	if !bytes.Equal(response.Body.Bytes(), stage5NarFixture("unmodified-body")) {
		t.Fatalf("body = %q", response.Body.String())
	}
}

// INVENTORY: server.14.1
func TestStage5_server_14_1(t *testing.T) {
	var seen atomic.Value
	name := strings.Repeat("a", 32) + "-hello"
	stage5StubDumpLog(t, []byte("log"), nil, &seen)
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/log/"+name)
	if response.Code != http.StatusOK || seen.Load() != name {
		t.Fatalf("status = %d, name = %v", response.Code, seen.Load())
	}
}

// INVENTORY: server.14.2
func TestStage5_server_14_2(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/log/short")
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "Invalid path.") {
		t.Fatalf("status = %d, body = %q", response.Code, response.Body.String())
	}
}

// INVENTORY: server.14.3
func TestStage5_server_14_3(t *testing.T) {
	stage5StubDumpLog(t, []byte("build log"), nil, nil)
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/log/"+strings.Repeat("a", 32))
	if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "text/plain" {
		t.Fatalf("status = %d, Content-Type = %q", response.Code, response.Header().Get("Content-Type"))
	}
}

// INVENTORY: server.14.4
func TestStage5_server_14_4(t *testing.T) {
	stage5StubDumpLog(t, nil, store.ErrNotFound, nil)
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/log/"+strings.Repeat("a", 32))
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "No such path.") {
		t.Fatalf("status = %d, body = %q", response.Code, response.Body.String())
	}
}

// INVENTORY: server.14.5
func TestStage5_server_14_5(t *testing.T) {
	stage5StubDumpLog(t, nil, errors.New("store failure"), nil)
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/log/"+strings.Repeat("a", 32))
	if response.Code != http.StatusInternalServerError || !strings.Contains(response.Body.String(), "Internal server error.") {
		t.Fatalf("status = %d, body = %q", response.Code, response.Body.String())
	}
}

// INVENTORY: server.14.6
func TestStage5_server_14_6(t *testing.T) {
	var seen atomic.Value
	name := strings.Repeat("a", 16) + "/" + strings.Repeat("b", 16)
	stage5StubDumpLog(t, []byte("log"), nil, &seen)
	stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/log/"+name)
	if seen.Load() != name {
		t.Fatalf("name = %v", seen.Load())
	}
}

// INVENTORY: server.14.7
func TestStage5_server_14_7(t *testing.T) {
	stage5StubDumpLog(t, []byte{}, nil, nil)
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/log/"+strings.Repeat("a", 32))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: server.15.1
func TestStage5_server_15_1(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/nix-cache-info")
	if response.Header().Get("Content-Type") != "text/plain" {
		t.Fatalf("Content-Type = %q", response.Header().Get("Content-Type"))
	}
}

// INVENTORY: server.15.2
func TestStage5_server_15_2(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/.nix-cache-discovery/v1/info")
	if response.Header().Get("Content-Type") != "text/plain" {
		t.Fatalf("Content-Type = %q", response.Header().Get("Content-Type"))
	}
}

// INVENTORY: server.15.3
func TestStage5_server_15_3(t *testing.T) {
	stage5StubPathInfo(t, stage5FixtureInfo())
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/"+stage5Hash+".narinfo")
	if response.Header().Get("Content-Type") != "text/x-nix-narinfo" {
		t.Fatalf("Content-Type = %q", response.Header().Get("Content-Type"))
	}
}

// INVENTORY: server.15.4
func TestStage5_server_15_4(t *testing.T) {
	stage5StubDumpPath(t, stage5NewStream("NAR", nil), nil, nil)
	stage5StubQuery(t,
		func(string) (string, error) { return "/nix/store/" + stage5Hash + "-hello", nil },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, nil },
	)
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/nar/"+stage5Hash+".nar")
	if response.Header().Get("Content-Type") != "text/plain" {
		t.Fatalf("Content-Type = %q", response.Header().Get("Content-Type"))
	}
}

// INVENTORY: server.15.5
func TestStage5_server_15_5(t *testing.T) {
	stage5StubDumpLog(t, []byte("log"), nil, nil)
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/log/"+strings.Repeat("a", 32))
	if response.Header().Get("Content-Type") != "text/plain" {
		t.Fatalf("Content-Type = %q", response.Header().Get("Content-Type"))
	}
}

// INVENTORY: server.15.6
func TestStage5_server_15_6(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, sourcesPath)
	if response.Header().Get("Content-Type") != "text/plain" {
		t.Fatalf("Content-Type = %q", response.Header().Get("Content-Type"))
	}
}

// INVENTORY: server.15.7
func TestStage5_server_15_7(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/nar/abc.txt")
	if response.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("Content-Type = %q", response.Header().Get("Content-Type"))
	}
}
