package tests

import (
	"strings"
	"testing"
)

// INVENTORY: flake.1.1
func TestStage5_flake_1_1(t *testing.T) {
	flake := read(t, "flake.nix")
	packageFile := read(t, "nix/package.nix")
	requireContains(t, flake, "packages = forEachSystem", "default = pkgs.callPackage ./nix/package.nix", "nix-cache-discovery = default")
	requireContains(t, packageFile, "pname = \"nix-cache-discovery\"", "mainProgram = \"nix-cache-discovery\"")
}

// INVENTORY: flake.1.4
func TestStage5_flake_1_4(t *testing.T) {
	flake := read(t, "flake.nix")
	requireContains(t, flake, "\"aarch64-linux\"", "forEachSystem")
}

// INVENTORY: flake.2.1
func TestStage5_flake_2_1(t *testing.T) {
	flake := read(t, "flake.nix")
	binary := read(t, "nix/binary.nix")
	requireContains(t, flake, "nix-cache-discovery-binary = mkBinary", "binaryInfo.system")
	requireContains(t, binary, "pname = name", "out/bin/${program}")
}

// INVENTORY: flake.4.1
func TestStage5_flake_4_1(t *testing.T) {
	requireContains(t, read(t, "flake.nix"), "ci = {", "exec nix flake check")
}

// INVENTORY: flake.5.5
func TestStage5_flake_5_5(t *testing.T) {
	requireContains(t, read(t, "nix/devshell.nix"), "go")
}

// INVENTORY: flake.5.6
func TestStage5_flake_5_6(t *testing.T) {
	requireContains(t, read(t, "nix/devshell.nix"), "nix")
}

// INVENTORY: flake.7.1
func TestStage5_flake_7_1(t *testing.T) {
	flake := read(t, "flake.nix")
	requireContains(t, flake, "checks = forEachSystem", "package = self.packages", "vm = import ./tests/two-node.nix", "default = pkgs.runCommand")
}

// INVENTORY: flake.11.1
func TestStage5_flake_11_1(t *testing.T) {
	packageFile := read(t, "nix/package.nix")
	native := read(t, "internal/store/nix.cpp")
	requireContains(t, packageFile, "CGO_ENABLED = \"1\"", "CXXFLAGS = \"-std=c++23\"")
	if !strings.Contains(native, "#include <nix/store/store-api.hh>") {
		t.Fatal("the cgo shim does not include the libstore headers")
	}
}
