package resolver

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/playgroundlogic/lki/internal/spec"
)

// fakeTool writes an executable script that exits with code when it sees
// -printf, and 0 otherwise.
func fakeTool(t *testing.T, code int) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "find")
	script := "#!/bin/sh\nfor a in \"$@\"; do [ \"$a\" = -printf ] && exit " + map[int]string{0: "0", 1: "1"}[code] + "; done\nexit 0\n"
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func listDirectoryFind(t *testing.T) *spec.Implementation {
	t.Helper()
	s, err := spec.LoadFile(filepath.Join("..", "..", "specs", "cli", "list_directory", "v2.0.0.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for i := range s.Spec.Implementation {
		if s.Spec.Implementation[i].Tool == "find" {
			return &s.Spec.Implementation[i]
		}
	}
	t.Fatal("no find implementation")
	return nil
}

func TestUnsupportedFeature_FindPrintf(t *testing.T) {
	impl := listDirectoryFind(t)
	if r := unsupportedFeature(impl, fakeTool(t, 1)); r == "" {
		t.Error("a find without -printf was accepted")
	}
	if r := unsupportedFeature(impl, fakeTool(t, 0)); r != "" {
		t.Errorf("a find with -printf was rejected: %s", r)
	}
}

// On the host, list_directory uses find only when find supports -printf.
func TestSelectImplementation_ListDirectoryMatchesHostFind(t *testing.T) {
	s, err := spec.LoadFile(filepath.Join("..", "..", "specs", "cli", "list_directory", "v2.0.0.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	sel, err := SelectImplementation(s, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	impl := sel.Impl
	findPath, lookErr := exec.LookPath("find")
	gnu := lookErr == nil && exec.Command(findPath, "/", "-maxdepth", "0", "-printf", "").Run() == nil
	want := "ls"
	if gnu {
		want = "find"
	}
	if impl.Tool != want {
		t.Errorf("selected %s, want %s (find supports -printf: %v)", impl.Tool, want, gnu)
	}
}
