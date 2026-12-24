package availability

import (
	"os"
	"testing"
	"time"
)

func TestParseDefaultsToReady(t *testing.T) {
	cases := map[string]State{
		"":         Ready,
		"ready":    Ready,
		"busy":     Busy,
		"no-cache": NoCache,
		"unknown":  Ready,
	}

	for value, expected := range cases {
		if actual := Parse(value); actual != expected {
			t.Errorf("Parse(%q) = %q, want %q", value, actual, expected)
		}
	}
}

func TestControllerTransitions(t *testing.T) {
	controller := NewController(false)
	now := time.Unix(0, 0)
	controller.now = func() time.Time { return now }

	if state := controller.State(); state != Ready {
		t.Fatalf("initial state = %q", state)
	}

	controller.SetDynamic(Busy)

	if state := controller.State(); state != Busy {
		t.Fatalf("dynamic state = %q", state)
	}

	controller.Pause(1)

	if state := controller.State(); state != NoCache {
		t.Fatalf("paused state = %q", state)
	}

	now = now.Add(30 * time.Second)

	if state := controller.State(); state != NoCache {
		t.Fatalf("state before pause expiry = %q", state)
	}

	now = now.Add(31 * time.Second)

	if state := controller.State(); state != Busy {
		t.Fatalf("state after pause expiry = %q", state)
	}

	controller.Pause(0)
	now = now.Add(time.Hour)

	if state := controller.State(); state != NoCache {
		t.Fatalf("indefinite pause state = %q", state)
	}

	controller.Unpause()

	if state := controller.State(); state != Busy {
		t.Fatalf("unpaused state = %q", state)
	}
}

func TestControllerReceiveOnlyAndUnpause(t *testing.T) {
	controller := NewController(true)

	if state := controller.State(); state != NoCache {
		t.Fatalf("receive-only state = %q", state)
	}

	controller.Unpause()

	if state := controller.State(); state != Ready {
		t.Fatalf("unpaused receive-only state = %q", state)
	}

	controller.SetDynamic(Busy)

	if state := controller.State(); state != Busy {
		t.Fatalf("unpaused dynamic state = %q", state)
	}

	if state := NewController(true).State(); state != NoCache {
		t.Fatalf("fresh receive-only state = %q", state)
	}
}

func TestSamplerUsesCPUWithHysteresis(t *testing.T) {
	files := map[string]string{
		"/proc/stat": "cpu 100 0 100 800 0 0 0 0\n",
	}

	sampler := &Sampler{
		state:          Ready,
		deviceResolved: true,
		readFile: func(path string) ([]byte, error) {
			value, ok := files[path]

			if !ok {
				return nil, os.ErrNotExist
			}

			return []byte(value), nil
		},
		statFile: func(string) (os.FileInfo, error) { return nil, os.ErrNotExist },
		now:      func() time.Time { return time.Unix(0, 0) },
	}

	if state := sampler.Sample(); state != Ready {
		t.Fatalf("baseline state = %q", state)
	}

	files["/proc/stat"] = "cpu 200 0 100 800 0 0 0 0\n"

	if state := sampler.Sample(); state != Busy {
		t.Fatalf("high CPU state = %q", state)
	}

	files["/proc/stat"] = "cpu 270 0 100 830 0 0 0 0\n"

	if state := sampler.Sample(); state != Busy {
		t.Fatalf("hysteresis state = %q", state)
	}

	files["/proc/stat"] = "cpu 320 0 100 880 0 0 0 0\n"

	if state := sampler.Sample(); state != Ready {
		t.Fatalf("low CPU state = %q", state)
	}
}

func TestSamplerUsesStoreDeviceIO(t *testing.T) {
	now := time.Unix(0, 0)
	ticks := "1 2 3 4 5 6 7 8 9 100 11\n"

	sampler := &Sampler{
		state:          Ready,
		deviceResolved: true,
		devicePath:     "/io",
		readFile: func(path string) ([]byte, error) {
			if path == "/io" {
				return []byte(ticks), nil
			}

			return nil, os.ErrNotExist
		},
		statFile: func(string) (os.FileInfo, error) { return nil, os.ErrNotExist },
		now:      func() time.Time { return now },
	}

	if state := sampler.Sample(); state != Ready {
		t.Fatalf("baseline state = %q", state)
	}

	now = now.Add(5 * time.Second)
	ticks = "1 2 3 4 5 6 7 8 9 4600 11\n"

	if state := sampler.Sample(); state != Busy {
		t.Fatalf("high IO state = %q", state)
	}

	now = now.Add(5 * time.Second)
	ticks = "1 2 3 4 5 6 7 8 9 7600 11\n"

	if state := sampler.Sample(); state != Ready {
		t.Fatalf("low IO state = %q", state)
	}
}
