package resolver_test

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/playgroundlogic/lki/internal/resolver"
	"github.com/playgroundlogic/lki/internal/spec"
)

// knownExampleFailures lists examples that do not resolve to their
// expected_command today, keyed by "<intent>#<index>", with the issues
// that explain them. Remove an entry when its example starts matching;
// the test fails on stale entries so the list stays accurate.
var knownExampleFailures = map[string]string{
	"commit_changes#2": "#96 mapping refs, #46 author_combined",
	"fetch_url#1":      "#96 mapping refs",
	"fetch_url#2":      "#46 header expansion",
	"grep_files#0":     "#98 example contradicts intent, #96",
	"grep_files#1":     "#97 ordered comparison, #96",
	"grep_files#2":     "#98 example flag order, #96",
	"grep_files#3":     "#96 mapping refs, #97",
	"list_directory#1": "#96 mapping refs",
	"write_file#2":     "#96 mapping refs",
	"write_file#3":     "#96 mapping refs",
}

// TestExamplesResolveToExpectedCommand resolves every Chapter 13 example
// in specs/cli and compares it with its expected_command (#50).
func TestExamplesResolveToExpectedCommand(t *testing.T) {
	specs, err := spec.LoadDir(filepath.Join(repoRoot(t), "specs", "cli"))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	total, matched := 0, 0
	for _, s := range specs {
		for i, ex := range s.Spec.Examples {
			key := fmt.Sprintf("%s#%d", s.Spec.Intent, i)
			seen[key] = true
			total++
			res, err := resolver.ResolveExample(s, ex)
			if err != nil {
				t.Errorf("%s: %v", key, err)
				continue
			}
			reason, known := knownExampleFailures[key]
			switch {
			case res.Match && known:
				t.Errorf("%s now matches; remove it from knownExampleFailures (%s)", key, reason)
			case res.Match:
				matched++
			case known:
				t.Logf("%s: known mismatch (%s)", key, reason)
			default:
				t.Errorf("%s (%q) does not resolve to expected_command [%s]\n got:  %q\n want: %q",
					key, ex.Description, res.Tool, res.Got, res.Want)
			}
		}
	}
	for key := range knownExampleFailures {
		if !seen[key] {
			t.Errorf("knownExampleFailures has %s, which is not an example", key)
		}
	}
	t.Logf("%d of %d examples match", matched, total)
}
