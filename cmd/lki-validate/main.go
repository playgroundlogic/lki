// Package main is the entrypoint for lki-validate.
//
// lki-validate checks that an LKI spec file conforms to the v0.2 format
// specification. It validates structural well-formedness, type references,
// capability declaration shape, interpolation grammar, and cross-section
// consistency.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/playgroundlogic/lki/internal/version"
	"os"
	"path/filepath"
	"strings"

	"github.com/playgroundlogic/lki/internal/spec"
	"github.com/playgroundlogic/lki/internal/types"
	"github.com/playgroundlogic/lki/internal/validate"
)

func main() {
	fs := flag.NewFlagSet("lki-validate", flag.ExitOnError)
	typeRegistry := fs.String("type-registry", "./types", "Path to types directory")
	toolRegistry := fs.String("tool-registry", "./registries/tools", "Path to tool registry directory")
	registryDir := fs.String("registry-dir", "", "Directory holding types/ and registries/ for v0.3+ specs (default: $LKI_REGISTRY_DIR, else the current directory)")
	strict := fs.Bool("strict", false, "Treat warnings as errors")
	jsonMode := fs.Bool("json", false, "Output structured JSON")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: lki-validate [flags] <spec-file-or-dir>\n\n")
		fmt.Fprintf(os.Stderr, "Validates LKI specs against the v0.2 format specification.\n\n")
		fmt.Fprintf(os.Stderr, "Flags:\n")
		fs.PrintDefaults()
	}

	showVersion := fs.Bool("version", false, "Print tool and LKI format versions")
	if err := fs.Parse(os.Args[1:]); err != nil {
		os.Exit(1)
	}
	if *showVersion {
		version.Print("lki-validate")
		return
	}

	args := fs.Args()
	if len(args) == 0 {
		fs.Usage()
		os.Exit(1)
	}

	cfg := validate.Config{
		TypeRegistryDir: resolveRegistryDir(*typeRegistry),
		ToolRegistryDir: resolveRegistryDir(*toolRegistry),
		Strict:          *strict,
	}
	regs, err := loadRegistries(*registryDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "lki-validate: %v\n", err)
		os.Exit(1)
	}
	cfg.Registries = regs

	res, err := checkPaths(args, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "lki-validate: %v\n", err)
		os.Exit(1)
	}
	allIssues := res.issues

	if *jsonMode {
		emitJSON(allIssues, res.fileCount, res.skippedOlder)
	} else {
		emitText(allIssues, res.fileCount, res.skippedOlder)
	}

	// Exit code: 1 if any errors, or if --strict and any warnings
	hasErrors := allIssues.HasErrors()
	if *strict {
		hasErrors = hasErrors || len(allIssues) > 0
	}
	if hasErrors {
		os.Exit(1)
	}
}

// checkResult is what checkPaths found.
type checkResult struct {
	issues       validate.Issues
	fileCount    int // files loaded (or that failed to parse)
	skippedOlder int // files skipped in a directory walk for a known-older lki_version
}

// checkPaths validates each argument: a spec file or a directory of specs.
// A file named explicitly with an unsupported lki_version is an error. In a
// directory walk, known-older versions are counted and skipped, and any
// other unsupported version is a warning.
func checkPaths(args []string, cfg validate.Config) (checkResult, error) {
	var res checkResult
	for _, arg := range args {
		info, err := os.Stat(arg)
		if err != nil {
			return res, err
		}
		explicit := !info.IsDir()
		paths := []string{arg}
		if !explicit {
			paths = collectSpecFiles(arg)
		}

		for _, path := range paths {
			s, loadErr := spec.LoadFile(path)
			if loadErr != nil {
				var uv *spec.UnsupportedVersionError
				if errors.As(loadErr, &uv) {
					supported := strings.Join(spec.SupportedFormatVersions, ", ")
					msg := fmt.Sprintf("lki_version %q is not supported by this lki-validate (supported: %s)", uv.Version, supported)
					if uv.Version == "(missing)" {
						msg = fmt.Sprintf("lki_version is missing (supported: %s)", supported)
					}
					switch {
					case explicit:
						res.issues = append(res.issues, validate.Issue{Severity: validate.Error, File: path, Section: "Chapter 2", Message: msg})
						res.fileCount++
					case uv.Version != "(missing)" && spec.IsKnownOlderFormatVersion(uv.Version):
						res.skippedOlder++
					default:
						res.issues = append(res.issues, validate.Issue{Severity: validate.Warning, File: path, Section: "Chapter 2", Message: msg + "; file skipped"})
					}
					continue
				}
				res.issues = append(res.issues, validate.Issue{
					Severity: validate.Error,
					File:     path,
					Section:  "Chapter 3",
					Message:  fmt.Sprintf("failed to parse: %v", loadErr),
				})
				res.fileCount++
				continue
			}
			res.fileCount++
			res.issues = append(res.issues, validate.Validate(s, cfg)...)
		}
	}
	return res, nil
}

