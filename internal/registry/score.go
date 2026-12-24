package registry

import (
	"math"
	"sort"
	"time"
)

const (
	// scoreAlpha is the EWMA smoothing factor for latency, success rate and
	// throughput. A higher value reacts faster to changes.
	scoreAlpha = 0.2

	// initialLatency is the latency a new peer is assumed to have until its
	// first measured response. A peer at or below it gets the full speed
	// weight.
	initialLatency = 50 * time.Millisecond

	// minimumSpeed keeps a very slow peer from dropping to a zero weight.
	minimumSpeed = 0.01

	// throughputTarget is the transfer rate that earns the full throughput
	// weight.
	throughputTarget = 50 * 1024 * 1024

	// cooldownBase is the first failure cooldown. It doubles per consecutive
	// failure up to cooldownMax.
	cooldownBase = time.Second
	cooldownMax  = 60 * time.Second

	// minimumScore keeps every peer selectable so a recovering peer is still
	// asked occasionally.
	minimumScore = 0.01
)

// initialPeerHealth fills the scoring fields of a newly discovered peer. New
// peers start neutral so the first requests can measure them.
func initialPeerHealth(peer Peer) Peer {
	peer.SuccessRate = 1
	peer.Score = 1

	return peer
}

// RecordSuccess updates a peer with the latency and transfer rate of a served
// request. bytes and elapsed are zero for a narinfo or a not-found reply.
func (registry *Registry) RecordSuccess(url string, latency time.Duration, bytes int64, elapsed time.Duration) {
	registry.mu.Lock()
	defer registry.mu.Unlock()

	peer, ok := registry.peers[url]

	if !ok {
		return
	}

	if latency < 0 {
		latency = 0
	}

	if peer.Latency <= 0 {
		peer.Latency = latency
	} else {
		peer.Latency = ewmaDuration(peer.Latency, latency)
	}

	peer.SuccessRate = ewma(peer.SuccessRate, 1)

	if bytes > 0 && elapsed > 0 {
		rate := float64(bytes) / elapsed.Seconds()

		if peer.Throughput <= 0 {
			peer.Throughput = rate
		} else {
			peer.Throughput = ewma(peer.Throughput, rate)
		}
	}

	peer.Failures = 0
	peer.CooldownUntil = time.Time{}
	peer.Score = scoreFor(peer)

	registry.peers[url] = peer
}

// RecordFailure marks a transient failure and starts an exponential cooldown.
// A peer in cooldown is treated as having an empty store, so it is skipped
// instead of being asked again.
func (registry *Registry) RecordFailure(url string) {
	registry.mu.Lock()
	defer registry.mu.Unlock()

	peer, ok := registry.peers[url]

	if !ok {
		return
	}

	peer.Failures++
	peer.SuccessRate = ewma(peer.SuccessRate, 0)

	cooldown := cooldownBase

	for attempt := 1; attempt < peer.Failures && cooldown < cooldownMax; attempt++ {
		cooldown *= 2
	}

	if cooldown > cooldownMax {
		cooldown = cooldownMax
	}

	peer.CooldownUntil = time.Now().Add(cooldown)
	peer.Score = scoreFor(peer)

	registry.peers[url] = peer
}

// Candidates returns the peers that are not cooling down, best score first.
func (registry *Registry) Candidates(now time.Time) []Peer {
	snapshot := registry.Snapshot()
	candidates := make([]Peer, 0, len(snapshot))

	for _, peer := range snapshot {
		if !peer.Availability.Usable() {
			continue
		}

		if peer.CooldownUntil.After(now) {
			continue
		}

		candidates = append(candidates, peer)
	}

	sort.SliceStable(candidates, func(left, right int) bool {
		if candidates[left].Score != candidates[right].Score {
			return candidates[left].Score > candidates[right].Score
		}

		return candidates[left].URL < candidates[right].URL
	})

	return candidates
}

// Order returns the peers in the order a request should ask them. Healthy
// peers are asked once each. The first peer is chosen by smooth weighted
// round-robin, so equal peers take turns and faster peers start more requests.
func (registry *Registry) Order(now time.Time) []Peer {
	candidates := registry.Candidates(now)

	if len(candidates) == 0 {
		return nil
	}

	start := registry.weightedStart(candidates)

	ordered := make([]Peer, 0, len(candidates))
	ordered = append(ordered, candidates[start:]...)
	ordered = append(ordered, candidates[:start]...)

	return ordered
}

func (registry *Registry) weightedStart(candidates []Peer) int {
	registry.mu.Lock()
	defer registry.mu.Unlock()

	if registry.current == nil {
		registry.current = make(map[string]float64)
	}

	live := make(map[string]struct{}, len(candidates))
	best := 0
	bestValue := math.Inf(-1)
	total := 0.0

	for index, peer := range candidates {
		live[peer.URL] = struct{}{}
		registry.current[peer.URL] += peer.Score
		total += peer.Score

		if registry.current[peer.URL] > bestValue {
			bestValue = registry.current[peer.URL]
			best = index
		}
	}

	for url := range registry.current {
		if _, ok := live[url]; !ok {
			delete(registry.current, url)
		}
	}

	registry.current[candidates[best].URL] -= total

	return best
}

func scoreFor(peer Peer) float64 {
	success := peer.SuccessRate

	if success <= 0 {
		success = minimumScore
	}

	speed := 1.0

	if peer.Latency > 0 {
		speed = float64(initialLatency) / float64(peer.Latency)

		if speed > 1 {
			speed = 1
		}

		if speed < minimumSpeed {
			speed = minimumSpeed
		}
	}

	throughput := 0.0

	if peer.Throughput > 0 {
		throughput = math.Min(1, peer.Throughput/throughputTarget)
	}

	score := success * (0.5 + 0.35*speed + 0.15*throughput)

	if score < minimumScore {
		score = minimumScore
	}

	return score
}

func ewma(current, sample float64) float64 {
	return current + scoreAlpha*(sample-current)
}

func ewmaDuration(current, sample time.Duration) time.Duration {
	return time.Duration(ewma(float64(current), float64(sample)))
}
