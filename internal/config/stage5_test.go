package config

import (
	"net/netip"
	"strings"
	"testing"
	"time"
)

func stage5Config() Config {
	return Config{
		Port:              5000,
		DiscoveryRanges:   []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")},
		AllowedClients:    []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")},
		DiscoveryInterval: time.Minute,
		DiscoveryTimeout:  time.Second,
		DiscoveryWorkers:  4,
		ProxyTimeout:      30 * time.Second,
		ProxyWait:         2 * time.Minute,
	}
}

func stage5Validate(t *testing.T, cfg Config) error {
	t.Helper()
	return cfg.Validate()
}

func stage5RequireError(t *testing.T, cfg Config, want string) {
	t.Helper()

	err := stage5Validate(t, cfg)
	if err == nil || err.Error() != want {
		t.Fatalf("Validate() error = %v, want %q", err, want)
	}
}

// INVENTORY: config.1.1
func TestStage5_config_1_1(t *testing.T) {
	prefixes, err := ParsePrefixes([]string{"192.168.1.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	if prefixes[0].String() != "192.168.1.0/24" {
		t.Fatalf("prefix = %s", prefixes[0])
	}
}

// INVENTORY: config.1.2
func TestStage5_config_1_2(t *testing.T) {
	prefixes, err := ParsePrefixes([]string{"192.168.1.7"})
	if err != nil {
		t.Fatal(err)
	}
	if prefixes[0].String() != "192.168.1.7/32" {
		t.Fatalf("prefix = %s", prefixes[0])
	}
}

// INVENTORY: config.1.3
func TestStage5_config_1_3(t *testing.T) {
	prefixes, err := ParsePrefixes([]string{"fd00::7"})
	if err != nil {
		t.Fatal(err)
	}
	if prefixes[0].String() != "fd00::7/128" {
		t.Fatalf("prefix = %s", prefixes[0])
	}
}

// INVENTORY: config.1.5
func TestStage5_config_1_5(t *testing.T) {
	prefixes, err := ParsePrefixes([]string{"", " "})
	if err != nil {
		t.Fatal(err)
	}
	if len(prefixes) != 0 {
		t.Fatalf("prefixes = %v", prefixes)
	}
}

// INVENTORY: config.1.6
func TestStage5_config_1_6(t *testing.T) {
	_, err := ParsePrefixes([]string{"not-a-prefix"})
	if err == nil || !strings.Contains(err.Error(), `invalid prefix "not-a-prefix"`) {
		t.Fatalf("error = %v", err)
	}
}

// INVENTORY: config.1.8
func TestStage5_config_1_8(t *testing.T) {
	values := []string{"192.168.1.7/24", "fd00::/64"}
	original := append([]string(nil), values...)

	if _, err := ParsePrefixes(values); err != nil {
		t.Fatal(err)
	}

	if len(values) != len(original) {
		t.Fatalf("length changed to %d", len(values))
	}
	for index := range values {
		if values[index] != original[index] {
			t.Fatalf("element %d changed to %q", index, values[index])
		}
	}
}

// INVENTORY: config.2.1
func TestStage5_config_2_1(t *testing.T) {
	cfg := stage5Config()
	cfg.Port = 0
	stage5RequireError(t, cfg, "port 0 is outside 1-65535")
}

// INVENTORY: config.2.2
func TestStage5_config_2_2(t *testing.T) {
	cfg := stage5Config()
	cfg.Port = 65536
	stage5RequireError(t, cfg, "port 65536 is outside 1-65535")
}

// INVENTORY: config.2.3
func TestStage5_config_2_3(t *testing.T) {
	cfg := stage5Config()
	cfg.DiscoveryWorkers = 0
	stage5RequireError(t, cfg, "discovery workers must be at least 1")
}

// INVENTORY: config.2.4
func TestStage5_config_2_4(t *testing.T) {
	cfg := stage5Config()
	cfg.DiscoveryInterval = 999 * time.Millisecond
	stage5RequireError(t, cfg, "discovery interval must be at least 1s")
}

// INVENTORY: config.2.5
func TestStage5_config_2_5(t *testing.T) {
	cfg := stage5Config()
	cfg.DiscoveryTimeout = 0
	stage5RequireError(t, cfg, "discovery timeout must be positive")
}

// INVENTORY: config.2.6
func TestStage5_config_2_6(t *testing.T) {
	cfg := stage5Config()
	cfg.ProxyTimeout = 0
	stage5RequireError(t, cfg, "proxy timeout must be positive")
}

// INVENTORY: config.2.7
func TestStage5_config_2_7(t *testing.T) {
	cfg := stage5Config()
	cfg.ProxyRetries = -1
	stage5RequireError(t, cfg, "proxy retries must not be negative")
}

// INVENTORY: config.2.8
func TestStage5_config_2_8(t *testing.T) {
	cfg := stage5Config()
	cfg.ProxyWait = 0
	stage5RequireError(t, cfg, "proxy wait must be positive")
}

// INVENTORY: config.2.9
func TestStage5_config_2_9(t *testing.T) {
	cfg := stage5Config()
	cfg.Port = 0
	cfg.DiscoveryWorkers = 0
	cfg.ProxyWait = 0
	stage5RequireError(t, cfg, "port 0 is outside 1-65535")
}

// INVENTORY: config.2.10
func TestStage5_config_2_10(t *testing.T) {
	for _, port := range []int{1, 65535} {
		cfg := stage5Config()
		cfg.Port = port
		cfg.DiscoveryInterval = time.Second
		cfg.DiscoveryTimeout = time.Nanosecond
		cfg.DiscoveryWorkers = 1
		cfg.ProxyRetries = 0
		if err := cfg.Validate(); err != nil {
			t.Fatalf("port %d: %v", port, err)
		}
	}
}

// INVENTORY: config.3.1
func TestStage5_config_3_1(t *testing.T) {
	cfg := stage5Config()
	cfg.DiscoveryRanges = nil
	stage5RequireError(t, cfg, "at least one discovery range is required")
}

// INVENTORY: config.3.2
func TestStage5_config_3_2(t *testing.T) {
	cfg := stage5Config()
	cfg.DiscoveryRanges = []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16")}
	cfg.AllowedClients = []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16")}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}

// INVENTORY: config.3.3
func TestStage5_config_3_3(t *testing.T) {
	cfg := stage5Config()
	cfg.DiscoveryRanges = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/15")}
	stage5RequireError(t, cfg, "discovery ranges exceed 65536 addresses")
}

// INVENTORY: config.3.4
func TestStage5_config_3_4(t *testing.T) {
	cfg := stage5Config()
	cfg.DiscoveryRanges = []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/17"),
		netip.MustParsePrefix("10.0.128.0/17"),
	}
	cfg.AllowedClients = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}

// INVENTORY: config.3.5
func TestStage5_config_3_5(t *testing.T) {
	cfg := stage5Config()
	cfg.DiscoveryRanges = []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/17"),
		netip.MustParsePrefix("10.0.128.0/17"),
		netip.MustParsePrefix("10.1.0.0/17"),
	}
	cfg.AllowedClients = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	stage5RequireError(t, cfg, "discovery ranges exceed 65536 addresses")
}

