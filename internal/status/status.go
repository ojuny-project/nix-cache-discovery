package status

import "time"

const (
	Path          = "/.nix-cache-discovery/v1/status"
	CacheInfoPath = "/nix-cache-info"
)

type Self struct {
	ID           string `json:"id"`
	Hostname     string `json:"hostname"`
	Port         int    `json:"port"`
	StoreDir     string `json:"store_dir"`
	Priority     int    `json:"priority"`
	Trusted      bool   `json:"trusted"`
	Availability string `json:"availability"`
}

type Peer struct {
	ID            string    `json:"id"`
	URL           string    `json:"url"`
	Address       string    `json:"address"`
	Hostname      string    `json:"hostname"`
	Availability  string    `json:"availability"`
	LastSeen      time.Time `json:"last_seen"`
	Misses        int       `json:"misses"`
	Score         float64   `json:"score"`
	LatencyMS     int64     `json:"latency_ms"`
	Failures      int       `json:"failures"`
	CooldownUntil time.Time `json:"cooldown_until"`
}

type Report struct {
	Self  Self   `json:"self"`
	Peers []Peer `json:"peers"`
}
