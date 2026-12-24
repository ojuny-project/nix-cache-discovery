package server

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/den/nix-cache-discovery/internal/proxy"
	"github.com/den/nix-cache-discovery/internal/registry"
	"github.com/den/nix-cache-discovery/internal/store"
)

const stage5Hash = "0123456789abcdfghijklmnpqrsvwxyz"

func stage5Logger() (*slog.Logger, *bytes.Buffer) {
	buffer := &bytes.Buffer{}
	return slog.New(slog.NewTextHandler(buffer, &slog.HandlerOptions{Level: slog.LevelDebug})), buffer
}

func stage5NewProxier(t *testing.T, peers, fallbacks []string) *proxy.Proxier {
	t.Helper()

	peersRegistry := registry.New()
	for _, url := range peers {
		peersRegistry.Mark(registry.Peer{ID: url, URL: url, Addr: netip.MustParseAddr("127.0.0.1")})
	}
	logger, _ := stage5Logger()
	proxier := proxy.New(peersRegistry, "/nix/store", "", "self", fallbacks, nil, false, time.Second, 0, "http", logger)
	proxier.WaitTimeout = 200 * time.Millisecond
	proxier.PollInterval = 10 * time.Millisecond
	return proxier
}

func stage5Server(t *testing.T, options Options) *Server {
	t.Helper()

	if options.Logger == nil {
		options.Logger, _ = stage5Logger()
	}
	if options.Proxier == nil {
		options.Proxier = stage5NewProxier(t, nil, nil)
	}
	return New(options)
}

func stage5Request(t *testing.T, server *Server, method, path string) *httptest.ResponseRecorder {
	t.Helper()

	request := httptest.NewRequest(method, path, nil)
	request.RemoteAddr = "127.0.0.1:40001"
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	return response
}

func stage5HTTP(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

func stage5StubQuery(t *testing.T, query func(string) (string, error), info func(string) (store.PathInfo, error)) {
	t.Helper()

	originalQuery := queryPathFromHashPart
	originalInfo := queryPathInfo
	t.Cleanup(func() {
		queryPathFromHashPart = originalQuery
		queryPathInfo = originalInfo
	})
	queryPathFromHashPart = query
	queryPathInfo = info
}

func stage5StubPathInfo(t *testing.T, info store.PathInfo) {
	t.Helper()

	stage5StubQuery(t,
		func(string) (string, error) { return info.StorePath, nil },
		func(string) (store.PathInfo, error) { return info, nil },
	)
}

func stage5FixtureInfo() store.PathInfo {
	return store.PathInfo{
		StorePath:  "/nix/store/" + stage5Hash + "-hello",
		NarHash:    "sha256:1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf",
		NarSize:    1234,
		References: []string{"/nix/store/" + stage5Hash + "-glibc"},
		Deriver:    "/nix/store/" + stage5Hash + "-hello.drv",
	}
}

// INVENTORY: server.1.1
func TestStage5_server_1_1(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{StoreDir: "/nix/store", Priority: 30}), http.MethodGet, "/nix-cache-info")
	if !strings.HasPrefix(response.Body.String(), "StoreDir: /nix/store") {
		t.Fatalf("body = %q", response.Body.String())
	}
}

// INVENTORY: server.1.2
func TestStage5_server_1_2(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{InstanceID: "self"}), http.MethodGet, "/.nix-cache-discovery/v1/info")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "id=self") {
		t.Fatalf("status = %d, body = %q", response.Code, response.Body.String())
	}
}

// INVENTORY: server.1.3
func TestStage5_server_1_3(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/.nix-cache-discovery/v1/sources")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: server.1.4
func TestStage5_server_1_4(t *testing.T) {
	stage5StubPathInfo(t, stage5FixtureInfo())
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/"+stage5Hash+".narinfo")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "StorePath:") {
		t.Fatalf("status = %d, body = %q", response.Code, response.Body.String())
	}
}

