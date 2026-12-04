package server

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/den/nix-cache-discovery/internal/store"
)

func stage5NarinfoInfo() store.PathInfo {
	return store.PathInfo{
		StorePath:  "/nix/store/" + stage5Hash + "-hello",
		NarHash:    "sha256:1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf",
		NarSize:    1234,
		References: []string{"/nix/store/" + stage5Hash + "-glibc", "/nix/store/" + stage5Hash + "-bash"},
		Deriver:    "/nix/store/" + stage5Hash + "-hello.drv",
		Signatures: []string{"test-1:AAAA"},
	}
}

func stage5Render(t *testing.T, info store.PathInfo, secret string) string {
	t.Helper()

	server := stage5Server(t, Options{StoreDir: "/nix/store", SecretKey: secret})
	body, err := server.renderNarinfo(info)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// INVENTORY: narinfo.1.1
func TestStage5_narinfo_1_1(t *testing.T) {
	body := stage5Render(t, stage5NarinfoInfo(), "")
	order := []string{"StorePath:", "URL:", "Compression:", "NarHash:", "NarSize:", "References:", "Deriver:", "Sig:"}
	position := 0
	for _, field := range order {
		index := strings.Index(body[position:], field)
		if index < 0 {
			t.Fatalf("field %s is out of order or missing in %q", field, body)
		}
		position += index
	}
}

// INVENTORY: narinfo.1.2
func TestStage5_narinfo_1_2(t *testing.T) {
	if !strings.Contains(stage5Render(t, stage5NarinfoInfo(), ""), "Compression: none\n") {
		t.Fatal("Compression is not none")
	}
}

// INVENTORY: narinfo.1.3
func TestStage5_narinfo_1_3(t *testing.T) {
	if !strings.Contains(stage5Render(t, stage5NarinfoInfo(), ""), "NarSize: 1234\n") {
		t.Fatal("NarSize is not decimal")
	}
}

// INVENTORY: narinfo.1.4
func TestStage5_narinfo_1_4(t *testing.T) {
	info := stage5NarinfoInfo()
	info.References = nil
	if strings.Contains(stage5Render(t, info, ""), "References:") {
		t.Fatal("References was rendered with no references")
	}
}

// INVENTORY: narinfo.1.5
func TestStage5_narinfo_1_5(t *testing.T) {
	info := stage5NarinfoInfo()
	info.Deriver = ""
	if strings.Contains(stage5Render(t, info, ""), "Deriver:") {
		t.Fatal("Deriver was rendered with no deriver")
	}
}

// INVENTORY: narinfo.1.6
func TestStage5_narinfo_1_6(t *testing.T) {
	if !strings.Contains(stage5Render(t, stage5NarinfoInfo(), ""), "StorePath: /nix/store/"+stage5Hash+"-hello\n") {
		t.Fatal("StorePath is not the absolute store path")
	}
}

// INVENTORY: narinfo.1.7
func TestStage5_narinfo_1_7(t *testing.T) {
	body := stage5Render(t, stage5NarinfoInfo(), "")
	if strings.HasSuffix(body, "\n\n") {
		t.Fatalf("blank line at the end: %q", body)
	}
	for _, line := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
		if line == "" {
			t.Fatal("blank line in the body")
		}
	}
}

// INVENTORY: narinfo.2.1
func TestStage5_narinfo_2_1(t *testing.T) {
	narHash := strings.TrimPrefix(stage5NarinfoInfo().NarHash, "sha256:")
	want := "URL: nar/" + stage5Hash + "-" + narHash + ".nar\n"
	if !strings.Contains(stage5Render(t, stage5NarinfoInfo(), ""), want) {
		t.Fatal("URL format is wrong")
	}
}

// INVENTORY: narinfo.2.2
func TestStage5_narinfo_2_2(t *testing.T) {
	body := stage5Render(t, stage5NarinfoInfo(), "")
	urlLine := ""
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "URL: ") {
			urlLine = line
		}
	}
	if strings.Contains(urlLine, "sha256:") {
		t.Fatalf("URL keeps the hash prefix: %q", urlLine)
	}
}

// INVENTORY: narinfo.2.3
func TestStage5_narinfo_2_3(t *testing.T) {
	body := stage5Render(t, stage5NarinfoInfo(), "")
	if !strings.Contains(body, "Compression: none\n") || !strings.Contains(body, ".nar\n") {
		t.Fatalf("body = %q", body)
	}
}

