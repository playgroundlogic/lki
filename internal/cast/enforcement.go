package cast

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/playgroundlogic/lki/internal/pdp"
	"github.com/playgroundlogic/lki/internal/spec"
)

// buildPDPQueries constructs all Cedar authorization queries for a stoop.
// One stoop may produce N queries (one per required capability), enforcing
// intent-level atomicity per LKI_FORMAT Chapter 11.2.7 (F-006).
//
// The mapping from intent capability to Cedar query:
//
//	filesystem.read  → Lki::Action::"Filesystem::Read"   resource=FilePath
//	filesystem.write → Lki::Action::"Filesystem::Write"  resource=FilePath
//	filesystem.delete → Lki::Action::"Filesystem::Delete" resource=FilePath
//	network.outbound → Lki::Action::"Network::Outbound"   resource=Host
//	state_mutation.git → Lki::Action::"StateMutation::Write::Git" resource=GitRepository
//	process.spawn → Lki::Action::"Process::Spawn"         resource=Tool
//
// Parameters are mapped to entity IDs and attributes using the spec's
// parameter declarations. When a capability uses interpolation (e.g. {path}),
// the actual parameter value from the tool call is used.
func buildPDPQueries(s *spec.Spec, toolInput map[string]any, plan pdpPrincipal, castID string) ([]PDPQuery, error) {
	return buildPDPQueriesWith(s, toolInput, plan, castID, v02Fields{toolInput})
}

