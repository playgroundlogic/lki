package resolver

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/playgroundlogic/lki/internal/spec"
)

func TestShippedHeaderAndAuthorArguments(t *testing.T) {
	fetch, err := spec.LoadFile(filepath.Join("../../specs/cli/fetch_url", "v2.0.0.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	params := map[string]any{
		"url": "https://example.com", "timeout": "30s", "follow_redirects": true, "method": "GET",
		"headers": map[string]any{"Accept": "application/json", "X-Label": "one & two"},
	}
	headers := fetch.Spec.Implementation[0]
	got, err := BuildCommand(fetch, &headers, params, "", "")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"curl", "--fail", "--silent", "--show-error", "--location=true", "--max-time", "30",
		"--header", "Accept: application/json", "--header", "X-Label: one & two", "https://example.com"}
	if got.IsShell || !reflect.DeepEqual(got.Args, want) {
		t.Fatalf("header arguments = %q, want %q", got.Args, want)
	}
	commit, err := spec.LoadFile(filepath.Join("../../specs/cli/commit_changes", "v2.0.0.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	git := commit.Spec.Implementation[0]
	got, err = BuildCommand(commit, &git, map[string]any{
		"repository_path": t.TempDir(), "message": "Test commit",
		"author_name": "Test O'Name", "author_email": "test@example.com",
	}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	want = []string{"git", "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", "commit", "--author=Test O'Name <test@example.com>", "--message", "Test commit"}
	if got.IsShell || !reflect.DeepEqual(got.Args, want) {
		t.Fatalf("commit arguments = %q, want %q", got.Args, want)
	}
}

func TestShippedCommandsKeepParameterBoundaries(t *testing.T) {
	const firstPath = "/tmp/first file"
	const secondPath = "/tmp/second file"
	const phrase = "first & second"
	tests := []struct {
		intent string
		params map[string]any
		values []string
		shell  bool
	}{
		{"read_file", map[string]any{"path": firstPath}, []string{firstPath}, false},
		{"remove_files", map[string]any{"paths": []string{firstPath, secondPath}}, []string{firstPath, secondPath}, false},
		{"list_directory", map[string]any{"path": firstPath}, []string{firstPath}, false},
		{"grep_files", map[string]any{"paths": []any{firstPath, secondPath}, "pattern": phrase}, []string{firstPath, secondPath, phrase}, false},
		{"fetch_url", map[string]any{"url": "https://example.com/?first=one&second=two", "output": firstPath},
			[]string{"https://example.com/?first=one&second=two", firstPath}, false},
		{"write_file", map[string]any{"path": firstPath, "content": phrase, "permissions": "0600"},
			[]string{firstPath, phrase, "0600"}, true},
		{"commit_changes", map[string]any{"repository_path": "/tmp/repository with spaces", "paths": []string{firstPath, secondPath}, "message": phrase},
			[]string{firstPath, secondPath, phrase}, true},
	}
	for _, tt := range tests {
		t.Run(tt.intent, func(t *testing.T) {
			s, err := spec.LoadFile(filepath.Join("../../specs/cli", tt.intent, "v2.0.0.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			applyDefaults(s, tt.params)
			cmd, err := BuildCommand(s, &s.Spec.Implementation[0], tt.params, "", "")
			if err != nil {
				t.Fatal(err)
			}
			if cmd.IsShell != tt.shell {
				t.Fatalf("shell mode = %v, want %v", cmd.IsShell, tt.shell)
			}
			args := cmd.Args[1:]
			if cmd.IsShell {
				args = cmd.Args[4:]
			}
			for _, value := range tt.values {
				if cmd.IsShell && strings.Contains(cmd.Args[2], value) {
					t.Errorf("parameter %q appears in shell source", value)
				}
				found := false
				for _, arg := range args {
					found = found || arg == value
				}
				if !found {
					t.Errorf("parameter %q is missing as a whole argument in %q", value, args)
				}
			}
		})
	}
}

func TestShippedGlobAndSyncMappings(t *testing.T) {
	tests := []struct {
		intent    string
		index     int
		params    map[string]any
		fragments []string
	}{
		{"grep_files", 0, map[string]any{
			"paths": []string{"/tmp/project"}, "pattern": "example",
			"include_glob": "*.go", "exclude_glob": "*_test.go",
		}, []string{"--glob '*.go'", "--glob !'*_test.go'"}},
		{"grep_files", 1, map[string]any{
			"paths": []string{"/tmp/project"}, "pattern": "example",
			"include_glob": "*.go", "exclude_glob": "*_test.go",
		}, []string{"--include='*.go'", "--exclude='*_test.go'"}},
		{"write_file", 0, map[string]any{
			"path": "/tmp/report.txt", "content": "example", "fsync": true,
		}, []string{"&& sync /tmp/report.txt"}},
	}
	for _, tt := range tests {
		s, err := spec.LoadFile(filepath.Join("../../specs/cli", tt.intent, "v2.0.0.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		impl := &s.Spec.Implementation[tt.index]
		t.Run(tt.intent+"/"+impl.Tool, func(t *testing.T) {
			applyDefaults(s, tt.params)
			rendered, err := InterpolateTemplate(s, impl, tt.params)
			if err != nil {
				t.Fatal(err)
			}
			for _, fragment := range tt.fragments {
				if !strings.Contains(rendered, fragment) {
					t.Errorf("rendered command %q is missing %q", rendered, fragment)
				}
			}
		})
	}
}

func TestMappingErrorsNameUnresolvedReferenceOrExpansion(t *testing.T) {
	for _, tt := range []struct {
		name    string
		mapping string
		want    string
	}{
		{"missing reference", "'--output={missing.path}'", "{missing.path}"},
		{"unknown expansion", "{resolver_expansion: unsupported_expansion}", "unsupported_expansion"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var node yaml.Node
			if err := yaml.Unmarshal([]byte(tt.mapping), &node); err != nil {
				t.Fatal(err)
			}
			impl := &spec.Implementation{
				Template:         yaml.Node{Kind: yaml.ScalarNode, Value: "tool {flags}"},
				ParameterMapping: map[string]yaml.Node{"flags": *node.Content[0]},
			}
			_, buildErr := BuildCommand(nil, impl, nil, "", "")
			_, renderErr := InterpolateTemplate(nil, impl, nil)
			for _, err := range []error{buildErr, renderErr} {
				if err == nil || !strings.Contains(err.Error(), "parameter_mapping.flags") || !strings.Contains(err.Error(), tt.want) {
					t.Errorf("error = %v, want mapping and %q", err, tt.want)
				}
			}
		})
	}
}

func TestBuildCommandBindsArguments(t *testing.T) {
	impl := &spec.Implementation{
		Template: yaml.Node{Kind: yaml.ScalarNode, Value: "tool {flag} -- {paths[ ]}"},
		ParameterMapping: map[string]yaml.Node{
			"flag": {Kind: yaml.ScalarNode, Value: "--label={label}"},
		},
	}
	params := map[string]any{
		"label": "a & b",
		"paths": []any{"one directory/file", "two's file"},
	}
	cmd, err := BuildCommand(nil, impl, params, "", "")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"tool", "--label=a & b", "--", "one directory/file", "two's file"}
	if cmd.IsShell || !reflect.DeepEqual(cmd.Args, want) {
		t.Fatalf("got shell=%v argv=%q, want direct argv=%q", cmd.IsShell, cmd.Args, want)
	}
}

func TestBuildCommandBindsShellArguments(t *testing.T) {
	dir := t.TempDir()
	impl := &spec.Implementation{
		Template: yaml.Node{Kind: yaml.ScalarNode, Value: "printf '%s' {content|shell_quoted} > '{name}.txt' && cat -- \"{name}.txt\""},
	}
	content := "first line\nsecond 'quoted' line\n"
	cmd, err := BuildCommand(nil, impl, map[string]any{"content": content, "name": "a spaced name"}, dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if !cmd.IsShell {
		t.Fatal("expected redirection to use the shell")
	}
	other, err := BuildCommand(nil, impl, map[string]any{"content": "different text", "name": "another filename"}, dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Args[2] != other.Args[2] {
		t.Fatalf("shell script changed with parameter values: %q versus %q", cmd.Args[2], other.Args[2])
	}
	result := Execute(context.Background(), cmd, DefaultTimeout)
	if result.Error != nil || result.ExitCode != 0 || string(result.Stdout) != content {
		t.Fatalf("exit=%d error=%v stdout=%q stderr=%q", result.ExitCode, result.Error, result.Stdout, result.Stderr)
	}
}

func TestBuildCommandRejectsControlInWorkingDirectory(t *testing.T) {
	impl := &spec.Implementation{
		Template:         yaml.Node{Kind: yaml.ScalarNode, Value: "git status"},
		WorkingDirectory: "{repository_path}",
	}
	_, err := BuildCommand(nil, impl, map[string]any{"repository_path": "repo\tname"}, "", "")
	if err == nil {
		t.Fatal("expected a working directory with a control character to be rejected")
	}
}

func TestBuildCommandRejectsInvalidPathArguments(t *testing.T) {
	s := &spec.Spec{}
	s.Spec.Signature.Inputs = []spec.Parameter{{Name: "path", Type: "FilePath@1.x"}}
	impl := &spec.Implementation{
		Template: yaml.Node{Kind: yaml.ScalarNode, Value: "find {path} -print"},
	}
	for _, tt := range []struct {
		name string
		path string
	}{
		{"option", "-name"},
		{"find expression token", "!"},
		{"line break", "/tmp/first\nsecond"},
		{"NUL", "/tmp/file\x00"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := BuildCommand(s, impl, map[string]any{"path": tt.path}, "", ""); err == nil {
				t.Fatal("expected command construction to reject the path")
			}
		})
	}
}

func TestBuildCommandChecksPathBeforeExtractingAttribute(t *testing.T) {
	s := &spec.Spec{}
	s.Spec.Signature.Inputs = []spec.Parameter{{Name: "path", Type: "FilePath@1.x"}}
	impl := &spec.Implementation{
		Template: yaml.Node{Kind: yaml.ScalarNode, Value: "mkdir -- {path.parent}"},
	}
	_, err := BuildCommand(s, impl, map[string]any{"path": "/tmp/example\tname"}, "", "")
	if err == nil {
		t.Fatal("expected rejection before path.parent removed the control character")
	}
}

func TestBuildCommandRendersModifiersAsArgumentData(t *testing.T) {
	impl := &spec.Implementation{
		Template: yaml.Node{Kind: yaml.ScalarNode, Value: "tool {text|shell_quoted_double} {text|json_escaped} {text|url_encoded}"},
	}
	text := "a \"é\"\n"
	cmd, err := BuildCommand(nil, impl, map[string]any{"text": text}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"tool", text, "a \\\"é\\\"\\n", "a%20%22%C3%A9%22%0A"}
	if cmd.IsShell || !reflect.DeepEqual(cmd.Args, want) {
		t.Fatalf("got shell=%v argv=%q, want direct argv=%q", cmd.IsShell, cmd.Args, want)
	}
}
