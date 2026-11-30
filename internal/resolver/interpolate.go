package resolver

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/playgroundlogic/lki/internal/spec"
)

// InterpolateTemplate resolves parameter_mapping, evaluates template cases
// (if cases-structured), and performs interpolation to produce the final
// command string per Chapter 6 and Chapter 8.7.
//
// The interpolation grammar handles:
//
//	{name}             — plain substitution
//	{name.attr}        — attribute access (url.host, path.parent, etc.)
//	{name[sep]}        — list join with separator
//	{name|modifier}    — render modifier (shell_quoted, etc.)
//
// Returns the final command string (may contain shell metacharacters;
// the caller checks needsShell to decide how to execute it).
func InterpolateTemplate(s *spec.Spec, impl *spec.Implementation, params map[string]any) (string, error) {
	params = commandParameters(s, params)
	// Step 1: resolve parameter_mapping into derived params
	derived := make(map[string]any, len(params))
	for k, v := range params {
		derived[k] = v
	}
	for key, node := range impl.ParameterMapping {
		headers, expanded, err := mappedHeaders(node, params)
		if err != nil {
			return "", fmt.Errorf("parameter_mapping.%s: %w", key, err)
		}
		if expanded {
			var flags []string
			for _, header := range headers {
				flags = append(flags, "--header", shellQuote(header))
			}
			derived[key] = strings.Join(flags, " ")
			continue
		}
		val, err := evaluateMappingNode(node, params)
		if err != nil {
			return "", fmt.Errorf("parameter_mapping.%s: %w", key, err)
		}
		rendered, err := interpolateString(normalizeCommand(val), params)
		if err != nil {
			return "", fmt.Errorf("parameter_mapping.%s: %w", key, err)
		}
		derived[key] = rendered
	}

	// Step 2: select the template string (cases or plain string)
	templateStr, err := selectTemplate(impl.Template, params)
	if err != nil {
		return "", fmt.Errorf("template selection: %w", err)
	}

	// Step 3: normalize the template text (join lines, collapse runs of
	// spaces), then interpolate {refs}. Normalizing first keeps
	// interpolated values byte-for-byte intact.
	templateStr = normalizeCommand(templateStr)
	result, err := interpolateString(templateStr, derived)
	if err != nil {
		return "", fmt.Errorf("template interpolation: %w", err)
	}

	return result, nil
}

func commandParameters(s *spec.Spec, params map[string]any) map[string]any {
	if s == nil || s.Spec.Intent != "commit_changes" {
		return params
	}
	resolved := make(map[string]any, len(params)+1)
	for key, value := range params {
		resolved[key] = value
	}
	delete(resolved, "author_combined")
	name, hasName := params["author_name"].(string)
	email, hasEmail := params["author_email"].(string)
	if hasName && hasEmail {
		resolved["author_combined"] = name + " <" + email + ">"
	}
	return resolved
}

// mappedHeaders returns complete header arguments in deterministic order.
func mappedHeaders(node yaml.Node, params map[string]any) ([]string, bool, error) {
	if node.Kind != yaml.MappingNode {
		return nil, false, nil
	}
	var expansion struct {
		Name string `yaml:"resolver_expansion"`
	}
	if err := node.Decode(&expansion); err != nil {
		return nil, false, err
	}
	if expansion.Name == "" {
		return nil, false, nil
	}
	if expansion.Name != "map_to_header_flags" {
		return nil, true, fmt.Errorf("unknown resolver expansion %q", expansion.Name)
	}
	headers := make(map[string]string)
	switch values := params["headers"].(type) {
	case nil:
	case map[string]string:
		headers = values
	case map[string]any:
		for name, value := range values {
			text, ok := value.(string)
			if !ok {
				return nil, true, fmt.Errorf("header %q must have a string value", name)
			}
			headers[name] = text
		}
	default:
		return nil, true, fmt.Errorf("headers must be a map")
	}
	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, name)
	}
	sort.Strings(names)
	// The shipped example places Authorization before the other headers.
	for i, name := range names {
		if strings.EqualFold(name, "Authorization") {
			copy(names[1:i+1], names[:i])
			names[0] = name
			break
		}
	}
	arguments := make([]string, 0, len(names))
	for _, name := range names {
		value := headers[name]
		if name == "" || strings.ContainsAny(name, ":\r\n\x00") || strings.ContainsAny(value, "\r\n\x00") {
			return nil, true, fmt.Errorf("invalid HTTP header name or value")
		}
		arguments = append(arguments, name+": "+value)
	}
	return arguments, true, nil
}