// INVENTORY: server.1.5
func TestStage5_server_1_5(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/nar/abc.txt")
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: server.1.6
func TestStage5_server_1_6(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/log/short")
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: server.1.7
func TestStage5_server_1_7(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/unknown")
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "File not found.") {
		t.Fatalf("status = %d, body = %q", response.Code, response.Body.String())
	}
}

// INVENTORY: server.1.8
func TestStage5_server_1_8(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/nix-cache-info/")
	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: server.1.9
func TestStage5_server_1_9(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{StoreDir: "/nix/store"}), http.MethodPost, "/nix-cache-info")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "StoreDir:") {
		t.Fatalf("status = %d, body = %q", response.Code, response.Body.String())
	}
}

// INVENTORY: server.1.10
func TestStage5_server_1_10(t *testing.T) {
	server := stage5Server(t, Options{Allowlist: []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}})
	request := httptest.NewRequest(http.MethodGet, "/nix-cache-info", nil)
	request.RemoteAddr = "10.0.0.3:40001"
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: server.2.1
func TestStage5_server_2_1(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{StoreDir: "/nix/store", Priority: 30}), http.MethodGet, "/nix-cache-info")
	want := "StoreDir: /nix/store\nWantMassQuery: 1\nPriority: 30\n"
	if response.Body.String() != want {
		t.Fatalf("body = %q, want %q", response.Body.String(), want)
	}
}

// INVENTORY: server.2.2
func TestStage5_server_2_2(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{StoreDir: "/custom/store"}), http.MethodGet, "/nix-cache-info")
	if !strings.Contains(response.Body.String(), "StoreDir: /custom/store\n") {
		t.Fatalf("body = %q", response.Body.String())
	}
}

// INVENTORY: server.2.3
func TestStage5_server_2_3(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/nix-cache-info")
	if !strings.Contains(response.Body.String(), "WantMassQuery: 1\n") {
		t.Fatalf("body = %q", response.Body.String())
	}
}

// INVENTORY: server.2.4
func TestStage5_server_2_4(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{Priority: 77}), http.MethodGet, "/nix-cache-info")
	if !strings.Contains(response.Body.String(), "Priority: 77\n") {
		t.Fatalf("body = %q", response.Body.String())
	}
}

// INVENTORY: server.2.5
func TestStage5_server_2_5(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/nix-cache-info")
	if response.Header().Get("Content-Type") != "text/plain" {
		t.Fatalf("Content-Type = %q", response.Header().Get("Content-Type"))
	}
}

// INVENTORY: server.2.6
func TestStage5_server_2_6(t *testing.T) {
	var hits atomic.Int32
	peer := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) { hits.Add(1) })
	response := stage5Request(t, stage5Server(t, Options{Proxier: stage5NewProxier(t, []string{peer.URL}, nil)}), http.MethodGet, "/nix-cache-info")
	if response.Code != http.StatusOK || hits.Load() != 0 {
		t.Fatalf("status = %d, peer hits = %d", response.Code, hits.Load())
	}
}

// INVENTORY: server.2.7
func TestStage5_server_2_7(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/nix-cache-info")
	body := response.Body.String()
	if strings.HasSuffix(body, "\n\n") || !strings.HasSuffix(body, "\n") {
		t.Fatalf("body = %q", body)
	}
}

// INVENTORY: server.3.1
func TestStage5_server_3_1(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{InstanceID: "id-7", Port: 5000}), http.MethodGet, "/.nix-cache-discovery/v1/info")
	lines := strings.Split(strings.TrimSuffix(response.Body.String(), "\n"), "\n")
	if len(lines) != 5 || !strings.HasPrefix(lines[0], "id=") || !strings.HasPrefix(lines[1], "version=") || !strings.HasPrefix(lines[2], "port=") || !strings.HasPrefix(lines[3], "hostname=") || !strings.HasPrefix(lines[4], "availability=") {
		t.Fatalf("body = %q", response.Body.String())
	}
}

// INVENTORY: server.3.2
func TestStage5_server_3_2(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/.nix-cache-discovery/v1/info")
	if !strings.Contains(response.Body.String(), "version=1\n") {
		t.Fatalf("body = %q", response.Body.String())
	}
}

// INVENTORY: server.3.3
func TestStage5_server_3_3(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{Port: 5055}), http.MethodGet, "/.nix-cache-discovery/v1/info")
	if !strings.Contains(response.Body.String(), "port=5055\n") {
		t.Fatalf("body = %q", response.Body.String())
	}
}

