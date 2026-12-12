package proxy

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/den/nix-cache-discovery/internal/registry"
)

func testProxier() *Proxier {
	return New(registry.New(), "/nix/store", "", "self", nil, nil, false, time.Second, 0, "http", slog.Default())
}

func TestCachedNarinfoKeepsTheSource(t *testing.T) {
	proxier := testProxier()
	hash := "0123456789abcdef0123456789abcdef"

	proxier.remember(hash, []byte("body"), "https://cache.nixos.org", "https://cache.nixos.org", upstreamNar{})

	entry, ok := proxier.cached(hash)
	if !ok || string(entry.body) != "body" {
		t.Fatalf("expected cached narinfo, got %q found=%v", entry.body, ok)
	}

	proxier.recordSource(hash, entry.source)

	if got := proxier.Sources()[hash]; got != "https://cache.nixos.org" {
		t.Fatalf("expected cached source, got %q", got)
	}
}

// INVENTORY: proxy.18.1
func TestRecordSourceAndSources(t *testing.T) {
	proxier := testProxier()
	hash := "0123456789abcdef0123456789abcdef"

	proxier.recordSource(hash, "https://cache.nixos.org")

	sources := proxier.Sources()

	if sources[hash] != "https://cache.nixos.org" {
		t.Fatalf("expected recorded source, got %q", sources[hash])
	}
}

func TestNarRequestRecordsTheSource(t *testing.T) {
	hash := "0123456789abcdef0123456789abcdef"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".narinfo") {
			hashPart := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), ".narinfo")
			narHash := "1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf"
			fmt.Fprintf(w, "StorePath: /nix/store/%s-hello\nNarHash: sha256:%s\nNarSize: 1\nURL: nar/%s.nar\n", hashPart, narHash, narHash)
			return
		}

		fmt.Fprint(w, narMagic+"nar")
	}))
	defer server.Close()

	proxier := New(registry.New(), "/nix/store", "", "self", []string{server.URL}, nil, false, time.Second, 0, "http", slog.Default())
	recorder := httptest.NewRecorder()

	found, err := proxier.narOnce(context.Background(), recorder, "/nar/"+hash+".nar", 0)

	if err != nil || !found {
		t.Fatalf("expected a streamed nar, found=%v err=%v", found, err)
	}

	if got := proxier.Sources()[hash]; got != "127.0.0.1" {
		t.Fatalf("expected the nar source host, got %q", got)
	}
}

func TestNarRequestRecordsTheStoreHash(t *testing.T) {
	storeHash := "0123456789abcdef0123456789abcdef"
	narHash := "1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".narinfo") {
			hashPart := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), ".narinfo")
			fmt.Fprintf(w, "StorePath: /nix/store/%s-hello\nNarHash: sha256:%s\nNarSize: 1\nURL: nar/%s.nar\n", hashPart, narHash, narHash)
			return
		}

		fmt.Fprint(w, narMagic+"nar")
	}))
	defer server.Close()

	proxier := New(registry.New(), "/nix/store", "", "self", []string{server.URL}, nil, false, time.Second, 0, "http", slog.Default())
	recorder := httptest.NewRecorder()

	found, err := proxier.narOnce(context.Background(), recorder, "/nar/"+storeHash+"-"+narHash+".nar", 0)

	if err != nil || !found {
		t.Fatalf("expected a streamed nar, found=%v err=%v", found, err)
	}

	if got := proxier.Sources()[storeHash]; got != "127.0.0.1" {
		t.Fatalf("expected the store hash key, got %q", got)
	}

	if got := proxier.Sources()[narHash]; got != "" {
		t.Fatalf("the nar hash must not be a key, got %q", got)
	}
}

// INVENTORY: proxy.18.4
// INVENTORY: proxy.18.5
func TestSourcesDropsExpiredEntries(t *testing.T) {
	proxier := testProxier()
	proxier.PositiveTTL = -time.Second
	hash := "0123456789abcdef0123456789abcdef"

	proxier.recordSource(hash, "https://cache.nixos.org")

	if len(proxier.Sources()) != 0 {
		t.Fatal("expected expired source to be removed")
	}
}

// INVENTORY: proxy.19.1
// INVENTORY: proxy.19.2
// INVENTORY: proxy.19.6
func TestPeerSourceUsesHostname(t *testing.T) {
	peer := registry.Peer{
		URL:      "http://192.168.1.5:5055",
		Hostname: "buildbox",
	}

	if got := peerSource(peer); got != "buildbox" {
		t.Fatalf("expected hostname source, got %q", got)
	}
}

// INVENTORY: proxy.19.4
func TestPeerSourceFallsBackToURL(t *testing.T) {
	peer := registry.Peer{URL: "http://192.168.1.5:5055"}

	if got := peerSource(peer); got != "192.168.1.5" {
		t.Fatalf("expected peer host, got %q", got)
	}
}

func TestFallbackSourceKeepsTheFQDN(t *testing.T) {
	if got := fallbackSource("https://cache.nixos.org/"); got != "cache.nixos.org" {
		t.Fatalf("unexpected fallback source %q", got)
	}
}

func TestRecordLocalMarksLocalhost(t *testing.T) {
	proxier := testProxier()
	hash := "0123456789abcdef0123456789abcdef"

	proxier.RecordLocal(hash)

	if got := proxier.Sources()[hash]; got != "localhost" {
		t.Fatalf("expected localhost, got %q", got)
	}
}
