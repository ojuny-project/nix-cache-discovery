package discovery

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/den/nix-cache-discovery/internal/registry"
)

func stage5Logger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

func stage5Prober(t *testing.T, scheme string, port int, workers int, selfID string) *Prober {
	t.Helper()

	return New(nil, port, time.Second, workers, scheme, selfID, registry.New(), stage5Logger())
}

func stage5PeerURL(t *testing.T, server *httptest.Server) (netip.Addr, int) {
	t.Helper()

	host, portText, err := net.SplitHostPort(strings.TrimPrefix(strings.TrimPrefix(server.URL, "http://"), "https://"))
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	return netip.MustParseAddr(host), port
}

func stage5InfoHandler(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, body)
	}
}

func stage5InfoServer(t *testing.T, body string) (*httptest.Server, netip.Addr, int) {
	t.Helper()

	server := httptest.NewServer(stage5InfoHandler(body))
	t.Cleanup(server.Close)
	address, port := stage5PeerURL(t, server)
	return server, address, port
}

type stage5RoundTripper func(*http.Request) (*http.Response, error)

func (roundTrip stage5RoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return roundTrip(request)
}

func stage5Response(request *http.Request, status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     make(http.Header),
		Request:    request,
	}
}

func stage5CountingTransport(status int, delay time.Duration) (http.RoundTripper, *atomic.Int32) {
	var active atomic.Int32
	var maximum atomic.Int32
	var calls atomic.Int32

	transport := stage5RoundTripper(func(request *http.Request) (*http.Response, error) {
		current := active.Add(1)
		calls.Add(1)
		for {
			seen := maximum.Load()
			if current <= seen || maximum.CompareAndSwap(seen, current) {
				break
			}
		}
		if delay > 0 {
			time.Sleep(delay)
		}
		active.Add(-1)
		return stage5Response(request, status, ""), nil
	})

	return transport, &maximum
}

// INVENTORY: discovery.1.1
func TestStage5_discovery_1_1(t *testing.T) {
	if InfoPath != "/.nix-cache-discovery/v1/info" {
		t.Fatalf("InfoPath = %q", InfoPath)
	}
}

// INVENTORY: discovery.1.2
func TestStage5_discovery_1_2(t *testing.T) {
	if Version != "1" {
		t.Fatalf("Version = %q", Version)
	}
}

// INVENTORY: discovery.1.4
func TestStage5_discovery_1_4(t *testing.T) {
	server, address, port := stage5InfoServer(t, "id=peer1\nversion=2\nport=5055\nhostname=peer1\n")
	prober := stage5Prober(t, "http", port, 1, "self")
	prober.client = server.Client()

	if _, err := prober.probeOnce(context.Background(), address); err == nil {
		t.Fatal("version 2 was accepted")
	}
}

// INVENTORY: discovery.1.5
func TestStage5_discovery_1_5(t *testing.T) {
	if strings.HasSuffix(InfoPath, "/") {
		t.Fatalf("InfoPath has a trailing slash: %q", InfoPath)
	}
}

// INVENTORY: discovery.2.1
func TestStage5_discovery_2_1(t *testing.T) {
	prober := stage5Prober(t, "http", 5000, 1, "self")
	transport, maximum := stage5CountingTransport(http.StatusNotFound, 0)
	prober.client.Transport = transport
	prober.Ranges = []netip.Prefix{netip.MustParsePrefix("192.168.1.1/32")}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { prober.Run(ctx, time.Hour); close(done) }()

	deadline := time.Now().Add(time.Second)
	for maximum.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done

	if maximum.Load() == 0 {
		t.Fatal("no scan ran without a gate")
	}
}

// INVENTORY: discovery.2.2
func TestStage5_discovery_2_2(t *testing.T) {
	prober := stage5Prober(t, "http", 5000, 1, "self")
	transport, maximum := stage5CountingTransport(http.StatusNotFound, 0)
	prober.client.Transport = transport
	prober.Ranges = []netip.Prefix{netip.MustParsePrefix("192.168.1.1/32")}
	prober.Gate = func() bool { return false }

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { prober.Run(ctx, 10*time.Millisecond); close(done) }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	<-done

	if maximum.Load() != 0 {
		t.Fatal("a scan ran while the gate was false")
	}
}

// INVENTORY: discovery.2.3
func TestStage5_discovery_2_3(t *testing.T) {
	prober := stage5Prober(t, "http", 5000, 1, "self")
	transport, maximum := stage5CountingTransport(http.StatusNotFound, 0)
	prober.client.Transport = transport
	prober.Ranges = []netip.Prefix{netip.MustParsePrefix("192.168.1.1/32")}
	prober.Gate = func() bool { return true }

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { prober.Run(ctx, time.Hour); close(done) }()
	deadline := time.Now().Add(time.Second)
	for maximum.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done

	if maximum.Load() == 0 {
		t.Fatal("no scan ran while the gate was true")
	}
}

// INVENTORY: discovery.2.4
func TestStage5_discovery_2_4(t *testing.T) {
	prober := stage5Prober(t, "http", 5000, 1, "self")
	transport, _ := stage5CountingTransport(http.StatusNotFound, 0)
	prober.client.Transport = transport

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { prober.Run(ctx, time.Hour); close(done) }()
	cancel()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run did not stop after cancellation")
	}
}