// INVENTORY: narinfo.2.4
func TestStage5_narinfo_2_4(t *testing.T) {
	if !strings.Contains(stage5Render(t, stage5NarinfoInfo(), ""), "nar/"+stage5Hash+"-") {
		t.Fatal("URL hash part does not match the store path")
	}
}

// INVENTORY: narinfo.2.5
func TestStage5_narinfo_2_5(t *testing.T) {
	if !strings.Contains(stage5Render(t, stage5NarinfoInfo(), ""), "NarHash: sha256:") {
		t.Fatal("NarHash lost the sha256: prefix")
	}
}

// INVENTORY: narinfo.2.6
func TestStage5_narinfo_2_6(t *testing.T) {
	for _, line := range strings.Split(stage5Render(t, stage5NarinfoInfo(), ""), "\n") {
		if strings.HasPrefix(line, "URL: ") && strings.Contains(line, "?") {
			t.Fatalf("URL has a query string: %q", line)
		}
	}
}

// INVENTORY: narinfo.3.1
func TestStage5_narinfo_3_1(t *testing.T) {
	body := stage5Render(t, stage5NarinfoInfo(), "")
	if !strings.Contains(body, "References: "+stage5Hash+"-glibc "+stage5Hash+"-bash\n") {
		t.Fatalf("body = %q", body)
	}
}

// INVENTORY: narinfo.3.2
func TestStage5_narinfo_3_2(t *testing.T) {
	body := stage5Render(t, stage5NarinfoInfo(), "")
	if !strings.Contains(body, stage5Hash+"-glibc "+stage5Hash+"-bash") || strings.Contains(body, "  ") {
		t.Fatalf("body = %q", body)
	}
}

// INVENTORY: narinfo.3.3
func TestStage5_narinfo_3_3(t *testing.T) {
	if !strings.Contains(stage5Render(t, stage5NarinfoInfo(), ""), "Deriver: "+stage5Hash+"-hello.drv\n") {
		t.Fatal("Deriver is not a basename")
	}
}

// INVENTORY: narinfo.3.4
func TestStage5_narinfo_3_4(t *testing.T) {
	info := stage5NarinfoInfo()
	info.References = []string{"/other/place"}
	if !strings.Contains(stage5Render(t, info, ""), "References: /other/place\n") {
		t.Fatal("a path outside the store dir was rewritten")
	}
}

// INVENTORY: narinfo.3.5
func TestStage5_narinfo_3_5(t *testing.T) {
	body := stage5Render(t, stage5NarinfoInfo(), "")
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "References:") && strings.HasSuffix(line, " ") {
			t.Fatal("References line has a trailing space")
		}
	}
}

// INVENTORY: narinfo.3.6
func TestStage5_narinfo_3_6(t *testing.T) {
	info := stage5NarinfoInfo()
	info.References = []string{"/nix/store"}
	if !strings.Contains(stage5Render(t, info, ""), "References: /nix/store\n") {
		t.Fatal("the store dir itself was rewritten")
	}
}

func stage5Signer(t *testing.T) string {
	t.Helper()

	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	original := signStore
	t.Cleanup(func() { signStore = original })
	signStore = func(_ string, message string) (string, error) {
		signature := ed25519.Sign(private, []byte(message))
		return "test-1:" + base64.StdEncoding.EncodeToString(signature), nil
	}
	return "test-1:" + base64.StdEncoding.EncodeToString(public)
}

// INVENTORY: narinfo.4.1
func TestStage5_narinfo_4_1(t *testing.T) {
	stage5Signer(t)
	body := stage5Render(t, stage5NarinfoInfo(), "test-1:secret")
	if count := strings.Count(body, "Sig: "); count != 1 {
		t.Fatalf("signature count = %d: %q", count, body)
	}
}

// INVENTORY: narinfo.4.2
func TestStage5_narinfo_4_2(t *testing.T) {
	var message string
	original := signStore
	t.Cleanup(func() { signStore = original })
	signStore = func(_ string, signed string) (string, error) {
		message = signed
		return "test-1:AAAA", nil
	}
	info := stage5NarinfoInfo()
	stage5Render(t, info, "test-1:secret")
	want := "1;/nix/store/" + stage5Hash + "-hello;sha256:1y1zn2h9pza8ha96l3xrvqananbqxcgw8iirgxixmmzwd8brlhrf;1234;/nix/store/" + stage5Hash + "-glibc,/nix/store/" + stage5Hash + "-bash"
	if message != want {
		t.Fatalf("fingerprint = %q, want %q", message, want)
	}
}