// selectTemplate evaluates a yaml.Node that is either a plain string template
// or a cases-structured template. Returns the selected template string.
func selectTemplate(node yaml.Node, params map[string]any) (string, error) {
	if node.Kind == 0 {
		return "", nil
	}
	if node.Kind == yaml.ScalarNode {
		return node.Value, nil
	}
	if node.Kind == yaml.MappingNode {
		// Decode into a map to inspect: could be cases-structured
		var m map[string]any
		if err := node.Decode(&m); err != nil {
			return "", fmt.Errorf("decode template map: %w", err)
		}
		if _, ok := m["cases"]; ok {
			return evaluateCases(node, params)
		}
		if base, ok := m["base"]; ok {
			return evaluateMergeTemplate(base.(string), node, params)
		}
		return "", fmt.Errorf("unrecognized template structure (keys: %v)", keys(m))
	}
	return "", fmt.Errorf("unexpected template YAML kind %v", node.Kind)
}

// evaluateCases evaluates a cases-structured template.
// Returns the command from the first matching `when` clause, or the `default`.
func evaluateCases(node yaml.Node, params map[string]any) (string, error) {
	// Decode the cases
	type caseEntry struct {
		When    string `yaml:"when"`
		Command string `yaml:"command"`
		Value   string `yaml:"value"`
		Default bool   // set when "when" is absent and the key is "default"
	}
	type casesNode struct {
		Cases []yaml.Node `yaml:"cases"`
	}

	var cn casesNode
	if err := node.Decode(&cn); err != nil {
		return "", fmt.Errorf("decode cases: %w", err)
	}

	for _, caseNode := range cn.Cases {
		var entry map[string]any
		if err := caseNode.Decode(&entry); err != nil {
			continue
		}
		// Check if this is a default case
		_, isDefault := entry["default"]
		when, hasWhen := entry["when"].(string)

		if isDefault || (!hasWhen && when == "") {
			// Default case
			cmd := getString(entry, "command", entry["value"])
			return cmd, nil
		}

		if hasWhen {
			result, err := evalExpression(when, params)
			if err != nil {
				// An unevaluable `when` is a spec error; never fall
				// through to another case silently (#97).
				return "", fmt.Errorf("case when %q: %w", when, err)
			}
			if result {
				cmd := getString(entry, "command", entry["value"])
				return cmd, nil
			}
		}
	}

	return "", fmt.Errorf("no matching case and no default in template")
}

// evaluateMergeTemplate applies merge-mode cases to a base template.
func evaluateMergeTemplate(base string, node yaml.Node, params map[string]any) (string, error) {
	type mergeCase struct {
		When  string `yaml:"when"`
		Merge struct {
			AppendAfterBase   string `yaml:"append_after_base"`
			PrependBeforeBase string `yaml:"prepend_before_base"`
		} `yaml:"merge"`
	}
	type mergeNode struct {
		Base  string      `yaml:"base"`
		Cases []yaml.Node `yaml:"cases"`
	}

	var mn mergeNode
	if err := node.Decode(&mn); err != nil {
		return base, nil
	}

	result := base
	for _, caseNode := range mn.Cases {
		var entry map[string]any
		caseNode.Decode(&entry)
		when, _ := entry["when"].(string)
		if when == "" {
			continue
		}
		matched, err := evalExpression(when, params)
		if err != nil {
			return "", fmt.Errorf("merge case when %q: %w", when, err)
		}
		if !matched {
			continue
		}
		if mergeMap, ok := entry["merge"].(map[string]any); ok {
			if append, ok := mergeMap["append_after_base"].(string); ok {
				result += append
			}
			if prepend, ok := mergeMap["prepend_before_base"].(string); ok {
				result = prepend + result
			}
		}
	}
	return result, nil
}