// INVENTORY: discovery.2.5
func TestStage5_discovery_2_5(t *testing.T) {
	prober := stage5Prober(t, "http", 5000, 1, "self")
	var scans atomic.Int32
	prober.client.Transport = stage5RoundTripper(func(request *http.Request) (*http.Response, error) {
		scans.Add(1)
		return stage5Response(request, http.StatusNotFound, ""), nil
	})
	prober.Ranges = []netip.Prefix{netip.MustParsePrefix("192.168.1.1/32")}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { prober.Run(ctx, time.Hour); close(done) }()
	deadline := time.Now().Add(time.Second)
	for scans.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	first := scans.Load()
	prober.ScanNow()
	for scans.Load() == first && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done

	if scans.Load() <= first {
		t.Fatal("ScanNow did not wake the loop")
	}
}

// INVENTORY: discovery.2.6
func TestStage5_discovery_2_6(t *testing.T) {
	prober := stage5Prober(t, "http", 5000, 1, "self")
	var scans atomic.Int32
	prober.client.Transport = stage5RoundTripper(func(request *http.Request) (*http.Response, error) {
		scans.Add(1)
		return stage5Response(request, http.StatusNotFound, ""), nil
	})
	prober.Ranges = []netip.Prefix{netip.MustParsePrefix("192.168.1.1/32")}
	var trusted atomic.Bool
	trusted.Store(true)
	prober.Gate = trusted.Load

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { prober.Run(ctx, 10*time.Millisecond); close(done) }()
	time.Sleep(40 * time.Millisecond)
	trusted.Store(false)
	time.Sleep(40 * time.Millisecond)
	before := scans.Load()
	time.Sleep(50 * time.Millisecond)
	after := scans.Load()
	cancel()
	<-done

	if after != before {
		t.Fatalf("scans continued after the gate closed: %d -> %d", before, after)
	}
}

// INVENTORY: discovery.2.7
func TestStage5_discovery_2_7(t *testing.T) {
	prober := stage5Prober(t, "http", 5000, 1, "self")
	var scans atomic.Int32
	prober.client.Transport = stage5RoundTripper(func(request *http.Request) (*http.Response, error) {
		scans.Add(1)
		return stage5Response(request, http.StatusNotFound, ""), nil
	})
	prober.Ranges = []netip.Prefix{netip.MustParsePrefix("192.168.1.1/32")}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { prober.Run(ctx, 50*time.Millisecond); close(done) }()
	time.Sleep(230 * time.Millisecond)
	cancel()
	<-done

	count := scans.Load()
	if count < 3 || count > 6 {
		t.Fatalf("scan count %d does not match about four intervals", count)
	}
}

// INVENTORY: discovery.3.5
func TestStage5_discovery_3_5(t *testing.T) {
	ranges := []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16")}
	targets := buildTargets(ranges, nil, []registry.Peer{{Addr: netip.MustParseAddr("10.0.0.5")}})
	for _, target := range targets {
		if !ranges[0].Contains(target) {
			t.Fatalf("target %s is outside the range", target)
		}
	}
}

// INVENTORY: discovery.3.6
func TestStage5_discovery_3_6(t *testing.T) {
	ranges := []netip.Prefix{netip.MustParsePrefix("192.168.1.0/30")}
	targets := buildTargets(ranges, nil, []registry.Peer{{Addr: netip.Addr{}}})
	if len(targets) != 4 {
		t.Fatalf("targets = %d", len(targets))
	}
}

// INVENTORY: discovery.3.7
func TestStage5_discovery_3_7(t *testing.T) {
	targets := buildTargets(nil, nil, []registry.Peer{{Addr: netip.MustParseAddr("192.168.1.9")}})
	if len(targets) != 0 {
		t.Fatalf("targets = %v", targets)
	}
}

// INVENTORY: discovery.3.8
func TestStage5_discovery_3_8(t *testing.T) {
	ranges := []netip.Prefix{netip.MustParsePrefix("192.168.1.0/30")}
	mapped := netip.MustParseAddr("::ffff:192.168.1.1")
	targets := buildTargets(ranges, nil, []registry.Peer{{Addr: mapped}})
	seen := map[netip.Addr]int{}
	for _, target := range targets {
		seen[target]++
	}
	if seen[netip.MustParseAddr("192.168.1.1")] != 1 {
		t.Fatalf("mapped peer was not deduplicated: %v", seen)
	}
}

// INVENTORY: discovery.4.5
func TestStage5_discovery_4_5(t *testing.T) {
	ranges := []netip.Prefix{netip.MustParsePrefix("192.168.0.0/30")}
	peer := netip.MustParseAddr("192.168.0.2")
	targets := buildTargets(ranges, nil, []registry.Peer{{Addr: peer}})
	if targets[0] != peer {
		t.Fatalf("first target = %s", targets[0])
	}
	if targets[1] != netip.MustParseAddr("192.168.0.0") {
		t.Fatalf("second target = %s", targets[1])
	}
}

// INVENTORY: discovery.4.6
func TestStage5_discovery_4_6(t *testing.T) {
	ranges := []netip.Prefix{netip.MustParsePrefix("192.168.0.0/29")}
	locals := []netip.Prefix{netip.MustParsePrefix("192.168.0.0/30")}
	peers := []registry.Peer{{Addr: netip.MustParseAddr("192.168.0.2")}}
	first := buildTargets(ranges, locals, peers)
	second := buildTargets(ranges, locals, peers)
	if len(first) != len(second) {
		t.Fatalf("lengths differ: %d and %d", len(first), len(second))
	}
	for index := range first {
		if first[index] != second[index] {
			t.Fatalf("order differs at %d", index)
		}
	}
}

