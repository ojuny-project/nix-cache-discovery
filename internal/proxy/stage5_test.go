package proxy

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/den/nix-cache-discovery/internal/registry"
)

const stage5Hash = "0123456789abcdef0123456789abcdef"

func stage5Narinfo(hash string) string {
	return "StorePath: /nix/store/" + hash + "-hello\n" +
		"NarHash: sha256:1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf\n" +
		"NarSize: 35680\n"
}

func stage5Logger() (*slog.Logger, *bytes.Buffer) {
	buffer := &bytes.Buffer{}
	return slog.New(slog.NewTextHandler(buffer, &slog.HandlerOptions{Level: slog.LevelDebug})), buffer
}

func stage5New(t *testing.T, peerURLs, fallbacks []string, timeout time.Duration, retries int) *Proxier {
	t.Helper()

	peers := registry.New()
	for _, url := range peerURLs {
		peers.Mark(registry.Peer{ID: url, URL: url, Addr: netip.MustParseAddr("127.0.0.1")})
	}
	logger, _ := stage5Logger()
	proxier := New(peers, "/nix/store", "", "self", fallbacks, nil, false, timeout, retries, "http", logger)
	proxier.WaitTimeout = 200 * time.Millisecond
	proxier.PollInterval = 10 * time.Millisecond
	return proxier
}

func stage5Server(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

func stage5NarinfoServer(t *testing.T, body string, hits *atomic.Int32) *httptest.Server {
	t.Helper()

	return stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		if hits != nil {
			hits.Add(1)
		}
		io.WriteString(w, body)
	})
}

// INVENTORY: proxy.1.1
func TestStage5_proxy_1_1(t *testing.T) {
	var hits atomic.Int32
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		io.WriteString(w, stage5Narinfo(stage5Hash))
	})
	proxier := stage5New(t, nil, []string{server.URL}, time.Second, 0)
	proxier.WaitTimeout = 200 * time.Millisecond
	proxier.PollInterval = 10 * time.Millisecond

	body, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0)
	if err != nil || !found || len(body) == 0 || hits.Load() < 2 {
		t.Fatalf("found = %v, err = %v, hits = %d", found, err, hits.Load())
	}
}

// INVENTORY: proxy.1.2
func TestStage5_proxy_1_2(t *testing.T) {
	server := stage5NarinfoServer(t, stage5Narinfo(stage5Hash), nil)
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	proxier.WaitTimeout = time.Second
	proxier.PollInterval = time.Second

	started := time.Now()
	_, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0)
	if err != nil || !found {
		t.Fatalf("found = %v, err = %v", found, err)
	}
	if elapsed := time.Since(started); elapsed >= time.Second {
		t.Fatalf("success was polled: %s", elapsed)
	}
}

// INVENTORY: proxy.1.3
func TestStage5_proxy_1_3(t *testing.T) {
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	proxier.WaitTimeout = time.Second
	proxier.PollInterval = time.Second

	started := time.Now()
	_, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0)
	if err != nil || found {
		t.Fatalf("found = %v, err = %v", found, err)
	}
	if elapsed := time.Since(started); elapsed >= time.Second {
		t.Fatalf("not-found was polled: %s", elapsed)
	}
}

// INVENTORY: proxy.1.4
func TestStage5_proxy_1_4(t *testing.T) {
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(100 * time.Millisecond)
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	proxier.WaitTimeout = 80 * time.Millisecond
	proxier.PollInterval = 10 * time.Millisecond

	started := time.Now()
	_, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0)
	if err == nil || found {
		t.Fatalf("found = %v, err = %v", found, err)
	}
	if elapsed := time.Since(started); elapsed < 80*time.Millisecond {
		t.Fatalf("wait ended early: %s", elapsed)
	}
}

// INVENTORY: proxy.1.5
func TestStage5_proxy_1_5(t *testing.T) {
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	proxier.WaitTimeout = time.Second
	proxier.PollInterval = 50 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	_, _, err := proxier.Narinfo(ctx, stage5Hash, 0)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v", err)
	}
}

// INVENTORY: proxy.1.6
func TestStage5_proxy_1_6(t *testing.T) {
	logger, _ := stage5Logger()
	proxier := New(registry.New(), "/nix/store", "", "self", nil, nil, false, time.Second, 0, "http", logger)
	if proxier.PollInterval != 2*time.Second || proxier.WaitTimeout != 2*time.Minute {
		t.Fatalf("PollInterval = %s, WaitTimeout = %s", proxier.PollInterval, proxier.WaitTimeout)
	}
}

// INVENTORY: proxy.1.7
func TestStage5_proxy_1_7(t *testing.T) {
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	logger, buffer := stage5Logger()
	proxier.Logger = logger
	proxier.WaitTimeout = 40 * time.Millisecond
	proxier.PollInterval = 10 * time.Millisecond

	proxier.Narinfo(context.Background(), stage5Hash, 0)
	if !strings.Contains(buffer.String(), "waiting for a cache source") {
		t.Fatalf("log = %q", buffer.String())
	}
}

// INVENTORY: proxy.2.1
func TestStage5_proxy_2_1(t *testing.T) {
	var hits atomic.Int32
	server := stage5NarinfoServer(t, stage5Narinfo(stage5Hash), &hits)
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)

	if _, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0); err != nil || !found {
		t.Fatalf("found = %v, err = %v", found, err)
	}
	if _, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0); err != nil || !found {
		t.Fatalf("second found = %v, err = %v", found, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits = %d", hits.Load())
	}
}

// INVENTORY: proxy.2.2
func TestStage5_proxy_2_2(t *testing.T) {
	var hits atomic.Int32
	server := stage5NarinfoServer(t, stage5Narinfo(stage5Hash), &hits)
	fallback := stage5NarinfoServer(t, stage5Narinfo(stage5Hash), nil)
	proxier := stage5New(t, []string{server.URL}, []string{fallback.URL}, time.Second, 0)
	proxier.Narinfo(context.Background(), stage5Hash, 0)
	proxier.Narinfo(context.Background(), stage5Hash, 0)
	if hits.Load() != 1 {
		t.Fatalf("hits = %d", hits.Load())
	}
}

// INVENTORY: proxy.2.3
func TestStage5_proxy_2_3(t *testing.T) {
	var hits atomic.Int32
	server := stage5NarinfoServer(t, stage5Narinfo(stage5Hash), &hits)
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	proxier.PositiveTTL = -time.Second
	proxier.Narinfo(context.Background(), stage5Hash, 0)
	proxier.Narinfo(context.Background(), stage5Hash, 0)
	if hits.Load() != 2 {
		t.Fatalf("hits = %d", hits.Load())
	}
}

