package resolver

import (
	"context"
	"reflect"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/playgroundlogic/lki/internal/spec"
)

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
