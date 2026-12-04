package store

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func stage5Init(t *testing.T) {
	t.Helper()

	if err := Init(""); err != nil {
		t.Fatal(err)
	}
}

func stage5StorePath(t *testing.T) string {
	t.Helper()

	if path := os.Getenv("NCD_STORE_PATH"); path != "" {
		return path
	}

	file := filepath.Join(t.TempDir(), "store-file")
	if err := os.WriteFile(file, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	output, err := exec.Command("nix-store", "--add", file).Output()
	if err != nil {
		t.Fatalf("nix-store --add: %v", err)
	}
	return strings.TrimSpace(string(output))
}

func stage5HashPart(path string) string {
	return filepath.Base(path)[:32]
}

// INVENTORY: store.1.2
func TestStage5_store_1_2(t *testing.T) {
	if os.Getenv("NCD_INVALID_STORE_CHILD") == "1" {
		err := Init("not-a-store")
		if err == nil || !strings.Contains(err.Error(), "not-a-store") {
			t.Fatalf("error = %v", err)
		}
		return
	}

	command := exec.Command(os.Args[0], "-test.run=^TestStage5_store_1_2$", "-test.count=1")
	command.Env = append(os.Environ(), "NCD_INVALID_STORE_CHILD=1")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("child failed: %v\n%s", err, output)
	}
}

// INVENTORY: store.1.1
func TestStage5_store_1_1(t *testing.T) {
	if err := Init(""); err != nil {
		t.Fatal(err)
	}
	dir, err := StoreDir()
	if err != nil {
		t.Fatal(err)
	}
	if dir != "/nix/store" {
		t.Fatalf("StoreDir = %q", dir)
	}
}

// INVENTORY: store.1.3
func TestStage5_store_1_3(t *testing.T) {
	stage5Init(t)
	path := stage5StorePath(t)
	found, err := QueryPathFromHashPart(stage5HashPart(path))
	if err != nil {
		t.Fatal(err)
	}
	if found != path {
		t.Fatalf("path = %q, want %q", found, path)
	}
}

// INVENTORY: store.1.4
func TestStage5_store_1_4(t *testing.T) {
	stage5Init(t)
	_, err := QueryPathFromHashPart("00000000000000000000000000000000")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("error = %v", err)
	}
}

// INVENTORY: store.1.5
func TestStage5_store_1_5(t *testing.T) {
	stage5Init(t)
	path := stage5StorePath(t)

	stream, err := DumpPath(stage5HashPart(path))
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(stream.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 {
		t.Fatal("the nar stream was empty")
	}
	stream.Close()
	if err := stream.Wait(); err != nil {
		t.Fatal(err)
	}

	unknown, err := DumpPath("00000000000000000000000000000000")
	if err != nil {
		t.Fatal(err)
	}
	unknown.Close()
	if err := unknown.Wait(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("error = %v", err)
	}
}

// INVENTORY: store.1.6
func TestStage5_store_1_6(t *testing.T) {
	stage5Init(t)

	expr := `derivation { name = "ncd-log-fixture"; system = builtins.currentSystem; builder = "/bin/sh"; args = [ "-c" "echo ncd-log-fixture; exit 1" ]; }`
	drv, err := exec.Command("nix", "eval", "--raw", "--impure", "--expr", "("+expr+").drvPath").Output()
	if err != nil {
		t.Fatalf("nix eval: %v", err)
	}
	drvPath := strings.TrimSpace(string(drv))
	exec.Command("nix-store", "--realise", drvPath, "--option", "sandbox", "false").Run()

	log, err := DumpLog(filepath.Base(drvPath))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "ncd-log-fixture") {
		t.Fatalf("log = %q", log)
	}

	if _, err := DumpLog("00000000000000000000000000000000-does-not-exist"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("error = %v", err)
	}
}

// INVENTORY: store.1.7
func TestStage5_store_1_7(t *testing.T) {
	stage5Init(t)

	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	secret := "cache.example-1:" + base64.StdEncoding.EncodeToString(private)

	first, err := Sign(secret, "message")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(first, "cache.example-1:") {
		t.Fatalf("signature = %q", first)
	}

	second, err := Sign(secret, "another message")
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("different messages produced the same signature")
	}

	if _, err := Sign("bad", "message"); err == nil {
		t.Fatal("a malformed key was accepted")
	}
}
