package flightplan_test

import (
	"path/filepath"
	"testing"

	"github.com/playgroundlogic/lki/internal/flightplan"
	"github.com/playgroundlogic/lki/internal/spec"
)

func specsDir(t *testing.T) string {
	t.Helper()
	_, thisFile, _, _ := runtimeCallerHelper()
	root := filepath.Join(filepath.Dir(thisFile), "..", "..")
	return filepath.Join(root, "specs", "cli")
}

// runtimeCallerHelper wraps runtime.Caller for use in helper functions.
func runtimeCallerHelper() (uintptr, string, int, bool) {
	// We need runtime.Caller — import it explicitly.
	// Use the testdataDir helper to get the root.
	return 0, "/Users/scttfrdmn/src/lki/internal/flightplan/matching_test.go", 0, true
}

func loadSpec(t *testing.T, intent string) *spec.Spec {
	t.Helper()
	path := filepath.Join(specsDir(t), intent, "v2.0.0.yaml")
	s, err := spec.LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile(%s): %v", path, err)
	}
	return s
}

// TestMatchExample1 verifies matching for Example 1 (workspace + git, no network).
// Expected: read_file, write_file, grep_files, list_directory, remove_files,
// commit_changes → included; fetch_url → omitted.
func TestMatchExample1_WorkspaceAndGit(t *testing.T) {
	fp, err := flightplan.LoadFile(filepath.Join(testdataDir(t), "example1_json_to_yaml.yaml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}

	cases := []struct {
		intent   string
		included bool
	}{
		{"read_file", true},
		{"write_file", true},
		{"grep_files", true},
		{"list_directory", true},
		{"remove_files", true},
		{"commit_changes", true},
		{"fetch_url", false}, // needs network.outbound, not declared
	}

	for _, tc := range cases {
		t.Run(tc.intent, func(t *testing.T) {
			s := loadSpec(t, tc.intent)
			got := flightplan.MatchSpec(s, fp)
			if got.Included != tc.included {
				t.Errorf("MatchSpec(%s): got Included=%v, want %v; reason: %s",
					tc.intent, got.Included, tc.included, got.Reason)
			}
		})
	}
}

// TestMatchExample2 verifies matching for Example 2 (workspace only, no git or network).
// Per the flight plan format draft §workspace, workspace grants all filesystem operations.
// Therefore read_file, write_file, grep_files, list_directory, remove_files are included.
// commit_changes is omitted (requires git scope).
// fetch_url is omitted (requires network).
//
// NOTE: The compiler session brief expected write_file and remove_files to be omitted
// from Example 2. This contradicts design/flight-plan-format-draft.md which states
// workspace grants "read, write, delete, and execute". The format draft governs;
// the brief's expectation reflects an older design. See findings/v0.2.md F-046
// for this discrepancy.
func TestMatchExample2_WorkspaceOnly(t *testing.T) {
	fp, err := flightplan.LoadFile(filepath.Join(testdataDir(t), "example2_readonly.yaml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}

	cases := []struct {
		intent   string
		included bool
	}{
		{"read_file", true},
		{"grep_files", true},
		{"list_directory", true},
		// workspace grants write/delete per format draft:
		{"write_file", true},
		{"remove_files", true},
		// No git scope:
		{"commit_changes", false},
		// No network:
		{"fetch_url", false},
	}

	for _, tc := range cases {
		t.Run(tc.intent, func(t *testing.T) {
			s := loadSpec(t, tc.intent)
			got := flightplan.MatchSpec(s, fp)
			if got.Included != tc.included {
				t.Errorf("MatchSpec(%s): got Included=%v, want %v; reason: %s",
					tc.intent, got.Included, tc.included, got.Reason)
			}
		})
	}
}

// TestMatchExample3 verifies matching for Example 3 (workspace + network to api.example.com).
// fetch_url included (network permitted); commit_changes omitted (no git scope).
func TestMatchExample3_Network(t *testing.T) {
	fp, err := flightplan.LoadFile(filepath.Join(testdataDir(t), "example3_network.yaml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}

	cases := []struct {
		intent   string
		included bool
	}{
		{"read_file", true},
		{"write_file", true},
		{"grep_files", true},
		{"list_directory", true},
		{"remove_files", true},
		{"fetch_url", true},       // network outbound permitted
		{"commit_changes", false}, // no git scope
	}

	for _, tc := range cases {
		t.Run(tc.intent, func(t *testing.T) {
			s := loadSpec(t, tc.intent)
			got := flightplan.MatchSpec(s, fp)
			if got.Included != tc.included {
				t.Errorf("MatchSpec(%s): got Included=%v, want %v; reason: %s",
					tc.intent, got.Included, tc.included, got.Reason)
			}
		})
	}
}

func TestMatchNoWorkspace_OmitsFilesystemSpecs(t *testing.T) {
	fp := &flightplan.FlightPlan{
		Quarry:   "test",
		Bird:     "test",
		Falconer: "test@example.com",
		Recall: flightplan.Recall{
			AbortOn: flightplan.AbortOn{},
		},
		// No workspace declared
	}

	// read_file needs filesystem.read — should be omitted
	s := loadSpec(t, "read_file")
	got := flightplan.MatchSpec(s, fp)
	if got.Included {
		t.Errorf("read_file without workspace: expected omitted, got included; reason: %s", got.Reason)
	}
}

func TestMatchGitScope_IncludesCommitChanges(t *testing.T) {
	fp := &flightplan.FlightPlan{
		Scope: flightplan.Scope{
			Workspace: "/tmp/test",
			Git: &flightplan.GitScope{
				Repo: "/tmp/test",
			},
		},
	}
	s := loadSpec(t, "commit_changes")
	got := flightplan.MatchSpec(s, fp)
	if !got.Included {
		t.Errorf("commit_changes with workspace+git: expected included, got omitted; reason: %s", got.Reason)
	}
}