// buildPDPQueriesWith builds the queries using ev to evaluate capability
// fields: the frozen v0.2 helpers, or internal/semantics for format 0.3.
func buildPDPQueriesWith(s *spec.Spec, toolInput map[string]any, plan pdpPrincipal, castID string, ev fieldEvaluator) ([]PDPQuery, error) {
	var queries []PDPQuery
	cap := s.Spec.Capability

	// Principal entity — the cast's bird+falconer acts as the principal
	principal := pdp.Entity{
		Type: "Lki::Principal",
		ID:   plan.principalID,
		Attributes: map[string]any{
			"id":          plan.principalID,
			"labels":      plan.labels,
			"working_dir": plan.workingDir,
			"session_id":  plan.sessionID,
		},
	}

	// Base context carried on every query
	baseCtx := func(intentName, intentVersion, purpose string) map[string]any {
		return map[string]any{
			"intent_name":    intentName,
			"intent_version": intentVersion,
			"purpose":        purpose,
		}
	}

	intentName := s.Spec.Intent
	intentVersion := s.Spec.IntentVersion

	capIdx := 0

	// ── Network capabilities ──────────────────────────────────────────────
	for _, n := range cap.Network {
		if n.Direction != "outbound" {
			continue // inbound not supported
		}
		// Check required_if condition (simplified: skip if there's a condition we can't evaluate)
		if n.RequiredIf != "" && !ev.required(n.RequiredIf) {
			continue
		}

		// Resolve host from interpolation or literal
		host := ev.interp(n.Host)
		if host == "" {
			host = "unknown-host"
		}
		// Strip port from host if present (e.g. "api.example.com:443" → "api.example.com")
		hostOnly := host
		if name, _, err := net.SplitHostPort(host); err == nil {
			hostOnly = name
		}

		// Resolve port
		portVal := ev.interp(n.Port)
		port := int64(443) // default
		if portVal != "" && portVal != "{url.port}" {
			fmt.Sscanf(portVal, "%d", &port)
		}

		// Resolve protocol
		protocol := ev.interp(n.Protocol)
		if protocol == "" || strings.Contains(protocol, "{") {
			protocol = "https"
		}

		ctx := baseCtx(intentName, intentVersion, n.Purpose)
		ctx["port"] = port
		ctx["protocol"] = protocol

		// Resource bounds from parameters
		for _, p := range s.Spec.Signature.Inputs {
			if p.IsResourceBound {
				if v, ok := toolInput[p.Name]; ok {
					ctx[p.Name+"_bound"] = durationToSeconds(fmt.Sprintf("%v", v))
				}
			}
		}

		q := PDPQuery{
			CapabilitySource: fmt.Sprintf("network[%d]", capIdx),
			Query: pdp.Query{
				Principal: principal,
				Action:    `Lki::Action::"Network::Outbound"`,
				Resource: pdp.Entity{
					Type: "Lki::Host",
					ID:   hostOnly,
					Attributes: map[string]any{
						"fqdn":        hostOnly,
						"is_loopback": isLoopback(hostOnly),
						"is_private":  isPrivate(hostOnly),
						"is_metadata": isMetadata(hostOnly),
					},
				},
				Context: ctx,
			},
		}
		queries = append(queries, q)
		capIdx++
	}

	// ── Filesystem capabilities ───────────────────────────────────────────
	fsIdx := 0
	for _, f := range cap.Filesystem {
		if f.RequiredIf != "" && !ev.required(f.RequiredIf) {
			continue
		}

		actionName := filesystemAction(f.Operation)

		// Resolve paths — may be a list or a single interpolation
		paths, err := ev.paths(f.Paths)
		if err != nil {
			return nil, err
		}
		if len(paths) == 0 {
			paths = []string{"/unknown"}
		}

		purpose := f.Purpose
		if purpose == "" {
			purpose = "user_facing"
		}

		for _, path := range paths {
			ctx := baseCtx(intentName, intentVersion, purpose)
			ctx["recursive"] = boolValue(f.Recursive)
			ctx["follow_symlinks"] = boolValue(f.FollowSymlinks)

			// Add resource-bound parameters
			for _, p := range s.Spec.Signature.Inputs {
				if p.IsResourceBound {
					if v, ok := toolInput[p.Name]; ok {
						ctx[p.Name+"_bound"] = durationToSeconds(fmt.Sprintf("%v", v))
					}
				}
			}

			q := PDPQuery{
				CapabilitySource: fmt.Sprintf("filesystem[%d]", fsIdx),
				Query: pdp.Query{
					Principal: principal,
					Action:    fmt.Sprintf(`Lki::Action::"%s"`, actionName),
					Resource: pdp.Entity{
						Type:       "Lki::FilePath",
						ID:         path,
						Attributes: filePathAttributes(path, plan.workingDir),
					},
					Context: ctx,
				},
			}
			queries = append(queries, q)
		}
		fsIdx++
	}

	// ── StateMutation capabilities ────────────────────────────────────────
	for smIdx, sm := range cap.StateMutation {
		if sm.RequiredIf != "" && !ev.required(sm.RequiredIf) {
			continue
		}

		if strings.HasPrefix(sm.ResourceType, "GitRepository") {
			// Resolve resource identifier
			repoPath := ev.interp(sm.ResourceIdentifier)
			if repoPath == "" {
				if v, ok := toolInput["repository_path"].(string); ok {
					repoPath = v
				} else {
					repoPath = plan.workingDir
				}
			}

			repoPath = canonicalizePath(repoPath, plan.workingDir)
			state, err := observeGit(repoPath)
			if err != nil {
				return nil, err
			}
			paths, err := gitPolicyPaths(repoPath, toolInput["paths"], state.staged)
			if err != nil {
				return nil, err
			}
			for i, path := range paths {
				fileCtx := baseCtx(intentName, intentVersion, "implementation_detail")
				fileCtx["recursive"] = false
				fileCtx["follow_symlinks"] = false
				queries = append(queries, PDPQuery{
					CapabilitySource: fmt.Sprintf("state_mutation[%d].paths[%d]", smIdx, i),
					Query: pdp.Query{
						Principal: principal,
						Action:    `Lki::Action::"Filesystem::Write"`,
						Resource: pdp.Entity{
							Type:       "Lki::FilePath",
							ID:         path,
							Attributes: filePathAttributes(path, plan.workingDir),
						},
						Context: fileCtx,
					},
				})
			}
			ctx := baseCtx(intentName, intentVersion, sm.Purpose)
			ctx["operation"] = "commit" // git write = commit operation
			ctx["visibility"] = sm.Visibility
			ctx["durability"] = sm.Durability
			ctx["reversibility"] = sm.Reversibility
			message, _ := toolInput["message"].(string)
			subject, _, _ := strings.Cut(message, "\n")
			ctx["message_subject_length"] = int64(utf8.RuneCountInString(strings.TrimSpace(subject)))
			ctx["files_affected_count"] = int64(len(paths))

			q := PDPQuery{
				CapabilitySource: fmt.Sprintf("state_mutation[%d]", smIdx),
				Query: pdp.Query{
					Principal: principal,
					Action:    `Lki::Action::"StateMutation::Write::Git"`,
					Resource: pdp.Entity{
						Type: "Lki::GitRepository",
						ID:   repoPath,
						Attributes: map[string]any{
							"canonical_path":            repoPath,
							"working_dir_rooted":        IsWithinDir(ResolvePath(repoPath), ResolvePath(plan.workingDir)),
							"current_branch":            state.branch,
							"has_uncommitted_changes":   state.hasChanges,
							"is_detached_head":          state.detached,
							"has_in_progress_operation": state.inProgress,
							"remote_count":              state.remoteCount,
						},
					},
					Context: ctx,
				},
			}
			queries = append(queries, q)
		}
		// FilePath mutations handled as filesystem ops; skip here
	}

	// ── Process capabilities ──────────────────────────────────────────────
	for procIdx, p := range cap.Process {
		if p.Operation != "spawn" {
			continue
		}
		if p.RequiredIf != "" && !ev.required(p.RequiredIf) {
			continue
		}
		// Git spawn subsumed by git scope — skip if there's also a state_mutation.git
		hasGitMutation := false
		for _, sm := range cap.StateMutation {
			if strings.HasPrefix(sm.ResourceType, "GitRepository") {
				hasGitMutation = true
			}
		}
		if p.Target == "git" && hasGitMutation {
			continue
		}
		// implementation_detail spawns subsumed by workspace
		if p.Purpose == "implementation_detail" && len(cap.Filesystem) > 0 {
			continue
		}

		ctx := baseCtx(intentName, intentVersion, p.Purpose)
		ctx["uid_required"] = p.UIDRequired
		if ctx["uid_required"] == "" {
			ctx["uid_required"] = "current"
		}
		ctx["arg_count"] = int64(3)

		q := PDPQuery{
			CapabilitySource: fmt.Sprintf("process[%d]", procIdx),
			Query: pdp.Query{
				Principal: principal,
				Action:    `Lki::Action::"Process::Spawn"`,
				Resource: pdp.Entity{
					Type: "Lki::Tool",
					ID:   p.Target,
					Attributes: map[string]any{
						"name":               p.Target,
						"is_system_critical": isSystemCriticalTool(p.Target),
						"version_available":  "unknown",
					},
				},
				Context: ctx,
			},
		}
		queries = append(queries, q)
		_ = procIdx
	}

	if err := ev.failure(); err != nil {
		return nil, err
	}
	return queries, nil
}

