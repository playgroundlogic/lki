package validate

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// checkImplementations validates all implementation entries.
// LKI_FORMAT_v0.2.md Chapter 8
func (v *validator) checkImplementations() Issues {
	var issues Issues
	params := v.declaredParamNames()
	impls := v.s.Spec.Implementation

	for i, impl := range impls {
		loc := fmt.Sprintf("spec.implementation[%d]", i)

		// tool is required — Chapter 8.1
		if impl.Tool == "" {
			issues = append(issues, v.err("Chapter 8.1", fmt.Sprintf("%s: tool is required", loc)))
		}

		// priority is required when there are multiple implementations — Chapter 8.2
		if len(impls) > 1 && impl.Priority == 0 {
			issues = append(issues, v.warn("Chapter 8.2", fmt.Sprintf("%s: priority should be set when multiple implementations exist", loc)))
		}

		// requires must be present — Chapter 8.3
		if impl.Requires == "" {
			issues = append(issues, v.warn("Chapter 8.3", fmt.Sprintf("%s: requires (minimum version constraint) is missing", loc)))
		}

		// working_directory must not contain "cd " patterns — Chapter 8.5
		if strings.Contains(impl.WorkingDirectory, "cd ") {
			issues = append(issues, v.err("Chapter 8.5", fmt.Sprintf("%s: working_directory must not use 'cd' (use working_directory field for directory context)", loc)))
		}

		// Build the set of valid parameter names for this implementation:
		// declared signature params + parameter_mapping keys (derived params).
		// Chapter 8.4: templates may reference both.
		implParams := make(map[string]bool, len(params))
		for k, v := range params {
			implParams[k] = v
		}
		for key := range impl.ParameterMapping {
			implParams[key] = true
		}

		// Check template parameter references — Chapter 8.4
		templateText := extractYAMLNodeText(impl.Template)
		if templateText != "" {
			issues = append(issues, v.checkInterpolationRefs(templateText, implParams, loc+".template")...)
		}

		// Check parameter_mapping values: they may reference signature params
		// or resolver-expansion names (e.g. {author_combined}) which are
		// implementation-internal composites not declared in the signature.
		// Per F-010 (carried from v0.1), v0.2 interpolation grammar doesn't
		// support composite/derived params; the resolver handles them.
		// We warn (not error) on undeclared refs in parameter_mapping values.
		for key, valNode := range impl.ParameterMapping {
			mapLoc := fmt.Sprintf("%s.parameter_mapping.%s", loc, key)
			mappingText := extractYAMLNodeText(valNode)
			if mappingText != "" {
				issues = append(issues, v.checkInterpolationRefsWarn(mappingText, params, mapLoc)...)
			}
		}
	}

	return issues
}

// checkInterpolationRefs scans a template string for {param_name} references
// and verifies each named parameter is declared.
// LKI_FORMAT_v0.2.md Chapter 6 (interpolation grammar)
func (v *validator) checkInterpolationRefs(template string, params map[string]bool, location string) Issues {
	var issues Issues

	// Find all {identifier} or {identifier.attribute} or {identifier[sep]} tokens
	for _, ref := range extractInterpolationRefs(template) {
		// Strip attribute/method suffix and modifier: {param.attr|modifier} → param
		name := ref
		if dotIdx := strings.IndexByte(name, '.'); dotIdx >= 0 {
			name = name[:dotIdx]
		}
		if brackIdx := strings.IndexByte(name, '['); brackIdx >= 0 {
			name = name[:brackIdx]
		}
		if pipeIdx := strings.IndexByte(name, '|'); pipeIdx >= 0 {
			name = name[:pipeIdx]
		}
		name = strings.TrimSpace(name)

		// Skip special resolver-expansion references (not parameter refs)
		if name == "resolver_expansion" || name == "" {
			continue
		}

		if !params[name] {
			issues = append(issues, v.err("Chapter 6.1", fmt.Sprintf("%s: interpolation {%s} references undeclared parameter %q", location, ref, name)))
		}
	}
	return issues
}

// checkInterpolationRefsWarn is like checkInterpolationRefs but emits
// warnings instead of errors for undeclared references.
func (v *validator) checkInterpolationRefsWarn(template string, params map[string]bool, location string) Issues {
	var issues Issues
	for _, ref := range extractInterpolationRefs(template) {
		name := ref
		if dotIdx := strings.IndexByte(name, '.'); dotIdx >= 0 {
			name = name[:dotIdx]
		}
		if brackIdx := strings.IndexByte(name, '['); brackIdx >= 0 {
			name = name[:brackIdx]
		}
		if pipeIdx := strings.IndexByte(name, '|'); pipeIdx >= 0 {
			name = name[:pipeIdx]
		}
		name = strings.TrimSpace(name)
		if name == "resolver_expansion" || name == "" {
			continue
		}
		if !params[name] {
			issues = append(issues, v.warn("Chapter 6.1", fmt.Sprintf("%s: interpolation {%s} references %q which is not a declared parameter — may be a resolver-side composite (F-010)", location, ref, name)))
		}
	}
	return issues
}

// extractInterpolationRefs returns the contents of all {...} interpolation
// references found in text.
func extractInterpolationRefs(text string) []string {
	var refs []string
	for {
		start := strings.IndexByte(text, '{')
		if start < 0 {
			break
		}
		end := strings.IndexByte(text[start:], '}')
		if end < 0 {
			break
		}
		content := text[start+1 : start+end]
		// Skip empty braces, YAML/shell constructs
		if content != "" && !strings.HasPrefix(content, "#") {
			refs = append(refs, content)
		}
		text = text[start+end+1:]
	}
	return refs
}

// extractYAMLNodeText recursively collects all scalar string values from a yaml.Node.
// This handles both plain string templates and cases-structured templates.
func extractYAMLNodeText(node yaml.Node) string {
	var b strings.Builder
	collectNodeStrings(&node, &b)
	return b.String()
}

func collectNodeStrings(node *yaml.Node, b *strings.Builder) {
	if node == nil {
		return
	}
	switch node.Kind {
	case yaml.ScalarNode:
		b.WriteString(node.Value)
		b.WriteString(" ")
	case yaml.SequenceNode, yaml.MappingNode:
		for _, child := range node.Content {
			collectNodeStrings(child, b)
		}
	case yaml.DocumentNode:
		for _, child := range node.Content {
			collectNodeStrings(child, b)
		}
	}
}
