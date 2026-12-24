package availability

import (
	"strings"
	"sync"
	"time"
)

const ControlPath = "/.nix-cache-discovery/v1/availability"

type State string

const (
	Ready   State = "ready"
	Busy    State = "busy"
	NoCache State = "no-cache"
)

func Parse(value string) State {
	switch State(strings.TrimSpace(value)) {
	case Busy:
		return Busy
	case NoCache:
		return NoCache
	default:
		return Ready
	}
}

func (state State) Usable() bool {
	return Parse(string(state)) == Ready
}

type Controller struct {
	mu          sync.RWMutex
	receiveOnly bool
	dynamic     State
	paused      bool
	pauseUntil  time.Time
	activated   bool
	now         func() time.Time
}

func NewController(receiveOnly bool) *Controller {
	return &Controller{
		receiveOnly: receiveOnly,
		dynamic:     Ready,
		now:         time.Now,
	}
}

func (controller *Controller) clock() time.Time {
	if controller.now != nil {
		return controller.now()
	}

	return time.Now()
}

func (controller *Controller) State() State {
	controller.mu.Lock()
	defer controller.mu.Unlock()

	return controller.stateLocked(controller.clock())
}

func (controller *Controller) stateLocked(now time.Time) State {
	if controller.paused {
		if controller.pauseUntil.IsZero() || now.Before(controller.pauseUntil) {
			return NoCache
		}

		controller.paused = false
		controller.pauseUntil = time.Time{}
	}

	if controller.receiveOnly && !controller.activated {
		return NoCache
	}

	return controller.dynamic
}

func (controller *Controller) SetDynamic(state State) {
	if state != Ready && state != Busy {
		return
	}

	controller.mu.Lock()
	defer controller.mu.Unlock()

	controller.dynamic = state
}

func (controller *Controller) Pause(minutes int) {
	controller.mu.Lock()
	defer controller.mu.Unlock()

	controller.paused = true

	if minutes > 0 {
		controller.pauseUntil = controller.clock().Add(time.Duration(minutes) * time.Minute)
	} else {
		controller.pauseUntil = time.Time{}
	}
}

func (controller *Controller) Unpause() {
	controller.mu.Lock()
	defer controller.mu.Unlock()

	controller.paused = false
	controller.pauseUntil = time.Time{}
	controller.activated = true
}
