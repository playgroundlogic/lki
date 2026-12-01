package spec_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/spec"
)

func TestLoadFile_UnsupportedVersionCarriesVersion(t *testing.T) {
	_, err := spec.LoadFile(filepath.Join(specRepoRoot(t), "specs", "cli", "read_file", "v1.0.0.yaml"))
	var uv *spec.UnsupportedVersionError
	if !errors.As(err, &uv) || uv.Version != "0.1" {
		t.Fatalf("err = %v, want UnsupportedVersionError for 0.1", err)
	}
	if !errors.Is(err, spec.ErrUnsupportedFormatVersion) {
		t.Error("UnsupportedVersionError does not match ErrUnsupportedFormatVersion")
	}
}

func TestLoadDirReport_ReportsSkippedFiles(t *testing.T) {
	specs, skipped, err := spec.LoadDirReport(filepath.Join(specRepoRoot(t), "specs", "cli"))
	if err != nil {
		t.Fatal(err)
	}
	if len(specs) == 0 || len(skipped) == 0 {
		t.Fatalf("specs=%d skipped=%d, want both non-zero", len(specs), len(skipped))
	}
	// Every skipped file is a frozen v1.0.0 spec: either lki_version 0.1,
	// or (three of them) no lki_version at all.
	for _, s := range skipped {
		if !strings.HasSuffix(s.Path, "v1.0.0.yaml") || !(s.KnownOlder() || s.Version == "(missing)") {
			t.Errorf("unexpected skip %+v", s)
		}
	}
}

func specRepoRoot(t *testing.T) string {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return abs
}
