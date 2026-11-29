package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/den/nix-cache-discovery/internal/discovery"
	"github.com/den/nix-cache-discovery/internal/status"
)

func TestResolveSelectsSelfByDefault(t *testing.T) {
	report := status.Report{Self: status.Self{Hostname: "host1"}}

	peer, err := resolve(report, "")

	if err != nil || peer != nil {
		t.Fatalf("expected self, got %+v, %v", peer, err)
	}
}

func TestResolveMatchesHostnameAndAddress(t *testing.T) {
	report := status.Report{
		Self:  status.Self{Hostname: "host1"},
		Peers: []status.Peer{{ID: "p", URL: "http://192.168.1.7:5000", Address: "192.168.1.7", Hostname: "Host2"}},
	}

	for _, target := range []string{"host2", "HOST2", "192.168.1.7"} {
		peer, err := resolve(report, target)

		if err != nil || peer == nil || peer.ID != "p" {
			t.Fatalf("target %q: got %+v, %v", target, peer, err)
		}
	}

	if _, err := resolve(report, "missing"); err == nil {
		t.Fatal("expected an unknown peer to fail")
	}
}

func TestRunStatusAndPeers(t *testing.T) {
	report := status.Report{
		Self: status.Self{
			ID:       "self-1",
			Hostname: "host1",
			Port:     5000,
			StoreDir: "/nix/store",
			Priority: 30,
			Trusted:  true,
		},
		Peers: []status.Peer{{
			ID:       "p",
			URL:      "http://192.168.1.7:5000",
			Address:  "192.168.1.7",
			Hostname: "host2",
			LastSeen: time.Now(),
		}},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(report)
	}))
	defer server.Close()

	var statusOut strings.Builder

	if err := Run([]string{"status", "-addr", server.URL}, &statusOut); err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"self-1", "host1", "/nix/store", "peers"} {
		if !strings.Contains(statusOut.String(), want) {
			t.Fatalf("status output lacks %q:\n%s", want, statusOut.String())
		}
	}

	var peersOut strings.Builder

	if err := Run([]string{"peers", "-addr", server.URL}, &peersOut); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(peersOut.String(), "host2") || !strings.Contains(peersOut.String(), "192.168.1.7") {
		t.Fatalf("peers output lacks the peer:\n%s", peersOut.String())
	}
}

func TestRunDetailsProbesThePeer(t *testing.T) {
	var report status.Report

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case status.Path:
			json.NewEncoder(w).Encode(report)
		case discovery.InfoPath:
			fmt.Fprint(w, "id=peer-1\nversion=1\nport=5001\nhostname=host2\n")
		case status.CacheInfoPath:
			fmt.Fprint(w, "StoreDir: /nix/store\nWantMassQuery: 1\nPriority: 30\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	report = status.Report{
		Self: status.Self{Hostname: "host1"},
		Peers: []status.Peer{{
			ID:       "peer-1",
			URL:      server.URL,
			Address:  "192.168.1.7",
			Hostname: "host2",
			LastSeen: time.Now(),
		}},
	}

	var out strings.Builder

	if err := Run([]string{"details", "-addr", server.URL, "host2"}, &out); err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"peer-1", "version", "5001", "/nix/store", "30"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("details output lacks %q:\n%s", want, out.String())
		}
	}
}

func TestRunDetailsSelectsSelf(t *testing.T) {
	report := status.Report{Self: status.Self{ID: "self-1", Hostname: "host1", Port: 5000, StoreDir: "/nix/store", Priority: 30, Trusted: true}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(report)
	}))
	defer server.Close()

	var out strings.Builder

	if err := Run([]string{"details", "-addr", server.URL}, &out); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out.String(), "self") || !strings.Contains(out.String(), "self-1") {
		t.Fatalf("details output lacks the local endpoint:\n%s", out.String())
	}
}