// INVENTORY: narinfo.4.3
func TestStage5_narinfo_4_3(t *testing.T) {
	var message string
	original := signStore
	t.Cleanup(func() { signStore = original })
	signStore = func(_ string, signed string) (string, error) {
		message = signed
		return "test-1:AAAA", nil
	}
	stage5Render(t, stage5NarinfoInfo(), "test-1:secret")
	if !strings.Contains(message, "/nix/store/"+stage5Hash+"-glibc,/nix/store/"+stage5Hash+"-bash") {
		t.Fatalf("message = %q", message)
	}
}

// INVENTORY: narinfo.4.4
func TestStage5_narinfo_4_4(t *testing.T) {
	original := signStore
	t.Cleanup(func() { signStore = original })
	signStore = func(string, string) (string, error) { return "", errors.New("cannot sign") }
	stage5StubPathInfo(t, stage5FixtureInfo())
	response := stage5Request(t, stage5Server(t, Options{SecretKey: "test-1:secret"}), "GET", "/"+stage5Hash+".narinfo")
	if response.Code != 500 {
		t.Fatalf("status = %d", response.Code)
	}
}

// INVENTORY: narinfo.4.5
func TestStage5_narinfo_4_5(t *testing.T) {
	stage5Signer(t)
	body := stage5Render(t, stage5NarinfoInfo(), "test-1:secret")
	if strings.Contains(body, "Sig: test-1:AAAA") {
		t.Fatalf("a stored signature was copied while signing: %q", body)
	}
}

// INVENTORY: narinfo.4.6
func TestStage5_narinfo_4_6(t *testing.T) {
	trusted := stage5Signer(t)
	body := stage5Render(t, stage5NarinfoInfo(), "test-1:secret")
	if err := verifySignatureForTest(t, body, trusted); err != nil {
		t.Fatal(err)
	}
}

func verifySignatureForTest(t *testing.T, body, trustedKey string) error {
	t.Helper()

	var signature string
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "Sig: ") {
			signature = strings.TrimPrefix(line, "Sig: ")
		}
	}
	_, encoded, ok := strings.Cut(signature, ":")
	if !ok {
		return errors.New("no signature")
	}
	_, publicText, ok := strings.Cut(trustedKey, ":")
	if !ok {
		return errors.New("no public key")
	}
	public, err := base64.StdEncoding.DecodeString(publicText)
	if err != nil {
		return err
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return err
	}
	info := stage5NarinfoInfo()
	if !ed25519.Verify(public, []byte(fingerprint(info)), raw) {
		return errors.New("signature does not verify")
	}
	return nil
}

// INVENTORY: narinfo.5.1
func TestStage5_narinfo_5_1(t *testing.T) {
	info := stage5NarinfoInfo()
	info.Signatures = []string{"test-1:AAAA", "test-2:BBBB"}
	body := stage5Render(t, info, "")
	if !strings.Contains(body, "Sig: test-1:AAAA\nSig: test-2:BBBB\n") {
		t.Fatalf("body = %q", body)
	}
}

// INVENTORY: narinfo.5.2
func TestStage5_narinfo_5_2(t *testing.T) {
	info := stage5NarinfoInfo()
	info.Signatures = []string{"test-2:BBBB", "test-1:AAAA"}
	body := stage5Render(t, info, "")
	if strings.Index(body, "test-2:BBBB") > strings.Index(body, "test-1:AAAA") {
		t.Fatalf("stored signature order changed: %q", body)
	}
}

// INVENTORY: narinfo.5.3
func TestStage5_narinfo_5_3(t *testing.T) {
	info := stage5NarinfoInfo()
	info.Signatures = nil
	if strings.Contains(stage5Render(t, info, ""), "Sig:") {
		t.Fatal("a Sig line was rendered without signatures")
	}
}

// INVENTORY: narinfo.5.4
func TestStage5_narinfo_5_4(t *testing.T) {
	info := stage5NarinfoInfo()
	info.Signatures = []string{"cache-1:existing"}
	if !strings.Contains(stage5Render(t, info, ""), "Sig: cache-1:existing\n") {
		t.Fatal("a passthrough signature was modified")
	}
}

// INVENTORY: narinfo.5.5
func TestStage5_narinfo_5_5(t *testing.T) {
	stage5Signer(t)
	info := stage5NarinfoInfo()
	info.Signatures = []string{"old-1:AAAA"}
	body := stage5Render(t, info, "test-1:secret")
	if strings.Contains(body, "old-1:AAAA") || !strings.Contains(body, "Sig: test-1:") {
		t.Fatalf("body = %q", body)
	}
}