func stage5ScanProber(t *testing.T, workers int, transport http.RoundTripper) *Prober {
	t.Helper()

	prober := stage5Prober(t, "http", 5000, workers, "self")
	prober.client.Transport = transport
	ranges := make([]netip.Prefix, 0, 20)
	for last := 1; last <= 20; last++ {
		ranges = append(ranges, netip.PrefixFrom(netip.AddrFrom4([4]byte{192, 168, 1, byte(last)}), 32))
	}
	prober.Ranges = ranges
	return prober
}

// INVENTORY: discovery.5.1
func TestStage5_discovery_5_1(t *testing.T) {
	transport, maximum := stage5CountingTransport(http.StatusNotFound, 10*time.Millisecond)
	prober := stage5ScanProber(t, 4, transport)
	prober.Scan(context.Background())
	if maximum.Load() > 4 || maximum.Load() < 2 {
		t.Fatalf("concurrency = %d", maximum.Load())
	}
}

// INVENTORY: discovery.5.2
func TestStage5_discovery_5_2(t *testing.T) {
	transport, maximum := stage5CountingTransport(http.StatusNotFound, 5*time.Millisecond)
	prober := stage5ScanProber(t, 1, transport)
	prober.Scan(context.Background())
	if maximum.Load() != 1 {
		t.Fatalf("concurrency = %d", maximum.Load())
	}
}

// INVENTORY: discovery.5.3
func TestStage5_discovery_5_3(t *testing.T) {
	transport, maximum := stage5CountingTransport(http.StatusNotFound, 10*time.Millisecond)
	prober := stage5ScanProber(t, 32, transport)
	prober.Scan(context.Background())
	if maximum.Load() != 20 {
		t.Fatalf("concurrency = %d", maximum.Load())
	}
}

// INVENTORY: discovery.5.4
func TestStage5_discovery_5_4(t *testing.T) {
	var active atomic.Int32
	prober := stage5ScanProber(t, 4, stage5RoundTripper(func(request *http.Request) (*http.Response, error) {
		active.Add(1)
		time.Sleep(2 * time.Millisecond)
		active.Add(-1)
		return stage5Response(request, http.StatusNotFound, ""), nil
	}))
	prober.Scan(context.Background())
	if active.Load() != 0 {
		t.Fatalf("active probes after Scan = %d", active.Load())
	}
}

// INVENTORY: discovery.5.5
func TestStage5_discovery_5_5(t *testing.T) {
	var calls atomic.Int32
	prober := stage5ScanProber(t, 4, stage5RoundTripper(func(request *http.Request) (*http.Response, error) {
		calls.Add(1)
		return stage5Response(request, http.StatusNotFound, ""), nil
	}))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	prober.Scan(ctx)
	if calls.Load() != 0 {
		t.Fatalf("calls = %d", calls.Load())
	}
}

// INVENTORY: discovery.5.6
func TestStage5_discovery_5_6(t *testing.T) {
	prober := stage5ScanProber(t, 4, stage5RoundTripper(func(request *http.Request) (*http.Response, error) {
		body := "id=" + request.URL.Hostname() + "\nversion=1\nport=5000\nhostname=peer\n"
		return stage5Response(request, http.StatusOK, body), nil
	}))
	if live := prober.Scan(context.Background()); live != 20 {
		t.Fatalf("live peers = %d", live)
	}
}

func stage5RetryServer(t *testing.T, handler http.HandlerFunc) (*httptest.Server, netip.Addr, int) {
	t.Helper()

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	address, port := stage5PeerURL(t, server)
	return server, address, port
}

func stage5FailOnce(t *testing.T, server *httptest.Server, attempts *atomic.Int32) http.RoundTripper {
	t.Helper()

	fallback := server.Client().Transport
	return stage5RoundTripper(func(request *http.Request) (*http.Response, error) {
		if attempts.Add(1) == 1 {
			return nil, errors.New("temporary network failure")
		}
		return fallback.RoundTrip(request)
	})
}

// INVENTORY: discovery.6.1
func TestStage5_discovery_6_1(t *testing.T) {
	var attempts atomic.Int32
	server, address, port := stage5InfoServer(t, "id=peer1\nversion=1\nport=5055\nhostname=peer1\n")
	prober := stage5Prober(t, "http", port, 1, "self")
	prober.client.Transport = stage5FailOnce(t, server, &attempts)

	peer, err := prober.probe(context.Background(), address)
	if err != nil || peer == nil || peer.ID != "peer1" {
		t.Fatalf("peer = %+v, err = %v", peer, err)
	}
	if attempts.Load() != 2 {
		t.Fatalf("attempts = %d", attempts.Load())
	}
}

// INVENTORY: discovery.6.2
func TestStage5_discovery_6_2(t *testing.T) {
	var attempts atomic.Int32
	server, address, port := stage5InfoServer(t, "id=peer1\nversion=1\nport=5055\nhostname=peer1\n")
	prober := stage5Prober(t, "http", port, 1, "self")
	prober.client.Transport = stage5FailOnce(t, server, &attempts)

	started := time.Now()
	if _, err := prober.probe(context.Background(), address); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(started); elapsed < 200*time.Millisecond {
		t.Fatalf("retry delay = %s", elapsed)
	}
}

// INVENTORY: discovery.6.3
func TestStage5_discovery_6_3(t *testing.T) {
	var attempts atomic.Int32
	_, address, port := stage5InfoServer(t, "id=peer1\nversion=1\nport=5055\nhostname=peer1\n")
	prober := stage5Prober(t, "http", port, 1, "self")
	prober.client.Transport = stage5RoundTripper(func(request *http.Request) (*http.Response, error) {
		attempts.Add(1)
		return nil, errors.New("network failure")
	})
	peers := registry.New()
	prober.Registry = peers

	peer, err := prober.probe(context.Background(), address)
	if err == nil || peer != nil || attempts.Load() != 2 || len(peers.Snapshot()) != 0 {
		t.Fatalf("peer = %+v, err = %v, attempts = %d", peer, err, attempts.Load())
	}
}