// evaluateMappingNode resolves one parameter_mapping entry (a yaml.Node that
// is either a plain string value or a cases-structured mapping).
func evaluateMappingNode(node yaml.Node, params map[string]any) (string, error) {
	fragment, err := selectMappingValue(node, params)
	if err != nil {
		return "", err
	}
	for _, match := range commandReference.FindAllStringSubmatch(fragment, -1) {
		ref, _ := splitModifier(match[1])
		name, _ := splitListSep(ref)
		param, attr := splitAttr(name)
		if _, ok := params[param]; !ok {
			return "", fmt.Errorf("unresolved reference %q: unknown parameter %q", match[0], param)
		}
		switch attr {
		case "", "host", "port", "scheme", "parent", "basename", "canonical", "seconds":
		default:
			return "", fmt.Errorf("unresolved reference %q: unknown attribute %q", match[0], attr)
		}
	}
	return fragment, nil
}

func selectMappingValue(node yaml.Node, params map[string]any) (string, error) {
	if node.Kind == 0 {
		return "", nil
	}
	if node.Kind == yaml.ScalarNode {
		return node.Value, nil
	}
	if node.Kind == yaml.MappingNode {
		var m map[string]any
		if err := node.Decode(&m); err != nil {
			return "", err
		}
		if _, ok := m["cases"]; ok {
			return evaluateCases(node, params)
		}
		return "", fmt.Errorf("unrecognized mapping node structure: %v", keys(m))
	}
	return "", nil
}

// interpolateString replaces all {expr} references in a template string
// using the provided parameter map.
// Handles: {name}, {name.attr}, {name[sep]}, {name|modifier}
func interpolateString(s string, params map[string]any) (string, error) {
	var result strings.Builder
	for {
		start := strings.Index(s, "{")
		if start < 0 {
			result.WriteString(s)
			break
		}
		end := strings.Index(s[start:], "}")
		if end < 0 {
			result.WriteString(s)
			break
		}
		end += start

		result.WriteString(s[:start])
		inner := s[start+1 : end]
		s = s[end+1:]

		val, err := resolveRef(inner, params)
		var lineErr *unquotedLineBreakError
		if errors.As(err, &lineErr) {
			return "", err
		}
		if err != nil {
			// For unknown refs, preserve the literal {ref} rather than failing
			result.WriteString("{")
			result.WriteString(inner)
			result.WriteString("}")
			continue
		}
		result.WriteString(val)
	}
	return result.String(), nil
}

// resolveRef resolves one interpolation reference: "name", "name.attr",
// "name[sep]", "name|modifier", or combinations.
func resolveRef(ref string, params map[string]any) (string, error) {
	// Split off modifier: "name.attr|modifier" → ref="name.attr", mod="modifier"
	ref, modifier := splitModifier(ref)

	// Split list separator: "paths[ ]" or "paths[,]"
	paramName, sep := splitListSep(ref)

	// Split attribute access: "url.host" → param="url", attr="host"
	param, attr := splitAttr(paramName)

	// Look up the parameter value
	val, ok := params[param]
	if !ok {
		return "", fmt.Errorf("unknown parameter %q", param)
	}

	var strVal string

	if sep != "" {
		// List join: {paths[ ]}
		strVal = joinList(val, sep)
	} else if attr != "" {
		// Attribute access: {url.host}, {path.parent}, etc.
		strVal = accessAttr(val, attr)
	} else {
		// Plain: {name}
		strVal = toString(val)
	}

	// A value inserted without a quoting modifier must not contain a line
	// break: unlike the joined template text, it would split the command.
	if !hasQuotingModifier(modifier) && strings.ContainsAny(strVal, "\n\r") {
		return "", &unquotedLineBreakError{ref: param}
	}

	// Apply modifier
	if modifier != "" {
		strVal = applyModifier(strVal, modifier)
	}

	return strVal, nil
}

