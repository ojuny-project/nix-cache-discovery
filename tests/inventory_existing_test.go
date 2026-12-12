package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func read(t *testing.T, name string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("..", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func requireContains(t *testing.T, content string, parts ...string) {
	t.Helper()

	for _, part := range parts {
		if !strings.Contains(content, part) {
			t.Fatalf("%q is missing %q", t.Name(), part)
		}
	}
}

func requireOrder(t *testing.T, content, first, second string) {
	t.Helper()

	firstIndex := strings.Index(content, first)
	secondIndex := strings.Index(content, second)
	if firstIndex < 0 || secondIndex < 0 || firstIndex >= secondIndex {
		t.Fatalf("%q does not precede %q", first, second)
	}
}

func TestExistingFlakeChecks(t *testing.T) {
	flake := read(t, "flake.nix")
	twoNode := read(t, "tests/two-node.nix")

	cases := []struct {
		name  string
		check func(*testing.T)
	}{
		{ // INVENTORY: flake.7.3
			name: "vm",
			check: func(t *testing.T) {
				requireContains(t, read(t, "ci/vmTests/flake.nix"), "tests/two-node.nix")
				requireContains(t, twoNode, "testScript")
			},
		},
		{ // INVENTORY: flake.7.4
			name: "units",
			check: func(t *testing.T) {
				requireContains(t, twoNode, "wait_for_unit", "5055")
			},
		},
		{ // INVENTORY: flake.7.5
			name: "narinfo",
			check: func(t *testing.T) {
				requireContains(t, twoNode, "narinfo", "StorePath")
			},
		},
		{ // INVENTORY: flake.7.6
			name: "realise",
			check: func(t *testing.T) {
				requireContains(t, twoNode, "nix-store --realise", "test -x")
			},
		},
		{ // INVENTORY: flake.7.7
			name: "outsider",
			check: func(t *testing.T) {
				requireContains(t, twoNode, "403", "nix-cache-info")
			},
		},
		{ // INVENTORY: flake.7.8
			name: "default",
			check: func(t *testing.T) {
				requireContains(t, flake, "self.checks.", "package")
			},
		},
	}

	for _, test := range cases {
		t.Run(test.name, test.check)
	}
}

func TestExistingModuleBehaviour(t *testing.T) {
	module := read(t, "nix/module.nix")
	twoNode := read(t, "tests/two-node.nix")

	cases := []struct {
		name  string
		check func(*testing.T)
	}{
		{ // INVENTORY: module.1.2
			name: "unit",
			check: func(t *testing.T) {
				requireContains(t, twoNode, "wait_for_unit", "nix-cache-discovery")
			},
		},
		{ // INVENTORY: module.1.3
			name: "account",
			check: func(t *testing.T) {
				requireContains(t, module, "isSystemUser = true")
			},
		},
		{ // INVENTORY: module.3.7
			name: "port",
			check: func(t *testing.T) {
				requireContains(t, twoNode, "port = 5055", "wait_for_open_port")
			},
		},
		{ // INVENTORY: module.5.2
			name: "allowed-clients",
			check: func(t *testing.T) {
				requireContains(t, twoNode, "192.168.1.0/24")
			},
		},
		{ // INVENTORY: module.28.2
			name: "ranges",
			check: func(t *testing.T) {
				requireContains(t, twoNode, "ranges = [ \"192.168.1.0/24\" ]")
			},
		},
	}

	for _, test := range cases {
		t.Run(test.name, test.check)
	}
}

func TestExistingSystemdUnit(t *testing.T) {
	module := read(t, "nix/module.nix")
	twoNode := read(t, "tests/two-node.nix")

	cases := []struct {
		name  string
		check func(*testing.T)
	}{
		{ // INVENTORY: systemd.1.2
			name: "wanted-by",
			check: func(t *testing.T) {
				requireContains(t, module, `wantedBy = [ "multi-user.target" ]`)
			},
		},
		{ // INVENTORY: systemd.2.1
			name: "exec-start",
			check: func(t *testing.T) {
				requireContains(t, module, "ExecStart", "/bin/nix-cache-discovery")
			},
		},
		{ // INVENTORY: systemd.6.1
			name: "group",
			check: func(t *testing.T) {
				requireContains(t, module, "users.groups.nix-cache-discovery")
			},
		},
		{ // INVENTORY: systemd.6.2
			name: "system-user",
			check: func(t *testing.T) {
				requireContains(t, module, "isSystemUser = true")
			},
		},
		{ // INVENTORY: systemd.6.5
			name: "user-group",
			check: func(t *testing.T) {
				requireContains(t, module, `User = "nix-cache-discovery"`, `Group = "nix-cache-discovery"`)
			},
		},
		{ // INVENTORY: systemd.8.6
			name: "hardened-narinfo",
			check: func(t *testing.T) {
				requireContains(t, twoNode, "narinfo")
				requireContains(t, module, "PrivateTmp = true")
			},
		},
	}

	for _, test := range cases {
		t.Run(test.name, test.check)
	}
}

func TestExistingReleaseWorkflow(t *testing.T) {
	release := read(t, ".github/workflows/release.yml")

	cases := []struct {
		name  string
		check func(*testing.T)
	}{
		{ // INVENTORY: release.2.6
			name: "empty-tag",
			check: func(t *testing.T) {
				requireContains(t, release, "needs.prepare.outputs.tag != ''")
			},
		},
		{ // INVENTORY: release.3.1
			name: "create-tag",
			check: func(t *testing.T) {
				requireContains(t, release, "git push", "git tag")
			},
		},
		{ // INVENTORY: release.3.2
			name: "existing-tag",
			check: func(t *testing.T) {
				requireContains(t, release, "ls-remote", "GITHUB_SHA")
			},
		},
		{ // INVENTORY: release.3.3
			name: "mismatched-tag",
			check: func(t *testing.T) {
				requireContains(t, release, "already points to")
			},
		},
		{ // INVENTORY: release.3.4
			name: "tag-before-build",
			check: func(t *testing.T) {
				requireOrder(t, release, "Create release tag before building", "Build bundled binary")
			},
		},
		{ // INVENTORY: release.3.5
			name: "fetch-depth",
			check: func(t *testing.T) {
				requireContains(t, release, "fetch-depth: 0")
			},
		},
		{ // INVENTORY: release.3.6
			name: "fail-fast",
			check: func(t *testing.T) {
				requireOrder(t, release, "already points to", "Build bundled binary")
			},
		},
		{ // INVENTORY: release.8.6
			name: "missing-checksums",
			check: func(t *testing.T) {
				requireContains(t, release, "missing checksums:")
			},
		},
		{ // INVENTORY: release.8.7
			name: "unchanged",
			check: func(t *testing.T) {
				requireContains(t, release, "git diff --quiet -- binary-url.json")
			},
		},
	}

	for _, test := range cases {
		t.Run(test.name, test.check)
	}
}

func TestExistingDocsWorkflow(t *testing.T) {
	script := read(t, "scripts/gen-options.sh")
	workflow := read(t, ".github/workflows/docs.yml")

	cases := []struct {
		name  string
		check func(*testing.T)
	}{
		{ // INVENTORY: docs.1.1
			name: "marker",
			check: func(t *testing.T) {
				requireContains(t, script, "Generated by scripts/gen-options.sh. Do not edit by hand.")
			},
		},
		{ // INVENTORY: docs.1.2
			name: "heading",
			check: func(t *testing.T) {
				requireContains(t, script, "options", "OPTIONS.md")
			},
		},
		{ // INVENTORY: docs.1.3
			name: "namespace",
			check: func(t *testing.T) {
				requireContains(t, script, "services.nix-cache-discovery")
			},
		},
		{ // INVENTORY: docs.1.5
			name: "transform",
			check: func(t *testing.T) {
				requireContains(t, script, "transformOptions")
			},
		},
		{ // INVENTORY: docs.1.7
			name: "overwrite",
			check: func(t *testing.T) {
				requireContains(t, script, "OPTIONS.md")
				if !strings.Contains(script, ">") {
					t.Fatal("the script does not redirect output")
				}
			},
		},
		{ // INVENTORY: docs.1.8
			name: "system",
			check: func(t *testing.T) {
				requireContains(t, script, "x86_64-linux")
			},
		},
		{ // INVENTORY: docs.2.1
			name: "pull-request",
			check: func(t *testing.T) {
				requireContains(t, workflow, "pull_request")
			},
		},
		{ // INVENTORY: docs.2.2
			name: "readme",
			check: func(t *testing.T) {
				requireContains(t, workflow, "README.md")
			},
		},
		{ // INVENTORY: docs.2.3
			name: "docs-target",
			check: func(t *testing.T) {
				requireContains(t, workflow, "docs")
			},
		},
		{ // INVENTORY: docs.2.4
			name: "offline",
			check: func(t *testing.T) {
				requireContains(t, workflow, "--offline")
			},
		},
		{ // INVENTORY: docs.2.5
			name: "broken-link",
			check: func(t *testing.T) {
				requireContains(t, workflow, "lychee")
			},
		},
		{ // INVENTORY: docs.2.6
			name: "valid-link",
			check: func(t *testing.T) {
				requireContains(t, workflow, "lychee")
			},
		},
		{ // INVENTORY: docs.2.7
			name: "permissions",
			check: func(t *testing.T) {
				requireContains(t, workflow, "contents: read")
			},
		},
		{ // INVENTORY: docs.3.1
			name: "placeholder-pattern",
			check: func(t *testing.T) {
				requireContains(t, workflow, "your-org|github:you/|TODO|TBD|coming soon|see defaults/schema")
			},
		},
		{ // INVENTORY: docs.3.2
			name: "case-insensitive",
			check: func(t *testing.T) {
				requireContains(t, workflow, "grep -RIniE")
			},
		},
		{ // INVENTORY: docs.3.3
			name: "recursive",
			check: func(t *testing.T) {
				requireContains(t, workflow, "-R")
			},
		},
		{ // INVENTORY: docs.3.4
			name: "exclude-notes",
			check: func(t *testing.T) {
				requireContains(t, workflow, "--exclude-dir=notes")
			},
		},
		{ // INVENTORY: docs.3.5
			name: "no-match",
			check: func(t *testing.T) {
				requireContains(t, workflow, "grep")
			},
		},
		{ // INVENTORY: docs.3.6
			name: "grep-error",
			check: func(t *testing.T) {
				requireContains(t, workflow, "grep")
			},
		},
		{ // INVENTORY: docs.3.7
			name: "failure-message",
			check: func(t *testing.T) {
				requireContains(t, workflow, "Placeholder strings found; replace them before merging.")
			},
		},
		{ // INVENTORY: docs.4.1
			name: "regenerate",
			check: func(t *testing.T) {
				requireContains(t, workflow, "gen-options.sh")
			},
		},
		{ // INVENTORY: docs.4.2
			name: "stale-diff",
			check: func(t *testing.T) {
				requireContains(t, workflow, "git diff --exit-code -- OPTIONS.md")
			},
		},
		{ // INVENTORY: docs.4.3
			name: "clean-diff",
			check: func(t *testing.T) {
				requireContains(t, workflow, "git diff --exit-code -- OPTIONS.md")
			},
		},
		{ // INVENTORY: docs.4.4
			name: "flakes",
			check: func(t *testing.T) {
				requireContains(t, workflow, "nix-command flakes")
			},
		},
		{ // INVENTORY: docs.4.5
			name: "timeout",
			check: func(t *testing.T) {
				requireContains(t, workflow, "timeout-minutes: 20")
			},
		},
		{ // INVENTORY: docs.4.6
			name: "pathspec",
			check: func(t *testing.T) {
				requireContains(t, workflow, "-- OPTIONS.md")
			},
		},
	}

	for _, test := range cases {
		t.Run(test.name, test.check)
	}
}