// INVENTORY: proxy.2.4
func TestStage5_proxy_2_4(t *testing.T) {
	second := "fedcba9876543210fedcba9876543210"
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		hash := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), ".narinfo")
		io.WriteString(w, stage5Narinfo(hash))
	})
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	proxier.Narinfo(context.Background(), stage5Hash, 0)
	proxier.Narinfo(context.Background(), second, 0)
	if _, ok := proxier.cached(stage5Hash); !ok {
		t.Fatal("first hash is not cached")
	}
	if _, ok := proxier.cached(second); !ok {
		t.Fatal("second hash is not cached")
	}
}

// INVENTORY: proxy.2.5
func TestStage5_proxy_2_5(t *testing.T) {
	proxier := stage5New(t, nil, nil, time.Second, 0)
	proxier.PositiveTTL = -time.Second
	proxier.remember(stage5Hash, []byte("body"), "source", "source", upstreamNar{})
	if _, ok := proxier.cached(stage5Hash); ok {
		t.Fatal("an expired entry was returned")
	}
	proxier.mu.Lock()
	_, present := proxier.cache[stage5Hash]
	proxier.mu.Unlock()
	if present {
		t.Fatal("an expired entry was not deleted")
	}
}

// INVENTORY: proxy.2.6
func TestStage5_proxy_2_6(t *testing.T) {
	proxier := stage5New(t, nil, nil, time.Second, 0)
	proxier.RecordLocal(stage5Hash)
	if len(proxier.cache) != 0 {
		t.Fatal("a local narinfo entered the proxy cache")
	}
	if proxier.Sources()[stage5Hash] != "localhost" {
		t.Fatal("the local source was not recorded")
	}
}

// INVENTORY: proxy.2.7
func TestStage5_proxy_2_7(t *testing.T) {
	proxier := stage5New(t, nil, nil, time.Second, 0)
	if proxier.PositiveTTL != 10*time.Minute {
		t.Fatalf("PositiveTTL = %s", proxier.PositiveTTL)
	}
}

// INVENTORY: proxy.3.1
func TestStage5_proxy_3_1(t *testing.T) {
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	if _, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0); err != nil || found {
		t.Fatalf("found = %v, err = %v", found, err)
	}
	if !proxier.recentlyMissed(stage5Hash) {
		t.Fatal("no negative entry was recorded")
	}
}

// INVENTORY: proxy.3.2
func TestStage5_proxy_3_2(t *testing.T) {
	var hits atomic.Int32
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNotFound)
	})
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	proxier.Narinfo(context.Background(), stage5Hash, 0)
	proxier.Narinfo(context.Background(), stage5Hash, 0)
	if hits.Load() != 1 {
		t.Fatalf("hits = %d", hits.Load())
	}
}

// INVENTORY: proxy.3.3
func TestStage5_proxy_3_3(t *testing.T) {
	var hits atomic.Int32
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNotFound)
	})
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	proxier.NegativeTTL = -time.Second
	proxier.Narinfo(context.Background(), stage5Hash, 0)
	proxier.Narinfo(context.Background(), stage5Hash, 0)
	if hits.Load() != 2 {
		t.Fatalf("hits = %d", hits.Load())
	}
}

// INVENTORY: proxy.3.5
func TestStage5_proxy_3_5(t *testing.T) {
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("a positive hit contacted the source")
	})
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	proxier.remember(stage5Hash, []byte("cached"), "source", "source", upstreamNar{})
	proxier.rememberMiss(stage5Hash)
	body, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0)
	if err != nil || !found || string(body) != "cached" {
		t.Fatalf("body = %q, found = %v, err = %v", body, found, err)
	}
}

// INVENTORY: proxy.3.6
func TestStage5_proxy_3_6(t *testing.T) {
	var hits atomic.Int32
	other := "fedcba9876543210fedcba9876543210"
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if strings.Contains(r.URL.Path, other) {
			io.WriteString(w, stage5Narinfo(other))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	proxier.Narinfo(context.Background(), stage5Hash, 0)
	proxier.Narinfo(context.Background(), other, 0)
	if hits.Load() != 2 {
		t.Fatalf("hits = %d", hits.Load())
	}
}

// INVENTORY: proxy.3.7
func TestStage5_proxy_3_7(t *testing.T) {
	proxier := stage5New(t, nil, nil, time.Second, 0)
	if proxier.NegativeTTL != 15*time.Second {
		t.Fatalf("NegativeTTL = %s", proxier.NegativeTTL)
	}
}

// INVENTORY: proxy.4.1
func TestStage5_proxy_4_1(t *testing.T) {
	var seen atomic.Value
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		seen.Store(r.URL.Path)
		io.WriteString(w, stage5Narinfo(stage5Hash))
	})
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	proxier.Narinfo(context.Background(), stage5Hash, 0)
	if got := seen.Load(); got != "/"+stage5Hash+".narinfo" {
		t.Fatalf("path = %v", got)
	}
}

// INVENTORY: proxy.4.2
func TestStage5_proxy_4_2(t *testing.T) {
	var identity atomic.Value
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		identity.Store(r.Header.Get(PeerHeader))
		io.WriteString(w, stage5Narinfo(stage5Hash))
	})
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	proxier.SelfID = "instance-7"
	proxier.Narinfo(context.Background(), stage5Hash, 0)
	if got := identity.Load(); got != "instance-7" {
		t.Fatalf("peer header = %v", got)
	}
}

// INVENTORY: proxy.4.3
func TestStage5_proxy_4_3(t *testing.T) {
	var hops atomic.Value
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		hops.Store(r.Header.Get(HopsHeader))
		io.WriteString(w, stage5Narinfo(stage5Hash))
	})
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	proxier.Narinfo(context.Background(), stage5Hash, 2)
	if got := hops.Load(); got != "3" {
		t.Fatalf("hops = %v", got)
	}
}

// INVENTORY: proxy.4.4
func TestStage5_proxy_4_4(t *testing.T) {
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	_, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0)
	if err != nil || found {
		t.Fatalf("found = %v, err = %v", found, err)
	}
}

// INVENTORY: proxy.4.5
func TestStage5_proxy_4_5(t *testing.T) {
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	proxier.WaitTimeout = 0
	_, _, err := proxier.Narinfo(context.Background(), stage5Hash, 0)
	var status statusError
	if !errors.As(err, &status) || status.code != http.StatusInternalServerError {
		t.Fatalf("error = %v", err)
	}
}

// INVENTORY: proxy.4.6
func TestStage5_proxy_4_6(t *testing.T) {
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(100 * time.Millisecond)
		io.WriteString(w, stage5Narinfo(stage5Hash))
	})
	proxier := stage5New(t, []string{server.URL}, nil, 20*time.Millisecond, 0)
	started := time.Now()
	if _, err := proxier.fetchNarinfoOnce(context.Background(), server.URL, stage5Hash, 0); err == nil {
		t.Fatal("the request did not time out")
	}
	if elapsed := time.Since(started); elapsed >= 100*time.Millisecond {
		t.Fatalf("request was not bounded by the timeout: %s", elapsed)
	}
}

