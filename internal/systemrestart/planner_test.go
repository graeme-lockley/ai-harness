package systemrestart

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

var fixedNow = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func sourceFixture(t *testing.T) (root, exe string) {
	t.Helper()
	root = t.TempDir()
	mustMkdir(t, filepath.Join(root, ".git"))
	mustWrite(t, filepath.Join(root, "scripts", "build.sh"), "#!/bin/sh\n")
	mustWrite(t, filepath.Join(root, "bin", "harness-ui"), "ui")
	exe = filepath.Join(root, "bin", "harness-server")
	return root, exe
}

func mustMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func mustWrite(t *testing.T, path, body string) {
	t.Helper()
	mustMkdir(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func healthyPlanDeps(alive bool) PlanDeps {
	return PlanDeps{
		Stat:  os.Stat,
		Alive: func(int) bool { return alive },
		Now:   func() time.Time { return fixedNow },
	}
}

func validPlanInput(root, exe string) PlanInput {
	return PlanInput{
		Executable: exe,
		Args:       []string{"--listen", "127.0.0.1:8741"},
		ServerPID:  111,
		Listen:     "127.0.0.1:8741",
		Handshake: Handshake{
			UIPID:  222,
			UIPort: 8742,
			UIAddr: "127.0.0.1:8741",
		},
		LogPath: filepath.Join(root, "logs", "restart.log"),
		Env:     []string{"PATH=/usr/bin"},
	}
}

func TestPlan_AcceptsSourceCheckout(t *testing.T) {
	root, exe := sourceFixture(t)
	spec, err := Plan(validPlanInput(root, exe), healthyPlanDeps(true))
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if spec.Root != root || spec.ServerExe != exe {
		t.Fatalf("spec root/exe = %q/%q, want %q/%q", spec.Root, spec.ServerExe, root, exe)
	}
	if spec.ServerPID != 111 || spec.UIPID != 222 || spec.UIPort != 8742 {
		t.Fatalf("spec identities = %+v", spec)
	}
	if spec.Listen != "127.0.0.1:8741" || spec.UIAddr != "127.0.0.1:8741" {
		t.Fatalf("spec addresses = %q/%q", spec.Listen, spec.UIAddr)
	}
	if !spec.CreatedAt.Equal(fixedNow) {
		t.Fatalf("CreatedAt = %v, want %v", spec.CreatedAt, fixedNow)
	}
	if spec.LogPath != filepath.Join(root, "logs", "restart.log") {
		t.Fatalf("LogPath = %q", spec.LogPath)
	}
	for _, addr := range []string{"localhost:8741", "[::1]:8741", "127.0.0.1:8741"} {
		in := validPlanInput(root, exe)
		in.Handshake.UIAddr = addr
		if _, err := Plan(in, healthyPlanDeps(true)); err != nil {
			t.Fatalf("loopback addr %q rejected: %v", addr, err)
		}
	}
	// A listen address without a host is still parsed as a host:port.
	in := validPlanInput(root, exe)
	in.Listen = ":8741"
	if _, err := Plan(in, healthyPlanDeps(true)); err != nil {
		t.Fatalf("wildcard listen rejected: %v", err)
	}
}

func TestPlan_PreservesServerArgs(t *testing.T) {
	root, exe := sourceFixture(t)
	in := validPlanInput(root, exe)
	in.Args = []string{"--flag", "value with space", "--listen=127.0.0.1:8741"}
	in.Env = []string{"PATH=/usr/bin", "HARNESS_DEBUG=1"}
	spec, err := Plan(in, healthyPlanDeps(true))
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if !reflect.DeepEqual(spec.ServerArgs, in.Args) {
		t.Fatalf("ServerArgs = %#v, want %#v", spec.ServerArgs, in.Args)
	}
	if !reflect.DeepEqual(spec.Env, in.Env) {
		t.Fatalf("Env = %#v, want %#v", spec.Env, in.Env)
	}
	in.Args[0] = "mutated"
	in.Env[0] = "mutated=1"
	if spec.ServerArgs[0] != "--flag" || spec.Env[0] != "PATH=/usr/bin" {
		t.Fatalf("spec aliases input slices: %#v / %#v", spec.ServerArgs, spec.Env)
	}
}

func TestPlan_RejectsNonSourceExecutable(t *testing.T) {
	root, _ := sourceFixture(t)
	for _, exe := range []string{
		filepath.Join(root, "bin", "other"),
		filepath.Join(root, "other", "harness-server"),
		filepath.Join(root, "harness-server"),
	} {
		_, err := Plan(validPlanInput(root, exe), healthyPlanDeps(true))
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("exe %q: err = %v, want ErrUnavailable", exe, err)
		}
	}
}

func TestPlan_RejectsMissingSourceFiles(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(t *testing.T, root string)
	}{
		{
			name: "missing .git",
			mutate: func(t *testing.T, root string) {
				if err := os.RemoveAll(filepath.Join(root, ".git")); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "missing build.sh",
			mutate: func(t *testing.T, root string) {
				if err := os.Remove(filepath.Join(root, "scripts", "build.sh")); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "missing harness-ui",
			mutate: func(t *testing.T, root string) {
				if err := os.Remove(filepath.Join(root, "bin", "harness-ui")); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "build.sh is a directory",
			mutate: func(t *testing.T, root string) {
				p := filepath.Join(root, "scripts", "build.sh")
				if err := os.Remove(p); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(p, 0o755); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "harness-ui is a directory",
			mutate: func(t *testing.T, root string) {
				p := filepath.Join(root, "bin", "harness-ui")
				if err := os.Remove(p); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(p, 0o755); err != nil {
					t.Fatal(err)
				}
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root, exe := sourceFixture(t)
			tc.mutate(t, root)
			_, err := Plan(validPlanInput(root, exe), healthyPlanDeps(true))
			if !errors.Is(err, ErrUnavailable) {
				t.Fatalf("err = %v, want ErrUnavailable", err)
			}
		})
	}
}

func TestPlan_RejectsBadHandshake(t *testing.T) {
	root, exe := sourceFixture(t)
	tests := []struct {
		name   string
		mutate func(*PlanInput)
	}{
		{"server pid zero", func(in *PlanInput) { in.ServerPID = 0 }},
		{"ui pid zero", func(in *PlanInput) { in.Handshake.UIPID = 0 }},
		{"ui pid same as server", func(in *PlanInput) { in.Handshake.UIPID = in.ServerPID }},
		{"ui port zero", func(in *PlanInput) { in.Handshake.UIPort = 0 }},
		{"ui port too high", func(in *PlanInput) { in.Handshake.UIPort = 65536 }},
		{"ui addr malformed", func(in *PlanInput) { in.Handshake.UIAddr = "127.0.0.1" }},
		{"ui addr non-loopback", func(in *PlanInput) { in.Handshake.UIAddr = "10.0.0.1:8741" }},
		{"ui addr bad host port", func(in *PlanInput) { in.Handshake.UIAddr = "127.0.0.1:notaport" }},
		{"ui addr ephemeral port", func(in *PlanInput) { in.Handshake.UIAddr = "127.0.0.1:0" }},
		{"ui addr port out of range", func(in *PlanInput) { in.Handshake.UIAddr = "127.0.0.1:70000" }},
		{"listen malformed", func(in *PlanInput) { in.Listen = "127.0.0.1" }},
		{"listen bad port", func(in *PlanInput) { in.Listen = "127.0.0.1:nope" }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := validPlanInput(root, exe)
			tc.mutate(&in)
			_, err := Plan(in, healthyPlanDeps(true))
			if !errors.Is(err, ErrUnavailable) {
				t.Fatalf("err = %v, want ErrUnavailable", err)
			}
		})
	}
}

func TestPlan_RejectsDeadUIPID(t *testing.T) {
	root, exe := sourceFixture(t)
	_, err := Plan(validPlanInput(root, exe), healthyPlanDeps(false))
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
}

func TestPlan_RejectsEphemeralListener(t *testing.T) {
	root, exe := sourceFixture(t)
	in := validPlanInput(root, exe)
	in.Listen = "127.0.0.1:0"
	_, err := Plan(in, healthyPlanDeps(true))
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
}

func TestPlan_RejectsWhenStatFails(t *testing.T) {
	root, exe := sourceFixture(t)
	deps := healthyPlanDeps(true)
	deps.Stat = func(string) (os.FileInfo, error) { return nil, os.ErrPermission }
	_, err := Plan(validPlanInput(root, exe), deps)
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
}