// INVENTORY: server.3.4
func TestStage5_server_3_4(t *testing.T) {
	original := hostnameOS
	t.Cleanup(func() { hostnameOS = original })
	hostnameOS = func() (string, error) { return "buildbox", nil }
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/.nix-cache-discovery/v1/info")
	if !strings.Contains(response.Body.String(), "hostname=buildbox\n") {
		t.Fatalf("body = %q", response.Body.String())
	}
}

// INVENTORY: server.3.5
func TestStage5_server_3_5(t *testing.T) {
	original := hostnameOS
	t.Cleanup(func() { hostnameOS = original })
	hostnameOS = func() (string, error) { return "", errors.New("unavailable") }
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/.nix-cache-discovery/v1/info")
	if !strings.Contains(response.Body.String(), "hostname=\n") {
		t.Fatalf("body = %q", response.Body.String())
	}
}

// INVENTORY: server.3.6
func TestStage5_server_3_6(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/.nix-cache-discovery/v1/info")
	if response.Header().Get("Content-Type") != "text/plain" {
		t.Fatalf("Content-Type = %q", response.Header().Get("Content-Type"))
	}
}

// INVENTORY: server.3.7
func TestStage5_server_3_7(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/.nix-cache-discovery/v1/info")
	for _, line := range strings.Split(strings.TrimSuffix(response.Body.String(), "\n"), "\n") {
		if !strings.Contains(line, "=") {
			t.Fatalf("line is not key=value: %q", line)
		}
	}
}

// INVENTORY: server.4.1
func TestStage5_server_4_1(t *testing.T) {
	proxier := stage5NewProxier(t, nil, nil)
	proxier.RecordLocal("aaaa0000000000000000000000000000")
	proxier.RecordLocal("bbbb0000000000000000000000000000")
	response := stage5Request(t, stage5Server(t, Options{Proxier: proxier}), http.MethodGet, sourcesPath)
	if !strings.Contains(response.Body.String(), "aaaa0000000000000000000000000000 localhost") || !strings.Contains(response.Body.String(), "bbbb0000000000000000000000000000 localhost") {
		t.Fatalf("body = %q", response.Body.String())
	}
}

// INVENTORY: server.4.3
func TestStage5_server_4_3(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, sourcesPath, nil)
	request.RemoteAddr = "not-an-address"
	response := httptest.NewRecorder()
	stage5Server(t, Options{}).handleSources(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: server.4.4
func TestStage5_server_4_4(t *testing.T) {
	proxier := stage5NewProxier(t, nil, nil)
	proxier.RecordLocal("bbbb0000000000000000000000000000")
	proxier.RecordLocal("aaaa0000000000000000000000000000")
	response := stage5Request(t, stage5Server(t, Options{Proxier: proxier}), http.MethodGet, sourcesPath)
	lines := strings.Split(strings.TrimSuffix(response.Body.String(), "\n"), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "aaaa") {
		t.Fatalf("body = %q", response.Body.String())
	}
}

// INVENTORY: server.4.5
func TestStage5_server_4_5(t *testing.T) {
	proxier := stage5NewProxier(t, nil, nil)
	proxier.RecordLocal("aaaa0000000000000000000000000000")
	response := stage5Request(t, stage5Server(t, Options{Proxier: proxier}), http.MethodGet, sourcesPath)
	if response.Body.String() != "aaaa0000000000000000000000000000 localhost\n" {
		t.Fatalf("body = %q", response.Body.String())
	}
}

// INVENTORY: server.4.6
func TestStage5_server_4_6(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, sourcesPath)
	if response.Code != http.StatusOK || response.Body.String() != "" {
		t.Fatalf("status = %d, body = %q", response.Code, response.Body.String())
	}
}

// INVENTORY: server.4.7
func TestStage5_server_4_7(t *testing.T) {
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, sourcesPath)
	if response.Header().Get("Content-Type") != "text/plain" {
		t.Fatalf("Content-Type = %q", response.Header().Get("Content-Type"))
	}
}

func stage5MissServer(t *testing.T) (*Server, *atomic.Int32) {
	t.Helper()

	var hits atomic.Int32
	peer := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNotFound)
	})
	stage5StubQuery(t,
		func(string) (string, error) { return "", store.ErrNotFound },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, store.ErrNotFound },
	)
	return stage5Server(t, Options{Proxier: stage5NewProxier(t, []string{peer.URL}, nil)}), &hits
}