// EvaluateStoop evaluates all PDP queries for a stoop and returns the results.
// Per Chapter 11.2.7 (F-006): atomicity requires ALL queries to Allow;
// any Deny fails the stoop.
func EvaluateStoop(c *Cast, queries []PDPQuery) ([]PDPQuery, bool, error) {
	result := make([]PDPQuery, len(queries))
	allAllow := true

	for i, q := range queries {
		start := time.Now()
		decision, err := pdp.Evaluate(c.schema, c.policies, q.Query)
		elapsed := time.Since(start).Milliseconds()
		if err != nil {
			return nil, false, fmt.Errorf("PDP evaluate %s: %w", q.CapabilitySource, err)
		}
		result[i] = PDPQuery{
			CapabilitySource: q.CapabilitySource,
			Query:            q.Query,
			Decision:         decision,
			DurationMS:       elapsed,
		}
		if !decision.Allowed {
			allAllow = false
			// Per atomicity rule: if any Deny, fail immediately.
			// Continue evaluating to collect all decisions for the audit log.
		}
	}
	return result, allAllow, nil
}

// ── Helper functions ──────────────────────────────────────────────────────────

type pdpPrincipal struct {
	principalID string
	labels      []string
	workingDir  string
	sessionID   string
}

func filesystemAction(operation string) string {
	switch operation {
	case "read":
		return "Filesystem::Read"
	case "write":
		return "Filesystem::Write"
	case "delete":
		return "Filesystem::Delete"
	case "execute":
		return "Filesystem::Execute"
	default:
		return "Filesystem::Read"
	}
}

