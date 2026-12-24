package server

import (
	"encoding/json"
	"net/http"
	"net/netip"

	"github.com/den/nix-cache-discovery/internal/availability"
	"github.com/den/nix-cache-discovery/internal/status"
)

func (server *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	address, err := netip.ParseAddrPort(r.RemoteAddr)

	if err != nil || !address.Addr().Unmap().IsLoopback() {
		http.Error(w, "Forbidden.\n", http.StatusForbidden)
		return
	}

	trusted := true

	if server.options.Trusted != nil {
		trusted = server.options.Trusted()
	}

	report := status.Report{
		Self: status.Self{
			ID:           server.options.InstanceID,
			Hostname:     server.hostname(),
			Port:         server.options.Port,
			StoreDir:     server.options.StoreDir,
			Priority:     server.options.Priority,
			Trusted:      trusted,
			Availability: string(server.currentAvailability()),
		},
		Peers: make([]status.Peer, 0),
	}

	if server.options.Peers != nil {
		for _, peer := range server.options.Peers.Snapshot() {
			report.Peers = append(report.Peers, status.Peer{
				ID:            peer.ID,
				URL:           peer.URL,
				Address:       peer.Addr.String(),
				Hostname:      peer.Hostname,
				Availability:  string(availability.Parse(string(peer.Availability))),
				LastSeen:      peer.LastSeen,
				Misses:        peer.Misses,
				Score:         peer.Score,
				LatencyMS:     peer.Latency.Milliseconds(),
				Failures:      peer.Failures,
				CooldownUntil: peer.CooldownUntil,
			})
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(report)
}
