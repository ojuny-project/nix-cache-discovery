package proxy

import (
	"context"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/den/nix-cache-discovery/internal/availability"
	"github.com/den/nix-cache-discovery/internal/registry"
)

func TestProxySkipsUnavailablePeers(t *testing.T) {
	var (
		readyHits   atomic.Int32
		busyHits    atomic.Int32
		noCacheHits atomic.Int32
	)

	ready := stage5NarinfoServer(t, stage5Narinfo(stage5Hash), &readyHits)
	busy := stage5NarinfoServer(t, stage5Narinfo(stage5Hash), &busyHits)
	noCache := stage5NarinfoServer(t, stage5Narinfo(stage5Hash), &noCacheHits)

	peers := registry.New()

	for _, item := range []struct {
		url   string
		state availability.State
	}{
		{busy.URL, availability.Busy},
		{noCache.URL, availability.NoCache},
		{ready.URL, ""},
	} {
		peers.Mark(registry.Peer{
			ID:           item.url,
			URL:          item.url,
			Addr:         netip.MustParseAddr("127.0.0.1"),
			Availability: item.state,
		})
	}

	logger, _ := stage5Logger()
	proxier := New(peers, "/nix/store", "", "self", nil, nil, false, time.Second, 0, "http", logger)
	proxier.WaitTimeout = 500 * time.Millisecond
	proxier.PollInterval = 10 * time.Millisecond

	_, found, err := proxier.Narinfo(context.Background(), stage5Hash, 0)

	if err != nil || !found {
		t.Fatalf("found = %v, err = %v", found, err)
	}

	if busyHits.Load() != 0 || noCacheHits.Load() != 0 || readyHits.Load() == 0 {
		t.Fatalf("ready = %d, busy = %d, no-cache = %d", readyHits.Load(), busyHits.Load(), noCacheHits.Load())
	}
}

func TestRegistryOrderSkipsUnavailablePeers(t *testing.T) {
	peers := registry.New()

	peers.Mark(registry.Peer{ID: "busy", URL: "http://busy", Availability: availability.Busy})
	peers.Mark(registry.Peer{ID: "no-cache", URL: "http://no-cache", Availability: availability.NoCache})
	peers.Mark(registry.Peer{ID: "ready", URL: "http://ready"})

	ordered := peers.Order(time.Now())

	if len(ordered) != 1 || ordered[0].URL != "http://ready" {
		t.Fatalf("ordered = %+v", ordered)
	}
}