// INVENTORY: server.5.2
func TestStage5_server_5_2(t *testing.T) {
	server, _ := stage5MissServer(t)
	for _, hash := range []string{strings.Repeat("a", 31), strings.Repeat("a", 33)} {
		response := stage5Request(t, server, http.MethodGet, "/"+hash+".narinfo")
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "Invalid path.") {
			t.Fatalf("hash length %d: status = %d, body = %q", len(hash), response.Code, response.Body.String())
		}
	}
}

// INVENTORY: server.5.3
func TestStage5_server_5_3(t *testing.T) {
	server, _ := stage5MissServer(t)
	for _, character := range []string{"e", "o", "t", "u"} {
		hash := strings.Repeat("a", 31) + character
		response := stage5Request(t, server, http.MethodGet, "/"+hash+".narinfo")
		if response.Code != http.StatusBadRequest {
			t.Fatalf("%q: status = %d", character, response.Code)
		}
	}
}

// INVENTORY: server.5.4
func TestStage5_server_5_4(t *testing.T) {
	allowed := "0123456789abcdfghijklmnpqrsvwxyz"
	hash := strings.Repeat(allowed, 2)
	if !validHashPart(hash) {
		t.Fatalf("allowed characters were rejected: %q", hash)
	}
}

// INVENTORY: server.5.5
func TestStage5_server_5_5(t *testing.T) {
	var seen atomic.Value
	stage5StubQuery(t,
		func(hash string) (string, error) { seen.Store(hash); return "", store.ErrNotFound },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, store.ErrNotFound },
	)
	server := stage5Server(t, Options{})
	stage5Request(t, server, http.MethodGet, "/"+stage5Hash+".narinfo")
	if got := seen.Load(); got != stage5Hash {
		t.Fatalf("hash = %v", got)
	}
}

// INVENTORY: server.5.6
func TestStage5_server_5_6(t *testing.T) {
	var seen atomic.Value
	stage5StubQuery(t,
		func(hash string) (string, error) { seen.Store(hash); return "", store.ErrNotFound },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, store.ErrNotFound },
	)
	stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/"+stage5Hash+".narinfo")
	if got := seen.Load(); got != stage5Hash {
		t.Fatalf("hash = %v", got)
	}
}

// INVENTORY: server.5.7
func TestStage5_server_5_7(t *testing.T) {
	server, _ := stage5MissServer(t)
	response := stage5Request(t, server, http.MethodGet, "/"+strings.Repeat("A", 32)+".narinfo")
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: server.5.8
func TestStage5_server_5_8(t *testing.T) {
	server, _ := stage5MissServer(t)
	response := stage5Request(t, server, http.MethodGet, "/short.narinfo")
	if !strings.HasPrefix(response.Body.String(), "Invalid path.") || !strings.HasSuffix(response.Body.String(), "\n") {
		t.Fatalf("body = %q", response.Body.String())
	}
}

// INVENTORY: server.6.1
func TestStage5_server_6_1(t *testing.T) {
	var peerHits atomic.Int32
	peer := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) { peerHits.Add(1) })
	stage5StubPathInfo(t, stage5FixtureInfo())
	server := stage5Server(t, Options{Proxier: stage5NewProxier(t, []string{peer.URL}, nil)})
	response := stage5Request(t, server, http.MethodGet, "/"+stage5Hash+".narinfo")
	if response.Code != http.StatusOK || peerHits.Load() != 0 {
		t.Fatalf("status = %d, peer hits = %d", response.Code, peerHits.Load())
	}
}

// INVENTORY: server.6.2
func TestStage5_server_6_2(t *testing.T) {
	stage5StubPathInfo(t, stage5FixtureInfo())
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/"+stage5Hash+".narinfo")
	if !strings.Contains(response.Body.String(), "StorePath: /nix/store/"+stage5Hash+"-hello\n") {
		t.Fatalf("body = %q", response.Body.String())
	}
}

// INVENTORY: server.6.3
func TestStage5_server_6_3(t *testing.T) {
	stage5StubQuery(t,
		func(string) (string, error) { return "/nix/store/" + stage5Hash + "-hello", nil },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, errors.New("store failure") },
	)
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/"+stage5Hash+".narinfo")
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "Cache unavailable.") {
		t.Fatalf("status = %d, body = %q", response.Code, response.Body.String())
	}
}

