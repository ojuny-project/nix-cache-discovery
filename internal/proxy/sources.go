package proxy

import (
	"net/url"
	"strings"
	"time"

	"github.com/den/nix-cache-discovery/internal/registry"
)

type sourceEntry struct {
	url     string
	expires time.Time
}

func (proxier *Proxier) recordSource(hashPart, source string) {
	if source == "" {
		return
	}

	proxier.mu.Lock()
	defer proxier.mu.Unlock()

	now := time.Now()

	if proxier.sources == nil {
		proxier.sources = make(map[string]sourceEntry)
	}

	for hash, entry := range proxier.sources {
		if now.After(entry.expires) {
			delete(proxier.sources, hash)
		}
	}

	proxier.sources[hashPart] = sourceEntry{url: source, expires: now.Add(proxier.PositiveTTL)}
}

func (proxier *Proxier) Sources() map[string]string {
	proxier.mu.Lock()
	defer proxier.mu.Unlock()

	now := time.Now()
	sources := make(map[string]string)

	for hash, entry := range proxier.sources {
		if now.After(entry.expires) {
			delete(proxier.sources, hash)
			continue
		}

		sources[hash] = entry.url
	}

	return sources
}

func (proxier *Proxier) RecordLocal(hashPart string) {
	proxier.recordSource(hashPart, "localhost")
}

func peerSource(peer registry.Peer) string {
	if peer.Hostname != "" {
		return peer.Hostname
	}

	parsed, err := url.Parse(peer.URL)

	if err != nil || parsed.Hostname() == "" {
		return peer.URL
	}

	return parsed.Hostname()
}

func fallbackSource(fallback string) string {
	parsed, err := url.Parse(fallback)

	if err != nil || parsed.Hostname() == "" {
		return strings.TrimSuffix(fallback, "/")
	}

	return parsed.Hostname()
}
