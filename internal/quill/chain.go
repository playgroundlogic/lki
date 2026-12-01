package quill

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Hash chain (schema 0.3, design/v0.3-audit-schema.md §3). Every entry
// after the first in a log carries prev_entry_id, the entry_id of the
// entry before it, inside the hashed body. The cast summary records the
// log's entry count, so a truncated log shows as incomplete.

// NewChainWriter opens a quill log in chain mode. If the file already has
// entries, the chain continues from its last entry.
func NewChainWriter(path string) (*Writer, error) {
	last, count, err := lastEntry(path)
	if err != nil {
		return nil, err
	}
	w, err := NewWriter(path)
	if err != nil {
		return nil, err
	}
	w.chain, w.last, w.count = true, last, count
	return w, nil
}

// SetPrevious makes the next entry link to id (the last entry of the log
// this one continues).
func (w *Writer) SetPrevious(id string) { w.last = id }

// Count is the number of entries in the log, including any written
// before this writer opened it.
func (w *Writer) Count() int { return w.count }

// LastEntryID returns the entry_id of a log's last entry ("" for an empty
// or missing log).
func LastEntryID(path string) (string, error) {
	id, _, err := lastEntry(path)
	return id, err
}

func lastEntry(path string) (string, int, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return "", 0, nil
	}
	if err != nil {
		return "", 0, fmt.Errorf("quill: open %s: %w", path, err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 64*1024*1024)
	last, count := "", 0
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var head struct {
			EntryID string `json:"entry_id"`
		}
		if err := json.Unmarshal(line, &head); err != nil {
			return "", 0, fmt.Errorf("quill: %s line %d: %w", path, count+1, err)
		}
		last = head.EntryID
		count++
	}
	return last, count, sc.Err()
}

// ChainReport is the result of verifying a log.
type ChainReport struct {
	Status    string // "ok" | "incomplete" | "broken" | "unchained" (schema 0.2)
	Entries   int
	BrokenAt  int    // 1-based line of the first failure (Status broken)
	Reason    string // why the log is broken or incomplete
	Continues string // previous_log named by the first entry, if any
}

// VerifyChain recomputes every entry_id in the log at path, checks every
// prev_entry_id link and the summary's entry_count. It reads raw JSON, so
// fields this build doesn't know still count toward the hash.
func VerifyChain(path string) (ChainReport, error) {
	f, err := os.Open(path)
	if err != nil {
		return ChainReport{}, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 64*1024*1024)
	rep := ChainReport{Status: "ok"}
	prev := ""
	chained := false
	var lastType string
	var lastCount int
	line := 0
	for sc.Scan() {
		b := bytes.TrimSpace(sc.Bytes())
		line++
		if len(b) == 0 {
			continue
		}
		m, err := decodeObject(b)
		if err != nil {
			return broken(rep, line, "not a JSON object: "+err.Error()), nil
		}
		rep.Entries++
		id, _ := m["entry_id"].(string)
		body, err := canonicalWithout(m, "entry_id")
		if err != nil {
			return broken(rep, line, err.Error()), nil
		}
		if want := fmt.Sprintf("sha256:%x", sha256.Sum256(body)); id != want {
			return broken(rep, line, fmt.Sprintf("entry_id %q does not match its content (%s)", id, want)), nil
		}
		if v, _ := m["schema_version"].(string); v != "0.2" {
			chained = true
		}
		link, _ := m["prev_entry_id"].(string)
		if rep.Entries == 1 {
			if seg, ok := m["segment"].(map[string]any); ok {
				rep.Continues, _ = seg["previous_log"].(string)
			}
			if link != "" && rep.Continues == "" {
				return broken(rep, line, "first entry links to a previous entry but names no previous_log"), nil
			}
		} else if chained && link != prev {
			return broken(rep, line, fmt.Sprintf("prev_entry_id %q, want %q", link, prev)), nil
		}
		prev = id
		lastType, _ = m["entry_type"].(string)
		lastCount = 0
		if cs, ok := m["cast_summary"].(map[string]any); ok {
			if n, ok := cs["entry_count"].(json.Number); ok {
				if v, err := n.Int64(); err == nil {
					lastCount = int(v)
				}
			}
		}
	}
	if err := sc.Err(); err != nil {
		return ChainReport{}, err
	}
	if !chained {
		rep.Status = "unchained"
		return rep, nil
	}
	switch {
	case lastType != "cast_summary":
		rep.Status, rep.Reason = "incomplete", "the log does not end with a cast summary"
	case lastCount != rep.Entries:
		rep.Status, rep.Reason = "incomplete", fmt.Sprintf("the summary counts %d entries, the log has %d", lastCount, rep.Entries)
	}
	return rep, nil
}

func broken(rep ChainReport, line int, reason string) ChainReport {
	rep.Status, rep.BrokenAt, rep.Reason = "broken", line, reason
	return rep
}

func decodeObject(b []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	return m, nil
}

func canonicalWithout(m map[string]any, key string) ([]byte, error) {
	c := make(map[string]any, len(m))
	for k, v := range m {
		if k != key {
			c[k] = v
		}
	}
	var buf bytes.Buffer
	if err := writeCanonical(&buf, c); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// PreviousSegment returns the segment index and last entry_id of the log
// a new segment continues.
func PreviousSegment(path string) (index int, lastID string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 64*1024*1024)
	first := true
	for sc.Scan() {
		b := bytes.TrimSpace(sc.Bytes())
		if len(b) == 0 {
			continue
		}
		var e struct {
			EntryID string         `json:"entry_id"`
			Segment *SegmentRecord `json:"segment"`
		}
		if err := json.Unmarshal(b, &e); err != nil {
			return 0, "", err
		}
		if first && e.Segment != nil {
			index = e.Segment.Index
		}
		first = false
		lastID = e.EntryID
	}
	return index, lastID, sc.Err()
}

// SegmentName is how a continuing log names the one before it.
func SegmentName(path string) string { return filepath.Base(path) }