// Classify shipped CLI tools until the tool registry (#78) supplies this
// attribute. Unknown tools conservatively receive the critical classification.
func isSystemCriticalTool(tool string) bool {
	switch tool {
	case "git", "curl", "wget", "cat", "find", "ls", "rg", "grep", "rm", "mv", "mktemp", "mkdir", "chmod", "sync":
		return false
	default:
		return true
	}
}

// resolveInterp resolves {param_name} interpolations in a string from toolInput.
// Handles whole-string interpolations like "{path}" and partial ones like "{repo}/.git".
func resolveInterp(s string, input map[string]any) string {
	if !strings.Contains(s, "{") {
		return s
	}
	// Replace all {param} and {param.attr} occurrences in the string
	result := s
	for {
		start := strings.Index(result, "{")
		if start < 0 {
			break
		}
		end := strings.Index(result[start:], "}")
		if end < 0 {
			break
		}
		end += start
		inner := result[start+1 : end]

		var replacement string
		if dot := strings.Index(inner, "."); dot > 0 {
			param := inner[:dot]
			attr := inner[dot+1:]
			if v, ok := input[param]; ok {
				replacement = extractAttr(fmt.Sprintf("%v", v), attr)
			} else {
				// Can't resolve — leave as-is and stop
				break
			}
		} else {
			if v, ok := input[inner]; ok {
				// For list values in mid-string context, take first element
				replacement = firstStringValue(v)
			} else {
				break
			}
		}
		result = result[:start] + replacement + result[end+1:]
	}
	return result
}

// firstStringValue returns the first string element of a value that may be
// a string, []string, or []any.
func firstStringValue(v any) string {
	switch val := v.(type) {
	case string:
		return val
	case []string:
		if len(val) > 0 {
			return val[0]
		}
	case []any:
		if len(val) > 0 {
			if s, ok := val[0].(string); ok {
				return s
			}
		}
	}
	return fmt.Sprintf("%v", v)
}

// extractAttr returns an attribute of a parameter value: a FilePath
// attribute (parent, basename, canonical) or a URL attribute (host, port,
// scheme, ...). FilePath parameters are already canonical when capability
// paths are resolved (CanonicalizeFilePaths runs first).
func extractAttr(value, attr string) string {
	switch attr {
	case "parent":
		if value == "" {
			return ""
		}
		return filepath.Dir(value)
	case "basename":
		if value == "" {
			return ""
		}
		return filepath.Base(value)
	case "canonical":
		return value
	}
	return spec.URLAttribute(value, attr)
}

// resolveFilePaths returns the concrete file paths from a capability's paths field.
// Handles: literal string, "{param}" interpolation that may resolve to a list,
// list of strings (each possibly with interpolation).
func resolveFilePaths(pathsField any, input map[string]any) []string {
	if pathsField == nil {
		return nil
	}
	switch v := pathsField.(type) {
	case string:
		// May be "{paths}" where paths is a list param
		if strings.Contains(v, "{") {
			// Extract param name
			inner := v
			if strings.HasPrefix(inner, "{") && strings.HasSuffix(inner, "}") {
				inner = inner[1 : len(inner)-1]
				// Handle attribute access: strip .attr
				if dot := strings.Index(inner, "."); dot > 0 {
					inner = inner[:dot]
				}
				// Look up in input — may be []string, []any, or string
				if val, ok := input[inner]; ok {
					return toStringSlice(val)
				}
			}
		}
		// Plain string or unresolvable interpolation
		resolved := resolveInterp(v, input)
		if resolved != "" && !strings.HasPrefix(resolved, "[") {
			return []string{resolved}
		}
		return nil
	case []any:
		var result []string
		for _, item := range v {
			if s, ok := item.(string); ok {
				resolved := resolveInterp(s, input)
				if resolved != "" {
					result = append(result, resolved)
				}
			}
		}
		return result
	case []string:
		return v
	}
	return nil
}