// INVENTORY: config.3.6
func TestStage5_config_3_6(t *testing.T) {
	cfg := stage5Config()
	cfg.DiscoveryRanges = []netip.Prefix{netip.MustParsePrefix("fd00::1/128")}
	cfg.AllowedClients = []netip.Prefix{netip.MustParsePrefix("fd00::/64")}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}

// INVENTORY: config.3.7
func TestStage5_config_3_7(t *testing.T) {
	cfg := stage5Config()
	cfg.DiscoveryRanges = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/12")}
	cfg.AllowedClients = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	stage5RequireError(t, cfg, "discovery ranges exceed 65536 addresses")
}

// INVENTORY: config.4.1
func TestStage5_config_4_1(t *testing.T) {
	cfg := stage5Config()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}

// INVENTORY: config.4.3
func TestStage5_config_4_3(t *testing.T) {
	cfg := stage5Config()
	cfg.DiscoveryRanges = []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16")}
	cfg.AllowedClients = []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}
	stage5RequireError(t, cfg, "discovery range 192.168.0.0/16 is not inside any allowed client prefix")
}

// INVENTORY: config.4.5
func TestStage5_config_4_5(t *testing.T) {
	cfg := stage5Config()
	cfg.AllowedClients = nil
	stage5RequireError(t, cfg, "at least one allowed client prefix is required")
}