// INVENTORY: narinfo.6.1
func TestStage5_narinfo_6_1(t *testing.T) {
	if !strings.HasPrefix(fingerprint(stage5NarinfoInfo()), "1;") {
		t.Fatal("fingerprint does not begin with 1;")
	}
}

// INVENTORY: narinfo.6.2
func TestStage5_narinfo_6_2(t *testing.T) {
	if !strings.Contains(fingerprint(stage5NarinfoInfo()), "; /nix/store/"+stage5Hash+"-hello;") && !strings.Contains(fingerprint(stage5NarinfoInfo()), "1;/nix/store/"+stage5Hash+"-hello;") {
		t.Fatal("store path is not absolute in the fingerprint")
	}
}

// INVENTORY: narinfo.6.3
func TestStage5_narinfo_6_3(t *testing.T) {
	if !strings.Contains(fingerprint(stage5NarinfoInfo()), ";1234;") {
		t.Fatal("NarSize is not decimal in the fingerprint")
	}
}

// INVENTORY: narinfo.6.4
func TestStage5_narinfo_6_4(t *testing.T) {
	value := fingerprint(stage5NarinfoInfo())
	if !strings.Contains(value, "/nix/store/"+stage5Hash+"-glibc,/nix/store/"+stage5Hash+"-bash") {
		t.Fatalf("fingerprint = %q", value)
	}
}

// INVENTORY: narinfo.6.5
func TestStage5_narinfo_6_5(t *testing.T) {
	info := stage5NarinfoInfo()
	info.References = nil
	value := fingerprint(info)
	if strings.HasSuffix(value, ",") || !strings.HasSuffix(value, ";") {
		t.Fatalf("fingerprint = %q", value)
	}
}

// INVENTORY: narinfo.6.6
func TestStage5_narinfo_6_6(t *testing.T) {
	info := stage5NarinfoInfo()
	value := fingerprint(info)
	first := strings.Index(value, "-glibc")
	second := strings.Index(value, "-bash")
	if first < 0 || second < 0 || first > second {
		t.Fatalf("reference order changed: %q", value)
	}
}

// INVENTORY: narinfo.7.1
func TestStage5_narinfo_7_1(t *testing.T) {
	if got := hashPartOfStorePath("/nix/store/" + stage5Hash + "-hello"); got != stage5Hash {
		t.Fatalf("hash = %q", got)
	}
}

// INVENTORY: narinfo.7.2
func TestStage5_narinfo_7_2(t *testing.T) {
	if got := hashPartOfStorePath("/nix/store/short"); got != "" {
		t.Fatalf("hash = %q", got)
	}
}

// INVENTORY: narinfo.7.3
func TestStage5_narinfo_7_3(t *testing.T) {
	if got := hashPartOfStorePath("/prefix/" + stage5Hash + "-hello"); got != stage5Hash {
		t.Fatalf("hash = %q", got)
	}
}

// INVENTORY: narinfo.7.4
func TestStage5_narinfo_7_4(t *testing.T) {
	hash := "0123456789abcdefghijklmnopqrstuv"
	if got := hashPartOfStorePath("/nix/store/" + hash + "-hello"); got != "" {
		t.Fatalf("hash = %q", got)
	}
}

// INVENTORY: narinfo.7.5
func TestStage5_narinfo_7_5(t *testing.T) {
	hash := "0123456789abcdfghijklmnpqrsvwxyz"
	if got := hashPartOfStorePath("/nix/store/" + hash + "-hello"); got != hash {
		t.Fatalf("hash = %q", got)
	}
}

// INVENTORY: narinfo.7.6
func TestStage5_narinfo_7_6(t *testing.T) {
	hash := strings.ToUpper(stage5Hash)
	if got := hashPartOfStorePath("/nix/store/" + hash + "-hello"); got != "" {
		t.Fatalf("hash = %q", got)
	}
}

// INVENTORY: narinfo.7.7
func TestStage5_narinfo_7_7(t *testing.T) {
	if got := hashPartOfStorePath(stage5Hash + "-hello"); got != stage5Hash {
		t.Fatalf("hash = %q", got)
	}
}

// INVENTORY: narinfo.7.8
func TestStage5_narinfo_7_8(t *testing.T) {
	if got := hashPartOfStorePath("/nix/store/" + stage5Hash + "-hello"); len(got) != 32 {
		t.Fatalf("hash = %q", got)
	}
}
