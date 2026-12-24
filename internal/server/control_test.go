package server

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/den/nix-cache-discovery/internal/availability"
	"github.com/den/nix-cache-discovery/internal/status"
)

func availabilityServer(controller *availability.Controller) *Server {
	return New(Options{
		Availability: controller,
		Logger:       slog.Default(),
	})
}

func controlRequest(action string, minutes int) *http.Request {
	body, _ := json.Marshal(availabilityRequest{Action: action, Minutes: minutes})
	request := httptest.NewRequest(http.MethodPost, availability.ControlPath, bytes.NewReader(body))
	request.RemoteAddr = "127.0.0.1:1234"
	return request
}

func TestAvailabilityControlPauseAndUnpause(t *testing.T) {
	controller := availability.NewController(false)
	server := availabilityServer(controller)

	response := httptest.NewRecorder()
	server.handleAvailability(response, controlRequest("pause", 0))

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}

	var result availabilityResponse

	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}

	if result.Availability != string(availability.NoCache) || controller.State() != availability.NoCache {
		t.Fatalf("result = %+v, state = %q", result, controller.State())
	}

	response = httptest.NewRecorder()
	server.handleAvailability(response, controlRequest("unpause", 0))

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}

	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}

	if result.Availability != string(availability.Ready) || controller.State() != availability.Ready {
		t.Fatalf("result = %+v, state = %q", result, controller.State())
	}
}

func TestAvailabilityControlRejectsInvalidRequests(t *testing.T) {
	server := availabilityServer(availability.NewController(false))

	request := controlRequest("pause", 1)
	request.RemoteAddr = "192.168.1.10:1234"
	response := httptest.NewRecorder()
	server.handleAvailability(response, request)

	if response.Code != http.StatusForbidden {
		t.Fatalf("non-loopback status = %d", response.Code)
	}

	request = httptest.NewRequest(http.MethodGet, availability.ControlPath, nil)
	request.RemoteAddr = "127.0.0.1:1234"
	response = httptest.NewRecorder()
	server.handleAvailability(response, request)

	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d", response.Code)
	}

	response = httptest.NewRecorder()
	server.handleAvailability(response, controlRequest("pause", -1))

	if response.Code != http.StatusBadRequest {
		t.Fatalf("negative pause status = %d", response.Code)
	}
}

func TestDiscoveryInfoAndStatusAdvertiseAvailability(t *testing.T) {
	controller := availability.NewController(true)
	server := availabilityServer(controller)

	info := httptest.NewRecorder()
	server.handleDiscoveryInfo(info)

	if !strings.Contains(info.Body.String(), "availability=no-cache") {
		t.Fatalf("info = %q", info.Body.String())
	}

	request := httptest.NewRequest(http.MethodGet, status.Path, nil)
	request.RemoteAddr = "127.0.0.1:1234"
	response := httptest.NewRecorder()
	server.handleStatus(response, request)

	var report status.Report

	if err := json.Unmarshal(response.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}

	if report.Self.Availability != string(availability.NoCache) {
		t.Fatalf("self availability = %q", report.Self.Availability)
	}
}
