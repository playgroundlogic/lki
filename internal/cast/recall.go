package cast

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/playgroundlogic/lki/internal/quill"
)

// Falconer recall (#65). A falconer recalls a running cast in one of two
// ways: by interrupting the process that runs it (SIGINT or SIGTERM,
// delivered to the cast as context cancellation), or from another
// terminal with `gauntlet recall`, which writes a control file next to the
// cast's quill log. The runtime checks for the file before every stoop.
//
// abort_on.explicit: false turns the control file off: the cast ignores
// it. An interrupt still ends the cast, since the process is stopping,
// but its summary records "interrupted" rather than "explicit", so the
// audit shows the plan's terms weren't used to stop it.

// RecallInterrupted: the host process was interrupted on a plan that
// doesn't accept explicit recall (abort_on.explicit: false).
const RecallInterrupted RecallReason = "interrupted"

var castIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// RecallPath is the control file that asks the cast castID to recall.
func RecallPath(quillDir, castID string) string {
	return filepath.Join(quillDir, castID+".recall")
}

// RecallPath is this cast's recall control file.
func (c *Cast) RecallPath() string { return RecallPath(c.cfg.QuillDir, c.id) }

// CheckExplicitRecall returns RecallExplicit when the falconer has asked
// for recall and the plan accepts explicit recall.
func (c *Cast) CheckExplicitRecall() RecallReason {
	if c.guard() || !c.plan.Recall.AbortOnExplicitRecall {
		return ""
	}
	if _, err := os.Stat(c.RecallPath()); err == nil {
		return RecallExplicit
	}
	return ""
}

// InterruptReason is the recall reason to record when the host process is
// interrupted: RecallExplicit, or RecallInterrupted when the plan doesn't
// accept explicit recall.
func (c *Cast) InterruptReason() RecallReason {
	if c.plan.Recall.AbortOnExplicitRecall {
		return RecallExplicit
	}
	return RecallInterrupted
}

// clearRecall removes the control file. Called when a cast starts (a
// leftover file from an earlier cast with the same ID must not recall it)
// and when it ends.
func (c *Cast) clearRecall() {
	_ = os.Remove(c.RecallPath())
}

// RequestRecall asks the running cast castID, whose quill log is in
// quillDir, to recall before its next stoop. It fails when the cast has no
// quill log there or has already ended.
func RequestRecall(quillDir, castID string) error {
	if !castIDPattern.MatchString(castID) {
		return fmt.Errorf("invalid cast ID %q", castID)
	}
	logPath := filepath.Join(quillDir, castID+".jsonl")
	data, err := os.ReadFile(logPath)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("no cast %s: %s does not exist", castID, logPath)
	}
	if err != nil {
		return fmt.Errorf("read quill log: %w", err)
	}
	// The cast may be appending as we read; a torn last line is skipped.
	for _, line := range strings.Split(string(data), "\n") {
		var e quill.Entry
		if json.Unmarshal([]byte(line), &e) != nil {
			continue
		}
		if e.EntryType == "cast_summary" && e.CastSummary != nil {
			return fmt.Errorf("cast %s has already ended (%s)", castID, e.CastSummary.RecallReason)
		}
	}
	f, err := os.OpenFile(RecallPath(quillDir, castID), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return nil // already requested
	}
	if err != nil {
		return fmt.Errorf("write recall request: %w", err)
	}
	_, werr := fmt.Fprintf(f, "requested_at: %s\n", time.Now().UTC().Format(time.RFC3339))
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	return werr
}
