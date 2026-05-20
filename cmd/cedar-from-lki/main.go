// Package main is the entrypoint for cedar-from-lki.
//
// cedar-from-lki projects LKI specs to Cedar artifacts (schema, policy
// templates, PDP query examples) per Chapter 9 of the LKI Format
// Specification.
package main

import (
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/playgroundlogic/lki/internal/cedar"
	"github.com/playgroundlogic/lki/internal/projection"
	"github.com/playgroundlogic/lki/internal/spec"
)

func main() {
	fs := flag.NewFlagSet("cedar-from-lki", flag.ExitOnError)
	outputDir := fs.String("o", "", "Output directory (default: ./projections)")
	formatVersion := fs.String("format-version", "0.2", "Target format version")
	checkMode := fs.Bool("check", false, "Verify-only mode; report deviations from committed projections")
	_ = checkMode // TODO: implement check mode

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: cedar-from-lki [flags] <specs-dir>\n\n")
		fmt.Fprintf(os.Stderr, "Projects LKI specs to Cedar artifacts per Chapter 9 of the format spec.\n\n")
		fmt.Fprintf(os.Stderr, "Flags:\n")
		fs.PrintDefaults()
	}

	if err := fs.Parse(os.Args[1:]); err != nil {
		os.Exit(1)
	}

	args := fs.Args()
	if len(args) == 0 {
		fs.Usage()
		os.Exit(1)
	}

	specsDir := args[0]
	outDir := *outputDir
	if outDir == "" {
		outDir = filepath.Join(".", "projections")
	}

	if err := run(specsDir, outDir, *formatVersion); err != nil {
		fmt.Fprintf(os.Stderr, "cedar-from-lki: %v\n", err)
		os.Exit(1)
	}
}

func run(specsDir, outDir, targetVersion string) error {
	// Load specs, tolerating parse failures for files that are likely older
	// format versions (their YAML structure may be incompatible with the v0.2 parser).
	var filtered []*spec.Spec
	var skipped int

	allSpecs, err := tryLoadDir(specsDir, targetVersion, &skipped)
	if err != nil {
		return fmt.Errorf("load specs: %w", err)
	}
	for _, s := range allSpecs {
		if s.LKIVersion == targetVersion {
			filtered = append(filtered, s)
		}
	}

	if skipped > 0 {
		fmt.Fprintf(os.Stderr, "cedar-from-lki: skipped %d file(s) with incompatible format version\n", skipped)
	}

	if len(filtered) == 0 {
		return fmt.Errorf("no specs found with lki_version=%q in %s", targetVersion, specsDir)
	}

	fmt.Fprintf(os.Stderr, "cedar-from-lki: projecting %d spec(s) at format version %s\n", len(filtered), targetVersion)

	for _, s := range filtered {
		if err := projectSpec(s, outDir); err != nil {
			return fmt.Errorf("spec %s@%s: %w", s.Spec.Intent, s.Spec.IntentVersion, err)
		}
	}

	return nil
}

// tryLoadDir attempts to load all .yaml files under dir, skipping files that
// fail to parse (likely older format versions). Skipped file count is added
// to the skipped pointer.
func tryLoadDir(dir, targetVersion string, skipped *int) ([]*spec.Spec, error) {
	var specs []*spec.Spec
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || (!strings.HasSuffix(p, ".yaml") && !strings.HasSuffix(p, ".yml")) {
			return nil
		}
		s, parseErr := spec.LoadFile(p)
		if parseErr != nil {
			// If the file fails to parse, check if it might be an older format version
			// by looking at the filename (v1.*.yaml pattern suggests v0.1 format).
			base := filepath.Base(p)
			if strings.HasPrefix(base, "v1.") {
				*skipped++
				return nil // skip older format specs gracefully
			}
			return parseErr // hard error for unexpected parse failures
		}
		if !spec.IsSupportedFormatVersion(s.LKIVersion) {
			*skipped++
			return nil
		}
		specs = append(specs, s)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return specs, nil
}

func projectSpec(s *spec.Spec, outDir string) error {
	// Output directory: <outDir>/<intent>/v<version>/
	// Strip trailing ".0" pairs per convention: v2.0.0 → directory "v2.0.0"
	versionDir := "v" + s.Spec.IntentVersion
	dir := filepath.Join(outDir, s.Spec.Intent, versionDir)

	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("mkdir %s: %w", dir, err)
	}

	// Schema
	schema, err := projection.ProjectSchema(s)
	if err != nil {
		return fmt.Errorf("project schema: %w", err)
	}
	schemaText := cedar.EmitSchema(schema)
	if err := writeFile(filepath.Join(dir, "schema.cedarschema"), schemaText); err != nil {
		return err
	}

	// Policies
	ps, err := projection.ProjectPolicies(s)
	if err != nil {
		return fmt.Errorf("project policies: %w", err)
	}
	policyText := cedar.EmitPolicies(ps)
	if err := writeFile(filepath.Join(dir, "policies.cedar"), policyText); err != nil {
		return err
	}

	// PDP query examples
	pdpText := cedar.EmitPDPQuery(schema, ps)
	if err := writeFile(filepath.Join(dir, "pdp-query.yaml"), pdpText); err != nil {
		return err
	}

	fmt.Fprintf(os.Stderr, "  %s@%s → %s\n", s.Spec.Intent, s.Spec.IntentVersion, dir)
	return nil
}

func writeFile(path, content string) error {
	// Ensure content ends with a newline
	if !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