// INVENTORY: config.4.6
func TestStage5_config_4_6(t *testing.T) {
	cfg := stage5Config()
	cfg.AllowedClients = []netip.Prefix{netip.MustParsePrefix("fd00::/64")}
	stage5RequireError(t, cfg, "discovery range 192.168.1.0/24 is not inside any allowed client prefix")
}

// INVENTORY: config.4.7
func TestStage5_config_4_7(t *testing.T) {
	cfg := stage5Config()
	cfg.DiscoveryRanges = []netip.Prefix{netip.MustParsePrefix("192.168.1.7/24")}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}

// INVENTORY: config.4.8
func TestStage5_config_4_8(t *testing.T) {
	cfg := stage5Config()
	cfg.AllowedClients = []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("192.168.1.0/24"),
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}

// INVENTORY: config.5.1
func TestStage5_config_5_1(t *testing.T) {
	cfg := stage5Config()
	cfg.TLSCertFile = "/tmp/ncd/cert.pem"
	stage5RequireError(t, cfg, "tls cert and key must be configured together")
}

// INVENTORY: config.5.2
func TestStage5_config_5_2(t *testing.T) {
	cfg := stage5Config()
	cfg.TLSKeyFile = "/tmp/ncd/key.pem"
	stage5RequireError(t, cfg, "tls cert and key must be configured together")
}

// INVENTORY: config.5.3
func TestStage5_config_5_3(t *testing.T) {
	cfg := stage5Config()
	cfg.TLSCertFile = "/tmp/ncd/cert.pem"
	cfg.TLSKeyFile = "/tmp/ncd/key.pem"
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}

// INVENTORY: config.5.4
func TestStage5_config_5_4(t *testing.T) {
	cfg := stage5Config()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}

// INVENTORY: config.5.5
func TestStage5_config_5_5(t *testing.T) {
	cfg := stage5Config()
	cfg.DiscoveryRanges = nil
	cfg.TLSCertFile = "/tmp/ncd/cert.pem"
	stage5RequireError(t, cfg, "at least one discovery range is required")
}

// INVENTORY: config.5.6
func TestStage5_config_5_6(t *testing.T) {
	cfg := stage5Config()
	cfg.TLSCertFile = "a"
	cfg.TLSKeyFile = "b"
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}

// INVENTORY: config.6.1
func TestStage5_config_6_1(t *testing.T) {
	cfg := stage5Config()
	cfg.TrustedNetworks = []netip.Prefix{netip.MustParsePrefix("203.0.113.7/32")}
	cfg.TrustCheckInterval = time.Minute
	stage5RequireError(t, cfg, "trusted networks require a public ip lookup url")
}

// INVENTORY: config.6.2
func TestStage5_config_6_2(t *testing.T) {
	cfg := stage5Config()
	cfg.TrustedNetworks = []netip.Prefix{netip.MustParsePrefix("203.0.113.7/32")}
	cfg.PublicIPURL = "http://example.org/ip"
	stage5RequireError(t, cfg, "trust check interval must be positive")
}

// INVENTORY: config.6.3
func TestStage5_config_6_3(t *testing.T) {
	cfg := stage5Config()
	cfg.TrustedNetworks = []netip.Prefix{netip.MustParsePrefix("203.0.113.7/32")}
	cfg.PublicIPURL = "http://example.org/ip"
	cfg.TrustCheckInterval = time.Minute
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}

// INVENTORY: config.6.4
func TestStage5_config_6_4(t *testing.T) {
	cfg := stage5Config()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}