// unquotedLineBreakError reports a line break in a value that a template
// inserts without a quoting modifier.
type unquotedLineBreakError struct{ ref string }

func (e *unquotedLineBreakError) Error() string {
	return fmt.Sprintf("parameter %q contains a line break but is not quoted in the template", e.ref)
}

// hasQuotingModifier reports whether a modifier chain quotes the value.
func hasQuotingModifier(modifier string) bool {
	for _, m := range strings.Split(modifier, "|") {
		if strings.TrimSpace(m) == "shell_quoted" {
			return true
		}
	}
	return false
}

// splitModifier splits "ref|modifier" into (ref, modifier).
func splitModifier(s string) (ref, modifier string) {
	if i := strings.Index(s, "|"); i >= 0 {
		return s[:i], s[i+1:]
	}
	return s, ""
}

// splitListSep detects "name[sep]" notation, returns (name, sep).
func splitListSep(s string) (name, sep string) {
	if i := strings.Index(s, "["); i >= 0 {
		j := strings.Index(s[i:], "]")
		if j >= 0 {
			sep = s[i+1 : i+j]
			if sep == "" {
				sep = " " // default separator
			}
			return s[:i], sep
		}
	}
	return s, ""
}

// splitAttr splits "param.attr" into (param, attr).
func splitAttr(s string) (param, attr string) {
	if i := strings.Index(s, "."); i >= 0 {
		return s[:i], s[i+1:]
	}
	return s, ""
}

// accessAttr retrieves a named attribute from a parameter value.
// Supports common LKI type attributes: url.host, url.scheme, url.port,
// path.parent, path.canonical, path.basename, duration.seconds.
func accessAttr(val any, attr string) string {
	s := toString(val)
	switch attr {
	case "host", "port", "scheme":
		return spec.URLAttribute(s, attr)
	case "parent":
		return filepath.Dir(s)
	case "basename":
		return filepath.Base(s)
	case "canonical":
		return s
	case "seconds":
		// Duration@1.x → seconds as integer string: "30s" → "30"
		return parseDurationSeconds(s)
	}
	return s
}

// parseDurationSeconds converts "30s", "5m", "1h" to integer seconds string.
func parseDurationSeconds(s string) string {
	duration, err := time.ParseDuration(s)
	if err != nil {
		return ""
	}
	return strconv.FormatFloat(duration.Seconds(), 'f', -1, 64)
}

// joinList converts a list-valued parameter to a string by joining elements.
func joinList(val any, sep string) string {
	switch v := val.(type) {
	case []string:
		return strings.Join(v, sep)
	case []any:
		parts := make([]string, len(v))
		for i, item := range v {
			parts[i] = toString(item)
		}
		return strings.Join(parts, sep)
	default:
		return toString(val)
	}
}

// applyModifier applies one render modifier to a string value.
func applyModifier(s, modifier string) string {
	// Handle chained modifiers: "shell_quoted|null_to_empty" (though rare)
	for _, mod := range strings.Split(modifier, "|") {
		s = applySingleModifier(s, strings.TrimSpace(mod))
	}
	return s
}

