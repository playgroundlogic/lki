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

	"github.com/playgroundlogic/lki/internal/spec"
	"github.com/playgroundlogic/lki/internal/validate"
)

func main() {
	fs := flag.NewFlagSet("lki-validate", flag.ExitOnError)
	typeRegistry := fs.String("type-registry", "./types", "Path to types directory")
	toolRegistry := fs.String("tool-registry", "./registries/tools", "Path to tool registry directory")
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

	var allIssues validate.Issues
	var fileCount int

	for _, arg := range args {
		info, err := os.Stat(arg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "lki-validate: %v\n", err)
			os.Exit(1)
		}

		var paths []string
		if info.IsDir() {
			paths = collectSpecFiles(arg)
		} else {
			paths = []string{arg}
		}

		for _, path := range paths {
			s, loadErr := spec.LoadFile(path)
			if loadErr != nil {
				// Skip unsupported format versions silently (v1.0.0 specs in a v0.2 directory).
				if errors.Is(loadErr, spec.ErrUnsupportedFormatVersion) {
					continue
				}
				allIssues = append(allIssues, validate.Issue{
					Severity: validate.Error,
					File:     path,
					Section:  "Chapter 3",
					Message:  fmt.Sprintf("failed to parse: %v", loadErr),
				})
				fileCount++
				continue
			}
			fileCount++
			issues := validate.Validate(s, cfg)
			allIssues = append(allIssues, issues...)
		}
	}

	if *jsonMode {
		emitJSON(allIssues, fileCount)
	} else {
		emitText(allIssues, fileCount)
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

func emitText(issues validate.Issues, fileCount int) {
	for _, issue := range issues {
		fmt.Fprintln(os.Stderr, issue)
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

func emitJSON(issues validate.Issues, fileCount int) {
	type jsonIssue struct {
		Severity string `json:"severity"`
		File     string `json:"file,omitempty"`
		Line     int    `json:"line,omitempty"`
		Col      int    `json:"col,omitempty"`
		Section  string `json:"section,omitempty"`
		Message  string `json:"message"`
	}
	type output struct {
		FileCount int         `json:"file_count"`
		Errors    int         `json:"errors"`
		Warnings  int         `json:"warnings"`
		Issues    []jsonIssue `json:"issues"`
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
		FileCount: fileCount,
		Errors:    len(issues.Errors()),
		Warnings:  len(issues.Warnings()),
		Issues:    jsonIssues,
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
