package server

import (
	"encoding/json"
	"net/http"
	"net/netip"

	"github.com/den/nix-cache-discovery/internal/availability"
)

type availabilityRequest struct {
	Action  string `json:"action"`
	Minutes int    `json:"minutes"`
}

type availabilityResponse struct {
	Availability string `json:"availability"`
}

func (server *Server) handleAvailability(w http.ResponseWriter, r *http.Request) {
	address, err := netip.ParseAddrPort(r.RemoteAddr)

	if err != nil || !address.Addr().Unmap().IsLoopback() {
		http.Error(w, "Forbidden.\n", http.StatusForbidden)
		return
	}

	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "Method not allowed.\n", http.StatusMethodNotAllowed)
		return
	}

	if server.options.Availability == nil {
		http.Error(w, "Availability control unavailable.\n", http.StatusServiceUnavailable)
		return
	}

	var request availabilityRequest

	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "Invalid request.\n", http.StatusBadRequest)
		return
	}

	switch request.Action {
	case "pause":
		if request.Minutes < 0 {
			http.Error(w, "Invalid pause duration.\n", http.StatusBadRequest)
			return
		}

		server.options.Availability.Pause(request.Minutes)
	case "unpause":
		server.options.Availability.Unpause()
	default:
		http.Error(w, "Invalid action.\n", http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(availabilityResponse{
		Availability: string(server.currentAvailability()),
	})
}

func (server *Server) currentAvailability() availability.State {
	if server.options.Availability == nil {
		return availability.Ready
	}

	return server.options.Availability.State()
}