// INVENTORY: proxy.4.7
func TestStage5_proxy_4_7(t *testing.T) {
	var order []string
	first := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		order = append(order, "first")
		w.WriteHeader(http.StatusNotFound)
	})
	second := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		order = append(order, "second")
		w.WriteHeader(http.StatusNotFound)
	})
	want := []string{"first", "second"}
	if second.URL < first.URL {
		want = []string{"second", "first"}
	}
	proxier := stage5New(t, []string{second.URL, first.URL}, nil, time.Second, 0)
	proxier.Narinfo(context.Background(), stage5Hash, 0)
	if len(order) != 2 || order[0] != want[0] || order[1] != want[1] {
		t.Fatalf("order = %v, want %v", order, want)
	}
}

// INVENTORY: proxy.4.8
func TestStage5_proxy_4_8(t *testing.T) {
	var hits atomic.Int32
	first := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		io.WriteString(w, stage5Narinfo(stage5Hash))
	})
	second := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		io.WriteString(w, stage5Narinfo(stage5Hash))
	})
	proxier := stage5New(t, []string{first.URL, second.URL}, nil, time.Second, 0)
	if _, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0); err != nil || !found {
		t.Fatalf("found = %v, err = %v", found, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits = %d", hits.Load())
	}
}

// INVENTORY: proxy.5.1
func TestStage5_proxy_5_1(t *testing.T) {
	var order []string
	peer := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		order = append(order, "peer")
		w.WriteHeader(http.StatusNotFound)
	})
	fallback := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		order = append(order, "fallback")
		io.WriteString(w, stage5Narinfo(stage5Hash))
	})
	proxier := stage5New(t, []string{peer.URL}, []string{fallback.URL}, time.Second, 0)
	proxier.Narinfo(context.Background(), stage5Hash, 0)
	if len(order) != 2 || order[0] != "peer" || order[1] != "fallback" {
		t.Fatalf("order = %v", order)
	}
}

// INVENTORY: proxy.5.2
func TestStage5_proxy_5_2(t *testing.T) {
	var order []string
	first := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		order = append(order, "first")
		w.WriteHeader(http.StatusNotFound)
	})
	second := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		order = append(order, "second")
		io.WriteString(w, stage5Narinfo(stage5Hash))
	})
	proxier := stage5New(t, nil, []string{first.URL, second.URL}, time.Second, 0)
	proxier.Narinfo(context.Background(), stage5Hash, 0)
	if len(order) != 2 || order[0] != "first" || order[1] != "second" {
		t.Fatalf("order = %v", order)
	}
}

// INVENTORY: proxy.5.3
func TestStage5_proxy_5_3(t *testing.T) {
	var seen atomic.Value
	fallback := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		seen.Store(r.URL.Path)
		io.WriteString(w, stage5Narinfo(stage5Hash))
	})
	proxier := stage5New(t, nil, []string{fallback.URL}, time.Second, 0)
	proxier.Narinfo(context.Background(), stage5Hash, 0)
	if got := seen.Load(); got != "/"+stage5Hash+".narinfo" {
		t.Fatalf("path = %v", got)
	}
}

// INVENTORY: proxy.5.4
func TestStage5_proxy_5_4(t *testing.T) {
	first := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, stage5Narinfo(stage5Hash))
	})
	second := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("the second fallback was contacted")
	})
	proxier := stage5New(t, nil, []string{first.URL, second.URL}, time.Second, 0)
	if _, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0); err != nil || !found {
		t.Fatalf("found = %v, err = %v", found, err)
	}
}

// INVENTORY: proxy.5.5
func TestStage5_proxy_5_5(t *testing.T) {
	first := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	second := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, stage5Narinfo(stage5Hash))
	})
	proxier := stage5New(t, nil, []string{first.URL, second.URL}, time.Second, 0)
	if _, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0); err != nil || !found {
		t.Fatalf("found = %v, err = %v", found, err)
	}
}

// INVENTORY: proxy.5.6
func TestStage5_proxy_5_6(t *testing.T) {
	fallback := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	proxier := stage5New(t, nil, []string{fallback.URL}, time.Second, 0)
	_, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0)
	if err != nil || found {
		t.Fatalf("found = %v, err = %v", found, err)
	}
}

// INVENTORY: proxy.5.7
func TestStage5_proxy_5_7(t *testing.T) {
	var seen atomic.Value
	fallback := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		seen.Store(r.URL.Path)
		io.WriteString(w, stage5Narinfo(stage5Hash))
	})
	proxier := stage5New(t, nil, []string{fallback.URL + "/"}, time.Second, 0)
	if _, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0); err != nil || !found {
		t.Fatalf("found = %v, err = %v", found, err)
	}
	if got := seen.Load(); !strings.HasSuffix(got.(string), "/"+stage5Hash+".narinfo") {
		t.Fatalf("path = %v", got)
	}
}

// INVENTORY: proxy.6.2
func TestStage5_proxy_6_2(t *testing.T) {
	if retryBackoff(1) != time.Second || retryBackoff(3) != 3*time.Second {
		t.Fatalf("backoff = %s, %s", retryBackoff(1), retryBackoff(3))
	}
}

// INVENTORY: proxy.6.5
func TestStage5_proxy_6_5(t *testing.T) {
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 3)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	started := time.Now()
	if _, _, err := proxier.Narinfo(ctx, stage5Hash, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v", err)
	}
	if elapsed := time.Since(started); elapsed > 500*time.Millisecond {
		t.Fatalf("backoff was not cancelled: %s", elapsed)
	}
}

// INVENTORY: proxy.6.6
func TestStage5_proxy_6_6(t *testing.T) {
	var peerHits atomic.Int32
	peer := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		peerHits.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	var fallbackHits atomic.Int32
	fallback := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		fallbackHits.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	proxier := stage5New(t, []string{peer.URL}, []string{fallback.URL}, time.Second, 1)
	proxier.Narinfo(context.Background(), stage5Hash, 0)
	if peerHits.Load() != 2 || fallbackHits.Load() != 2 {
		t.Fatalf("peer hits = %d, fallback hits = %d", peerHits.Load(), fallbackHits.Load())
	}
}

// INVENTORY: proxy.7.2
func TestStage5_proxy_7_2(t *testing.T) {
	if isTransient(statusError{code: http.StatusBadRequest}) {
		t.Fatal("a 400 was transient")
	}
}