// INVENTORY: discovery.6.4
func TestStage5_discovery_6_4(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	server, address, port := stage5RetryServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		cancel()
	})
	prober := stage5Prober(t, "http", port, 1, "self")
	prober.client = server.Client()

	started := time.Now()
	if _, err := prober.probe(ctx, address); err == nil {
		t.Fatal("expected the cancelled context to abort the retry")
	}
	if elapsed := time.Since(started); elapsed >= 200*time.Millisecond {
		t.Fatalf("retry delay was not aborted: %s", elapsed)
	}
}

// INVENTORY: discovery.6.5
func TestStage5_discovery_6_5(t *testing.T) {
	var attempts atomic.Int32
	_, address, port := stage5InfoServer(t, "id=peer1\nversion=1\nport=5055\nhostname=peer1\n")
	prober := stage5Prober(t, "http", port, 1, "self")
	prober.client.Transport = stage5RoundTripper(func(request *http.Request) (*http.Response, error) {
		attempts.Add(1)
		return nil, errors.New("network failure")
	})

	if _, err := prober.probe(context.Background(), address); err == nil {
		t.Fatal("expected failure")
	}
	if attempts.Load() != 2 {
		t.Fatalf("attempts = %d", attempts.Load())
	}
}

// INVENTORY: discovery.6.6
func TestStage5_discovery_6_6(t *testing.T) {
	var attempts atomic.Int32
	server, address, port := stage5RetryServer(t, func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		<-r.Context().Done()
	})
	prober := New(nil, port, 50*time.Millisecond, 1, "http", "self", registry.New(), stage5Logger())
	prober.client = server.Client()

	started := time.Now()
	if _, err := prober.probe(context.Background(), address); err == nil {
		t.Fatal("expected a timeout")
	}
	if attempts.Load() == 0 {
		t.Fatal("no attempt was made")
	}
	if elapsed := time.Since(started); elapsed < 100*time.Millisecond {
		t.Fatalf("attempts did not use the probe timeout: %s", elapsed)
	}
}

func stage5StatusProbe(t *testing.T, status int) (int32, error) {
	t.Helper()

	var attempts atomic.Int32
	server, address, port := stage5RetryServer(t, func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(status)
	})
	prober := stage5Prober(t, "http", port, 1, "self")
	prober.client = server.Client()
	_, err := prober.probe(context.Background(), address)
	return attempts.Load(), err
}

// INVENTORY: discovery.7.1
func TestStage5_discovery_7_1(t *testing.T) {
	attempts, err := stage5StatusProbe(t, http.StatusNotFound)
	if attempts != 1 || err == nil {
		t.Fatalf("attempts = %d, err = %v", attempts, err)
	}
}

// INVENTORY: discovery.7.2
func TestStage5_discovery_7_2(t *testing.T) {
	attempts, err := stage5StatusProbe(t, http.StatusInternalServerError)
	if attempts != 1 || err == nil {
		t.Fatalf("attempts = %d, err = %v", attempts, err)
	}
}

// INVENTORY: discovery.7.3
func TestStage5_discovery_7_3(t *testing.T) {
	_, err := stage5StatusProbe(t, http.StatusNotFound)
	if err == nil || !strings.Contains(err.Error(), "unexpected discovery status 404") {
		t.Fatalf("error = %v", err)
	}
}

// INVENTORY: discovery.7.4
func TestStage5_discovery_7_4(t *testing.T) {
	var attempts atomic.Int32
	server, address, port := stage5RetryServer(t, func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusNotFound)
	})
	prober := stage5Prober(t, "http", port, 1, "self")
	prober.client = server.Client()
	peers := registry.New()
	prober.Registry = peers
	prober.probe(context.Background(), address)
	if len(peers.Snapshot()) != 0 {
		t.Fatal("a peer was registered for an unexpected status")
	}
}

// INVENTORY: discovery.7.5
func TestStage5_discovery_7_5(t *testing.T) {
	server, address, port := stage5InfoServer(t, "id=peer1\nversion=1\nport=5055\nhostname=peer1\n")
	prober := stage5Prober(t, "http", port, 1, "self")
	prober.client = server.Client()
	peer, err := prober.probeOnce(context.Background(), address)
	if err != nil || peer == nil {
		t.Fatalf("peer = %+v, err = %v", peer, err)
	}
}

// INVENTORY: discovery.7.6
func TestStage5_discovery_7_6(t *testing.T) {
	attempts, err := stage5StatusProbe(t, http.StatusNoContent)
	if attempts != 1 || err == nil {
		t.Fatalf("attempts = %d, err = %v", attempts, err)
	}
}

func stage5ProbeOnce(t *testing.T, body string, selfID string) (*registry.Peer, netip.Addr, int, error) {
	t.Helper()

	server, address, port := stage5InfoServer(t, body)
	prober := stage5Prober(t, "http", port, 1, selfID)
	prober.client = server.Client()
	peer, err := prober.probeOnce(context.Background(), address)
	return peer, address, port, err
}