func applySingleModifier(s, mod string) string {
	switch mod {
	case "shell_quoted":
		return shellQuote(s)
	case "shell_quoted_double":
		escape := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "$", "\\$", "\x60", "\\\x60")
		return "\"" + escape.Replace(s) + "\""
	case "null_to_empty":
		return s // null already handled at resolution time
	case "url_encoded":
		return urlEncode(s)
	case "json_escaped":
		var encoded strings.Builder
		encoder := json.NewEncoder(&encoded)
		encoder.SetEscapeHTML(false)
		// Encoding a string into a strings.Builder cannot fail.
		_ = encoder.Encode(s)
		return encoded.String()[1 : encoded.Len()-2]
	}
	return s
}

// shellQuote wraps s in single quotes, escaping embedded single quotes.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// urlEncode percent-encodes UTF-8 bytes outside RFC 3986's unreserved set.
func urlEncode(s string) string {
	const safe = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_.~"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if strings.IndexByte(safe, c) >= 0 {
			b.WriteByte(c)
		} else {
			b.WriteString(fmt.Sprintf("%%%02X", c))
		}
	}
	return b.String()
}

// toString converts any value to a string for interpolation.
func toString(v any) string {
	if v == nil {
		return ""
	}
	switch val := v.(type) {
	case string:
		return val
	case bool:
		if val {
			return "true"
		}
		return "false"
	case int:
		return fmt.Sprintf("%d", val)
	case int64:
		return fmt.Sprintf("%d", val)
	case float64:
		if val == float64(int64(val)) {
			return fmt.Sprintf("%d", int64(val))
		}
		return fmt.Sprintf("%g", val)
	default:
		return fmt.Sprintf("%v", v)
	}
}

// ── Expression evaluator for `when` clauses (simplified) ─────────────────────

// evalExpression evaluates a `when` expression against params.
//
// Supported forms, loosest-binding first:
//
//	A or B
//	A and B
//	not A
//	X is null | X is not null
//	X == Y | X != Y | X < Y | X <= Y | X > Y | X >= Y
//	true | false | <boolean parameter>
//
// == and != compare numerically when both sides are numbers, and as
// strings otherwise. Ordered comparisons require numbers on both sides.
// Any other form is an error: an expression the evaluator cannot read
// must not select a case (#97). F-042 tracks the formal grammar.
func evalExpression(expr string, params map[string]any) (bool, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return false, fmt.Errorf("empty expression")
	}

	if parts := splitOnKeyword(expr, " or "); len(parts) > 1 {
		for _, part := range parts {
			result, err := evalExpression(part, params)
			if err != nil {
				return false, err
			}
			if result {
				return true, nil
			}
		}
		return false, nil
	}

	if parts := splitOnKeyword(expr, " and "); len(parts) > 1 {
		for _, part := range parts {
			result, err := evalExpression(part, params)
			if err != nil {
				return false, err
			}
			if !result {
				return false, nil
			}
		}
		return true, nil
	}

	if strings.HasPrefix(expr, "not ") {
		result, err := evalExpression(strings.TrimPrefix(expr, "not "), params)
		return !result, err
	}

	if strings.HasSuffix(expr, " is not null") {
		param := strings.TrimSpace(extractParamName(strings.TrimSuffix(expr, " is not null")))
		v, ok := params[param]
		return ok && v != nil && v != "", nil
	}
	if strings.HasSuffix(expr, " is null") {
		param := strings.TrimSpace(extractParamName(strings.TrimSuffix(expr, " is null")))
		v, ok := params[param]
		return !ok || v == nil || v == "", nil
	}

	// Two-character operators are checked before their one-character prefixes.
	for _, op := range []string{" >= ", " <= ", " == ", " != ", " > ", " < "} {
		idx := strings.Index(expr, op)
		if idx < 0 {
			continue
		}
		left := resolveParamOrLiteral(expr[:idx], params)
		right := resolveParamOrLiteral(expr[idx+len(op):], params)
		return compareValues(strings.TrimSpace(op), left, right)
	}

	switch expr {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	if v, ok := params[expr]; ok {
		if b, ok := v.(bool); ok {
			return b, nil
		}
	}
	return false, fmt.Errorf("unsupported expression %q", expr)
}

