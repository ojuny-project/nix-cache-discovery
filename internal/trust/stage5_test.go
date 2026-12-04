package trust

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/den/nix-cache-discovery/internal/discovery"
	"github.com/den/nix-cache-discovery/internal/registry"
	"github.com/den/nix-cache-discovery/internal/server"
)

func stage5Logger() (*slog.Logger, *bytes.Buffer) {
	buffer := &bytes.Buffer{}
	return slog.New(slog.NewTextHandler(buffer, &slog.HandlerOptions{Level: slog.LevelDebug})), buffer
}

func stage5Lookup(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

func stage5Monitor(t *testing.T, networks []string, url string) *Monitor {
	t.Helper()

	prefixes := make([]netip.Prefix, 0, len(networks))
	for _, network := range networks {
		prefixes = append(prefixes, netip.MustParsePrefix(network))
	}
	logger, _ := stage5Logger()
	return New(prefixes, url, time.Second, logger)
}

// INVENTORY: trust.1.1
func TestStage5_trust_1_1(t *testing.T) {
	monitor := stage5Monitor(t, nil, "http://example.org/ip")
	if monitor.Enabled() {
		t.Fatal("Enabled = true with no networks")
	}
}

// INVENTORY: trust.1.2
func TestStage5_trust_1_2(t *testing.T) {
	monitor := stage5Monitor(t, nil, "http://example.org/ip")
	if !monitor.Trusted() {
		t.Fatal("Trusted = false before a refresh")
	}
}

// INVENTORY: trust.1.3
func TestStage5_trust_1_3(t *testing.T) {
	var hits atomic.Int32
	lookup := stage5Lookup(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write([]byte("203.0.113.7"))
	})
	monitor := stage5Monitor(t, nil, lookup.URL)
	monitor.Refresh(nil)
	if hits.Load() != 0 {
		t.Fatalf("lookup hits = %d", hits.Load())
	}
}

// INVENTORY: trust.1.4
func TestStage5_trust_1_4(t *testing.T) {
	var hits atomic.Int32
	lookup := stage5Lookup(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write([]byte("203.0.113.7"))
	})
	monitor := stage5Monitor(t, nil, lookup.URL)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { monitor.Run(ctx, 10*time.Millisecond, nil); close(done) }()
	time.Sleep(35 * time.Millisecond)
	cancel()
	<-done
	if hits.Load() != 0 {
		t.Fatalf("lookup hits = %d", hits.Load())
	}
}

// INVENTORY: trust.2.1
func TestStage5_trust_2_1(t *testing.T) {
	lookup := stage5Lookup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("198.51.100.7"))
	})
	monitor := stage5Monitor(t, []string{"203.0.113.0/24"}, lookup.URL)
	monitor.Refresh(nil)

	handler := server.New(server.Options{
		Allowlist: []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")},
		Trusted:   monitor.Trusted,
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	request := httptest.NewRequest(http.MethodGet, "/nix-cache-info", nil)
	request.RemoteAddr = "192.168.1.10:40001"
	response := httptest.NewRecorder()
	handler.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusForbidden {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: trust.2.2
func TestStage5_trust_2_2(t *testing.T) {
	lookup := stage5Lookup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("198.51.100.7"))
	})
	monitor := stage5Monitor(t, []string{"203.0.113.0/24"}, lookup.URL)
	monitor.Refresh(nil)

	var scans atomic.Int32
	prober := discovery.New(nil, 5000, time.Second, 1, "http", "self", registry.New(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	prober.Gate = monitor.Trusted
	prober.Ranges = []netip.Prefix{netip.MustParsePrefix("192.168.1.1/32")}
	prober.SetClient(&http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		scans.Add(1)
		return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header), Request: request}, nil
	})})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { prober.Run(ctx, time.Hour); close(done) }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	<-done

	if scans.Load() != 0 {
		t.Fatalf("scans = %d", scans.Load())
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (roundTrip roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return roundTrip(request)
}

// INVENTORY: trust.2.3
func TestStage5_trust_2_3(t *testing.T) {
	var body atomic.Value
	body.Store("203.0.113.7")
	lookup := stage5Lookup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(body.Load().(string)))
	})
	monitor := stage5Monitor(t, []string{"203.0.113.0/24"}, lookup.URL)
	peers := registry.New()
	peers.Mark(registry.Peer{ID: "a", URL: "http://a.example:5055", Addr: netip.MustParseAddr("192.168.1.10")})

	monitor.Refresh(func(bool) {})
	body.Store("198.51.100.7")
	monitor.Refresh(func(trusted bool) {
		if !trusted {
			peers.Clear()
		}
	})

	if len(peers.Snapshot()) != 0 {
		t.Fatal("a transition to untrusted did not clear peers")
	}
}