// INVENTORY: discovery.8.1
func TestStage5_discovery_8_1(t *testing.T) {
	peer, address, port, err := stage5ProbeOnce(t, "id=peer1\nversion=1\nport=5055\nhostname=peer1\n", "self")
	if err != nil {
		t.Fatal(err)
	}
	if peer.ID != "peer1" || peer.Addr != address || peer.Hostname != "peer1" || peer.LastSeen.IsZero() {
		t.Fatalf("peer = %+v", peer)
	}
	if peer.URL != "http://"+net.JoinHostPort(address.String(), strconv.Itoa(port)) {
		t.Fatalf("URL = %s", peer.URL)
	}
}

// INVENTORY: discovery.8.2
func TestStage5_discovery_8_2(t *testing.T) {
	if _, _, _, err := stage5ProbeOnce(t, "version=1\nport=5055\nhostname=peer1\n", "self"); err == nil {
		t.Fatal("a body without an id was accepted")
	}
}

// INVENTORY: discovery.8.3
func TestStage5_discovery_8_3(t *testing.T) {
	if _, _, _, err := stage5ProbeOnce(t, "id=self\nversion=1\nport=5055\nhostname=peer1\n", "self"); err == nil {
		t.Fatal("the local instance id was accepted as a peer")
	}
}

// INVENTORY: discovery.8.4
func TestStage5_discovery_8_4(t *testing.T) {
	if _, _, _, err := stage5ProbeOnce(t, "id=peer1\nversion=2\nport=5055\nhostname=peer1\n", "self"); err == nil {
		t.Fatal("version 2 was accepted")
	}
}

// INVENTORY: discovery.8.5
func TestStage5_discovery_8_5(t *testing.T) {
	if _, _, _, err := stage5ProbeOnce(t, "no fields here\n", "self"); err == nil {
		t.Fatal("a body without fields was accepted")
	}
}

// INVENTORY: discovery.8.6
func TestStage5_discovery_8_6(t *testing.T) {
	body := "id=peer1\nversion=1\nport=5055\nhostname=peer1\nmalformed\nunknown=value\n"
	peer, _, _, err := stage5ProbeOnce(t, body, "self")
	if err != nil || peer == nil || peer.ID != "peer1" {
		t.Fatalf("peer = %+v, err = %v", peer, err)
	}
}

// INVENTORY: discovery.8.7
func TestStage5_discovery_8_7(t *testing.T) {
	peer, address, port, err := stage5ProbeOnce(t, "id=peer1\nversion=1\nport=5055\nhostname=peer1\n", "self")
	if err != nil {
		t.Fatal(err)
	}
	want := "http://" + net.JoinHostPort(address.String(), strconv.Itoa(port))
	if peer.URL != want {
		t.Fatalf("URL = %q, want %q", peer.URL, want)
	}
}

func stage5BodyProbe(t *testing.T, body string) (*registry.Peer, error) {
	t.Helper()

	server, address, port := stage5InfoServer(t, body)
	prober := stage5Prober(t, "http", port, 1, "self")
	prober.client = server.Client()
	return prober.probeOnce(context.Background(), address)
}

// INVENTORY: discovery.9.1
func TestStage5_discovery_9_1(t *testing.T) {
	body := "id=peer1\nversion=1\nhostname=peer1\n" + strings.Repeat("x", 8192)
	peer, err := stage5BodyProbe(t, body)
	if err != nil || peer == nil {
		t.Fatalf("peer = %+v, err = %v", peer, err)
	}
}

// INVENTORY: discovery.9.2
func TestStage5_discovery_9_2(t *testing.T) {
	body := "id=peer1\nversion=1\nport=5055\nhostname=peer1\n" + strings.Repeat("x", 8192)
	peer, err := stage5BodyProbe(t, body)
	if err != nil || peer == nil || peer.Hostname != "peer1" {
		t.Fatalf("peer = %+v, err = %v", peer, err)
	}
}

// INVENTORY: discovery.9.3
func TestStage5_discovery_9_3(t *testing.T) {
	body := "id=peer1\nversion=1\n" + strings.Repeat("x", 5000) + "\nhostname=peer1\n"
	peer, err := stage5BodyProbe(t, body)
	if err != nil || peer == nil {
		t.Fatalf("peer = %+v, err = %v", peer, err)
	}
	if peer.Hostname != "" {
		t.Fatalf("hostname past the limit was parsed: %q", peer.Hostname)
	}
}

// INVENTORY: discovery.9.4
func TestStage5_discovery_9_4(t *testing.T) {
	prefix := "id=peer1\nversion=1\nport=5055\n"
	body := prefix + strings.Repeat("x", 4096-len(prefix))
	if len(body) != 4096 {
		t.Fatalf("fixture length = %d", len(body))
	}
	peer, err := stage5BodyProbe(t, body)
	if err != nil || peer == nil || peer.ID != "peer1" {
		t.Fatalf("peer = %+v, err = %v", peer, err)
	}
}

// INVENTORY: discovery.9.5
func TestStage5_discovery_9_5(t *testing.T) {
	body := "id=peer1\nversion=1\nport=5055\nhostname=peer1\n" + strings.Repeat("x", 8192)
	peer, err := stage5BodyProbe(t, body)
	if err != nil || peer == nil {
		t.Fatalf("truncation reported an error: %v", err)
	}
}

// INVENTORY: discovery.10.1
func TestStage5_discovery_10_1(t *testing.T) {
	server := httptest.NewTLSServer(stage5InfoHandler("id=peer1\nversion=1\nport=5055\nhostname=peer1\n"))
	defer server.Close()
	address, port := stage5PeerURL(t, server)
	prober := New(nil, port, time.Second, 1, "https", "self", registry.New(), stage5Logger())
	prober.client = server.Client()
	if _, err := prober.probe(context.Background(), address); err != nil {
		t.Fatal(err)
	}
}

