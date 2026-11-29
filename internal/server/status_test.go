package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/den/nix-cache-discovery/internal/registry"
	"github.com/den/nix-cache-discovery/internal/status"
)

func TestStatusRejectsNonLoopbackClients(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, status.Path, nil)
	request.RemoteAddr = "192.168.1.10:1234"
	response := httptest.NewRecorder()

	testServer().handleStatus(response, request)

	if response.Code != http.StatusForbidden {
		t.Fatalf("expected forbidden, got %d", response.Code)
	}
}

func TestStatusReportsSelfAndPeers(t *testing.T) {
	peers := registry.New()
	peers.Mark(registry.Peer{
		ID:       "peer-1",
		URL:      "http://192.168.1.7:5000",
		Addr:     netip.MustParseAddr("192.168.1.7"),
		Hostname: "host2",
	})
	server := New(Options{
		InstanceID: "self-1",
		Port:       5000,
		StoreDir:   "/nix/store",
		Priority:   30,
		Peers:      peers,
		Trusted:    func() bool { return false },
	})
	request := httptest.NewRequest(http.MethodGet, status.Path, nil)
	request.RemoteAddr = "127.0.0.1:1234"
	response := httptest.NewRecorder()

	server.handleStatus(response, request)

	var report status.Report

	if err := json.Unmarshal(response.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}

	if report.Self.ID != "self-1" || report.Self.Port != 5000 || report.Self.StoreDir != "/nix/store" || report.Self.Priority != 30 {
		t.Fatalf("unexpected self: %+v", report.Self)
	}

	if report.Self.Trusted {
		t.Fatal("expected the trusted flag to be reported")
	}

	if len(report.Peers) != 1 || report.Peers[0].Hostname != "host2" || report.Peers[0].Address != "192.168.1.7" {
		t.Fatalf("unexpected peers: %+v", report.Peers)
	}
}