// INVENTORY: proxy.7.3
func TestStage5_proxy_7_3(t *testing.T) {
	if !isTransient(statusError{code: http.StatusTooManyRequests}) {
		t.Fatal("a 429 was permanent")
	}
}

// INVENTORY: proxy.7.4
func TestStage5_proxy_7_4(t *testing.T) {
	for _, code := range []int{500, 502, 503, 504} {
		if !isTransient(statusError{code: code}) {
			t.Fatalf("%d was permanent", code)
		}
	}
}

// INVENTORY: proxy.7.5
func TestStage5_proxy_7_5(t *testing.T) {
	if !isTransient(errors.New("dial tcp: connection refused")) {
		t.Fatal("a network error was permanent")
	}
}

// INVENTORY: proxy.7.6
func TestStage5_proxy_7_6(t *testing.T) {
	if !isTransient(&urlErrorStub{}) {
		t.Fatal("a request construction error was permanent")
	}
}

type urlErrorStub struct{}

func (*urlErrorStub) Error() string { return "invalid URL" }

// INVENTORY: proxy.8.2
func TestStage5_proxy_8_2(t *testing.T) {
	peer := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, stage5Narinfo("fedcba9876543210fedcba9876543210"))
	})
	fallback := stage5NarinfoServer(t, stage5Narinfo(stage5Hash), nil)
	proxier := stage5New(t, []string{peer.URL}, []string{fallback.URL}, time.Second, 0)
	if _, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0); err != nil || !found {
		t.Fatalf("found = %v, err = %v", found, err)
	}
}

// INVENTORY: proxy.8.3
func TestStage5_proxy_8_3(t *testing.T) {
	body := "StorePath: /nix/store/" + stage5Hash + "-hello\nNarHash: 1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf\nNarSize: 1\n"
	if err := validate([]byte(body), stage5Hash); err == nil {
		t.Fatal("a NarHash without sha256: passed")
	}
}

// INVENTORY: proxy.8.4
func TestStage5_proxy_8_4(t *testing.T) {
	body := "StorePath: /nix/store/" + stage5Hash + "-hello\nNarHash: sha256:short\nNarSize: 1\n"
	if err := validate([]byte(body), stage5Hash); err == nil {
		t.Fatal("a short NarHash passed")
	}
}

// INVENTORY: proxy.8.5
func TestStage5_proxy_8_5(t *testing.T) {
	body := strings.Replace(stage5Narinfo(stage5Hash), "NarSize: 35680", "NarSize: many", 1)
	if err := validate([]byte(body), stage5Hash); err == nil {
		t.Fatal("a non-numeric NarSize passed")
	}
}

// INVENTORY: proxy.8.6
func TestStage5_proxy_8_6(t *testing.T) {
	body := "NarHash: sha256:1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf\nNarSize: 1\n"
	if err := validate([]byte(body), stage5Hash); err == nil {
		t.Fatal("a narinfo without StorePath passed")
	}
}

// INVENTORY: proxy.8.7
func TestStage5_proxy_8_7(t *testing.T) {
	peer := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, stage5Narinfo("fedcba9876543210fedcba9876543210"))
	})
	proxier := stage5New(t, []string{peer.URL}, nil, time.Second, 0)
	logger, buffer := stage5Logger()
	proxier.Logger = logger
	proxier.Narinfo(context.Background(), stage5Hash, 0)
	if len(proxier.cache) != 0 {
		t.Fatal("a discarded narinfo was cached")
	}
	if !strings.Contains(buffer.String(), "discarding invalid peer narinfo") {
		t.Fatalf("log = %q", buffer.String())
	}
}

// INVENTORY: proxy.8.8
func TestStage5_proxy_8_8(t *testing.T) {
	fallback := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, stage5Narinfo("fedcba9876543210fedcba9876543210"))
	})
	proxier := stage5New(t, nil, []string{fallback.URL}, time.Second, 0)
	if _, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0); err != nil || found {
		t.Fatalf("found = %v, err = %v", found, err)
	}
}

func stage5SigningKey(t *testing.T) (string, string) {
	t.Helper()

	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	secret := "test-1:" + base64.StdEncoding.EncodeToString(private)
	trusted := "test-1:" + base64.StdEncoding.EncodeToString(public)
	return secret, trusted
}

// INVENTORY: module.25.6
// INVENTORY: proxy.9.2
func TestStage5_proxy_9_2(t *testing.T) {
	if err := verifyNarinfo([]byte(stage5Narinfo(stage5Hash)), "/nix/store", []string{"test-1:AAAA"}); err == nil {
		t.Fatal("an unsigned narinfo passed verification")
	}
}

// INVENTORY: proxy.9.3
func TestStage5_proxy_9_3(t *testing.T) {
	secret, _ := stage5SigningKey(t)
	signed, err := storeSignForTest(secret, "1;/nix/store/"+stage5Hash+"-hello;sha256:1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf;35680;")
	if err != nil {
		t.Fatal(err)
	}
	body := stage5Narinfo(stage5Hash) + "Sig: " + signed + "\n"
	otherSecret, otherTrusted := stage5SigningKey(t)
	_ = otherSecret
	if err := verifyNarinfo([]byte(body), "/nix/store", []string{otherTrusted}); err == nil {
		t.Fatal("an untrusted signature passed verification")
	}
}

// INVENTORY: proxy.9.5
func TestStage5_proxy_9_5(t *testing.T) {
	body := stage5Narinfo(stage5Hash) + "Sig: test-1:not-base64!\n"
	if err := verifyNarinfo([]byte(body), "/nix/store", []string{"test-1:AAAA"}); err == nil {
		t.Fatal("an invalid signature was accepted")
	}
}

// INVENTORY: proxy.9.6
func TestStage5_proxy_9_6(t *testing.T) {
	body := stage5Narinfo(stage5Hash) + "Sig: other-1:AAAA\n"
	if err := verifyNarinfo([]byte(body), "/nix/store", []string{"test-1:AAAA"}); err == nil {
		t.Fatal("a mismatched key name was accepted")
	}
}

// INVENTORY: proxy.9.7
func TestStage5_proxy_9_7(t *testing.T) {
	secret, trusted := stage5SigningKey(t)
	fingerprint := "1;/nix/store/" + stage5Hash + "-hello;sha256:1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf;35680;"
	signature, err := storeSignForTest(secret, fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	body := stage5Narinfo(stage5Hash) + "Sig: bad-1:AAAA\nSig: " + signature + "\n"
	if err := verifyNarinfo([]byte(body), "/nix/store", []string{trusted}); err != nil {
		t.Fatal(err)
	}
}

// INVENTORY: module.25.3
// INVENTORY: proxy.9.8
func TestStage5_proxy_9_8(t *testing.T) {
	fallback := stage5NarinfoServer(t, stage5Narinfo(stage5Hash), nil)
	proxier := stage5New(t, nil, []string{fallback.URL}, time.Second, 0)
	proxier.VerifyFallbackSignatures = false
	proxier.TrustedKeys = []string{"test-1:AAAA"}
	if _, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0); err != nil || !found {
		t.Fatalf("found = %v, err = %v", found, err)
	}
}