// INVENTORY: discovery.10.2
func TestStage5_discovery_10_2(t *testing.T) {
	server := httptest.NewTLSServer(stage5InfoHandler("id=peer1\nversion=1\nport=5055\nhostname=peer1\n"))
	defer server.Close()
	address, port := stage5PeerURL(t, server)
	prober := New(nil, port, time.Second, 1, "https", "self", registry.New(), stage5Logger())
	prober.client = server.Client()
	peer, err := prober.probe(context.Background(), address)
	if err != nil || peer == nil {
		t.Fatalf("peer = %+v, err = %v", peer, err)
	}
}

// INVENTORY: discovery.10.3
func TestStage5_discovery_10_3(t *testing.T) {
	prober := New(nil, 5000, time.Second, 1, "http", "self", registry.New(), stage5Logger())
	transport, ok := prober.client.Transport.(*http.Transport)
	if !ok || transport.TLSClientConfig != nil {
		t.Fatal("http mode configured TLS")
	}
}

// INVENTORY: discovery.10.4
func TestStage5_discovery_10_4(t *testing.T) {
	server := httptest.NewServer(stage5InfoHandler("id=peer1\nversion=1\nport=5055\nhostname=peer1\n"))
	defer server.Close()
	address, port := stage5PeerURL(t, server)
	prober := New(nil, port, time.Second, 1, "https", "self", registry.New(), stage5Logger())
	if _, err := prober.probe(context.Background(), address); err == nil {
		t.Fatal("a plain HTTP peer was discovered in https mode")
	}
}

type stage5Conn struct {
	local net.Addr
}

func (connection *stage5Conn) Read([]byte) (int, error)         { return 0, io.EOF }
func (connection *stage5Conn) Write(data []byte) (int, error)   { return len(data), nil }
func (connection *stage5Conn) Close() error                     { return nil }
func (connection *stage5Conn) LocalAddr() net.Addr              { return connection.local }
func (connection *stage5Conn) RemoteAddr() net.Addr             { return connection.local }
func (connection *stage5Conn) SetDeadline(time.Time) error      { return nil }
func (connection *stage5Conn) SetReadDeadline(time.Time) error  { return nil }
func (connection *stage5Conn) SetWriteDeadline(time.Time) error { return nil }

func stage5StubDial(t *testing.T, local string) *atomic.Bool {
	t.Helper()

	originalDial := dialUDP
	originalPrefixes := localPrefixList
	dialed := &atomic.Bool{}
	t.Cleanup(func() {
		dialUDP = originalDial
		localPrefixList = originalPrefixes
	})
	dialUDP = func(address string) (net.Conn, error) {
		dialed.Store(true)
		udp := &net.UDPAddr{IP: net.ParseIP(local), Port: 4242}
		return &stage5Conn{local: udp}, nil
	}
	localPrefixList = func() []netip.Prefix {
		return []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}
	}
	return dialed
}

// INVENTORY: discovery.11.1
func TestStage5_discovery_11_1(t *testing.T) {
	stage5StubDial(t, "192.168.1.5")
	prefix, ok := primaryPrefix()
	if !ok || prefix.String() != "192.168.1.0/24" {
		t.Fatalf("prefix = %s, ok = %v", prefix, ok)
	}
}

// INVENTORY: discovery.11.2
func TestStage5_discovery_11_2(t *testing.T) {
	original := dialUDP
	t.Cleanup(func() { dialUDP = original })
	dialUDP = func(string) (net.Conn, error) { return nil, errors.New("no route") }
	if _, ok := primaryPrefix(); ok {
		t.Fatal("a dial failure reported a prefix")
	}
}

// INVENTORY: discovery.11.3
func TestStage5_discovery_11_3(t *testing.T) {
	stage5StubDial(t, "10.9.9.9")
	if _, ok := primaryPrefix(); ok {
		t.Fatal("an address outside the interface prefixes reported a prefix")
	}
}

// INVENTORY: discovery.11.4
func TestStage5_discovery_11_4(t *testing.T) {
	var target atomic.Value
	original := dialUDP
	t.Cleanup(func() { dialUDP = original })
	dialUDP = func(address string) (net.Conn, error) {
		target.Store(address)
		udp := &net.UDPAddr{IP: net.ParseIP("192.168.1.5"), Port: 4242}
		return &stage5Conn{local: udp}, nil
	}
	originalPrefixes := localPrefixList
	t.Cleanup(func() { localPrefixList = originalPrefixes })
	localPrefixList = func() []netip.Prefix {
		return []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}
	}

	primaryPrefix()
	if got := target.Load(); got != "1.1.1.1:80" {
		t.Fatalf("dialed %v", got)
	}
}

// INVENTORY: discovery.11.5
func TestStage5_discovery_11_5(t *testing.T) {
	stage5StubDial(t, "192.168.1.5")
	prefix, ok := primaryPrefix()
	if !ok || prefix != prefix.Masked() {
		t.Fatalf("unmasked prefix %s", prefix)
	}
}

// INVENTORY: discovery.11.6
func TestStage5_discovery_11_6(t *testing.T) {
	originalDial := dialUDP
	originalPrefixes := localPrefixList
	t.Cleanup(func() {
		dialUDP = originalDial
		localPrefixList = originalPrefixes
	})
	dialUDP = func(string) (net.Conn, error) {
		return &stage5Conn{local: &net.UDPAddr{IP: net.ParseIP("192.168.1.5")}}, nil
	}
	localPrefixList = func() []netip.Prefix {
		return []netip.Prefix{
			netip.MustParsePrefix("192.168.1.0/24"),
			netip.MustParsePrefix("192.168.0.0/16"),
		}
	}
	prefix, ok := primaryPrefix()
	if !ok || prefix.String() != "192.168.1.0/24" {
		t.Fatalf("prefix = %s, ok = %v", prefix, ok)
	}
}