// toStringSlice converts various slice/string types to []string.
func toStringSlice(v any) []string {
	switch val := v.(type) {
	case []string:
		return val
	case []any:
		result := make([]string, 0, len(val))
		for _, item := range val {
			if s, ok := item.(string); ok {
				result = append(result, s)
			}
		}
		return result
	case string:
		if val != "" {
			return []string{val}
		}
	}
	return nil
}

// filePathAttributes returns observed attributes for a FilePath entity.
// Resolves symlinks before comparison so macOS /var → /private/var paths
// match correctly.
func filePathAttributes(path, workingDir string) map[string]any {
	// Resolve symlinks for accurate prefix comparison
	resolvedPath := ResolvePath(path)
	resolvedWorkingDir := ResolvePath(workingDir)
	isWithin := IsWithinDir(resolvedPath, resolvedWorkingDir)
	isSystem := isSystemPath(resolvedPath)
	_, statErr := os.Stat(resolvedPath)
	attrs := map[string]any{
		"canonical":             path,
		"is_absolute":           strings.HasPrefix(path, "/"),
		"extension":             pathExtension(path),
		"is_system_path":        isSystem,
		"is_within_working_dir": isWithin,
		"is_writable_by_policy": !isSystem,
	}
	if statErr == nil || os.IsNotExist(statErr) {
		attrs["exists"] = statErr == nil
	}
	return attrs
}

// resolvePath resolves symlinks in a path, falling back to the original
// if resolution fails (e.g. path doesn't exist yet).
// IsWithinDir reports whether path is root or lies beneath it. Both are
// compared after filepath.Clean, on whole path components: "/a/b" is not
// within "/a/bc". An empty root contains nothing. Callers pass resolved
// (symlink-free) paths.
func IsWithinDir(path, root string) bool {
	if path == "" || root == "" {
		return false
	}
	path, root = filepath.Clean(path), filepath.Clean(root)
	if path == root {
		return true
	}
	if !strings.HasSuffix(root, string(filepath.Separator)) {
		root += string(filepath.Separator)
	}
	return strings.HasPrefix(path, root)
}

// ResolvePath resolves symlinks in a path, falling back gracefully.
// When the path doesn't exist (e.g. a file about to be created), resolves
// the nearest existing ancestor directory and appends the remainder.
// This handles macOS /var → /private/var symlinks for temp directories.
func ResolvePath(path string) string {
	if path == "" {
		return path
	}
	// Try direct resolution first (works for existing paths)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	// Path doesn't exist — resolve the parent and reconstruct
	dir := filepath.Dir(path)
	base := filepath.Base(path)
	if dir == path || dir == "." {
		return path
	}
	if resolvedDir, err := filepath.EvalSymlinks(dir); err == nil {
		return filepath.Join(resolvedDir, base)
	}
	// Recurse up the directory tree
	resolvedParent := ResolvePath(dir)
	return filepath.Join(resolvedParent, base)
}

