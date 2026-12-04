package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/den/nix-cache-discovery/internal/proxy"
	"github.com/den/nix-cache-discovery/internal/registry"
	"github.com/den/nix-cache-discovery/internal/store"
)

func stage5Access(t *testing.T, allowlist []string, trusted func() bool) *Server {
	t.Helper()

	prefixes := make([]netip.Prefix, 0, len(allowlist))
	for _, prefix := range allowlist {
		prefixes = append(prefixes, netip.MustParsePrefix(prefix))
	}
	return stage5Server(t, Options{Allowlist: prefixes, Trusted: trusted})
}

func stage5From(server *Server, remote, path string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, path, nil)
	request.RemoteAddr = remote
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	return response
}

// INVENTORY: access.1.1
func TestStage5_access_1_1(t *testing.T) {
	response := stage5From(stage5Access(t, []string{"192.168.1.0/24"}, nil), "192.168.1.10:40002", "/nix-cache-info")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: access.1.2
func TestStage5_access_1_2(t *testing.T) {
	response := stage5From(stage5Access(t, nil, nil), "not-an-address", "/nix-cache-info")
	if response.Code != http.StatusForbidden || !strings.HasPrefix(response.Body.String(), "Forbidden.") {
		t.Fatalf("status = %d, body = %q", response.Code, response.Body.String())
	}
}

// INVENTORY: access.1.3
func TestStage5_access_1_3(t *testing.T) {
	response := stage5From(stage5Access(t, []string{"192.168.1.0/24"}, nil), "[::ffff:192.168.1.10]:40002", "/nix-cache-info")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: access.1.5
func TestStage5_access_1_5(t *testing.T) {
	logger, buffer := stage5Logger()
	server := stage5Access(t, nil, nil)
	server.options.Logger = logger
	response := stage5From(server, "not-an-address", "/nix-cache-info")
	if response.Code != http.StatusForbidden || strings.Contains(buffer.String(), "rejected non-local connection") {
		t.Fatalf("status = %d, log = %q", response.Code, buffer.String())
	}
}

// INVENTORY: access.1.6
func TestStage5_access_1_6(t *testing.T) {
	server := stage5Access(t, []string{"192.168.1.0/24"}, nil)
	for _, path := range []string{"/nix-cache-info", "/" + stage5Hash + ".narinfo"} {
		if response := stage5From(server, "10.0.0.3:40001", path); response.Code != http.StatusForbidden {
			t.Fatalf("%s: status = %d", path, response.Code)
		}
	}
}

// INVENTORY: access.2.3
func TestStage5_access_2_3(t *testing.T) {
	response := stage5From(stage5Access(t, nil, func() bool { return false }), "127.0.0.1:40001", "/nix-cache-info")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: access.2.5
func TestStage5_access_2_5(t *testing.T) {
	server, _ := stage5MissServer(t)
	response := stage5From(server, "127.0.0.1:40001", "/"+stage5Hash+".narinfo")
	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: access.2.6
func TestStage5_access_2_6(t *testing.T) {
	server := stage5Access(t, nil, func() bool { return false })
	paths := []string{"/nix-cache-info", "/.nix-cache-discovery/v1/info", sourcesPath, "/" + stage5Hash + ".narinfo", "/nar/" + stage5Hash + ".nar", "/log/" + strings.Repeat("a", 32)}
	for _, path := range paths {
		if response := stage5From(server, "127.0.0.1:40001", path); response.Code == http.StatusForbidden {
			t.Fatalf("%s was forbidden", path)
		}
	}
}

// INVENTORY: access.3.2
func TestStage5_access_3_2(t *testing.T) {
	response := stage5From(stage5Access(t, []string{"192.168.1.0/24"}, nil), "10.0.0.3:40002", "/nix-cache-info")
	if response.Code != http.StatusForbidden || !strings.HasPrefix(response.Body.String(), "Forbidden.") {
		t.Fatalf("status = %d, body = %q", response.Code, response.Body.String())
	}
}

// INVENTORY: access.3.4
func TestStage5_access_3_4(t *testing.T) {
	server := stage5Access(t, []string{"192.168.1.0/24"}, nil)
	for _, remote := range []string{"192.168.1.0:40001", "192.168.1.255:40001"} {
		if response := stage5From(server, remote, "/nix-cache-info"); response.Code != http.StatusOK {
			t.Fatalf("%s: status = %d", remote, response.Code)
		}
	}
}

// INVENTORY: access.3.5
func TestStage5_access_3_5(t *testing.T) {
	response := stage5From(stage5Access(t, []string{"192.168.1.0/24"}, nil), "[fd00::1]:40002", "/nix-cache-info")
	if response.Code != http.StatusForbidden {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: access.3.6
func TestStage5_access_3_6(t *testing.T) {
	logger, buffer := stage5Logger()
	server := stage5Access(t, []string{"192.168.1.0/24"}, nil)
	server.options.Logger = logger
	response := stage5From(server, "10.0.0.3:40002", "/nix-cache-info")
	if response.Code != http.StatusForbidden {
		t.Fatalf("status = %d", response.Code)
	}
	output := buffer.String()
	if !strings.Contains(output, "rejected non-local connection") || !strings.Contains(output, "10.0.0.3") || !strings.Contains(output, "/nix-cache-info") {
		t.Fatalf("log = %q", output)
	}
}

// INVENTORY: access.3.7
func TestStage5_access_3_7(t *testing.T) {
	server := stage5Access(t, nil, nil)
	for _, remote := range []string{"10.0.0.3:40001", "192.168.1.10:40001"} {
		if response := stage5From(server, remote, "/nix-cache-info"); response.Code != http.StatusForbidden {
			t.Fatalf("%s: status = %d", remote, response.Code)
		}
	}
}

// INVENTORY: access.4.1
func TestStage5_access_4_1(t *testing.T) {
	response := stage5From(stage5Access(t, []string{"192.168.1.0/24"}, nil), "192.168.1.10:40001", "/nix-cache-info")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: access.4.2
func TestStage5_access_4_2(t *testing.T) {
	response := stage5From(stage5Access(t, []string{"192.168.1.0/24"}, func() bool { return true }), "192.168.1.10:40001", "/nix-cache-info")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: access.4.3
func TestStage5_access_4_3(t *testing.T) {
	response := stage5From(stage5Access(t, []string{"192.168.1.0/24"}, func() bool { return false }), "192.168.1.10:40001", "/nix-cache-info")
	if response.Code != http.StatusForbidden {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: access.4.4
func TestStage5_access_4_4(t *testing.T) {
	response := stage5From(stage5Access(t, nil, func() bool { return false }), "127.0.0.1:40001", "/nix-cache-info")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: access.4.5
func TestStage5_access_4_5(t *testing.T) {
	var trusted atomic.Bool
	server := stage5Access(t, []string{"192.168.1.0/24"}, trusted.Load)
	if response := stage5From(server, "192.168.1.10:40001", "/nix-cache-info"); response.Code != http.StatusForbidden {
		t.Fatalf("first status = %d", response.Code)
	}
	trusted.Store(true)
	if response := stage5From(server, "192.168.1.10:40001", "/nix-cache-info"); response.Code != http.StatusOK {
		t.Fatalf("second status = %d", response.Code)
	}
}

// INVENTORY: access.4.6
func TestStage5_access_4_6(t *testing.T) {
	logger, buffer := stage5Logger()
	server := stage5Access(t, []string{"192.168.1.0/24"}, func() bool { return false })
	server.options.Logger = logger
	response := stage5From(server, "192.168.1.10:40001", "/nix-cache-info")
	if response.Code != http.StatusForbidden || !strings.Contains(buffer.String(), "rejected non-local connection") {
		t.Fatalf("status = %d, log = %q", response.Code, buffer.String())
	}
}

// INVENTORY: access.4.7
func TestStage5_access_4_7(t *testing.T) {
	var calls atomic.Int32
	server := stage5Access(t, []string{"192.168.1.0/24"}, func() bool {
		calls.Add(1)
		return true
	})
	stage5From(server, "192.168.1.10:40001", "/nix-cache-info")
	stage5From(server, "192.168.1.10:40001", "/nix-cache-info")
	if calls.Load() != 2 {
		t.Fatalf("trust calls = %d", calls.Load())
	}
}

func stage5PeerServer(t *testing.T) (*Server, *registry.Registry) {
	t.Helper()

	peers := registry.New()
	peers.Mark(registry.Peer{
		ID:   "peer-1",
		URL:  "http://192.168.1.7:5055",
		Addr: netip.MustParseAddr("192.168.1.7"),
	})
	return stage5Server(t, Options{InstanceID: "self-1", Peers: peers}), peers
}

func stage5PeerRequest(server *Server, header string, remote string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, "/"+stage5Hash+".narinfo", nil)
	request.RemoteAddr = remote
	if header != "" {
		request.Header.Set(proxy.PeerHeader, header)
	}
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	return response
}

// INVENTORY: access.5.1
func TestStage5_access_5_1(t *testing.T) {
	server, _ := stage5PeerServer(t)
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.RemoteAddr = "192.168.1.7:40001"
	if server.isPeerRequest(request) {
		t.Fatal("a request without a header was a peer request")
	}
}

// INVENTORY: access.5.2
func TestStage5_access_5_2(t *testing.T) {
	server, _ := stage5PeerServer(t)
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.RemoteAddr = "192.168.1.7:40001"
	request.Header.Set(proxy.PeerHeader, "self-1")
	if server.isPeerRequest(request) {
		t.Fatal("the local instance id was a peer request")
	}
}

// INVENTORY: access.5.3
func TestStage5_access_5_3(t *testing.T) {
	server, _ := stage5PeerServer(t)
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.RemoteAddr = "192.168.1.7:40001"
	request.Header.Set(proxy.PeerHeader, "peer-1")
	if !server.isPeerRequest(request) {
		t.Fatal("a known peer was not identified")
	}
}

// INVENTORY: access.5.4
func TestStage5_access_5_4(t *testing.T) {
	server, _ := stage5PeerServer(t)
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.RemoteAddr = "192.168.1.8:40001"
	request.Header.Set(proxy.PeerHeader, "peer-1")
	if server.isPeerRequest(request) {
		t.Fatal("a peer id from another address was accepted")
	}
}

// INVENTORY: access.5.5
func TestStage5_access_5_5(t *testing.T) {
	server, _ := stage5PeerServer(t)
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.RemoteAddr = "192.168.1.7:40001"
	request.Header.Set(proxy.PeerHeader, "unknown")
	if server.isPeerRequest(request) {
		t.Fatal("an unknown id was accepted")
	}
}

// INVENTORY: access.5.6
func TestStage5_access_5_6(t *testing.T) {
	server, _ := stage5PeerServer(t)
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.RemoteAddr = "not-an-address"
	request.Header.Set(proxy.PeerHeader, "peer-1")
	if server.isPeerRequest(request) {
		t.Fatal("an unparsable RemoteAddr was a peer request")
	}
}

// INVENTORY: access.5.7
func TestStage5_access_5_7(t *testing.T) {
	var hits atomic.Int32
	peerHTTP := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) { hits.Add(1) })
	peers := registry.New()
	peers.Mark(registry.Peer{ID: "peer-1", URL: peerHTTP.URL, Addr: netip.MustParseAddr("192.168.1.7")})
	stage5StubQuery(t,
		func(string) (string, error) { return "", store.ErrNotFound },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, store.ErrNotFound },
	)
	server := stage5Server(t, Options{
		InstanceID: "self-1",
		Peers:      peers,
		Allowlist:  []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")},
		Proxier:    stage5NewProxier(t, []string{peerHTTP.URL}, nil),
	})
	response := stage5PeerRequest(server, "peer-1", "192.168.1.7:40001")
	if response.Code != http.StatusNotFound || hits.Load() != 0 {
		t.Fatalf("status = %d, hits = %d", response.Code, hits.Load())
	}
}

// INVENTORY: access.6.1
func TestStage5_access_6_1(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	if hopsFrom(request) != 0 {
		t.Fatalf("hops = %d", hopsFrom(request))
	}
}

// INVENTORY: access.6.2
func TestStage5_access_6_2(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set(proxy.HopsHeader, "abc")
	if hopsFrom(request) != 0 {
		t.Fatalf("hops = %d", hopsFrom(request))
	}
}

// INVENTORY: access.6.3
func TestStage5_access_6_3(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set(proxy.HopsHeader, "-1")
	if hopsFrom(request) != 0 {
		t.Fatalf("hops = %d", hopsFrom(request))
	}
}

// INVENTORY: access.6.4
func TestStage5_access_6_4(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set(proxy.HopsHeader, "4")
	if hopsFrom(request) != 4 {
		t.Fatalf("hops = %d", hopsFrom(request))
	}
}

// INVENTORY: access.6.5
func TestStage5_access_6_5(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set(proxy.HopsHeader, "1000000")
	if hopsFrom(request) != 1000000 {
		t.Fatalf("hops = %d", hopsFrom(request))
	}
	server, _ := stage5PeerServer(t)
	if !server.localOnly(request) {
		t.Fatal("a very large hop count was not local-only")
	}
}

// INVENTORY: access.6.7
func TestStage5_access_6_7(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set(proxy.HopsHeader, "")
	if hopsFrom(request) != 0 {
		t.Fatalf("hops = %d", hopsFrom(request))
	}
}

// INVENTORY: access.7.1
func TestStage5_access_7_1(t *testing.T) {
	var hits atomic.Int32
	peerHTTP := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) { hits.Add(1) })
	peers := registry.New()
	peers.Mark(registry.Peer{ID: "peer-1", URL: peerHTTP.URL, Addr: netip.MustParseAddr("192.168.1.7")})
	stage5StubQuery(t,
		func(string) (string, error) { return "", store.ErrNotFound },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, store.ErrNotFound },
	)
	server := stage5Server(t, Options{
		InstanceID: "self-1",
		Peers:      peers,
		Allowlist:  []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")},
		Proxier:    stage5NewProxier(t, []string{peerHTTP.URL}, nil),
	})
	response := stage5PeerRequest(server, "peer-1", "192.168.1.7:40001")
	if response.Code != http.StatusNotFound || hits.Load() != 0 {
		t.Fatalf("status = %d, hits = %d", response.Code, hits.Load())
	}
}

// INVENTORY: access.7.2
func TestStage5_access_7_2(t *testing.T) {
	var hits atomic.Int32
	peer := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) { hits.Add(1) })
	stage5StubQuery(t,
		func(string) (string, error) { return "", store.ErrNotFound },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, store.ErrNotFound },
	)
	server := stage5Server(t, Options{Proxier: stage5NewProxier(t, []string{peer.URL}, nil)})
	request := httptest.NewRequest(http.MethodGet, "/"+stage5Hash+".narinfo", nil)
	request.RemoteAddr = "127.0.0.1:40001"
	request.Header.Set(proxy.HopsHeader, "2")
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusNotFound || hits.Load() != 0 {
		t.Fatalf("status = %d, hits = %d", response.Code, hits.Load())
	}
}

// INVENTORY: access.7.3
func TestStage5_access_7_3(t *testing.T) {
	stage5StubQuery(t,
		func(string) (string, error) { return "", store.ErrNotFound },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, store.ErrNotFound },
	)
	peer := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "StorePath: /nix/store/"+stage5Hash+"-hello\nNarHash: sha256:1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf\nNarSize: 1\n")
	})
	server := stage5Server(t, Options{Proxier: stage5NewProxier(t, []string{peer.URL}, nil)})
	request := httptest.NewRequest(http.MethodGet, "/"+stage5Hash+".narinfo", nil)
	request.RemoteAddr = "127.0.0.1:40001"
	request.Header.Set(proxy.HopsHeader, "1")
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: access.7.4
func TestStage5_access_7_4(t *testing.T) {
	server, _ := stage5MissServer(t)
	request := httptest.NewRequest(http.MethodGet, "/"+stage5Hash+".narinfo", nil)
	request.RemoteAddr = "127.0.0.1:40001"
	request.Header.Set(proxy.HopsHeader, "2")
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: access.7.5
func TestStage5_access_7_5(t *testing.T) {
	stage5StubQuery(t,
		func(string) (string, error) { return "", store.ErrNotFound },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, store.ErrNotFound },
	)
	server := stage5Server(t, Options{})
	request := httptest.NewRequest(http.MethodGet, "/nar/"+stage5Hash+".nar", nil)
	request.RemoteAddr = "127.0.0.1:40001"
	request.Header.Set(proxy.HopsHeader, "2")
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: access.7.6
func TestStage5_access_7_6(t *testing.T) {
	stage5StubPathInfo(t, stage5FixtureInfo())
	server := stage5Server(t, Options{})
	request := httptest.NewRequest(http.MethodGet, "/"+stage5Hash+".narinfo", nil)
	request.RemoteAddr = "127.0.0.1:40001"
	request.Header.Set(proxy.HopsHeader, "2")
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: access.7.7
func TestStage5_access_7_7(t *testing.T) {
	stage5StubQuery(t,
		func(string) (string, error) { return "", store.ErrNotFound },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, store.ErrNotFound },
	)
	peer := stage5HTTP(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "StorePath: /nix/store/"+stage5Hash+"-hello\nNarHash: sha256:1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf\nNarSize: 1\n")
	})
	server := stage5Server(t, Options{Proxier: stage5NewProxier(t, []string{peer.URL}, nil)})
	response := stage5From(server, "127.0.0.1:40001", "/"+stage5Hash+".narinfo")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: access.8.1