func stage5LocalPrefixes(t *testing.T, found []net.Interface, addresses map[string][]net.Addr, listErr error) []netip.Prefix {
	t.Helper()

	originalInterfaces := interfaces
	originalAddrs := interfaceAddrs
	t.Cleanup(func() {
		interfaces = originalInterfaces
		interfaceAddrs = originalAddrs
	})
	interfaces = func() ([]net.Interface, error) { return found, listErr }
	interfaceAddrs = func(iface net.Interface) ([]net.Addr, error) { return addresses[iface.Name], nil }
	return localPrefixes()
}

// INVENTORY: discovery.12.1
func TestStage5_discovery_12_1(t *testing.T) {
	prefixes := stage5LocalPrefixes(t, []net.Interface{
		{Name: "eth0", Flags: net.FlagUp},
		{Name: "eth1"},
	}, map[string][]net.Addr{"eth0": {&net.IPNet{IP: net.ParseIP("192.168.1.5"), Mask: net.CIDRMask(24, 32)}}}, nil)
	if len(prefixes) != 1 {
		t.Fatalf("prefixes = %v", prefixes)
	}
}

// INVENTORY: discovery.12.2
func TestStage5_discovery_12_2(t *testing.T) {
	prefixes := stage5LocalPrefixes(t, []net.Interface{
		{Name: "lo", Flags: net.FlagUp | net.FlagLoopback},
	}, map[string][]net.Addr{"lo": {&net.IPNet{IP: net.ParseIP("127.0.0.1"), Mask: net.CIDRMask(8, 32)}}}, nil)
	if len(prefixes) != 0 {
		t.Fatalf("prefixes = %v", prefixes)
	}
}

// INVENTORY: discovery.12.3
func TestStage5_discovery_12_3(t *testing.T) {
	prefixes := stage5LocalPrefixes(t, []net.Interface{{Name: "eth0", Flags: net.FlagUp}},
		map[string][]net.Addr{"eth0": {&net.IPNet{IP: net.ParseIP("127.0.0.1"), Mask: net.CIDRMask(8, 32)}}}, nil)
	if len(prefixes) != 0 {
		t.Fatalf("prefixes = %v", prefixes)
	}
}

// INVENTORY: discovery.12.4
func TestStage5_discovery_12_4(t *testing.T) {
	prefixes := stage5LocalPrefixes(t, []net.Interface{{Name: "eth0", Flags: net.FlagUp}}, map[string][]net.Addr{"eth0": {
		&net.IPNet{IP: net.ParseIP("169.254.1.1"), Mask: net.CIDRMask(16, 32)},
		&net.IPNet{IP: net.ParseIP("fe80::1"), Mask: net.CIDRMask(64, 128)},
	}}, nil)
	if len(prefixes) != 0 {
		t.Fatalf("prefixes = %v", prefixes)
	}
}

// INVENTORY: discovery.12.5
func TestStage5_discovery_12_5(t *testing.T) {
	prefixes := stage5LocalPrefixes(t, []net.Interface{{Name: "eth0", Flags: net.FlagUp}},
		map[string][]net.Addr{"eth0": {&net.IPNet{IP: net.ParseIP("192.168.1.5"), Mask: net.CIDRMask(24, 32)}}}, nil)
	if len(prefixes) != 1 || prefixes[0].String() != "192.168.1.0/24" {
		t.Fatalf("prefixes = %v", prefixes)
	}
}

// INVENTORY: discovery.12.6
func TestStage5_discovery_12_6(t *testing.T) {
	prefixes := stage5LocalPrefixes(t, []net.Interface{{Name: "eth0", Flags: net.FlagUp}}, map[string][]net.Addr{"eth0": {
		&net.IPNet{IP: net.ParseIP("192.168.1.5"), Mask: net.CIDRMask(24, 32)},
		&net.IPNet{IP: net.ParseIP("10.0.0.5"), Mask: net.CIDRMask(8, 32)},
	}}, nil)
	if len(prefixes) != 2 {
		t.Fatalf("prefixes = %v", prefixes)
	}
}

// INVENTORY: discovery.12.7
func TestStage5_discovery_12_7(t *testing.T) {
	prefixes := stage5LocalPrefixes(t, []net.Interface{{Name: "eth0", Flags: net.FlagUp}},
		map[string][]net.Addr{"eth0": {&net.IPNet{IP: net.ParseIP("192.168.1.5"), Mask: net.CIDRMask(24, 32)}, badAddr{}}}, nil)
	if len(prefixes) != 1 {
		t.Fatalf("prefixes = %v", prefixes)
	}
}

type badAddr struct{}

func (badAddr) Network() string { return "bad" }
func (badAddr) String() string  { return "not-an-address" }

// INVENTORY: discovery.12.8
func TestStage5_discovery_12_8(t *testing.T) {
	prefixes := stage5LocalPrefixes(t, nil, nil, errors.New("no interfaces"))
	if len(prefixes) != 0 {
		t.Fatalf("prefixes = %v", prefixes)
	}
}

