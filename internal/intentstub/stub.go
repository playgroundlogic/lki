// Package intentstub provides canned results for LKI intent execution.
// Session 3 uses stubs in place of real command execution.
// Session 4 replaces this with the real resolver pipeline (LKI_FORMAT Chapter 11).
//
// The boundary: IntentExecutor is the interface the gauntlet uses.
// The gauntlet calls Execute(intentName, params) and gets back a result.
// In Session 3, stubs return canned data. In Session 4, the real resolver
// is wired in by implementing IntentExecutor with the pipeline.
package intentstub

import (
	"fmt"
	"time"
)

// Result is the outcome of a (stubbed) intent execution.
type Result struct {
	Output   any    // the intent's return value (type depends on intent)
	DurationMS int64
	Error    error  // non-nil for execution failures (distinct from PDP deny)
}

// IntentExecutor executes an intent and returns the result.
// Session 3: StubExecutor. Session 4: real resolver.
type IntentExecutor interface {
	Execute(intentName string, params map[string]any) Result
}

// StubExecutor returns canned results for all known v0.2 CLI intents.
type StubExecutor struct{}

// Execute returns a canned result for the named intent.
func (s *StubExecutor) Execute(intentName string, params map[string]any) Result {
	start := time.Now()
	out := cannedResult(intentName, params)
	return Result{
		Output:     out,
		DurationMS: time.Since(start).Milliseconds() + 1, // at least 1ms
	}
}

// cannedResult returns a plausible stubbed output for each intent.
func cannedResult(intent string, params map[string]any) any {
	switch intent {
	case "read_file":
		path, _ := params["path"].(string)
		return map[string]any{
			"path":    path,
			"content": fmt.Sprintf("[stubbed content of %s]", path),
			"bytes":   42,
		}

	case "write_file":
		path, _ := params["path"].(string)
		return map[string]any{
			"path":          path,
			"bytes_written": 100,
			"result":        "written",
		}

	case "list_directory":
		path, _ := params["path"].(string)
		return map[string]any{
			"path":    path,
			"entries": []map[string]any{
				{"name": "file1.txt", "type": "file", "size": 1024},
				{"name": "file2.yaml", "type": "file", "size": 512},
				{"name": "subdir", "type": "directory"},
			},
			"truncated": false,
		}

	case "grep_files":
		pattern, _ := params["pattern"].(string)
		return map[string]any{
			"pattern": pattern,
			"matches": []map[string]any{
				{"path": "/stubbed/file.go", "line": 42, "text": fmt.Sprintf("// contains %s", pattern)},
			},
			"total_matches": 1,
		}

	case "remove_files":
		return map[string]any{
			"removed": 1,
			"errors":  0,
		}

	case "commit_changes":
		return map[string]any{
			"commit_hash":  "deadbeef1234567890abcdef1234567890abcdef",
			"short_hash":   "deadbeef",
			"branch":       "main",
			"files_changed": 1,
		}

	case "fetch_url":
		url, _ := params["url"].(string)
		return map[string]any{
			"url":           url,
			"status_code":   200,
			"bytes":         1024,
			"content_type":  "application/json",
		}

	default:
		return map[string]any{
			"intent": intent,
			"result": "stubbed",
		}
	}
}