// INVENTORY: trust.2.4
func TestStage5_trust_2_4(t *testing.T) {
	lookup := stage5Lookup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("203.0.113.7"))
	})
	monitor := stage5Monitor(t, []string{"203.0.113.0/24"}, lookup.URL)
	peers := registry.New()
	peers.Mark(registry.Peer{ID: "a", URL: "http://a.example:5055", Addr: netip.MustParseAddr("192.168.1.10")})

	monitor.Refresh(func(trusted bool) {
		if !trusted {
			peers.Clear()
		}
	})

	if len(peers.Snapshot()) != 1 {
		t.Fatal("a transition to trusted cleared peers")
	}
}

// INVENTORY: trust.2.5
func TestStage5_trust_2_5(t *testing.T) {
	lookup := stage5Lookup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("198.51.100.7"))
	})
	monitor := stage5Monitor(t, []string{"203.0.113.0/24"}, lookup.URL)
	monitor.Refresh(nil)

	handler := server.New(server.Options{Trusted: monitor.Trusted, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	request := httptest.NewRequest(http.MethodGet, "/nix-cache-info", nil)
	request.RemoteAddr = "127.0.0.1:40001"
	response := httptest.NewRecorder()
	handler.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: trust.2.6
func TestStage5_trust_2_6(t *testing.T) {
	var body atomic.Value
	body.Store("198.51.100.7")
	lookup := stage5Lookup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(body.Load().(string)))
	})
	monitor := stage5Monitor(t, []string{"203.0.113.0/24"}, lookup.URL)
	monitor.Refresh(nil)

	var scans atomic.Int32
	prober := discovery.New(nil, 5000, time.Second, 1, "http", "self", registry.New(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	prober.Gate = monitor.Trusted
	prober.Ranges = []netip.Prefix{netip.MustParsePrefix("192.168.1.1/32")}
	prober.SetClient(&http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		scans.Add(1)
		return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header), Request: request}, nil
	})})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		prober.Run(ctx, 10*time.Millisecond)
		close(done)
	}()
	go monitor.Run(ctx, 10*time.Millisecond, nil)

	time.Sleep(40 * time.Millisecond)
	body.Store("203.0.113.7")
	deadline := time.Now().Add(time.Second)
	for scans.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done

	if scans.Load() == 0 {
		t.Fatal("discovery did not resume after trust returned")
	}
}

// INVENTORY: trust.2.7
func TestStage5_trust_2_7(t *testing.T) {
	lookup := stage5Lookup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("203.0.113.7"))
	})
	monitor := stage5Monitor(t, []string{"203.0.113.0/24"}, lookup.URL)
	var calls atomic.Int32

	monitor.Refresh(func(bool) { calls.Add(1) })
	monitor.Refresh(func(bool) { calls.Add(1) })

	if calls.Load() != 1 {
		t.Fatalf("onChange calls = %d", calls.Load())
	}
}

func stage5Address(t *testing.T, status int, body string) (netip.Addr, error) {
	t.Helper()

	lookup := stage5Lookup(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		io.WriteString(w, body)
	})
	monitor := stage5Monitor(t, []string{"203.0.113.0/24"}, lookup.URL)
	return monitor.publicAddress()
}

// INVENTORY: trust.3.3
func TestStage5_trust_3_3(t *testing.T) {
	address, err := stage5Address(t, http.StatusOK, "2001:db8::7\n")
	if err != nil || address.String() != "2001:db8::7" {
		t.Fatalf("address = %s, err = %v", address, err)
	}
}

// INVENTORY: trust.3.4
func TestStage5_trust_3_4(t *testing.T) {
	address, err := stage5Address(t, http.StatusOK, "::ffff:203.0.113.7\n")
	if err != nil || address.String() != "203.0.113.7" {
		t.Fatalf("address = %s, err = %v", address, err)
	}
}

// INVENTORY: trust.3.5
func TestStage5_trust_3_5(t *testing.T) {
	_, err := stage5Address(t, http.StatusInternalServerError, "203.0.113.7")
	if err == nil || !strings.Contains(err.Error(), "public address lookup returned 500") {
		t.Fatalf("error = %v", err)
	}
}

// INVENTORY: trust.3.6
func TestStage5_trust_3_6(t *testing.T) {
	if _, err := stage5Address(t, http.StatusOK, "not-an-address"); err == nil {
		t.Fatal("an unparsable body was accepted")
	}
}

// INVENTORY: trust.3.7
func TestStage5_trust_3_7(t *testing.T) {
	if _, err := stage5Address(t, http.StatusOK, strings.Repeat(" ", 200)+"203.0.113.7"); err == nil {
		t.Fatal("the body was not limited to 128 bytes")
	}
}

// INVENTORY: trust.3.8
func TestStage5_trust_3_8(t *testing.T) {
	lookup := stage5Lookup(t, func(w http.ResponseWriter, r *http.Request) {})
	url := lookup.URL
	lookup.Close()
	monitor := stage5Monitor(t, []string{"203.0.113.0/24"}, url)
	if _, err := monitor.publicAddress(); err == nil {
		t.Fatal("a network error was discarded")
	}
}

