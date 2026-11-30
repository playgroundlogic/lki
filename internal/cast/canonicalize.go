package cast

import (
	"path/filepath"
	"strings"

	"github.com/playgroundlogic/lki/internal/spec"
)

// CanonicalizeFilePaths returns a copy of params with all FilePath@1.x and
// list<FilePath@1.x> parameters canonicalized.
//
// Canonicalization is the "canonicalize once" step that closes the soundness
// gap in F-053: Cedar policy must evaluate the same path that the resolver
// executes against. By canonicalizing before buildPDPQueries AND before
// Execute(), we guarantee they consume the identical canonical form.
//
// Canonicalization steps (per filepath semantics, not Cedar):
//  1. filepath.Abs — resolve relative paths against the workspace directory
//  2. ResolvePath — resolve symlinks (handles macOS /var → /private/var)
//  3. filepath.Clean — normalize . and .. components
//
// If canonicalization fails (e.g. the parent directory doesn't exist),
// the original path is kept. Canonicalization is best-effort for paths
// that don't yet exist (e.g. output files being created).
func CanonicalizeFilePaths(s *spec.Spec, params map[string]any, workspaceDir string) map[string]any {
	result := make(map[string]any, len(params))
	for k, v := range params {
		result[k] = v
	}

	for _, p := range s.Spec.Signature.Inputs {
		val, ok := result[p.Name]
		if !ok || val == nil {
			continue
		}

		switch {
		case isFilePathType(p.Type):
			if s, ok := val.(string); ok && s != "" {
				result[p.Name] = canonicalizePath(s, workspaceDir)
			}
		case isFilePathListType(p.Type):
			base := workspaceDir
			if s.Spec.Intent == "commit_changes" && p.Name == "paths" {
				if repo, ok := params["repository_path"].(string); ok && repo != "" {
					base = canonicalizePath(repo, workspaceDir)
				}
			}
			result[p.Name] = canonicalizePathList(val, base)
		}
	}

	return result
}

// isFilePathType returns true for FilePath@... type references.
func isFilePathType(t string) bool {
	base := t
	if i := strings.Index(base, "@"); i >= 0 {
		base = base[:i]
	}
	return base == "FilePath"
}

// isFilePathListType returns true for list<FilePath@...> type references.
func isFilePathListType(t string) bool {
	if !strings.HasPrefix(t, "list<") {
		return false
	}
	inner := strings.TrimPrefix(strings.TrimSuffix(t, ">"), "list<")
	return isFilePathType(strings.TrimSpace(inner))
}

// canonicalizePath canonicalizes a single filesystem path.
func canonicalizePath(path, workspaceDir string) string {
	// Step 1: make absolute (relative to workspace)
	if !filepath.IsAbs(path) {
		if workspaceDir != "" {
			path = filepath.Join(workspaceDir, path)
		} else {
			// Fall back to process working directory
			if abs, err := filepath.Abs(path); err == nil {
				path = abs
			}
		}
	}

	// Step 2: clean (normalize .., ., double slashes)
	path = filepath.Clean(path)

	// Step 3: resolve symlinks (handles macOS /var → /private/var etc.)
	// ResolvePath is defined in enforcement.go — handles non-existent paths
	// by resolving the nearest existing ancestor.
	return ResolvePath(path)
}

// canonicalizePathList canonicalizes a list-valued FilePath parameter.
func canonicalizePathList(val any, workspaceDir string) any {
	switch v := val.(type) {
	case []string:
		result := make([]string, len(v))
		for i, s := range v {
			result[i] = canonicalizePath(s, workspaceDir)
		}
		return result
	case []any:
		result := make([]any, len(v))
		for i, item := range v {
			if s, ok := item.(string); ok {
				result[i] = canonicalizePath(s, workspaceDir)
			} else {
				result[i] = item
			}
		}
		return result
	}
	return val
}