// INVENTORY: server.6.4
func TestStage5_server_6_4(t *testing.T) {
	var peerHits atomic.Int32
	peer := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) { peerHits.Add(1) })
	stage5StubPathInfo(t, stage5FixtureInfo())
	server := stage5Server(t, Options{Proxier: stage5NewProxier(t, []string{peer.URL}, nil)})
	stage5Request(t, server, http.MethodGet, "/"+stage5Hash+".narinfo")
	stage5Request(t, server, http.MethodGet, "/"+stage5Hash+".narinfo")
	if peerHits.Load() != 0 {
		t.Fatalf("peer hits = %d", peerHits.Load())
	}
}

// INVENTORY: server.6.5
func TestStage5_server_6_5(t *testing.T) {
	stage5StubPathInfo(t, stage5FixtureInfo())
	// A peer URL that cannot be reached still leaves the local path servable.
	server := stage5Server(t, Options{Proxier: stage5NewProxier(t, []string{"http://127.0.0.1:1"}, nil)})
	response := stage5Request(t, server, http.MethodGet, "/"+stage5Hash+".narinfo")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: server.6.6
func TestStage5_server_6_6(t *testing.T) {
	stage5StubPathInfo(t, stage5FixtureInfo())
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/"+stage5Hash+".narinfo")
	if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "text/x-nix-narinfo" {
		t.Fatalf("status = %d, Content-Type = %q", response.Code, response.Header().Get("Content-Type"))
	}
}

// INVENTORY: server.6.7
func TestStage5_server_6_7(t *testing.T) {
	fallback := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "StorePath: /nix/store/"+stage5Hash+"-hello\nNarHash: sha256:1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf\nNarSize: 1\n")
	})
	stage5StubQuery(t,
		func(string) (string, error) { return "", store.ErrNotFound },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, store.ErrNotFound },
	)
	server := stage5Server(t, Options{Proxier: stage5NewProxier(t, nil, []string{fallback.URL})})
	response := stage5Request(t, server, http.MethodGet, "/"+stage5Hash+".narinfo")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %q", response.Code, response.Body.String())
	}
}

// INVENTORY: server.7.1
func TestStage5_server_7_1(t *testing.T) {
	server, _ := stage5MissServer(t)
	response := stage5Request(t, server, http.MethodGet, "/"+stage5Hash+".narinfo")
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "No such path.") {
		t.Fatalf("status = %d, body = %q", response.Code, response.Body.String())
	}
}

// INVENTORY: server.7.2
func TestStage5_server_7_2(t *testing.T) {
	var hits atomic.Int32
	peer := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) { hits.Add(1) })
	peers := registry.New()
	peers.Mark(registry.Peer{ID: "peer-1", URL: peer.URL, Addr: netip.MustParseAddr("192.168.1.7")})
	stage5StubQuery(t,
		func(string) (string, error) { return "", store.ErrNotFound },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, store.ErrNotFound },
	)
	server := stage5Server(t, Options{Peers: peers, Allowlist: []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}, Proxier: stage5NewProxier(t, []string{peer.URL}, nil)})
	request := httptest.NewRequest(http.MethodGet, "/"+stage5Hash+".narinfo", nil)
	request.RemoteAddr = "192.168.1.7:40001"
	request.Header.Set(proxy.PeerHeader, "peer-1")
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusNotFound || hits.Load() != 0 {
		t.Fatalf("status = %d, hits = %d", response.Code, hits.Load())
	}
}

// INVENTORY: server.7.3
func TestStage5_server_7_3(t *testing.T) {
	server, hits := stage5MissServer(t)
	request := httptest.NewRequest(http.MethodGet, "/"+stage5Hash+".narinfo", nil)
	request.RemoteAddr = "127.0.0.1:40001"
	request.Header.Set(proxy.HopsHeader, "2")
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusNotFound || hits.Load() != 0 {
		t.Fatalf("status = %d, hits = %d", response.Code, hits.Load())
	}
}