func TestStage5_access_8_1(t *testing.T) {
	response := stage5From(stage5Access(t, []string{"192.168.1.0/24"}, nil), "192.168.1.10:40001", "/nix-cache-info")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: access.8.2
func TestStage5_access_8_2(t *testing.T) {
	stage5StubPathInfo(t, stage5FixtureInfo())
	response := stage5From(stage5Access(t, []string{"192.168.1.0/24"}, nil), "192.168.1.10:40001", "/"+stage5Hash+".narinfo")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: access.8.3
func TestStage5_access_8_3(t *testing.T) {
	stage5StubDumpPath(t, stage5NewStream("NAR", nil), nil, nil)
	stage5StubQuery(t,
		func(string) (string, error) { return "/nix/store/" + stage5Hash + "-hello", nil },
		func(string) (store.PathInfo, error) { return store.PathInfo{}, nil },
	)
	response := stage5From(stage5Access(t, []string{"192.168.1.0/24"}, nil), "192.168.1.10:40001", "/nar/"+stage5Hash+".nar")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: access.8.4
func TestStage5_access_8_4(t *testing.T) {
	stage5StubDumpLog(t, []byte("log"), nil, nil)
	response := stage5From(stage5Access(t, []string{"192.168.1.0/24"}, nil), "192.168.1.10:40001", "/log/"+strings.Repeat("a", 32))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: module.9.5
func TestStage5_module_9_5(t *testing.T) {
	server := stage5Access(t, []string{"192.168.1.0/24"}, func() bool { return false })
	if response := stage5From(server, "127.0.0.1:40001", "/nix-cache-info"); response.Code != http.StatusOK {
		t.Fatalf("loopback status = %d", response.Code)
	}
	if response := stage5From(server, "192.168.1.10:40001", "/nix-cache-info"); response.Code != http.StatusForbidden {
		t.Fatalf("non-loopback status = %d", response.Code)
	}
}

// INVENTORY: access.8.6
func TestStage5_access_8_6(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/nix-cache-info", nil)
	request.RemoteAddr = "10.0.0.3:40001"
	request.Header.Set("Authorization", "Bearer token")
	response := httptest.NewRecorder()
	stage5Access(t, []string{"192.168.1.0/24"}, nil).Handler().ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("status = %d", response.Code)
	}
}