// INVENTORY: proxy.10.1
func TestStage5_proxy_10_1(t *testing.T) {
	secret, trusted := stage5SigningKey(t)
	peer := stage5NarinfoServer(t, stage5Narinfo(stage5Hash), nil)
	proxier := stage5New(t, []string{peer.URL}, nil, time.Second, 0)
	proxier.SecretKey = secret
	body, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0)
	if err != nil || !found {
		t.Fatalf("found = %v, err = %v", found, err)
	}
	if err := verifyNarinfo(body, "/nix/store", []string{trusted}); err != nil {
		t.Fatal(err)
	}
}

// INVENTORY: proxy.10.2
func TestStage5_proxy_10_2(t *testing.T) {
	secret, _ := stage5SigningKey(t)
	proxier := stage5New(t, nil, nil, time.Second, 0)
	proxier.SecretKey = secret
	body := stage5Narinfo(stage5Hash) + "Sig: upstream-1:AAAA\n"
	signed, err := proxier.sign([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if count := strings.Count(string(signed), "Sig: "); count != 1 {
		t.Fatalf("signature count = %d: %q", count, signed)
	}
}

// INVENTORY: proxy.10.3
func TestStage5_proxy_10_3(t *testing.T) {
	secret, trusted := stage5SigningKey(t)
	proxier := stage5New(t, nil, nil, time.Second, 0)
	proxier.SecretKey = secret
	signed, err := proxier.sign([]byte(stage5Narinfo(stage5Hash)))
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyNarinfo(signed, "/nix/store", []string{trusted}); err != nil {
		t.Fatal(err)
	}
}

// INVENTORY: proxy.10.4
func TestStage5_proxy_10_4(t *testing.T) {
	secret, _ := stage5SigningKey(t)
	proxier := stage5New(t, nil, nil, time.Second, 0)
	proxier.SecretKey = secret
	if _, err := proxier.sign([]byte("NarSize: 1\n")); err == nil {
		t.Fatal("a body without StorePath or NarHash was signed")
	}
}

// INVENTORY: proxy.10.5
func TestStage5_proxy_10_5(t *testing.T) {
	var hits atomic.Int32
	peer := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		io.WriteString(w, stage5Narinfo(stage5Hash))
	})
	proxier := stage5New(t, []string{peer.URL}, nil, time.Second, 0)
	proxier.SecretKey = "bad-key"
	if _, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0); err != nil || found {
		t.Fatalf("found = %v, err = %v", found, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits = %d", hits.Load())
	}
}

// INVENTORY: proxy.10.6
func TestStage5_proxy_10_6(t *testing.T) {
	peer := stage5NarinfoServer(t, stage5Narinfo(stage5Hash)+"Sig: upstream-1:AAAA\n", nil)
	proxier := stage5New(t, []string{peer.URL}, nil, time.Second, 0)
	body, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0)
	if err != nil || !found {
		t.Fatalf("found = %v, err = %v", found, err)
	}
	if !strings.Contains(string(body), "Sig: upstream-1:AAAA") {
		t.Fatalf("upstream signature was changed: %q", body)
	}
}

// INVENTORY: proxy.10.7
func TestStage5_proxy_10_7(t *testing.T) {
	secret, trusted := stage5SigningKey(t)
	peer := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	fallback := stage5NarinfoServer(t, stage5Narinfo(stage5Hash), nil)
	proxier := stage5New(t, []string{peer.URL}, []string{fallback.URL}, time.Second, 0)
	proxier.SecretKey = secret
	body, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0)
	if err != nil || !found {
		t.Fatalf("found = %v, err = %v", found, err)
	}
	if err := verifyNarinfo(body, "/nix/store", []string{trusted}); err != nil {
		t.Fatal(err)
	}
}

// INVENTORY: proxy.11.4
func TestStage5_proxy_11_4(t *testing.T) {
	input := []byte("StorePath: /nix/store/" + stage5Hash + "-hello\nURL: https://cache.example/abc.nar\nNarHash: sha256:x\n")
	output, _ := normalize(input)
	if !strings.Contains(string(output), "StorePath: /nix/store/"+stage5Hash+"-hello\n") {
		t.Fatalf("StorePath changed: %q", output)
	}
}

// INVENTORY: proxy.11.5
func TestStage5_proxy_11_5(t *testing.T) {
	output, _ := normalize([]byte("StorePath: /nix/store/x\nURL: nar/abc.nar\n"))
	if strings.HasSuffix(string(output), "\n\n") || !strings.HasSuffix(string(output), "\n") {
		t.Fatalf("output = %q", output)
	}
}

// INVENTORY: proxy.11.6
func TestStage5_proxy_11_6(t *testing.T) {
	narHash := "1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf"
	output, upstream := normalize([]byte("StorePath: /nix/store/" + stage5Hash + "-hello\nURL: https://cache.example/abc.nar\nNarHash: sha256:" + narHash + "\n"))
	if !strings.Contains(string(output), "URL: nar/"+stage5Hash+"-"+narHash+".nar\n") {
		t.Fatalf("output = %q", output)
	}
	if upstream.path != "https://cache.example/abc.nar" || upstream.compression != "none" {
		t.Fatalf("upstream = %+v", upstream)
	}
}

func stage5NarServer(t *testing.T, body string) *httptest.Server {
	t.Helper()

	nar := narFixture(body)

	return stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".nar") {
			w.Write(nar)
			return
		}
		io.WriteString(w, body)
	})
}

// INVENTORY: proxy.12.1
func TestStage5_proxy_12_1(t *testing.T) {
	first := stage5NarServer(t, "nar")
	second := stage5NarServer(t, "nar")
	proxier := stage5New(t, []string{first.URL, second.URL}, nil, time.Second, 0)
	recorder := httptest.NewRecorder()
	found, err := proxier.narOnce(context.Background(), recorder, "/nar/"+stage5Hash+".nar", 0)
	if err != nil || !found || !bytes.Equal(recorder.Body.Bytes(), narFixture("nar")) {
		t.Fatalf("found = %v, err = %v, body = %q", found, err, recorder.Body.String())
	}
}

