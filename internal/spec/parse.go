package spec

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// ErrUnsupportedFormatVersion is returned by LoadFile when lki_version is
// not in SupportedFormatVersions. LoadDir silently skips such files.
var ErrUnsupportedFormatVersion = errors.New("unsupported lki_version")

// LoadFile parses a single LKI spec file at the given path.
// Returns ErrUnsupportedFormatVersion (wrapped) when lki_version is not in
// SupportedFormatVersions. Returns errors for I/O failures, YAML parse
// failures, or missing required top-level fields. Deeper validation
// (capability shape, type registry resolution, etc.) is lki-validate's job.
func LoadFile(path string) (*Spec, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	// Peek at lki_version before full unmarshal so we can return the sentinel
	// error before YAML structure differences cause confusing unmarshal errors.
	// A missing lki_version ("") is treated as unsupported — all v0.2 specs
	// must declare it, and pre-v0.2 specs (which have no lki_version field)
	// should be skipped cleanly.
	var peek struct {
		LKIVersion string `yaml:"lki_version"`
	}
	_ = yaml.Unmarshal(data, &peek)
	if !IsSupportedFormatVersion(peek.LKIVersion) {
		ver := peek.LKIVersion
		if ver == "" {
			ver = "(missing)"
		}
		return nil, fmt.Errorf("%s: %w: %s", path, ErrUnsupportedFormatVersion, ver)
	}

	var s Spec
	if err := yaml.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	s.Path = path

	if err := checkRequiredFields(&s, path); err != nil {
		return nil, err
	}
	return &s, nil
}

// LoadDir loads all .yaml spec files under dir recursively, sorted by
// path for deterministic ordering. Files that fail to parse abort the
// whole load with the file's error.
//
// Convention: spec files live at <dir>/cli/<intent>/v<N>.0.0.yaml. This
// loader doesn't enforce that layout — it picks up any .yaml under dir
// — but downstream tools (cedar-from-lki) may impose the convention.
func LoadDir(dir string) ([]*Spec, error) {
	var paths []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if strings.HasSuffix(p, ".yaml") || strings.HasSuffix(p, ".yml") {
			paths = append(paths, p)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk %s: %w", dir, err)
	}
	sort.Strings(paths)

	specs := make([]*Spec, 0, len(paths))
	for _, p := range paths {
		s, err := LoadFile(p)
		if err != nil {
			if errors.Is(err, ErrUnsupportedFormatVersion) {
				continue // silently skip older/future format versions
			}
			return nil, err
		}
		specs = append(specs, s)
	}
	return specs, nil
}

// checkRequiredFields verifies that the parsed spec has the v0.2-required
// top-level fields. Returns nil on success.
func checkRequiredFields(s *Spec, path string) error {
	if s.LKIVersion == "" {
		return fmt.Errorf("%s: missing required field lki_version", path)
	}
	if s.Spec.Intent == "" {
		return fmt.Errorf("%s: missing required field spec.intent", path)
	}
	if s.Spec.IntentVersion == "" {
		return fmt.Errorf("%s: missing required field spec.intent_version", path)
	}
	if s.Spec.Description == "" {
		return fmt.Errorf("%s: missing required field spec.description", path)
	}
	if s.Spec.Behavior == "" {
		return fmt.Errorf("%s: missing required field spec.behavior", path)
	}
	if len(s.Spec.Implementation) == 0 {
		return fmt.Errorf("%s: spec.implementation must have at least one entry", path)
	}
	return nil
}

// SupportedFormatVersions lists the lki_version values this parser
// handles. Specs declaring versions outside this set produce a
// warning at load time (TODO: surface via a separate validation pass).
var SupportedFormatVersions = []string{"0.2"}

// IsSupportedFormatVersion reports whether v is one of the supported
// format versions.
func IsSupportedFormatVersion(v string) bool {
	for _, sv := range SupportedFormatVersions {
		if sv == v {
			return true
		}
	}
	return false
}
