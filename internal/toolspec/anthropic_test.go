package toolspec_test

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/spec"
	"github.com/playgroundlogic/lki/internal/toolspec"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(thisFile), "..", "..")
}

func loadSpec(t *testing.T, intent string) *spec.Spec {
	t.Helper()
	path := filepath.Join(repoRoot(t), "specs", "cli", intent, "v2.0.0.yaml")
	s, err := spec.LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile(%s): %v", path, err)
	}
	return s
}

func TestFromSpec_FetchURL(t *testing.T) {
	s := loadSpec(t, "fetch_url")
	def := toolspec.FromSpec(s)

	// Name
	if def.Name != "fetch_url" {
		t.Errorf("Name: got %q, want fetch_url", def.Name)
	}

	// Description length
	words := len(strings.Fields(def.Description))
	if words < 100 {
		t.Errorf("Description word count: got %d, want >= 100", words)
	}
	if words > 600 {
		t.Errorf("Description word count: got %d, want <= 600", words)
	}

	// Description must include the one-liner
	if !strings.Contains(def.Description, "HTTP") {
		t.Error("Description missing HTTP mention")
	}

	// Description should include at least one example pattern
	if !strings.Contains(def.Description, "Example") && !strings.Contains(def.Description, "example") {
		t.Error("Description missing example content")
	}

	// Description should include anti-pattern warning
	if !strings.Contains(strings.ToLower(def.Description), "do not") &&
		!strings.Contains(strings.ToLower(def.Description), "not use") {
		t.Error("Description missing anti-pattern warning")
	}

	// InputSchema
	schema := def.InputSchema
	if schema.Type != "object" {
		t.Errorf("Schema.Type: got %q, want object", schema.Type)
	}

	// All 6 parameters
	params := []string{"url", "output", "headers", "method", "timeout", "follow_redirects"}
	for _, p := range params {
		if _, ok := schema.Properties[p]; !ok {
			t.Errorf("Schema.Properties missing %q", p)
		}
	}

	// url is required
	urlRequired := false
	for _, r := range schema.Required {
		if r == "url" {
			urlRequired = true
		}
	}
	if !urlRequired {
		t.Error("url not in required list")
	}

	// output is optional
	outputRequired := false
	for _, r := range schema.Required {
		if r == "output" {
			outputRequired = true
		}
	}
	if outputRequired {
		t.Error("output should NOT be in required list (it's optional)")
	}

	// timeout has Duration pattern
	timeout, ok := schema.Properties["timeout"]
	if !ok {
		t.Fatal("timeout property missing")
	}
	if timeout.Pattern == "" {
		t.Error("timeout.Pattern is empty; should have Duration pattern")
	}
	if timeout.Type != "string" {
		t.Errorf("timeout.Type: got %q, want string", timeout.Type)
	}

	// method has enum values
	method, ok := schema.Properties["method"]
	if !ok {
		t.Fatal("method property missing")
	}
	if len(method.Enum) == 0 {
		t.Error("method.Enum is empty; should have GET/HEAD")
	}
}

func TestFromSpec_CommitChanges(t *testing.T) {
	s := loadSpec(t, "commit_changes")
	def := toolspec.FromSpec(s)

	if def.Name != "commit_changes" {
		t.Errorf("Name: got %q", def.Name)
	}

	// repository_path required, paths optional
	if _, ok := def.InputSchema.Properties["repository_path"]; !ok {
		t.Error("repository_path missing from schema")
	}
	if _, ok := def.InputSchema.Properties["paths"]; !ok {
		t.Error("paths missing from schema")
	}
	if _, ok := def.InputSchema.Properties["message"]; !ok {
		t.Error("message missing from schema")
	}

	// paths should be an array type
	paths := def.InputSchema.Properties["paths"]
	if paths.Type != "array" {
		t.Errorf("paths.Type: got %q, want array", paths.Type)
	}
	if paths.Items == nil {
		t.Error("paths.Items is nil (should be FilePath property)")
	}
}