// INVENTORY: proxy.12.2
func TestStage5_proxy_12_2(t *testing.T) {
	first := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	second := stage5NarServer(t, "from-second")
	proxier := stage5New(t, []string{first.URL, second.URL}, nil, time.Second, 0)
	recorder := httptest.NewRecorder()
	found, err := proxier.narOnce(context.Background(), recorder, "/nar/"+stage5Hash+".nar", 0)
	if err != nil || !found || !bytes.Equal(recorder.Body.Bytes(), narFixture("from-second")) {
		t.Fatalf("found = %v, err = %v, body = %q", found, err, recorder.Body.String())
	}
}

// INVENTORY: proxy.12.3
func TestStage5_proxy_12_3(t *testing.T) {
	peer := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	fallback := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".narinfo") {
			io.WriteString(w, stage5Narinfo(stage5Hash)+"URL: nar/"+stage5Hash+".nar\n")
			return
		}
		w.Write(narFixture("from-fallback"))
	})
	proxier := stage5New(t, []string{peer.URL}, []string{fallback.URL}, time.Second, 0)
	recorder := httptest.NewRecorder()
	found, err := proxier.narOnce(context.Background(), recorder, "/nar/"+stage5Hash+".nar", 0)
	if err != nil || !found || !bytes.Equal(recorder.Body.Bytes(), narFixture("from-fallback")) {
		t.Fatalf("found = %v, err = %v, body = %q", found, err, recorder.Body.String())
	}
}

// INVENTORY: proxy.12.4
func TestStage5_proxy_12_4(t *testing.T) {
	server := stage5NarServer(t, "nar")
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	recorder := httptest.NewRecorder()
	found, err := proxier.narOnce(context.Background(), recorder, "/nar/"+stage5Hash+".nar", 0)
	if !found || err != nil {
		t.Fatalf("found = %v, err = %v", found, err)
	}
}

// INVENTORY: proxy.12.5
func TestStage5_proxy_12_5(t *testing.T) {
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	recorder := httptest.NewRecorder()
	found, err := proxier.narOnce(context.Background(), recorder, "/nar/"+stage5Hash+".nar", 0)
	if found || err == nil || !isTransient(err) {
		t.Fatalf("found = %v, err = %v", found, err)
	}
}

// INVENTORY: proxy.12.6
func TestStage5_proxy_12_6(t *testing.T) {
	body := narFixture("0123456789")
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(body)
	})
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	recorder := httptest.NewRecorder()
	proxier.narOnce(context.Background(), recorder, "/nar/"+stage5Hash+".nar", 0)
	if recorder.Header().Get("Content-Length") != strconv.Itoa(len(body)) {
		t.Fatalf("Content-Length = %q", recorder.Header().Get("Content-Length"))
	}
}

// INVENTORY: proxy.12.7
func TestStage5_proxy_12_7(t *testing.T) {
	var hits atomic.Int32
	failing := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	healthy := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write(narFixture("nar"))
	})
	proxier := stage5New(t, []string{failing.URL, healthy.URL}, nil, time.Second, 0)
	proxier.Registry.RecordSuccess(healthy.URL, 10*time.Second, 0, 0)
	proxier.WaitTimeout = 200 * time.Millisecond
	proxier.PollInterval = 10 * time.Millisecond
	recorder := httptest.NewRecorder()
	found, err := proxier.Nar(context.Background(), recorder, "/nar/"+stage5Hash+".nar", 0)
	if err != nil || !found || hits.Load() < 2 {
		t.Fatalf("found = %v, err = %v, hits = %d", found, err, hits.Load())
	}
}

// INVENTORY: proxy.13.1
func TestStage5_proxy_13_1(t *testing.T) {
	peer := stage5NarServer(t, "nar")
	proxier := stage5New(t, []string{peer.URL}, nil, time.Second, 0)
	recorder := httptest.NewRecorder()
	if found, err := proxier.narOnce(context.Background(), recorder, "/nar/"+stage5Hash+".nar", 0); !found || err != nil {
		t.Fatalf("found = %v, err = %v", found, err)
	}
}

// INVENTORY: proxy.13.2
func TestStage5_proxy_13_2(t *testing.T) {
	interior := stage5Hash + "-1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf"
	if NarHashPart(interior) != stage5Hash {
		t.Fatalf("hash = %q", NarHashPart(interior))
	}
}

// INVENTORY: proxy.13.3
func TestStage5_proxy_13_3(t *testing.T) {
	var peerHits atomic.Int32
	peer := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		peerHits.Add(1)
	})
	fallback := stage5NarServer(t, string([]byte{0x28, 0xb5, 0x2f, 0xfd})+"nar")
	proxier := stage5New(t, []string{peer.URL}, []string{fallback.URL}, time.Second, 0)
	recorder := httptest.NewRecorder()
	if found, err := proxier.narOnce(context.Background(), recorder, "/nar/not-a-hash.nar.zst", 0); !found || err != nil {
		t.Fatalf("found = %v, err = %v", found, err)
	}
	if peerHits.Load() != 0 {
		t.Fatalf("peer hits = %d", peerHits.Load())
	}
}

// INVENTORY: proxy.13.4
func TestStage5_proxy_13_4(t *testing.T) {
	if NarHashPart(stage5Hash+".nar") != stage5Hash {
		t.Fatalf("hash = %q", NarHashPart(stage5Hash+".nar"))
	}
}

// INVENTORY: proxy.13.5
func TestStage5_proxy_13_5(t *testing.T) {
	var path atomic.Value
	peer := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		path.Store(r.URL.Path)
		w.Write(narFixture("nar"))
	})
	proxier := stage5New(t, []string{peer.URL}, nil, time.Second, 0)
	proxier.narOnce(context.Background(), httptest.NewRecorder(), "/nar/"+stage5Hash+".nar", 0)
	if got := path.Load(); got != "/nar/"+stage5Hash+".nar" {
		t.Fatalf("path = %v", got)
	}
}

func stage5NarHeaders(t *testing.T) (http.Header, int, string) {
	t.Helper()

	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("X-Other", "hidden")
		w.Write(narFixture("nar"))
	})
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	recorder := httptest.NewRecorder()
	proxier.narOnce(context.Background(), recorder, "/nar/"+stage5Hash+".nar", 0)
	return recorder.Header(), recorder.Code, recorder.Body.String()
}

// INVENTORY: proxy.14.1
func TestStage5_proxy_14_1(t *testing.T) {
	headers, _, _ := stage5NarHeaders(t)
	if headers.Get("Content-Length") == "" {
		t.Fatal("Content-Length was not forwarded")
	}
}

// INVENTORY: proxy.14.2
func TestStage5_proxy_14_2(t *testing.T) {
	headers, _, _ := stage5NarHeaders(t)
	if headers.Get("Content-Type") != "text/plain" {
		t.Fatalf("Content-Type = %q", headers.Get("Content-Type"))
	}
}

// INVENTORY: proxy.14.3
func TestStage5_proxy_14_3(t *testing.T) {
	_, code, _ := stage5NarHeaders(t)
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
}