// INVENTORY: trust.4.2
func TestStage5_trust_4_2(t *testing.T) {
	lookup := stage5Lookup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("203.0.113.7"))
	})
	url := lookup.URL
	monitor := stage5Monitor(t, []string{"203.0.113.0/24"}, url)
	lookup.Close()
	var calls atomic.Int32

	monitor.Refresh(func(bool) { calls.Add(1) })

	if calls.Load() != 0 {
		t.Fatalf("onChange calls = %d", calls.Load())
	}
}

// INVENTORY: trust.4.3
func TestStage5_trust_4_3(t *testing.T) {
	logger, buffer := stage5Logger()
	monitor := New([]netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")}, "http://127.0.0.1:1", time.Second, logger)
	monitor.Refresh(nil)
	if !strings.Contains(buffer.String(), "cannot determine public address") {
		t.Fatalf("log = %q", buffer.String())
	}
}

// INVENTORY: trust.4.4
func TestStage5_trust_4_4(t *testing.T) {
	var body atomic.Value
	body.Store("198.51.100.7")
	lookup := stage5Lookup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(body.Load().(string)))
	})
	monitor := stage5Monitor(t, []string{"203.0.113.0/24"}, lookup.URL)
	monitor.Refresh(nil)
	body.Store("203.0.113.7")
	monitor.Refresh(nil)
	if !monitor.Trusted() {
		t.Fatal("a later successful lookup did not update the state")
	}
}

// INVENTORY: trust.4.6
func TestStage5_trust_4_6(t *testing.T) {
	lookup := stage5Lookup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("198.51.100.7"))
	})
	url := lookup.URL
	monitor := stage5Monitor(t, []string{"203.0.113.0/24"}, url)
	monitor.Refresh(nil)
	lookup.Close()
	monitor.Refresh(nil)
	if monitor.Trusted() {
		t.Fatal("a failed lookup changed an untrusted state to trusted")
	}
}

// INVENTORY: trust.5.1
func TestStage5_trust_5_1(t *testing.T) {
	var hits atomic.Int32
	lookup := stage5Lookup(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write([]byte("203.0.113.7"))
	})
	monitor := stage5Monitor(t, []string{"203.0.113.0/24"}, lookup.URL)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { monitor.Run(ctx, time.Hour, nil); close(done) }()
	deadline := time.Now().Add(time.Second)
	for hits.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done
	if hits.Load() != 1 {
		t.Fatalf("lookup hits = %d", hits.Load())
	}
}

// INVENTORY: trust.5.2
func TestStage5_trust_5_2(t *testing.T) {
	var hits atomic.Int32
	lookup := stage5Lookup(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write([]byte("203.0.113.7"))
	})
	monitor := stage5Monitor(t, []string{"203.0.113.0/24"}, lookup.URL)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { monitor.Run(ctx, 10*time.Millisecond, nil); close(done) }()
	time.Sleep(55 * time.Millisecond)
	cancel()
	<-done
	if hits.Load() < 2 {
		t.Fatalf("lookup hits = %d", hits.Load())
	}
}

// INVENTORY: trust.5.3
func TestStage5_trust_5_3(t *testing.T) {
	lookup := stage5Lookup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("203.0.113.7"))
	})
	monitor := stage5Monitor(t, []string{"203.0.113.0/24"}, lookup.URL)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { monitor.Run(ctx, time.Hour, nil); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run did not stop after cancellation")
	}
}

// INVENTORY: trust.5.4
func TestStage5_trust_5_4(t *testing.T) {
	lookup := stage5Lookup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("203.0.113.7"))
	})
	monitor := stage5Monitor(t, []string{"203.0.113.0/24"}, lookup.URL)
	var got atomic.Bool
	monitor.Refresh(func(trusted bool) { got.Store(trusted) })
	if !got.Load() {
		t.Fatal("onChange was not called with true")
	}
}

// INVENTORY: trust.5.5
func TestStage5_trust_5_5(t *testing.T) {
	lookup := stage5Lookup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("203.0.113.7"))
	})
	monitor := stage5Monitor(t, []string{"203.0.113.0/24"}, lookup.URL)
	var calls atomic.Int32
	monitor.Refresh(func(bool) { calls.Add(1) })
	monitor.Refresh(func(bool) { calls.Add(1) })
	if calls.Load() != 1 {
		t.Fatalf("onChange calls = %d", calls.Load())
	}
}

// INVENTORY: trust.5.6
func TestStage5_trust_5_6(t *testing.T) {
	lookup := stage5Lookup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("203.0.113.7"))
	})
	monitor := stage5Monitor(t, []string{"203.0.113.0/24"}, lookup.URL)
	monitor.Refresh(nil)
	if !monitor.Trusted() {
		t.Fatal("the startup state was not known before Run")
	}
}

// INVENTORY: trust.5.7
func TestStage5_trust_5_7(t *testing.T) {
	logger, buffer := stage5Logger()
	lookup := stage5Lookup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("203.0.113.7"))
	})
	monitor := New([]netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")}, lookup.URL, time.Second, logger)
	monitor.Refresh(nil)
	output := buffer.String()
	if !strings.Contains(output, "trusted network state changed") || !strings.Contains(output, "publicAddress=203.0.113.7") {
		t.Fatalf("log = %q", output)
	}
}