// INVENTORY: server.7.4
func TestStage5_server_7_4(t *testing.T) {
	server, _ := stage5MissServer(t)
	response := stage5Request(t, server, http.MethodGet, "/"+stage5Hash+".narinfo")
	if !strings.HasSuffix(response.Body.String(), "\n") || response.Header().Get("Retry-After") != "" {
		t.Fatalf("body = %q, Retry-After = %q", response.Body.String(), response.Header().Get("Retry-After"))
	}
}

// INVENTORY: server.7.5
func TestStage5_server_7_5(t *testing.T) {
	server, hits := stage5MissServer(t)
	stage5Request(t, server, http.MethodGet, "/"+stage5Hash+".narinfo")
	stage5Request(t, server, http.MethodGet, "/"+stage5Hash+".narinfo")
	if hits.Load() != 1 {
		t.Fatalf("hits = %d", hits.Load())
	}
}

// INVENTORY: server.7.6
func TestStage5_server_7_6(t *testing.T) {
	var peerHits atomic.Int32
	peer := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) {
		peerHits.Add(1)
		w.WriteHeader(http.StatusNotFound)
	})
	var fallbackHits atomic.Int32
	fallback := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) {
		fallbackHits.Add(1)
		w.WriteHeader(http.StatusNotFound)
	})
	stage5StubQuery(t,
		func(string) (string, error) { return "", store.ErrNotFound },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, store.ErrNotFound },
	)
	server := stage5Server(t, Options{Proxier: stage5NewProxier(t, []string{peer.URL}, []string{fallback.URL})})
	response := stage5Request(t, server, http.MethodGet, "/"+stage5Hash+".narinfo")
	if response.Code != http.StatusNotFound || peerHits.Load() != 1 || fallbackHits.Load() != 1 {
		t.Fatalf("status = %d, peer hits = %d, fallback hits = %d", response.Code, peerHits.Load(), fallbackHits.Load())
	}
}

func stage5FailingServer(t *testing.T, status int) (*Server, *atomic.Int32) {
	t.Helper()

	var hits atomic.Int32
	peer := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(status)
	})
	stage5StubQuery(t,
		func(string) (string, error) { return "", store.ErrNotFound },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, store.ErrNotFound },
	)
	proxier := stage5NewProxier(t, []string{peer.URL}, nil)
	proxier.WaitTimeout = 0
	return stage5Server(t, Options{Proxier: proxier}), &hits
}

// INVENTORY: server.8.1
func TestStage5_server_8_1(t *testing.T) {
	server, _ := stage5FailingServer(t, http.StatusServiceUnavailable)
	response := stage5Request(t, server, http.MethodGet, "/"+stage5Hash+".narinfo")
	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: server.8.2
func TestStage5_server_8_2(t *testing.T) {
	server, _ := stage5FailingServer(t, http.StatusServiceUnavailable)
	response := stage5Request(t, server, http.MethodGet, "/"+stage5Hash+".narinfo")
	if response.Header().Get("Retry-After") != "" {
		t.Fatalf("Retry-After = %q", response.Header().Get("Retry-After"))
	}
}

// INVENTORY: server.8.3
func TestStage5_server_8_3(t *testing.T) {
	server, _ := stage5FailingServer(t, http.StatusServiceUnavailable)
	response := stage5Request(t, server, http.MethodGet, "/"+stage5Hash+".narinfo")
	if !strings.Contains(response.Body.String(), "No such path.") || !strings.HasSuffix(response.Body.String(), "\n") {
		t.Fatalf("body = %q", response.Body.String())
	}
}

// INVENTORY: server.8.4
func TestStage5_server_8_4(t *testing.T) {
	logger, buffer := stage5Logger()
	server, _ := stage5FailingServer(t, http.StatusServiceUnavailable)
	server.options.Logger = logger
	stage5Request(t, server, http.MethodGet, "/"+stage5Hash+".narinfo")
	if !strings.Contains(buffer.String(), "cache source unavailable") || !strings.Contains(buffer.String(), stage5Hash) {
		t.Fatalf("log = %q", buffer.String())
	}
}

// INVENTORY: server.8.5
func TestStage5_server_8_5(t *testing.T) {
	server, hits := stage5FailingServer(t, http.StatusServiceUnavailable)
	request := httptest.NewRequest(http.MethodGet, "/"+stage5Hash+".narinfo", nil)
	request.RemoteAddr = "127.0.0.1:40001"
	request.Header.Set(proxy.HopsHeader, "2")
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusNotFound || hits.Load() != 0 {
		t.Fatalf("status = %d, hits = %d", response.Code, hits.Load())
	}
}

// INVENTORY: server.8.6
func TestStage5_server_8_6(t *testing.T) {
	peer := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	fallback := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "StorePath: /nix/store/"+stage5Hash+"-hello\nNarHash: sha256:1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf\nNarSize: 1\n")
	})
	stage5StubQuery(t,
		func(string) (string, error) { return "", store.ErrNotFound },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, store.ErrNotFound },
	)
	server := stage5Server(t, Options{Proxier: stage5NewProxier(t, []string{peer.URL}, []string{fallback.URL})})
	response := stage5Request(t, server, http.MethodGet, "/"+stage5Hash+".narinfo")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: server.8.7
