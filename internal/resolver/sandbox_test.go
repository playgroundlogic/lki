package resolver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/playgroundlogic/lki/internal/spec"
)

// Tests for #12 (F-051): the execution sandbox.

func loadShippedSpec(t *testing.T, intent string) *spec.Spec {
	t.Helper()
	s, err := spec.LoadFile(filepath.Join("..", "..", "specs", "cli", intent, "v2.0.0.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPolicyFor(t *testing.T) {
	ws, tmp := t.TempDir(), t.TempDir()
	home, _ := os.UserHomeDir()

	w := PolicyFor(loadShippedSpec(t, "write_file"), ws, "/bin/sh", tmp)
	if !slices.Contains(w.WriteDirs, realPath(ws)) || !slices.Contains(w.WriteDirs, realPath(tmp)) || w.Network {
		t.Errorf("write_file policy = %+v", w)
	}
	r := PolicyFor(loadShippedSpec(t, "read_file"), ws, "/bin/cat", tmp)
	if slices.Contains(r.WriteDirs, realPath(ws)) || r.Network {
		t.Errorf("read_file may write the workspace or use the network: %+v", r)
	}
	if r.ReadDeny != realPath(home) || !slices.Contains(r.ReadAllow, realPath(ws)) ||
		!slices.Contains(r.ReadAllow, filepath.Join(realPath(home), ".gitconfig")) {
		t.Errorf("read_file read rules = %+v", r)
	}
	if c := PolicyFor(loadShippedSpec(t, "commit_changes"), ws, "/usr/bin/git", tmp); !slices.Contains(c.WriteDirs, realPath(ws)) {
		t.Errorf("commit_changes (a state mutation) can't write the repository: %+v", c)
	}
	if f := PolicyFor(loadShippedSpec(t, "fetch_url"), ws, "/usr/bin/curl", tmp); !f.Network {
		t.Errorf("fetch_url has no network: %+v", f)
	}
}

// sandboxedRun runs script under p in dir and reports success.
func sandboxedRun(t *testing.T, p SandboxPolicy, dir string, args ...string) (bool, string) {
	t.Helper()
	rc, why := sandboxCommand(&ResolvedCommand{Args: args, WorkingDir: dir, Env: DefaultEnv}, p)
	if rc == nil {
		t.Skipf("sandbox unavailable: %s", why)
	}
	res := Execute(context.Background(), rc, 30*time.Second)
	return res.Success(), string(res.Stdout) + string(res.Stderr)
}

func TestSandbox_Enforcement(t *testing.T) {
	root := t.TempDir()
	ws, out, home := filepath.Join(root, "ws"), filepath.Join(root, "out"), filepath.Join(root, "home")
	for _, d := range []string{ws, out, home} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(ws, "doc.txt"), []byte("workspace file\n"), 0o644)
	os.WriteFile(filepath.Join(home, "secret.txt"), []byte("ssh key\n"), 0o600)
	p := SandboxPolicy{
		WriteDirs: []string{realPath(ws)},
		ReadDeny:  realPath(home),
		ReadAllow: []string{realPath(ws)},
	}
	sh := "/bin/sh"

	if ok, msg := sandboxedRun(t, p, ws, sh, "-c", "echo x > in.txt && cat doc.txt"); !ok {
		t.Errorf("write and read inside the workspace failed: %s", msg)
	}
	if ok, _ := sandboxedRun(t, p, ws, sh, "-c", "echo x > "+filepath.Join(out, "f.txt")); ok {
		t.Error("wrote outside the workspace")
	}
	if _, err := os.Stat(filepath.Join(out, "f.txt")); err == nil {
		t.Error("file outside the workspace exists")
	}
	if ok, msg := sandboxedRun(t, p, ws, "/bin/cat", filepath.Join(home, "secret.txt")); ok || strings.Contains(msg, "ssh key") {
		t.Errorf("read under the denied home: ok=%v %q", ok, msg)
	}
	if ok, msg := sandboxedRun(t, p, ws, sh, "-c", "echo y > /dev/null"); !ok {
		t.Errorf("/dev/null not writable: %s", msg)
	}

	ro := p
	ro.WriteDirs = nil
	if ok, _ := sandboxedRun(t, ro, ws, sh, "-c", "echo x > in2.txt"); ok {
		t.Error("a read-only policy wrote the workspace")
	}
}

func TestSandbox_Network(t *testing.T) {
	curl, err := exec.LookPath("curl")
	if err != nil {
		t.Skip("curl not installed")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("pong")) }))
	defer srv.Close()
	dir := t.TempDir()

	denied := SandboxPolicy{WriteDirs: []string{realPath(dir)}}
	rc, _ := sandboxCommand(&ResolvedCommand{Args: []string{"/bin/true"}, Env: DefaultEnv}, denied)
	if rc != nil && rc.SandboxNote != "" {
		t.Skipf("network isn't fenced here: %s", rc.SandboxNote)
	}
	if ok, msg := sandboxedRun(t, denied, dir, curl, "-sS", "-m", "5", srv.URL); ok || strings.Contains(msg, "pong") {
		t.Errorf("network reached with network denied: %q", msg)
	}
	allowed := denied
	allowed.Network = true
	if ok, msg := sandboxedRun(t, allowed, dir, curl, "-sS", "-m", "5", srv.URL); !ok || !strings.Contains(msg, "pong") {
		t.Errorf("network blocked with network allowed: %q", msg)
	}
}

func TestResolverSandboxModes(t *testing.T) {
	s := loadShippedSpec(t, "read_file")
	cmd := &ResolvedCommand{Args: []string{"/bin/cat", "x"}, Env: DefaultEnv, ExecPath: "/bin/cat"}

	off := &Resolver{WorkspaceDir: t.TempDir(), Sandbox: SandboxOff}
	got, cleanup, err := off.sandbox(s, cmd)
	if err != nil || got.Sandboxed {
		t.Errorf("off: sandboxed=%v err=%v", got.Sandboxed, err)
	}
	cleanup()

	auto := &Resolver{WorkspaceDir: t.TempDir(), Sandbox: SandboxAuto}
	got, cleanup, err = auto.sandbox(s, cmd)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if _, why := platformSandbox(cmd, SandboxPolicy{}); why == "" {
		if !got.Sandboxed {
			t.Error("auto on a supported platform didn't sandbox")
		}
		tmp := ""
		for _, e := range got.Env {
			if v, ok := strings.CutPrefix(e, "TMPDIR="); ok {
				tmp = v
			}
		}
		if tmp == "" {
			t.Error("sandboxed command has no private TMPDIR")
		} else if _, err := os.Stat(tmp); err != nil {
			t.Errorf("private TMPDIR missing: %v", err)
		}
	} else if got.Sandboxed || !strings.HasPrefix(got.SandboxNote, "unsandboxed:") {
		t.Errorf("auto on an unsupported platform: sandboxed=%v note=%q", got.Sandboxed, got.SandboxNote)
	}
}

func TestDefaultSandboxMode(t *testing.T) {
	for env, want := range map[string]SandboxMode{"": SandboxAuto, "off": SandboxOff, "REQUIRE": SandboxRequire, "bogus": SandboxAuto} {
		t.Setenv(SandboxEnv, env)
		if got := DefaultSandboxMode(); got != want {
			t.Errorf("LKI_SANDBOX=%q → %q, want %q", env, got, want)
		}
	}
}
