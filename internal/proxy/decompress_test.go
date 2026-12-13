package proxy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
)

func stage5CompressedNar(t *testing.T, body string) []byte {
	t.Helper()

	var buffer bytes.Buffer

	encoder, err := zstd.NewWriter(&buffer)

	if err != nil {
		t.Fatal(err)
	}

	if _, err := encoder.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}

	encoder.Close()

	return buffer.Bytes()
}

func stage5ZstdNarinfo(storeHash, narHash string, narSize int) string {
	return "StorePath: /nix/store/" + storeHash + "-hello\n" +
		"URL: nar/" + narHash + ".nar.zst\n" +
		"Compression: zstd\n" +
		"NarHash: sha256:" + narHash + "\n" +
		fmt.Sprintf("NarSize: %d\n", narSize)
}

// INVENTORY: proxy.21.1
func TestStage5_proxy_21_1(t *testing.T) {
	narHash := "1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf"
	body := narFixture("payload")
	compressed := stage5CompressedNar(t, string(body))
	fallback := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, ".narinfo"):
			io.WriteString(w, stage5ZstdNarinfo(stage5Hash, narHash, len(body)))
		case strings.HasSuffix(r.URL.Path, ".nar.zst"):
			w.Write(compressed)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	proxier := stage5New(t, nil, []string{fallback.URL}, time.Second, 0)
	recorder := httptest.NewRecorder()
	found, err := proxier.Nar(context.Background(), recorder, "/nar/"+stage5Hash+"-hello.nar", 0)
	if !found || err != nil {
		t.Fatalf("found = %v, err = %v", found, err)
	}
	if !bytes.Equal(recorder.Body.Bytes(), body) {
		t.Fatalf("body = %q", recorder.Body.String())
	}
}

// INVENTORY: proxy.21.2
func TestStage5_proxy_21_2(t *testing.T) {
	fallback := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".narinfo") {
			io.WriteString(w, stage5Narinfo(stage5Hash))
			return
		}
		io.WriteString(w, "not a nar")
	})
	proxier := stage5New(t, nil, []string{fallback.URL}, time.Second, 0)
	recorder := httptest.NewRecorder()
	found, _ := proxier.Nar(context.Background(), recorder, "/nar/"+stage5Hash+"-hello.nar", 0)
	if found {
		t.Fatal("a source without the nix archive magic was accepted")
	}
	if recorder.Body.Len() != 0 {
		t.Fatalf("body = %q", recorder.Body.String())
	}
}

// A real uncompressed NAR from a fallback is served unchanged. This is the
// regression for the check that compared the first bytes with the magic string
// instead of reading the 8-byte length prefix.
// INVENTORY: proxy.22.1
func TestNarServesRealUncompressedNar(t *testing.T) {
	body := narFixture("payload")
	fallback := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".narinfo") {
			io.WriteString(w, stage5Narinfo(stage5Hash))
			return
		}
		w.Write(body)
	})
	proxier := stage5New(t, nil, []string{fallback.URL}, time.Second, 0)
	recorder := httptest.NewRecorder()
	found, err := proxier.Nar(context.Background(), recorder, "/nar/"+stage5Hash+"-hello.nar", 0)
	if !found || err != nil {
		t.Fatalf("found = %v, err = %v", found, err)
	}
	if !bytes.Equal(recorder.Body.Bytes(), body) {
		t.Fatalf("body = %q", recorder.Body.String())
	}
}

// A 200 response that is not a NAR is permanent: it must be rejected at once,
// without the wait loop re-downloading it every PollInterval.
// INVENTORY: proxy.22.2
func TestNarDoesNotRetryInvalidNar(t *testing.T) {
	var bodyHits atomic.Int32
	fallback := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".narinfo") {
			io.WriteString(w, stage5Narinfo(stage5Hash))
			return
		}
		bodyHits.Add(1)
		io.WriteString(w, "<!doctype html>")
	})
	proxier := stage5New(t, nil, []string{fallback.URL}, time.Second, 0)
	proxier.WaitTimeout = 3 * time.Second
	proxier.PollInterval = 10 * time.Millisecond

	started := time.Now()
	found, err := proxier.Nar(context.Background(), httptest.NewRecorder(), "/nar/"+stage5Hash+"-hello.nar", 0)
	elapsed := time.Since(started)

	if found {
		t.Fatal("a non-NAR body was accepted")
	}
	if !errors.Is(err, errInvalidNar) {
		t.Fatalf("err = %v", err)
	}
	if bodyHits.Load() != 1 {
		t.Fatalf("body downloads = %d", bodyHits.Load())
	}
	if elapsed > time.Second {
		t.Fatalf("rejection took %s", elapsed)
	}
}

// INVENTORY: proxy.21.3
func TestStage5_proxy_21_3(t *testing.T) {
	narHash := "1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf"
	compressed := stage5CompressedNar(t, string(narFixture("payload")))
	var peerHits atomic.Int32
	peer := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		peerHits.Add(1)
		w.WriteHeader(http.StatusNotFound)
	})
	fallback := stage5Server(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".nar.zst") {
			w.Write(compressed)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})
	proxier := stage5New(t, []string{peer.URL}, []string{fallback.URL}, time.Second, 0)
	recorder := httptest.NewRecorder()
	found, err := proxier.Nar(context.Background(), recorder, "/nar/"+stage5Hash+"-"+narHash+".nar.zst", 0)
	if !found || err != nil {
		t.Fatalf("found = %v, err = %v", found, err)
	}
	if !bytes.Equal(recorder.Body.Bytes(), compressed) {
		t.Fatalf("compressed body changed")
	}
	if peerHits.Load() != 0 {
		t.Fatalf("peer hits = %d", peerHits.Load())
	}
}