// compareValues applies a comparison operator to two resolved operands.
func compareValues(op string, left, right any) (bool, error) {
	lf, lnum := toFloat(left)
	rf, rnum := toFloat(right)
	switch op {
	case "==", "!=":
		var eq bool
		if lnum && rnum {
			eq = lf == rf
		} else {
			eq = fmt.Sprintf("%v", left) == strings.Trim(fmt.Sprintf("%v", right), `"`)
		}
		return eq == (op == "=="), nil
	}
	if !lnum || !rnum {
		return false, fmt.Errorf("%v %s %v: ordered comparison needs numbers", left, op, right)
	}
	switch op {
	case "<":
		return lf < rf, nil
	case "<=":
		return lf <= rf, nil
	case ">":
		return lf > rf, nil
	case ">=":
		return lf >= rf, nil
	}
	return false, fmt.Errorf("unknown operator %q", op)
}

// toFloat converts numeric values and numeric strings to float64.
func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case float64:
		return n, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f, err == nil
	}
	return 0, false
}

// splitOnKeyword splits expr on an exact keyword substring, respecting
// that the keyword should appear as a standalone word.
func splitOnKeyword(expr, keyword string) []string {
	var parts []string
	for {
		idx := strings.Index(expr, keyword)
		if idx < 0 {
			parts = append(parts, expr)
			break
		}
		parts = append(parts, strings.TrimSpace(expr[:idx]))
		expr = expr[idx+len(keyword):]
	}
	return parts
}

// extractParamName strips attribute access from "param.attr" → "param".
func extractParamName(s string) string {
	if i := strings.Index(s, "."); i >= 0 {
		return s[:i]
	}
	return s
}

// resolveParamOrLiteral resolves an expression atom: param ref or literal.
func resolveParamOrLiteral(s string, params map[string]any) any {
	s = strings.TrimSpace(s)
	// Quoted string literal
	if strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`) {
		return s[1 : len(s)-1]
	}
	// Boolean literals
	if s == "true" {
		return true
	}
	if s == "false" {
		return false
	}
	// Parameter reference
	paramName := extractParamName(s)
	if v, ok := params[paramName]; ok {
		return v
	}
	return s
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func getString(m map[string]any, key string, fallback any) string {
	if v, ok := m[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	if s, ok := fallback.(string); ok {
		return s
	}
	return ""
}

func keys(m map[string]any) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	return ks
}

// NeedsShell returns true if a command string requires shell execution
// (contains shell metacharacters that can't be expressed as pure argv).
// See F-055 for why some LKI specs require this.
func NeedsShell(cmd string) bool {
	shellMeta := []string{"&&", "||", ";", ">>", ">", "<", "|", "$(", "${", "&", "`"}
	for _, m := range shellMeta {
		if strings.Contains(cmd, m) {
			return true
		}
	}
	return false
}

// BuildArgv constructs an argv from a non-shell command string.
// Handles quoted args (single and double quotes) and space separation.
// For shell commands, use ["sh", "-c", cmd] instead.
func BuildArgv(cmd string) []string {
	// Simple whitespace tokenizer that respects quoted strings
	var args []string
	var current strings.Builder
	inSingle := false
	inDouble := false

	for _, ch := range strings.TrimSpace(cmd) {
		switch {
		case ch == '\'' && !inDouble:
			inSingle = !inSingle
		case ch == '"' && !inSingle:
			inDouble = !inDouble
		case (ch == ' ' || ch == '\t' || ch == '\n') && !inSingle && !inDouble:
			if current.Len() > 0 {
				args = append(args, current.String())
				current.Reset()
			}
		default:
			current.WriteRune(ch)
		}
	}
	if current.Len() > 0 {
		args = append(args, current.String())
	}
	return args
}
