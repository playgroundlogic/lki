package resolver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// End-to-end: the sandbox must engage for commands the resolver builds,
// whose executable starts as a bare name ("sh", "cat"). Earlier tests built
// absolute paths by hand and missed that the wrapper refused them.
func TestResolverExecute_SandboxEngages(t *testing.T) {
	if _, why := platformSandbox(&ResolvedCommand{Args: []string{"/bin/true"}}, SandboxPolicy{}); why != "" {
		t.Skipf("no sandbox on this platform: %s", why)
	}
	root := t.TempDir()
	ws, out, home := filepath.Join(root, "ws"), filepath.Join(root, "out"), filepath.Join(root, "home")
	for _, d := range []string{ws, out, home} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	secret := filepath.Join(home, "secret.txt")
	os.WriteFile(secret, []byte("not for the agent\n"), 0o600)
	t.Setenv("HOME", home)

	r := NewResolver(filepath.Join("..", "..", "specs", "cli"), ws)
	r.Sandbox = SandboxRequire

	// A write inside the workspace runs.
	inside := filepath.Join(ws, "inside.txt")
	if res := r.Execute("write_file", map[string]any{"path": inside, "content": "ok"}); res.Error != nil {
		t.Fatalf("write inside the workspace failed: %v", res.Error)
	}
	if b, err := os.ReadFile(inside); err != nil || string(b) != "ok" {
		t.Fatalf("inside.txt = %q, %v", b, err)
	}

	// The resolver itself doesn't check containment (Cedar does, earlier);
	// the sandbox is what stops this write.
	outside := filepath.Join(out, "outside.txt")
	if res := r.Execute("write_file", map[string]any{"path": outside, "content": "escaped"}); res.Error == nil {
		t.Error("write outside the workspace succeeded under the sandbox")
	}
	if _, err := os.Stat(outside); err == nil {
		t.Error("outside.txt exists: the sandbox did not engage")
	}

	// Reads under $HOME outside the workspace are denied.
	res := r.Execute("read_file", map[string]any{"path": secret})
	if res.Error == nil || strings.Contains(stringOf(res.Output), "not for the agent") {
		t.Errorf("read under $HOME succeeded: err=%v output=%v", res.Error, res.Output)
	}
}

func stringOf(v any) string {
	if m, ok := v.(map[string]any); ok {
		for _, x := range m {
			if s, ok := x.(string); ok && strings.Contains(s, "not for the agent") {
				return s
			}
		}
	}
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