func emitText(issues validate.Issues, fileCount, skippedOlder int) {
	for _, issue := range issues {
		fmt.Fprintln(os.Stderr, issue)
	}
	if skippedOlder > 0 {
		fmt.Fprintf(os.Stderr, "lki-validate: skipped %d file(s) with an older lki_version (%s)\n",
			skippedOlder, strings.Join(spec.KnownOlderFormatVersions, ", "))
	}

	errors := len(issues.Errors())
	warnings := len(issues.Warnings())
	if errors == 0 && warnings == 0 {
		fmt.Fprintf(os.Stderr, "lki-validate: %d file(s) checked, no issues\n", fileCount)
	} else {
		fmt.Fprintf(os.Stderr, "lki-validate: %d file(s) checked, %d error(s), %d warning(s)\n",
			fileCount, errors, warnings)
	}
}

func emitJSON(issues validate.Issues, fileCount, skippedOlder int) {
	type jsonIssue struct {
		Severity string `json:"severity"`
		File     string `json:"file,omitempty"`
		Line     int    `json:"line,omitempty"`
		Col      int    `json:"col,omitempty"`
		Section  string `json:"section,omitempty"`
		Message  string `json:"message"`
	}
	type output struct {
		FileCount    int         `json:"file_count"`
		SkippedOlder int         `json:"skipped_older_versions"`
		Errors       int         `json:"errors"`
		Warnings     int         `json:"warnings"`
		Issues       []jsonIssue `json:"issues"`
	}

	var jsonIssues []jsonIssue
	for _, issue := range issues {
		jsonIssues = append(jsonIssues, jsonIssue{
			Severity: issue.Severity.String(),
			File:     issue.File,
			Line:     issue.Line,
			Col:      issue.Col,
			Section:  issue.Section,
			Message:  issue.Message,
		})
	}
	if jsonIssues == nil {
		jsonIssues = []jsonIssue{}
	}

	out := output{
		FileCount:    fileCount,
		SkippedOlder: skippedOlder,
		Errors:       len(issues.Errors()),
		Warnings:     len(issues.Warnings()),
		Issues:       jsonIssues,
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.Encode(out)
}

// collectSpecFiles returns .yaml paths under dir, skipping unsupported versions.
func collectSpecFiles(dir string) []string {
	var paths []string
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		if e.IsDir() {
			paths = append(paths, collectSpecFiles(path)...)
		} else if filepath.Ext(e.Name()) == ".yaml" || filepath.Ext(e.Name()) == ".yml" {
			paths = append(paths, path)
		}
	}
	return paths
}

// resolveRegistryDir returns an absolute path to a registry directory,
// falling back to the given path if it can't be made absolute.
func resolveRegistryDir(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return abs
}

// loadRegistries loads the type and tool registries of every format that
// has one (v0.3 and later) under root. A format with no types/v<format>
// directory is skipped; one that exists but fails to load is an error.
func loadRegistries(root string) (map[string]*types.Registry, error) {
	if root == "" {
		root = os.Getenv(types.RegistryDirEnv)
	}
	if root == "" {
		root = "."
	}
	out := map[string]*types.Registry{}
	for _, format := range []string{"0.3"} {
		if _, err := os.Stat(filepath.Join(root, "types", "v"+format)); err != nil {
			continue
		}
		reg, err := types.Load(root, format)
		if err != nil {
			return nil, err
		}
		out[format] = reg
	}
	return out, nil
}
