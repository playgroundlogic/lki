package quill

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Writer appends quill entries to a JSONL file.
type Writer struct {
	path string
	f    *os.File
	// chain mode (schema 0.3): link each entry to the last and fsync.
	chain bool
	last  string
	count int
}

// NewWriter opens (or creates) the quill log file at the given path.
// The directory is created if it does not exist.
func NewWriter(path string) (*Writer, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, fmt.Errorf("quill: mkdir %s: %w", filepath.Dir(path), err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return nil, fmt.Errorf("quill: open %s: %w", path, err)
	}
	return &Writer{path: path, f: f}, nil
}

// Write appends one quill entry to the log.
// It computes entry_id before writing if not already set.
func (w *Writer) Write(e *Entry) error {
	if w.chain && e.PrevEntryID == "" && w.last != "" {
		e.PrevEntryID = w.last
	}
	if e.EntryID == "" {
		id, err := EntryID(e)
		if err != nil {
			return fmt.Errorf("quill: compute entry_id: %w", err)
		}
		e.EntryID = id
	}
	data, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("quill: marshal entry: %w", err)
	}
	if _, err := fmt.Fprintf(w.f, "%s\n", data); err != nil {
		return err
	}
	if w.chain {
		// A chained entry counts as written only once it is on disk.
		if err := w.f.Sync(); err != nil {
			return fmt.Errorf("quill: sync %s: %w", w.path, err)
		}
		w.last = e.EntryID
		w.count++
	}
	return nil
}

// Close flushes and closes the quill log.
func (w *Writer) Close() error {
	return w.f.Close()
}

// QuillPath returns the standard quill log path for a cast.
// Convention: .lki/quills/<cast_id>.jsonl relative to the working directory.
func QuillPath(castID string) string {
	return filepath.Join(".lki", "quills", castID+".jsonl")
}

// Now returns the current time as an RFC3339 string with millisecond precision.
func Now() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
}

// NowFrom formats a time.Time as RFC3339 with milliseconds.
func NowFrom(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

// sessionTag names the entry's session in summary lines: "cast/<id>", or
// "guard/<session-id>" for a guard session, whose entries have no cast_id.
func (e *Entry) sessionTag() string {
	if e.CastID == "" && e.Principal.SessionID != "" {
		return "guard/" + e.Principal.SessionID
	}
	return "cast/" + e.CastID
}

// SummaryLine formats a quill entry as a one-line human-readable summary.
// Format per format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md §Live quill emission:
//
//	cast/8f2a3b4c stoop/03 Filesystem::Write /path/to/file   ALLOW   4ms
//	cast/8f2a3b4c stoop/08 Network::Outbound api.example.com:443/https   THWART   policy: no-network-permitted
func SummaryLine(e *Entry) string {
	if e.EntryType == "execution" && e.Execution != nil {
		return fmt.Sprintf("%s stoop/%02d executed   %s   %dms", e.sessionTag(), e.StoopNumber, e.Execution.Result, e.Execution.DurationMS)
	}
	// Build the resource/target description
	target := ""
	if len(e.PDPDecisions) > 0 {
		// Describe the decision that determined the outcome: the first
		// Deny for a thwarted stoop, otherwise the first decision.
		d := e.PDPDecisions[0]
		for _, cand := range e.PDPDecisions {
			if cand.Decision == "Deny" {
				d = cand
				break
			}
		}
		// Extract action name (strip Lki::Action:: prefix) and resource ID
		action := d.CedarRequest.Action
		if idx := strings.LastIndex(action, "\""); idx > 0 {
			// Has quoted form: Lki::Action::"Filesystem::Write"
			start := strings.LastIndex(action[:idx], "\"")
			if start >= 0 {
				action = action[start+1 : idx]
			}
		}
		resourceID := d.CedarRequest.Resource
		// Strip entity type prefix: Lki::FilePath::"/path" → /path
		if ridx := strings.LastIndex(resourceID, "\""); ridx > 0 {
			rstart := strings.LastIndex(resourceID[:ridx], "\"")
			if rstart >= 0 {
				resourceID = resourceID[rstart+1 : ridx]
			}
		}
		target = action + " " + resourceID
	} else if e.EntryType != "cast_summary" && e.Intent.Name != "" {
		// No policy decision (for example, a request rejected for its
		// inputs): name the intent.
		target = e.Intent.Name
	} else if e.EntryType == "cast_summary" && e.CastSummary != nil {
		return fmt.Sprintf("%s recall  %s", e.sessionTag(), e.CastSummary.RecallReason)
	}

	outcome := strings.ToUpper(e.IntentOutcome)
	if outcome == "DENY" {
		outcome = "THWART"
		// Add determining policy info
		for _, d := range e.PDPDecisions {
			if d.Decision == "Deny" && len(d.DeterminingPolicies) > 0 {
				outcome += "   policy: " + strings.Join(d.DeterminingPolicies, ",")
				break
			}
		}
	}

	durationStr := "0ms"
	if e.Execution != nil {
		durationStr = fmt.Sprintf("%dms", e.Execution.DurationMS)
	} else if len(e.PDPDecisions) > 0 {
		var totalMS int64
		for _, d := range e.PDPDecisions {
			totalMS += d.EvaluationDurationMS
		}
		durationStr = fmt.Sprintf("%dms", totalMS)
	}

	return fmt.Sprintf("%s stoop/%02d %s   %s   %s",
		e.sessionTag(), e.StoopNumber, target, outcome, durationStr)
}

// ReadAll reads all quill entries from a JSONL file at path.
func ReadAll(path string) ([]*Entry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var entries []*Entry
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		var e Entry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			return nil, fmt.Errorf("quill parse: %w", err)
		}
		entries = append(entries, &e)
	}
	return entries, nil
}
