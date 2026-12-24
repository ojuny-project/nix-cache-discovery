package discovery

import (
	"context"
	"testing"

	"github.com/den/nix-cache-discovery/internal/availability"
	"github.com/den/nix-cache-discovery/internal/registry"
)

func TestProbeReadsAvailability(t *testing.T) {
	server, address, port := stage5InfoServer(t, "id=peer1\nversion=1\nport=5055\nhostname=peer1\navailability=busy\n")
	prober := stage5Prober(t, "http", port, 1, "self")
	prober.client = server.Client()

	peer, err := prober.probeOnce(context.Background(), address)

	if err != nil {
		t.Fatal(err)
	}

	if peer.Availability != availability.Busy {
		t.Fatalf("availability = %q", peer.Availability)
	}
}

func TestProbeDefaultsMissingAvailabilityToReady(t *testing.T) {
	server, address, port := stage5InfoServer(t, "id=peer1\nversion=1\nport=5055\nhostname=peer1\n")
	prober := stage5Prober(t, "http", port, 1, "self")
	prober.client = server.Client()

	peer, err := prober.probeOnce(context.Background(), address)

	if err != nil {
		t.Fatal(err)
	}

	if peer.Availability != availability.Ready {
		t.Fatalf("availability = %q", peer.Availability)
	}

	peers := registry.New()
	peers.Mark(registry.Peer{ID: "peer1", URL: peer.URL, Addr: peer.Addr})

	if ordered := peers.Order(peer.LastSeen); len(ordered) != 1 || ordered[0].Availability != availability.Ready {
		t.Fatalf("ordered = %+v", ordered)
	}
}