// INVENTORY: discovery.13.1
func TestStage5_discovery_13_1(t *testing.T) {
	prober := stage5Prober(t, "http", 5000, 1, "self")
	first := netip.MustParsePrefix("192.168.1.0/24")
	second := netip.MustParsePrefix("10.0.0.0/8")

	prober.SetRanges([]netip.Prefix{first})
	prober.SetRanges([]netip.Prefix{second})

	ranges := prober.ranges()
	if len(ranges) != 1 || ranges[0] != second {
		t.Fatalf("ranges = %v", ranges)
	}
}

// INVENTORY: discovery.13.2
// INVENTORY: module.13.7
func TestStage5_discovery_13_2(t *testing.T) {
	prober := stage5Prober(t, "http", 5000, 1, "self")
	prober.SetRanges([]netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")})
	prober.SetRanges(nil)
	if ranges := prober.ranges(); len(ranges) != 0 {
		t.Fatalf("ranges = %v", ranges)
	}
}

// INVENTORY: discovery.13.4
func TestStage5_discovery_13_4(t *testing.T) {
	prober := stage5Prober(t, "http", 5000, 1, "self")
	recovered := netip.MustParsePrefix("192.168.50.0/24")
	prober.SetRanges([]netip.Prefix{recovered})
	ranges := prober.ranges()
	if len(ranges) != 1 || ranges[0] != recovered {
		t.Fatalf("ranges = %v", ranges)
	}
}

// INVENTORY: module.13.10
func TestStage5_module_13_10(t *testing.T) {
	prober := stage5Prober(t, "http", 5000, 1, "self")
	var scans atomic.Int32
	prober.SetClient(&http.Client{Transport: stage5RoundTripper(func(request *http.Request) (*http.Response, error) {
		scans.Add(1)
		return stage5Response(request, http.StatusNotFound, ""), nil
	})})
	prober.Ranges = []netip.Prefix{netip.MustParsePrefix("192.168.1.1/32")}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { prober.Run(ctx, time.Hour); close(done) }()
	deadline := time.Now().Add(time.Second)
	for scans.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}

	prober.SetRanges([]netip.Prefix{netip.MustParsePrefix("192.168.2.1/32")})
	before := scans.Load()
	prober.ScanNow()
	for scans.Load() == before && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done

	if scans.Load() <= before {
		t.Fatal("regaining a prefix did not trigger an immediate scan")
	}
}

// INVENTORY: cli.16.5
func TestStage5_cli_16_5(t *testing.T) {
	prober := stage5Prober(t, "http", 5000, 1, "self")
	var scans atomic.Int32
	prober.SetClient(&http.Client{Transport: stage5RoundTripper(func(request *http.Request) (*http.Response, error) {
		scans.Add(1)
		return stage5Response(request, http.StatusNotFound, ""), nil
	})})
	prober.Ranges = []netip.Prefix{netip.MustParsePrefix("192.168.1.1/32")}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { prober.Run(ctx, time.Hour); close(done) }()
	deadline := time.Now().Add(time.Second)
	for scans.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	first := scans.Load()
	prober.ScanNow()
	for scans.Load() == first && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done

	if scans.Load() <= first {
		t.Fatal("ScanNow did not trigger an extra scan before the interval")
	}
}

// INVENTORY: discovery.13.8
func TestStage5_discovery_13_8(t *testing.T) {
	prober := stage5Prober(t, "http", 5000, 1, "self")
	one := []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}
	two := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12")}
	prober.SetRanges(one)

	var wait sync.WaitGroup
	wait.Add(1)
	go func() {
		defer wait.Done()
		for index := 0; index < 1000; index++ {
			if index%2 == 0 {
				prober.SetRanges(two)
			} else {
				prober.SetRanges(one)
			}
		}
	}()

	for index := 0; index < 1000; index++ {
		ranges := prober.ranges()
		if len(ranges) != 1 && len(ranges) != 2 {
			t.Fatalf("partially applied ranges: %v", ranges)
		}
	}
	wait.Wait()
}

// INVENTORY: discovery.14.1
func TestStage5_discovery_14_1(t *testing.T) {
	prefix := netip.MustParsePrefix("192.168.0.0/16")
	got, ok := intersect(prefix, prefix)
	if !ok || got != prefix {
		t.Fatalf("intersect = %s, %v", got, ok)
	}
}

// INVENTORY: discovery.14.6
func TestStage5_discovery_14_6(t *testing.T) {
	if _, ok := intersect(netip.Prefix{}, netip.MustParsePrefix("192.168.0.0/16")); ok {
		t.Fatal("an invalid prefix intersected")
	}
}

// INVENTORY: discovery.14.7
func TestStage5_discovery_14_7(t *testing.T) {
	prefix := netip.MustParsePrefix("192.168.1.0/24")
	var targets []netip.Addr
	enumerate(prefix, func(address netip.Addr) { targets = append(targets, address) })
	if targets[0] != netip.MustParseAddr("192.168.1.0") {
		t.Fatalf("first address = %s", targets[0])
	}
	if targets[len(targets)-1] != netip.MustParseAddr("192.168.1.255") {
		t.Fatalf("last address = %s", targets[len(targets)-1])
	}
}

// INVENTORY: discovery.14.8
func TestStage5_discovery_14_8(t *testing.T) {
	prefix := netip.MustParsePrefix("192.168.1.0/24")
	count := 0
	enumerate(prefix, func(netip.Addr) { count++ })
	if count != 256 {
		t.Fatalf("count = %d", count)
	}
}

// INVENTORY: discovery.14.9
func TestStage5_discovery_14_9(t *testing.T) {
	count := 0
	enumerate(netip.MustParsePrefix("192.168.1.7/32"), func(netip.Addr) { count++ })
	if count != 1 {
		t.Fatalf("count = %d", count)
	}
}