func isSystemPath(path string) bool {
	// More precise system path detection — avoid false positives on
	// /var/folders (macOS temp dir) and /private/var/folders.
	// Only flag known privileged system directories.
	systemPrefixes := []string{
		"/etc", "/usr", "/bin", "/sbin",
		"/var/log", "/var/lib", "/var/run", "/var/cache", "/var/spool",
		"/boot", "/lib", "/lib64", "/proc", "/sys", "/dev",
	}
	// Also flag /private/etc etc for macOS where /etc → /private/etc
	privatePrefixes := []string{
		"/private/etc", "/private/usr", "/private/var/log",
		"/private/var/lib", "/private/var/run",
	}
	for _, prefix := range append(systemPrefixes, privatePrefixes...) {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

func pathExtension(path string) string {
	if i := strings.LastIndex(path, "."); i > 0 {
		if j := strings.LastIndex(path, "/"); j < i {
			return path[i:]
		}
	}
	return ""
}

func isLoopback(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func isPrivate(host string) bool {
	return strings.HasPrefix(host, "10.") ||
		strings.HasPrefix(host, "192.168.") ||
		strings.HasPrefix(host, "172.")
}

func isMetadata(host string) bool {
	return host == "169.254.169.254" || host == "metadata.google.internal"
}

// boolValue converts an any value (possibly string or bool) to bool.
func boolValue(v any) bool {
	switch b := v.(type) {
	case bool:
		return b
	case string:
		return b == "true"
	}
	return false
}

// durationToSeconds converts a duration string like "30s" to seconds (int64).
func durationToSeconds(s string) int64 {
	duration, err := time.ParseDuration(s)
	if err != nil {
		return 30
	}
	seconds := duration / time.Second
	if duration%time.Second > 0 {
		seconds++
	}
	return int64(seconds)
}

// evalRequiredIf evaluates a required_if expression against input params.
// Delegates to the resolver's expression evaluator for full grammar support.
// Falls back to "true" (capability required) for expressions that fail evaluation.
func evalRequiredIf(expr string, input map[string]any) bool {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return true
	}
	// Use the local expression evaluator (handles the patterns in v0.2 specs:
	// "X is null/not null", "X == Y", "X != Y", "A and B", "A or B").
	result, err := evalSimpleExpr(expr, input)
	if err != nil {
		// Evaluation failed — conservatively include the capability
		return true
	}
	return result
}

// evalSimpleExpr evaluates boolean expressions for required_if fields.
// Handles: "X is null/not null", "X == Y", "X != Y", "A and B", "A or B".
func evalSimpleExpr(expr string, input map[string]any) (bool, error) {
	expr = strings.TrimSpace(expr)

	// "A or B"
	if idx := strings.Index(expr, " or "); idx >= 0 {
		left, _ := evalSimpleExpr(expr[:idx], input)
		if left {
			return true, nil
		}
		return evalSimpleExpr(expr[idx+4:], input)
	}

	// "A and B"
	if idx := strings.Index(expr, " and "); idx >= 0 {
		left, _ := evalSimpleExpr(expr[:idx], input)
		if !left {
			return false, nil
		}
		return evalSimpleExpr(expr[idx+5:], input)
	}

	// "X is not null"
	if strings.HasSuffix(expr, " is not null") {
		param := strings.TrimSuffix(expr, " is not null")
		v, ok := input[strings.TrimSpace(param)]
		return ok && v != nil && v != "", nil
	}

	// "X is null"
	if strings.HasSuffix(expr, " is null") {
		param := strings.TrimSuffix(expr, " is null")
		v, ok := input[strings.TrimSpace(param)]
		return !ok || v == nil || v == "", nil
	}

	// "X == Y"
	if idx := strings.Index(expr, " == "); idx >= 0 {
		left := strings.TrimSpace(expr[:idx])
		right := strings.TrimSpace(strings.Trim(expr[idx+4:], `"`))
		v, ok := input[left]
		if !ok {
			return false, nil
		}
		return fmt.Sprintf("%v", v) == right, nil
	}

	// "X != Y"
	if idx := strings.Index(expr, " != "); idx >= 0 {
		left := strings.TrimSpace(expr[:idx])
		right := strings.TrimSpace(strings.Trim(expr[idx+4:], `"`))
		v, ok := input[left]
		if !ok {
			return true, nil // absent != anything
		}
		return fmt.Sprintf("%v", v) != right, nil
	}

	if expr == "true" {
		return true, nil
	}
	if expr == "false" {
		return false, nil
	}

	return true, nil // default: assume required
}