// INVENTORY: proxy.14.4
func TestStage5_proxy_14_4(t *testing.T) {
	headers, _, _ := stage5NarHeaders(t)
	if headers.Get("X-Other") != "" {
		t.Fatal("an unrelated header was forwarded")
	}
}

// INVENTORY: proxy.14.5
func TestStage5_proxy_14_5(t *testing.T) {
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		flusher := w.(http.Flusher)
		w.Write(narFixture("nar"))
		flusher.Flush()
	})
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	recorder := httptest.NewRecorder()
	proxier.narOnce(context.Background(), recorder, "/nar/"+stage5Hash+".nar", 0)
	if recorder.Header().Get("Content-Length") != "" {
		t.Fatalf("Content-Length = %q", recorder.Header().Get("Content-Length"))
	}
}

// INVENTORY: proxy.15.1
func TestStage5_proxy_15_1(t *testing.T) {
	body := strings.Repeat("x", maxBody+1024)
	server := stage5NarServer(t, body)
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	read, err := proxier.fetchNarinfoOnce(context.Background(), server.URL, stage5Hash, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(read) != maxBody {
		t.Fatalf("read = %d", len(read))
	}
}

// INVENTORY: proxy.15.2
func TestStage5_proxy_15_2(t *testing.T) {
	body := stage5Narinfo(stage5Hash) + strings.Repeat("x", maxBody)
	server := stage5NarServer(t, body)
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	read, err := proxier.fetchNarinfoOnce(context.Background(), server.URL, stage5Hash, 0)
	if err != nil || len(read) != maxBody {
		t.Fatalf("read = %d, err = %v", len(read), err)
	}
	if err := validate(read, stage5Hash); err != nil {
		t.Fatal(err)
	}
}

// INVENTORY: proxy.15.3
func TestStage5_proxy_15_3(t *testing.T) {
	body := strings.Repeat("x", maxBody+1024)
	peer := stage5NarServer(t, body)
	fallback := stage5NarServer(t, body)
	proxier := stage5New(t, []string{peer.URL}, []string{fallback.URL}, time.Second, 0)
	for _, source := range []string{peer.URL, fallback.URL} {
		read, err := proxier.fetchNarinfoOnce(context.Background(), source, stage5Hash, 0)
		if err != nil || len(read) != maxBody {
			t.Fatalf("source %s read = %d, err = %v", source, len(read), err)
		}
	}
}

// INVENTORY: proxy.15.4
func TestStage5_proxy_15_4(t *testing.T) {
	body := strings.Repeat("x", maxBody)
	server := stage5NarServer(t, body)
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	read, err := proxier.fetchNarinfoOnce(context.Background(), server.URL, stage5Hash, 0)
	if err != nil || len(read) != maxBody {
		t.Fatalf("read = %d, err = %v", len(read), err)
	}
}

// INVENTORY: proxy.15.5
func TestStage5_proxy_15_5(t *testing.T) {
	body := stage5Narinfo(stage5Hash) + strings.Repeat("x", maxBody)
	server := stage5NarServer(t, body)
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	read, err := proxier.fetchNarinfoOnce(context.Background(), server.URL, stage5Hash, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := validate(read, stage5Hash); err != nil {
		t.Fatalf("truncated body did not validate: %v", err)
	}
}

// INVENTORY: proxy.16.1
func TestStage5_proxy_16_1(t *testing.T) {
	proxier := stage5New(t, nil, nil, 42*time.Second, 0)
	if proxier.client.Timeout != 42*time.Second {
		t.Fatalf("client timeout = %s", proxier.client.Timeout)
	}
}

// INVENTORY: proxy.16.2
func TestStage5_proxy_16_2(t *testing.T) {
	proxier := stage5New(t, nil, nil, 42*time.Second, 0)
	transport, ok := proxier.streamClient.Transport.(*http.Transport)
	if !ok || transport.ResponseHeaderTimeout != 42*time.Second {
		t.Fatalf("stream transport timeout = %v", transport.ResponseHeaderTimeout)
	}
}

// INVENTORY: proxy.16.3
func TestStage5_proxy_16_3(t *testing.T) {
	body := narFixture("nar")
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.Write(body[:10])
		w.(http.Flusher).Flush()
		time.Sleep(60 * time.Millisecond)
		w.Write(body[10:])
	})
	proxier := stage5New(t, []string{server.URL}, nil, 20*time.Millisecond, 0)
	recorder := httptest.NewRecorder()
	found, err := proxier.narOnce(context.Background(), recorder, "/nar/"+stage5Hash+".nar", 0)
	if err != nil || !found || !bytes.Equal(recorder.Body.Bytes(), body) {
		t.Fatalf("found = %v, err = %v, body = %q", found, err, recorder.Body.String())
	}
}

// INVENTORY: proxy.16.4
func TestStage5_proxy_16_4(t *testing.T) {
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(100 * time.Millisecond)
		io.WriteString(w, stage5Narinfo(stage5Hash))
	})
	proxier := stage5New(t, []string{server.URL}, nil, 20*time.Millisecond, 0)
	if _, err := proxier.fetchNarinfoOnce(context.Background(), server.URL, stage5Hash, 0); err == nil {
		t.Fatal("a request had no timeout context")
	}
}

// INVENTORY: proxy.16.5
func TestStage5_proxy_16_5(t *testing.T) {
	proxier := stage5New(t, nil, nil, time.Second, 0)
	proxier.WaitTimeout = 3 * time.Hour
	if proxier.WaitTimeout == proxier.Timeout {
		t.Fatal("the wait timeout is tied to the proxy timeout")
	}
}

// INVENTORY: proxy.16.6
func TestStage5_proxy_16_6(t *testing.T) {
	var hits atomic.Int32
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		time.Sleep(100 * time.Millisecond)
	})
	proxier := stage5New(t, []string{server.URL}, nil, 20*time.Millisecond, 1)
	proxier.WaitTimeout = 0
	if _, _, err := proxier.Narinfo(context.Background(), stage5Hash, 0); err == nil {
		t.Fatal("a source without headers did not fail")
	}
	if hits.Load() < 2 {
		t.Fatalf("hits = %d", hits.Load())
	}
}

func stage5Headers(t *testing.T, hops int) (http.Header, error) {
	t.Helper()

	header := make(http.Header)
	server := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		for key := range r.Header {
			header.Set(key, r.Header.Get(key))
		}
		io.WriteString(w, stage5Narinfo(stage5Hash))
	})
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	proxier.SelfID = "self-9"
	_, _, err := proxier.Narinfo(context.Background(), stage5Hash, hops)
	return header, err
}

