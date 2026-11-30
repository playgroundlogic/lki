package quill_test

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/quill"
)

var updateVectors = flag.Bool("update-vectors", false, "rewrite entry_id values in testdata/entry_id_vectors.json")

type entryIDVector struct {
	Name    string          `json:"name"`
	Entry   json.RawMessage `json:"entry"`
	EntryID string          `json:"entry_id"`
}

// TestEntryIDVectors checks EntryID against committed test vectors, which
// a second implementation can use to check its canonicalization.
func TestEntryIDVectors(t *testing.T) {
	path := filepath.Join("testdata", "entry_id_vectors.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var vectors []entryIDVector
	if err := json.Unmarshal(data, &vectors); err != nil {
		t.Fatal(err)
	}
	for i := range vectors {
		v := &vectors[i]
		var e quill.Entry
		if err := json.Unmarshal(v.Entry, &e); err != nil {
			t.Fatalf("%s: %v", v.Name, err)
		}
		got, err := quill.EntryID(&e)
		if err != nil {
			t.Fatalf("%s: %v", v.Name, err)
		}
		if *updateVectors {
			v.EntryID = got
			continue
		}
		if got != v.EntryID {
			t.Errorf("%s: entry_id = %s, want %s", v.Name, got, v.EntryID)
		}
		e.EntryID = got
		if err := quill.VerifyEntryID(&e); err != nil {
			t.Errorf("%s: %v", v.Name, err)
		}
	}
	if *updateVectors {
		out, err := json.MarshalIndent(vectors, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(out, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEntryID_IgnoresExistingEntryID(t *testing.T) {
	e := &quill.Entry{SchemaVersion: "0.2", CastID: "c", IntentOutcome: "Allow"}
	a, _ := quill.EntryID(e)
	e.EntryID = "sha256:something-else"
	b, _ := quill.EntryID(e)
	if a != b {
		t.Errorf("entry_id influenced its own hash: %s vs %s", a, b)
	}
	e.EntryID = a
	if err := quill.VerifyEntryID(e); err != nil {
		t.Error(err)
	}
	e.CastID = "tampered"
	if quill.VerifyEntryID(e) == nil {
		t.Error("VerifyEntryID accepted a modified entry")
	}
}

func TestCanonicalBody_NoHTMLEscapingAndNoEntryID(t *testing.T) {
	e := &quill.Entry{EntryID: "x", CastID: "a<b>&c\u2028"}
	body, err := quill.CanonicalBody(e)
	if err != nil {
		t.Fatal(err)
	}
	s := string(body)
	for _, bad := range []string{`\u003c`, `\u003e`, `\u0026`, `\u2028`, `"entry_id"`} {
		if strings.Contains(s, bad) {
			t.Errorf("canonical body contains %s: %s", bad, s)
		}
	}
	if !strings.Contains(s, "a<b>&c\u2028") {
		t.Errorf("canonical body did not keep the string literally: %s", s)
	}
}