// INVENTORY: config.6.5
func TestStage5_config_6_5(t *testing.T) {
	cfg := stage5Config()
	cfg.TrustedNetworks = []netip.Prefix{netip.MustParsePrefix("203.0.113.7/32")}
	stage5RequireError(t, cfg, "trusted networks require a public ip lookup url")
}

// INVENTORY: config.6.6
func TestStage5_config_6_6(t *testing.T) {
	cfg := stage5Config()
	cfg.TrustedNetworks = []netip.Prefix{netip.MustParsePrefix("203.0.113.7/32")}
	cfg.PublicIPURL = "http://example.org/ip"
	cfg.TrustCheckInterval = -time.Second
	stage5RequireError(t, cfg, "trust check interval must be positive")
}

// INVENTORY: config.7.1
func TestStage5_config_7_1(t *testing.T) {
	cfg := stage5Config()
	cfg.Fallbacks = []string{"http://a.example", "https://b.example"}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}

// INVENTORY: config.7.2
func TestStage5_config_7_2(t *testing.T) {
	cfg := stage5Config()
	cfg.Fallbacks = []string{"ftp://example.org"}
	stage5RequireError(t, cfg, `fallback substituter "ftp://example.org" must be an http or https URL`)
}

// INVENTORY: config.7.3
func TestStage5_config_7_3(t *testing.T) {
	cfg := stage5Config()
	cfg.Fallbacks = []string{"cache.example.org"}
	stage5RequireError(t, cfg, `fallback substituter "cache.example.org" must be an http or https URL`)
}

// INVENTORY: config.7.4
func TestStage5_config_7_4(t *testing.T) {
	cfg := stage5Config()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}

// INVENTORY: config.7.5
func TestStage5_config_7_5(t *testing.T) {
	cfg := stage5Config()
	cfg.Fallbacks = []string{"HTTPS://example.org"}
	stage5RequireError(t, cfg, `fallback substituter "HTTPS://example.org" must be an http or https URL`)
}

// INVENTORY: config.7.6
func TestStage5_config_7_6(t *testing.T) {
	cfg := stage5Config()
	cfg.Fallbacks = []string{"https://example.org/"}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}

// INVENTORY: config.7.7
func TestStage5_config_7_7(t *testing.T) {
	cfg := stage5Config()
	cfg.Fallbacks = []string{"ftp://a.example", "https://ok.example"}
	stage5RequireError(t, cfg, `fallback substituter "ftp://a.example" must be an http or https URL`)
}

// INVENTORY: config.8.1
func TestStage5_config_8_1(t *testing.T) {
	if got := ListenAddress("0.0.0.0", 5000); got != "0.0.0.0:5000" {
		t.Fatalf("ListenAddress = %q", got)
	}
}

// INVENTORY: config.8.2
func TestStage5_config_8_2(t *testing.T) {
	if got := ListenAddress("::1", 5000); got != "[::1]:5000" {
		t.Fatalf("ListenAddress = %q", got)
	}
}

// INVENTORY: config.8.3
func TestStage5_config_8_3(t *testing.T) {
	if got := ListenAddress("", 5000); got != ":5000" {
		t.Fatalf("ListenAddress = %q", got)
	}
}

// INVENTORY: config.8.4
func TestStage5_config_8_4(t *testing.T) {
	if got := ListenAddress("cache.example", 5000); got != "cache.example:5000" {
		t.Fatalf("ListenAddress = %q", got)
	}
}

// INVENTORY: config.8.5
func TestStage5_config_8_5(t *testing.T) {
	if got := ListenAddress("10.0.0.1", 5000); got != "10.0.0.1:5000" {
		t.Fatalf("ListenAddress = %q", got)
	}
}

// INVENTORY: config.8.6
func TestStage5_config_8_6(t *testing.T) {
	if got := ListenAddress("0.0.0.0", 65535); got != "0.0.0.0:65535" {
		t.Fatalf("ListenAddress = %q", got)
	}
}
