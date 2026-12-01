// Package main is the entrypoint for cedar-from-lki.
//
// cedar-from-lki projects LKI specs to Cedar artifacts (schema, policy
// templates, PDP query examples) per Chapter 9 of the LKI Format
// Specification.
package main

import (
	"flag"
	"fmt"
	"github.com/playgroundlogic/lki/internal/version"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/playgroundlogic/lki/internal/cedar"
	"github.com/playgroundlogic/lki/internal/projection"
	"github.com/playgroundlogic/lki/internal/spec"
)

func main() {
	fs := flag.NewFlagSet("cedar-from-lki", flag.ExitOnError)
	outputDir := fs.String("o", "", "Output directory (default: ./projections)")
	formatVersion := fs.String("format-version", "", "Project only specs at this lki_version (default: every supported version)")
	checkMode := fs.Bool("check", false, "Compare the projection with the files in the output directory instead of writing; exit 1 if any differ")
	diffMode := fs.Bool("diff", false, "Like --check, and print a unified diff for each file that differs")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: cedar-from-lki [flags] <specs-dir>\n\n")
		fmt.Fprintf(os.Stderr, "Projects LKI specs to Cedar artifacts per Chapter 9 of the format spec.\n\n")
		fmt.Fprintf(os.Stderr, "Flags:\n")
		fs.PrintDefaults()
	}

	showVersion := fs.Bool("version", false, "Print tool and LKI format versions")
	if err := fs.Parse(os.Args[1:]); err != nil {
		os.Exit(1)
	}
	if *showVersion {
		version.Print("cedar-from-lki")
		return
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

	mode := modeWrite
	if *checkMode {
		mode = modeCheck
	}
	if *diffMode {
		mode = modeDiff
	}
	differing, err := run(specsDir, outDir, *formatVersion, mode, os.Stdout)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cedar-from-lki: %v\n", err)
		os.Exit(1)
	}
	if mode != modeWrite {
		if len(differing) > 0 {
			fmt.Fprintf(os.Stderr, "cedar-from-lki: %d file(s) differ from the projection:\n", len(differing))
			for _, f := range differing {
				fmt.Fprintf(os.Stderr, "  %s\n", f)
			}
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "cedar-from-lki: projections in %s are up to date\n", outDir)
	}
}

type runMode int

const (
	modeWrite runMode = iota // write projection files
	modeCheck                // compare with files on disk
	modeDiff                 // compare and print unified diffs
)

// run projects every spec at targetVersion ("" for every supported
// version; projections are keyed by intent version, so formats don't
// collide). In write mode it writes the
// files under outDir. In check and diff modes it writes nothing and returns
// the files whose content differs from (or is missing in) outDir; diff mode
// also prints a unified diff for each to w.
func run(specsDir, outDir, targetVersion string, mode runMode, w io.Writer) ([]string, error) {
	// Files with an unsupported lki_version are skipped and reported.
	allSpecs, skipped, err := spec.LoadDirReport(specsDir)
	for _, sk := range skipped {
		if !sk.KnownOlder() {
			fmt.Fprintf(os.Stderr, "cedar-from-lki: warning: %s: lki_version %q is not supported; no projection generated\n", sk.Path, sk.Version)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("load specs: %w", err)
	}

	var filtered []*spec.Spec
	formats := map[string]bool{}
	for _, s := range allSpecs {
		if targetVersion == "" || s.LKIVersion == targetVersion {
			filtered = append(filtered, s)
			formats[s.LKIVersion] = true
		}
	}

	if len(filtered) == 0 {
		if targetVersion == "" {
			return nil, fmt.Errorf("no supported specs found in %s", specsDir)
		}
		return nil, fmt.Errorf("no specs found with lki_version=%q in %s", targetVersion, specsDir)
	}

	var formatList []string
	for f := range formats {
		formatList = append(formatList, f)
	}
	sort.Strings(formatList)
	fmt.Fprintf(os.Stderr, "cedar-from-lki: projecting %d spec(s) at format version %s\n", len(filtered), strings.Join(formatList, ", "))

	var differing []string
	for _, s := range filtered {
		files, err := renderSpec(s, outDir)
		if err != nil {
			return nil, fmt.Errorf("spec %s@%s: %w", s.Spec.Intent, s.Spec.IntentVersion, err)
		}
		for _, f := range files {
			if mode == modeWrite {
				if err := writeFile(f.path, f.content); err != nil {
					return nil, err
				}
				continue
			}
			old, err := os.ReadFile(f.path)
			if err != nil && !os.IsNotExist(err) {
				return nil, fmt.Errorf("read %s: %w", f.path, err)
			}
			if string(old) == f.content {
				continue
			}
			differing = append(differing, f.path)
			if mode == modeDiff {
				fmt.Fprint(w, unifiedDiff(f.path+" (committed)", f.path+" (projected)", string(old), f.content))
			}
		}
		if mode == modeWrite {
			fmt.Fprintf(os.Stderr, "  %s@%s → %s\n", s.Spec.Intent, s.Spec.IntentVersion, filepath.Dir(files[0].path))
		}
	}
	return differing, nil
}

type renderedFile struct{ path, content string }

// renderSpec projects one spec into its three files under
// <outDir>/<intent>/v<version>/, without touching the filesystem.
func renderSpec(s *spec.Spec, outDir string) ([]renderedFile, error) {
	dir := filepath.Join(outDir, s.Spec.Intent, "v"+s.Spec.IntentVersion)

	schema, err := projection.ProjectSchema(s)
	if err != nil {
		return nil, fmt.Errorf("project schema: %w", err)
	}
	ps, err := projection.ProjectPolicies(s)
	if err != nil {
		return nil, fmt.Errorf("project policies: %w", err)
	}
	return []renderedFile{
		{filepath.Join(dir, "schema.cedarschema"), withNewline(cedar.EmitSchema(schema))},
		{filepath.Join(dir, "policies.cedar"), withNewline(cedar.EmitPolicies(ps))},
		{filepath.Join(dir, "pdp-query.yaml"), withNewline(cedar.EmitPDPQuery(schema, ps))},
	}, nil
}

func withNewline(s string) string {
	if !strings.HasSuffix(s, "\n") {
		return s + "\n"
	}
	return s
}

func writeFile(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("mkdir %s: %w", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