func TestStage5_server_8_7(t *testing.T) {
	server, _ := stage5FailingServer(t, http.StatusNotFound)
	response := stage5Request(t, server, http.MethodGet, "/"+stage5Hash+".narinfo")
	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: server.9.1
func TestStage5_server_9_1(t *testing.T) {
	stage5StubQuery(t,
		func(string) (string, error) { return "/nix/store/short", nil },
		func(string) (store.PathInfo, error) { return store.PathInfo{StorePath: "/nix/store/short"}, nil },
	)
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/"+stage5Hash+".narinfo")
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "Cache unavailable.") {
		t.Fatalf("status = %d, body = %q", response.Code, response.Body.String())
	}
}

// INVENTORY: server.9.2
func TestStage5_server_9_2(t *testing.T) {
	stage5StubQuery(t,
		func(string) (string, error) { return "/nix/store/short", nil },
		func(string) (store.PathInfo, error) { return store.PathInfo{StorePath: "/nix/store/short"}, nil },
	)
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/"+stage5Hash+".narinfo")
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: server.9.3
func TestStage5_server_9_3(t *testing.T) {
	original := signStore
	t.Cleanup(func() { signStore = original })
	signStore = func(string, string) (string, error) { return "", errors.New("cannot sign") }
	logger, buffer := stage5Logger()
	stage5StubPathInfo(t, stage5FixtureInfo())
	server := stage5Server(t, Options{SecretKey: "test-1:AAAA", Logger: logger})
	response := stage5Request(t, server, http.MethodGet, "/"+stage5Hash+".narinfo")
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(buffer.String(), "cannot render narinfo") {
		t.Fatalf("status = %d, log = %q", response.Code, buffer.String())
	}
}

// INVENTORY: server.9.4
func TestStage5_server_9_4(t *testing.T) {
	server, _ := stage5MissServer(t)
	response := stage5Request(t, server, http.MethodGet, "/"+stage5Hash+".narinfo")
	if response.Code == http.StatusInternalServerError {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: server.9.5
func TestStage5_server_9_5(t *testing.T) {
	stage5StubQuery(t,
		func(string) (string, error) { return "/nix/store/short", nil },
		func(string) (store.PathInfo, error) { return store.PathInfo{StorePath: "/nix/store/short"}, nil },
	)
	response := stage5Request(t, stage5Server(t, Options{}), http.MethodGet, "/"+stage5Hash+".narinfo")
	if !strings.Contains(response.Body.String(), "Cache unavailable.") || !strings.HasSuffix(response.Body.String(), "\n") {
		t.Fatalf("body = %q", response.Body.String())
	}
}

// INVENTORY: server.9.6
func TestStage5_server_9_6(t *testing.T) {
	logger, buffer := stage5Logger()
	stage5StubQuery(t,
		func(string) (string, error) { return "/nix/store/short", nil },
		func(string) (store.PathInfo, error) { return store.PathInfo{StorePath: "/nix/store/short"}, nil },
	)
	server := stage5Server(t, Options{Logger: logger})
	stage5Request(t, server, http.MethodGet, "/"+stage5Hash+".narinfo")
	output := buffer.String()
	if !strings.Contains(output, stage5Hash) || !strings.Contains(output, "store path has no valid hash part") {
		t.Fatalf("log = %q", output)
	}
}
