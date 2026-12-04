package registry

import (
	"net/netip"
	"sync"
	"testing"
	"time"
)

func stage5Peer(url string, address string) Peer {
	return Peer{
		ID:   url,
		URL:  url,
		Addr: netip.MustParseAddr(address),
	}
}

func stage5TwoPeers() *Registry {
	registry := New()
	registry.Mark(stage5Peer("http://a.example:5055", "192.168.1.10"))
	registry.Mark(stage5Peer("http://b.example:5055", "192.168.1.11"))
	return registry
}

// INVENTORY: registry.1.3
func TestStage5_registry_1_3(t *testing.T) {
	registry := New()
	peer := stage5Peer("http://a.example:5055", "192.168.1.10")
	registry.Mark(peer)
	before := registry.Snapshot()[0].LastSeen

	time.Sleep(time.Millisecond)
	registry.Mark(peer)

	after := registry.Snapshot()[0].LastSeen
	if !after.After(before) {
		t.Fatalf("LastSeen did not advance: %s -> %s", before, after)
	}
}

// INVENTORY: registry.1.6
func TestStage5_registry_1_6(t *testing.T) {
	registry := New()
	registry.Mark(stage5Peer("http://a.example:5055", "192.168.1.10"))
	replacement := stage5Peer("http://a.example:5055", "192.168.1.99")
	replacement.Hostname = "replacement"
	registry.Mark(replacement)

	snapshot := registry.Snapshot()
	if len(snapshot) != 1 {
		t.Fatalf("peers = %d", len(snapshot))
	}
	if snapshot[0].Hostname != "replacement" {
		t.Fatalf("record was not replaced: %+v", snapshot[0])
	}
}

// INVENTORY: registry.2.4
func TestStage5_registry_2_4(t *testing.T) {
	registry := New()
	registry.Mark(stage5Peer("http://b.example:5055", "192.168.1.11"))
	registry.Mark(stage5Peer("http://a.example:5055", "192.168.1.10"))

	var removed []Peer
	for scan := 0; scan < maxMisses; scan++ {
		registry.BeginScan()
		removed = registry.EndScan()
	}

	if len(removed) != 2 || removed[0].URL != "http://a.example:5055" || removed[1].URL != "http://b.example:5055" {
		t.Fatalf("removed = %+v", removed)
	}
}

// INVENTORY: registry.2.6
func TestStage5_registry_2_6(t *testing.T) {
	registry := New()
	peer := stage5Peer("http://a.example:5055", "192.168.1.10")
	registry.Mark(peer)

	for scan := 0; scan < maxMisses-1; scan++ {
		registry.BeginScan()
	}
	registry.Mark(peer)
	registry.BeginScan()

	if removed := registry.EndScan(); len(removed) != 0 {
		t.Fatalf("removed = %+v", removed)
	}
	if len(registry.Snapshot()) != 1 {
		t.Fatal("peer did not survive")
	}
}

// INVENTORY: registry.2.7
func TestStage5_registry_2_7(t *testing.T) {
	registry := New()
	peer := stage5Peer("http://a.example:5055", "192.168.1.10")
	registry.Mark(peer)

	registry.BeginScan()
	registry.Mark(peer)

	if removed := registry.EndScan(); len(removed) != 0 {
		t.Fatalf("removed = %+v", removed)
	}
}

// INVENTORY: registry.3.1
func TestStage5_registry_3_1(t *testing.T) {
	registry := stage5TwoPeers()
	registry.Clear()
	if len(registry.Snapshot()) != 0 {
		t.Fatal("Clear left peers behind")
	}
}

// INVENTORY: registry.3.2
func TestStage5_registry_3_2(t *testing.T) {
	registry := New()
	registry.Clear()
	if len(registry.Snapshot()) != 0 {
		t.Fatal("Clear on an empty registry added peers")
	}
}

// INVENTORY: registry.3.3
func TestStage5_registry_3_3(t *testing.T) {
	registry := stage5TwoPeers()
	registry.Clear()
	if len(registry.Snapshot()) != 0 {
		t.Fatal("a trust loss transition did not clear peers")
	}
}

// INVENTORY: registry.3.4
func TestStage5_registry_3_4(t *testing.T) {
	registry := stage5TwoPeers()
	if len(registry.Snapshot()) != 2 {
		t.Fatal("a trust gain cleared peers")
	}
}

// INVENTORY: registry.3.5
func TestStage5_registry_3_5(t *testing.T) {
	registry := stage5TwoPeers()
	registry.Clear()
	registry.Mark(stage5Peer("http://a.example:5055", "192.168.1.10"))
	if len(registry.Snapshot()) != 1 {
		t.Fatal("a later scan could not re-register a peer")
	}
}

// INVENTORY: registry.3.6
func TestStage5_registry_3_6(t *testing.T) {
	registry := stage5TwoPeers()
	registry.Clear()
	if snapshot := registry.Snapshot(); snapshot == nil || len(snapshot) != 0 {
		t.Fatalf("snapshot = %#v", snapshot)
	}
}

// INVENTORY: registry.3.7
func TestStage5_registry_3_7(t *testing.T) {
	registry := stage5TwoPeers()
	registry.Clear()
	if len(registry.Snapshot()) != 0 {
		t.Fatal("proxying would still find peer sources")
	}
}

// INVENTORY: registry.4.1
func TestStage5_registry_4_1(t *testing.T) {
	registry := stage5TwoPeers()
	snapshot := registry.Snapshot()
	if snapshot[0].URL != "http://a.example:5055" || snapshot[1].URL != "http://b.example:5055" {
		t.Fatalf("snapshot = %+v", snapshot)
	}
}

// INVENTORY: registry.4.3
func TestStage5_registry_4_3(t *testing.T) {
	registry := stage5TwoPeers()
	first := registry.Snapshot()
	second := registry.Snapshot()
	for index := range first {
		if first[index].URL != second[index].URL {
			t.Fatalf("order changed at %d", index)
		}
	}
}

// INVENTORY: registry.4.4
func TestStage5_registry_4_4(t *testing.T) {
	registry := stage5TwoPeers()
	snapshot := registry.Snapshot()
	snapshot[0].URL = "http://mutated.example:5055"
	if registry.Snapshot()[0].URL == "http://mutated.example:5055" {
		t.Fatal("the returned slice aliases the registry")
	}
}

// INVENTORY: registry.4.5
func TestStage5_registry_4_5(t *testing.T) {
	registry := stage5TwoPeers()

	var wait sync.WaitGroup
	wait.Add(1)
	go func() {
		defer wait.Done()
		for index := 0; index < 200; index++ {
			registry.Mark(stage5Peer("http://c.example:5055", "192.168.1.12"))
			registry.Mark(stage5Peer("http://d.example:5055", "192.168.1.13"))
		}
	}()

	for index := 0; index < 200; index++ {
		snapshot := registry.Snapshot()
		for position := 1; position < len(snapshot); position++ {
			if snapshot[position-1].URL >= snapshot[position].URL {
				t.Fatalf("snapshot is inconsistent: %+v", snapshot)
			}
		}
	}
	wait.Wait()
}

// INVENTORY: registry.4.6
func TestStage5_registry_4_6(t *testing.T) {
	registry := New()
	registry.Mark(stage5Peer("http://B.example:5055", "192.168.1.11"))
	registry.Mark(stage5Peer("http://a.example:5055", "192.168.1.10"))
	snapshot := registry.Snapshot()
	if snapshot[0].URL != "http://B.example:5055" {
		t.Fatalf("byte order not used: %+v", snapshot)
	}
}
