package resolver_test

import (
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/resolver"
)

func TestInterpolationModifiers(t *testing.T) {
	tests := []struct {
		modifier string
		input    string
		want     string
	}{
		{"shell_quoted_double", "plain café", "\"plain café\""},
		{"shell_quoted_double", "\"\\$\x60\n", "\"\\\"\\\\\\$\\\x60\n\""},
		{"json_escaped", "<café & tea>", "<café & tea>"},
		{"json_escaped", "\"\\\n\t\x01", "\\\"\\\\\\n\\t\\u0001"},
		{"url_encoded", "plain_AZ-09.~", "plain_AZ-09.~"},
		{"url_encoded", "café /+~", "caf%C3%A9%20%2F%2B~"},
		{"url_encoded", "€\n", "%E2%82%AC%0A"},
	}
	for _, tt := range tests {
		t.Run(tt.modifier, func(t *testing.T) {
			got := resolver.ApplyModifierExported(tt.input, tt.modifier)
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestInterpolateString_Plain(t *testing.T) {
	params := map[string]any{"path": "/tmp/test.txt"}
	result, err := resolver.InterpolateStringExported("cat -- {path}", params)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "cat -- /tmp/test.txt" {
		t.Errorf("got %q, want %q", result, "cat -- /tmp/test.txt")
	}
}

func TestInterpolateString_URLAttributes(t *testing.T) {
	params := map[string]any{"url": "https://api.github.com/repos/test"}
	result, err := resolver.InterpolateStringExported("curl {url.scheme}://{url.host}", params)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "curl https://api.github.com" {
		t.Errorf("got %q, want %q", result, "curl https://api.github.com")
	}
}

func TestInterpolateString_ListJoin(t *testing.T) {
	params := map[string]any{"paths": []string{"/tmp/a.txt", "/tmp/b.txt"}}
	result, err := resolver.InterpolateStringExported("rm -- {paths[ ]}", params)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "rm -- /tmp/a.txt /tmp/b.txt" {
		t.Errorf("got %q, want %q", result, "rm -- /tmp/a.txt /tmp/b.txt")
	}
}

func TestInterpolateString_ShellQuote(t *testing.T) {
	params := map[string]any{"message": "hello world's message"}
	result, err := resolver.InterpolateStringExported("{message|shell_quoted}", params)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.HasPrefix(result, "'") || !strings.HasSuffix(result, "'") {
		t.Errorf("expected shell-quoted string, got %q", result)
	}
	if !strings.Contains(result, "world") {
		t.Errorf("content not preserved in shell quote: %q", result)
	}
}

func TestInterpolateString_PathParent(t *testing.T) {
	params := map[string]any{"path": "/tmp/subdir/file.txt"}
	result, err := resolver.InterpolateStringExported("{path.parent}", params)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "/tmp/subdir" {
		t.Errorf("got %q, want /tmp/subdir", result)
	}
}

func TestInterpolateString_DurationSeconds(t *testing.T) {
	params := map[string]any{"timeout": "30s"}
	result, err := resolver.InterpolateStringExported("--max-time {timeout.seconds}", params)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "--max-time 30" {
		t.Errorf("got %q, want '--max-time 30'", result)
	}
}

func TestEvalExpression_IsNull(t *testing.T) {
	params := map[string]any{"output": nil}
	result, err := resolver.EvalExpressionExported("output is null", params)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if !result {
		t.Error("expected output is null to be true")
	}
}

func TestEvalExpression_IsNotNull(t *testing.T) {
	params := map[string]any{"output": "/tmp/out.json"}
	result, err := resolver.EvalExpressionExported("output is not null", params)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if !result {
		t.Error("expected output is not null to be true")
	}
}

func TestEvalExpression_Equality(t *testing.T) {
	params := map[string]any{"mode": "replace", "atomic": true}
	result, err := resolver.EvalExpressionExported("atomic == true and mode == replace", params)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if !result {
		t.Error("expected true for atomic==true and mode==replace")
	}
}

func TestEvalExpression_Inequality(t *testing.T) {
	params := map[string]any{"mode": "append"}
	result, err := resolver.EvalExpressionExported("mode == replace", params)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if result {
		t.Error("expected false for mode==replace when mode==append")
	}
}

func TestNeedsShell_True(t *testing.T) {
	cmds := []string{
		"printf '%s' 'hello' > /tmp/f",
		"git add && git commit",
		"cat file | grep pattern",
		"tmpfile=$(mktemp)",
	}
	for _, cmd := range cmds {
		if !resolver.NeedsShell(cmd) {
			t.Errorf("NeedsShell(%q): expected true", cmd)
		}
	}
}

func TestNeedsShell_False(t *testing.T) {
	cmds := []string{
		"cat -- /tmp/test.txt",
		"rm -rf /tmp/subdir",
		"git commit --message 'hello'",
	}
	for _, cmd := range cmds {
		if resolver.NeedsShell(cmd) {
			t.Errorf("NeedsShell(%q): expected false", cmd)
		}
	}
}

func TestBuildArgv(t *testing.T) {
	result := resolver.BuildArgv("cat -- /tmp/test.txt")
	expected := []string{"cat", "--", "/tmp/test.txt"}
	if len(result) != len(expected) {
		t.Fatalf("argv: got %v, want %v", result, expected)
	}
	for i, v := range result {
		if v != expected[i] {
			t.Errorf("argv[%d]: got %q, want %q", i, v, expected[i])
		}
	}
}

// TestInterpolateTemplate_CommitChanges verifies the full template pipeline
// for commit_changes (a cases-structured template).
func TestInterpolateTemplate_CommitChanges(t *testing.T) {
	s := loadSpec(t, "commit_changes")
	impl := &s.Spec.Implementation[0]
	params := map[string]any{
		"repository_path": "/tmp/repo",
		"message":         "Test commit",
		"allow_empty":     false,
		"sign":            false,
		"paths":           nil,
	}
	cmd, err := resolver.InterpolateTemplate(s, impl, params)
	if err != nil {
		t.Fatalf("InterpolateTemplate: %v", err)
	}
	if !strings.Contains(cmd, "git commit") {
		t.Errorf("expected 'git commit' in command: %q", cmd)
	}
	if !strings.Contains(cmd, "Test commit") {
		t.Errorf("expected message in command: %q", cmd)
	}
}

// TestInterpolateTemplate_ReadFile verifies simple template interpolation.
func TestInterpolateTemplate_ReadFile(t *testing.T) {
	s := loadSpec(t, "read_file")
	impl := &s.Spec.Implementation[0]
	params := map[string]any{
		"path":     "/tmp/test.txt",
		"encoding": "utf_8",
		"max_size": "10MB",
	}
	cmd, err := resolver.InterpolateTemplate(s, impl, params)
	if err != nil {
		t.Fatalf("InterpolateTemplate: %v", err)
	}
	if !strings.Contains(cmd, "/tmp/test.txt") {
		t.Errorf("expected path in command: %q", cmd)
	}
}
