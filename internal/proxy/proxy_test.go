package proxy

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
)

// INVENTORY: proxy.11.3
func TestNormalizeKeepsRelativeURL(t *testing.T) {
	input := []byte("StorePath: /nix/store/abc\nURL: nar/abc.nar\nSig: key:sig\n")

	output, _ := normalize(input)

	if !strings.Contains(string(output), "URL: nar/abc.nar\n") {
		t.Fatalf("relative URL was not preserved: %q", output)
	}
}

// INVENTORY: proxy.11.1
// INVENTORY: proxy.11.2
// INVENTORY: proxy.11.7
func TestNormalizeRewritesAbsoluteURL(t *testing.T) {
	storeHash := "9l0j15jg8634hkb6d4c9y95mpxl0nhrd"
	narHash := "1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf"
	input := []byte("StorePath: /nix/store/" + storeHash + "-jq-1.8.2-bin\nURL: https://cache.nixos.org/nar/" + narHash + ".nar.zst?token=1\nCompression: zstd\nNarHash: sha256:" + narHash + "\n")

	output, upstream := normalize(input)

	want := "URL: nar/" + storeHash + "-" + narHash + ".nar\n"

	if !strings.Contains(string(output), want) {
		t.Fatalf("absolute URL was not rewritten: %q", output)
	}

	if !strings.Contains(string(output), "Compression: none\n") {
		t.Fatalf("compression was not rewritten: %q", output)
	}

	if upstream.compression != "zstd" || upstream.path != "https://cache.nixos.org/nar/"+narHash+".nar.zst" {
		t.Fatalf("unexpected upstream %+v", upstream)
	}
}

func TestNormalizeAddsTrailingNewline(t *testing.T) {
	output, _ := normalize([]byte("URL: nar/abc.nar"))

	if !strings.HasSuffix(string(output), "\n") {
		t.Fatalf("missing trailing newline: %q", output)
	}
}

func TestNormalizeDropsCompressedFileFields(t *testing.T) {
	storeHash := "9l0j15jg8634hkb6d4c9y95mpxl0nhrd"
	narHash := "1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf"
	input := []byte("StorePath: /nix/store/" + storeHash + "-jq-1.8.2-bin\nURL: nar/" + narHash + ".nar.zst\nCompression: zstd\nFileHash: sha256:abc\nFileSize: 12\nNarHash: sha256:" + narHash + "\n")

	output, _ := normalize(input)

	if strings.Contains(string(output), "FileHash:") || strings.Contains(string(output), "FileSize:") {
		t.Fatalf("compressed file fields survived: %q", output)
	}
}

func TestNormalizePrefixesTheStoreHash(t *testing.T) {
	storeHash := "9l0j15jg8634hkb6d4c9y95mpxl0nhrd"
	narHash := "1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf"
	input := []byte("StorePath: /nix/store/" + storeHash + "-jq-1.8.2-bin\nURL: nar/" + narHash + ".nar.zst\nNarHash: sha256:" + narHash + "\n")

	output, _ := normalize(input)

	want := "URL: nar/" + storeHash + "-" + narHash + ".nar\n"

	if !strings.Contains(string(output), want) {
		t.Fatalf("the uncompressed URL prefix is missing: %q", output)
	}
}

func TestNormalizeRewritesAnAbsoluteURLWithTheStoreHash(t *testing.T) {
	storeHash := "9l0j15jg8634hkb6d4c9y95mpxl0nhrd"
	narHash := "1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf"
	input := []byte("StorePath: /nix/store/" + storeHash + "-jq-1.8.2-bin\nURL: https://cache.nixos.org/nar/" + storeHash + "-" + narHash + ".nar.zst?token=1\nNarHash: sha256:" + narHash + "\n")

	output, _ := normalize(input)

	want := "URL: nar/" + storeHash + "-" + narHash + ".nar\n"

	if !strings.Contains(string(output), want) {
		t.Fatalf("the absolute URL was not normalized: %q", output)
	}
}

// INVENTORY: proxy.8.1
func TestValidateAcceptsMatchingNarinfo(t *testing.T) {
	body := []byte(
		"StorePath: /nix/store/9l0j15jg8634hkb6d4c9y95mpxl0nhrd-jq-1.8.2-bin\n" +
			"NarHash: sha256:1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf\n" +
			"NarSize: 35680\n",
	)

	if err := validate(body, "9l0j15jg8634hkb6d4c9y95mpxl0nhrd"); err != nil {
		t.Fatal(err)
	}
}

func TestValidateRejectsMismatchedHash(t *testing.T) {
	body := []byte(
		"StorePath: /nix/store/00000000000000000000000000000000-jq-1.8.2-bin\n" +
			"NarHash: sha256:1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf\n" +
			"NarSize: 35680\n",
	)

	if err := validate(body, "9l0j15jg8634hkb6d4c9y95mpxl0nhrd"); err == nil {
		t.Fatal("expected validation error")
	}
}

// INVENTORY: proxy.9.1
// INVENTORY: proxy.9.4
func TestVerifyNarinfoAcceptsTrustedSignature(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)

	if err != nil {
		t.Fatal(err)
	}

	const (
		storeDir  = "/nix/store"
		storePath = storeDir + "/9l0j15jg8634hkb6d4c9y95mpxl0nhrd-jq-1.8.2-bin"
		narHash   = "sha256:1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf"
	)

	fingerprint := "1;" + storePath + ";" + narHash + ";35680;" + storePath
	signature := base64.StdEncoding.EncodeToString(ed25519.Sign(privateKey, []byte(fingerprint)))
	key := "test-1:" + base64.StdEncoding.EncodeToString(publicKey)

	body := []byte(
		"StorePath: " + storePath + "\n" +
			"NarHash: " + narHash + "\n" +
			"NarSize: 35680\n" +
			"References: 9l0j15jg8634hkb6d4c9y95mpxl0nhrd-jq-1.8.2-bin\n" +
			"Sig: test-1:" + signature + "\n",
	)

	if err := verifyNarinfo(body, storeDir, []string{key}); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyNarinfoRejectsTamperedNarinfo(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)

	if err != nil {
		t.Fatal(err)
	}

	const (
		storeDir  = "/nix/store"
		storePath = storeDir + "/9l0j15jg8634hkb6d4c9y95mpxl0nhrd-jq-1.8.2-bin"
		narHash   = "sha256:1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf"
	)

	fingerprint := "1;" + storePath + ";" + narHash + ";35680;" + storePath
	signature := base64.StdEncoding.EncodeToString(ed25519.Sign(privateKey, []byte(fingerprint)))
	key := "test-1:" + base64.StdEncoding.EncodeToString(publicKey)

	body := []byte(
		"StorePath: " + storePath + "\n" +
			"NarHash: " + narHash + "\n" +
			"NarSize: 99999\n" +
			"References: 9l0j15jg8634hkb6d4c9y95mpxl0nhrd-jq-1.8.2-bin\n" +
			"Sig: test-1:" + signature + "\n",
	)

	if err := verifyNarinfo(body, storeDir, []string{key}); err == nil {
		t.Fatal("expected verification failure")
	}
}