func TestFromSpec_AllSpecsProduceDefs(t *testing.T) {
	intents := []string{"fetch_url", "read_file", "grep_files", "list_directory",
		"remove_files", "commit_changes", "write_file"}

	for _, intent := range intents {
		t.Run(intent, func(t *testing.T) {
			s := loadSpec(t, intent)
			def := toolspec.FromSpec(s)

			if def.Name == "" {
				t.Error("Name is empty")
			}
			if def.Description == "" {
				t.Error("Description is empty")
			}
			if def.InputSchema.Type != "object" {
				t.Errorf("InputSchema.Type: got %q, want object", def.InputSchema.Type)
			}
			if len(def.InputSchema.Properties) == 0 {
				t.Error("InputSchema.Properties is empty")
			}
			words := len(strings.Fields(def.Description))
			if words < 50 {
				t.Errorf("Description suspiciously short: %d words", words)
			}
		})
	}
}

func TestToAnthropicTool_FetchURL(t *testing.T) {
	s := loadSpec(t, "fetch_url")
	def := toolspec.FromSpec(s)
	tool := toolspec.ToAnthropicTool(def)

	if tool.Name != "fetch_url" {
		t.Errorf("Name: got %q", tool.Name)
	}
	if !tool.Description.Valid() {
		t.Error("Description not set")
	}
	// Properties should be a map[string]any
	if tool.InputSchema.Properties == nil {
		t.Error("InputSchema.Properties is nil")
	}
	props, ok := tool.InputSchema.Properties.(map[string]any)
	if !ok {
		t.Errorf("InputSchema.Properties type: got %T, want map[string]any", tool.InputSchema.Properties)
	}
	if _, exists := props["url"]; !exists {
		t.Error("url missing from Anthropic schema properties")
	}
}

func TestToAnthropicTools_AllSpecs(t *testing.T) {
	intents := []string{"fetch_url", "read_file", "grep_files", "list_directory",
		"remove_files", "commit_changes", "write_file"}

	var specs []*spec.Spec
	for _, intent := range intents {
		specs = append(specs, loadSpec(t, intent))
	}

	defs := toolspec.FromSpecs(specs)
	if len(defs) != 7 {
		t.Fatalf("FromSpecs: got %d defs, want 7", len(defs))
	}

	tools := toolspec.ToAnthropicTools(defs)
	if len(tools) != 7 {
		t.Fatalf("ToAnthropicTools: got %d tools, want 7", len(tools))
	}

	for i, tool := range tools {
		if tool.OfTool == nil {
			t.Errorf("tools[%d].OfTool is nil", i)
		}
		if tool.OfTool.Name == "" {
			t.Errorf("tools[%d].OfTool.Name is empty", i)
		}
	}
}

// TestSchemaTypes verifies specific LKI type mappings.
func TestSchemaTypes(t *testing.T) {
	cases := []struct {
		intent   string
		param    string
		wantType string
	}{
		{"fetch_url", "url", "string"},               // URL@1.x → string (format: uri)
		{"fetch_url", "timeout", "string"},           // Duration@1.x → string (with pattern)
		{"fetch_url", "method", "string"},            // enum<GET, HEAD> → string (with enum)
		{"fetch_url", "output", "string"},            // FilePath@1.x → string
		{"fetch_url", "headers", "object"},           // map<string,string> → object
		{"commit_changes", "paths", "array"},         // list<FilePath@1.x> → array
		{"commit_changes", "allow_empty", "boolean"}, // bool → boolean
	}

	for _, tc := range cases {
		t.Run(tc.intent+"/"+tc.param, func(t *testing.T) {
			s := loadSpec(t, tc.intent)
			def := toolspec.FromSpec(s)
			prop, ok := def.InputSchema.Properties[tc.param]
			if !ok {
				t.Fatalf("property %q not found in schema", tc.param)
			}
			if prop.Type != tc.wantType {
				t.Errorf("type: got %q, want %q", prop.Type, tc.wantType)
			}
		})
	}
}