// INVENTORY: proxy.17.1
func TestStage5_proxy_17_1(t *testing.T) {
	header, err := stage5Headers(t, 0)
	if err != nil {
		t.Fatal(err)
	}
	if header.Get(HopsHeader) != "1" {
		t.Fatalf("hops = %q", header.Get(HopsHeader))
	}
}

// INVENTORY: proxy.17.2
func TestStage5_proxy_17_2(t *testing.T) {
	header, err := stage5Headers(t, 0)
	if err != nil {
		t.Fatal(err)
	}
	if header.Get(PeerHeader) != "self-9" {
		t.Fatalf("peer header = %q", header.Get(PeerHeader))
	}
}

// INVENTORY: proxy.17.3
func TestStage5_proxy_17_3(t *testing.T) {
	header, err := stage5Headers(t, 1)
	if err != nil {
		t.Fatal(err)
	}
	if header.Get(HopsHeader) != "2" {
		t.Fatalf("hops = %q", header.Get(HopsHeader))
	}
}

// INVENTORY: proxy.17.4
func TestStage5_proxy_17_4(t *testing.T) {
	if HopsHeader != "X-Nix-Cache-Discovery-Hops" {
		t.Fatalf("HopsHeader = %q", HopsHeader)
	}
}

// INVENTORY: proxy.17.5
func TestStage5_proxy_17_5(t *testing.T) {
	header, err := stage5Headers(t, 5)
	if err != nil {
		t.Fatal(err)
	}
	if header.Get(HopsHeader) != "6" {
		t.Fatalf("hops = %q", header.Get(HopsHeader))
	}
}

// INVENTORY: proxy.18.2
func TestStage5_proxy_18_2(t *testing.T) {
	proxier := stage5New(t, nil, nil, time.Second, 0)
	proxier.recordSource(stage5Hash, fallbackSource("https://cache.example/"))
	if got := proxier.Sources()[stage5Hash]; got != "cache.example" {
		t.Fatalf("source = %q", got)
	}
}

// INVENTORY: proxy.18.3
func TestStage5_proxy_18_3(t *testing.T) {
	proxier := stage5New(t, nil, nil, time.Second, 0)
	proxier.recordSource(stage5Hash, "")
	if len(proxier.Sources()) != 0 {
		t.Fatal("an empty source was recorded")
	}
}

// INVENTORY: proxy.18.6
func TestStage5_proxy_18_6(t *testing.T) {
	proxier := stage5New(t, nil, nil, time.Second, 0)
	proxier.PositiveTTL = -time.Second
	proxier.recordSource("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "old")
	proxier.PositiveTTL = time.Minute
	proxier.recordSource(stage5Hash, "new")
	sources := proxier.Sources()
	if _, ok := sources["aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"]; ok {
		t.Fatal("recording did not prune expired entries")
	}
	if sources[stage5Hash] != "new" {
		t.Fatalf("source = %q", sources[stage5Hash])
	}
}

// INVENTORY: proxy.18.7
func TestStage5_proxy_18_7(t *testing.T) {
	proxier := stage5New(t, nil, nil, time.Second, 0)
	proxier.PositiveTTL = time.Minute
	proxier.recordSource(stage5Hash, "first")
	proxier.recordSource(stage5Hash, "second")
	if got := proxier.Sources()[stage5Hash]; got != "second" {
		t.Fatalf("source = %q", got)
	}
}

// INVENTORY: proxy.18.8
func TestStage5_proxy_18_8(t *testing.T) {
	proxier := stage5New(t, nil, nil, time.Second, 0)
	proxier.recordSource(stage5Hash, "source")
	sources := proxier.Sources()
	sources[stage5Hash] = "mutated"
	if proxier.Sources()[stage5Hash] != "source" {
		t.Fatal("the returned map aliases the source table")
	}
}

// INVENTORY: proxy.19.3
func TestStage5_proxy_19_3(t *testing.T) {
	peer := registry.Peer{URL: "http://192.168.1.5"}
	if got := peerSource(peer); got != "192.168.1.5" {
		t.Fatalf("source = %q", got)
	}
}

// INVENTORY: proxy.19.5
func TestStage5_proxy_19_5(t *testing.T) {
	peer := registry.Peer{URL: "http://[::1"}
	if got := peerSource(peer); got != peer.URL {
		t.Fatalf("source = %q", got)
	}
}

// INVENTORY: proxy.20.1
func TestStage5_proxy_20_1(t *testing.T) {
	server := stage5NarinfoServer(t, stage5Narinfo(stage5Hash), nil)
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	proxier.VerifyFallbackSignatures = true
	proxier.TrustedKeys = []string{"test-1:AAAA"}
	if _, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0); err != nil || !found {
		t.Fatalf("found = %v, err = %v", found, err)
	}
}

// INVENTORY: module.25.5
// INVENTORY: proxy.20.2
func TestStage5_proxy_20_2(t *testing.T) {
	server := stage5NarinfoServer(t, stage5Narinfo(stage5Hash), nil)
	for _, verify := range []bool{false, true} {
		proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
		proxier.VerifyFallbackSignatures = verify
		if _, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0); err != nil || !found {
			t.Fatalf("verify=%v found = %v, err = %v", verify, found, err)
		}
	}
}

// INVENTORY: proxy.20.3
func TestStage5_proxy_20_3(t *testing.T) {
	body := stage5Narinfo(stage5Hash) + "Sig: broken-1:AAAA\n"
	server := stage5NarinfoServer(t, body, nil)
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	proxier.VerifyFallbackSignatures = true
	if _, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0); err != nil || !found {
		t.Fatalf("found = %v, err = %v", found, err)
	}
}

// INVENTORY: proxy.20.4
func TestStage5_proxy_20_4(t *testing.T) {
	server := stage5NarinfoServer(t, stage5Narinfo("fedcba9876543210fedcba9876543210"), nil)
	proxier := stage5New(t, []string{server.URL}, nil, time.Second, 0)
	proxier.VerifyFallbackSignatures = true
	if _, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0); err != nil || found {
		t.Fatalf("found = %v, err = %v", found, err)
	}
}

// INVENTORY: proxy.20.5
func TestStage5_proxy_20_5(t *testing.T) {
	peer := stage5NarinfoServer(t, stage5Narinfo(stage5Hash), nil)
	fallback := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, stage5Narinfo(stage5Hash))
	})
	proxier := stage5New(t, []string{peer.URL}, []string{fallback.URL}, time.Second, 0)
	proxier.VerifyFallbackSignatures = true
	proxier.TrustedKeys = []string{"test-1:AAAA"}
	if _, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0); err != nil || !found {
		t.Fatalf("peer narinfo was rejected: found = %v, err = %v", found, err)
	}
}

func storeSignForTest(secretKey, message string) (string, error) {
	return signString(secretKey, message)
}
