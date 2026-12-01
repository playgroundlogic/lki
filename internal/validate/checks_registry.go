package validate

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/playgroundlogic/lki/internal/types"
)

// checkTypeRegistry validates type references against the type registry.
// LKI_FORMAT_v0.2.md Chapter 5
//
// When the type registry is a placeholder (contains only a README),
// this emits a single warning and skips type-resolution checks. This
// is the expected state while the registry is being populated.
func (v *validator) checkTypeRegistry() Issues {
	if reg := v.cfg.Registries[v.s.LKIVersion]; reg != nil {
		return v.checkTypesV03(reg)
	}
	if v.cfg.TypeRegistryDir == "" {
		return nil // no registry path configured; skip
	}

	// Check if the registry directory is a placeholder (contains only README)
	if isPlaceholderDir(v.cfg.TypeRegistryDir) {
		return Issues{v.warn("Chapter 5", fmt.Sprintf(
			"type registry at %s is a placeholder (README only); type reference resolution skipped — populate the registry to enable this check",
			v.cfg.TypeRegistryDir,
		))}
	}

	// Registry is populated; validate type references
	var issues Issues

	// Collect all type refs from the spec
	for _, p := range v.s.Spec.Signature.Inputs {
		issues = append(issues, v.resolveTypeRef(p.Type, fmt.Sprintf("spec.signature.inputs.%s.type", p.Name))...)
	}
	if v.s.Spec.Signature.Output.Type != "" {
		issues = append(issues, v.resolveTypeRef(v.s.Spec.Signature.Output.Type, "spec.signature.output.type")...)
	}
	for _, sm := range v.s.Spec.Capability.StateMutation {
		issues = append(issues, v.resolveTypeRef(sm.ResourceType, "spec.capability.state_mutation.resource_type")...)
	}

	return issues
}

// checkToolRegistry validates tool references against the tool registry.
// LKI_FORMAT_v0.2.md Chapter 9.6
func (v *validator) checkToolRegistry() Issues {
	if reg := v.cfg.Registries[v.s.LKIVersion]; reg != nil {
		return v.checkToolsV03(reg)
	}
	if v.cfg.ToolRegistryDir == "" {
		return nil
	}

	if isPlaceholderDir(v.cfg.ToolRegistryDir) {
		return Issues{v.warn("Chapter 9.6", fmt.Sprintf(
			"tool registry at %s is a placeholder (README only); tool reference resolution skipped — populate the registry to enable this check",
			v.cfg.ToolRegistryDir,
		))}
	}

	// Registry is populated; validate tool references
	var issues Issues

	for i, p := range v.s.Spec.Capability.Process {
		if p.Target != "" {
			issues = append(issues, v.resolveTool(p.Target, fmt.Sprintf("spec.capability.process[%d].target", i))...)
		}
	}
	for i, impl := range v.s.Spec.Implementation {
		if impl.Tool != "" {
			issues = append(issues, v.resolveTool(impl.Tool, fmt.Sprintf("spec.implementation[%d].tool", i))...)
		}
	}

	return issues
}

// isPlaceholderDir returns true if dir contains only a README.md and no .yaml files.
func isPlaceholderDir(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return true // can't read → treat as placeholder
	}
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".yaml" || filepath.Ext(e.Name()) == ".yml" {
			return false
		}
	}
	return true // only README (or empty)
}

// resolveTypeRef checks that a type reference resolves in the populated registry.
// For v0.2 this is a stub — full resolution requires registry file parsing.
func (v *validator) resolveTypeRef(typeRef, location string) Issues {
	// TODO: parse registry files and verify TypeName@version exists
	// For now, the structural check in checkTypeRef covers syntax; this
	// would add registry-resolution checks when the registry is populated.
	return nil
}

// resolveTool checks that a tool name exists in the populated tool registry.
// For v0.2 this is a stub.
func (v *validator) resolveTool(toolName, location string) Issues {
	// TODO: parse tool registry and verify toolName is declared
	return nil
}

// checkTypesV03 resolves every named type reference against a v0.3
// registry. Primitives and compound forms are built in; per-spec types
// come from the spec's own types: section.
func (v *validator) checkTypesV03(reg *types.Registry) Issues {
	var issues Issues
	local := map[string]bool{}
	for name := range v.s.Spec.Types {
		local[name] = true
	}
	check := func(ref, location string) {
		for _, name := range namedTypes(ref) {
			if local[strings.SplitN(name, "@", 2)[0]] {
				continue
			}
			if _, err := reg.Type(name); err != nil {
				issues = append(issues, v.err("Chapter 5", fmt.Sprintf("%s: %v", location, err)))
			}
		}
	}
	for _, p := range v.s.Spec.Signature.Inputs {
		check(p.Type, fmt.Sprintf("spec.signature.inputs.%s.type", p.Name))
	}
	if v.s.Spec.Signature.Output.Type != "" {
		check(v.s.Spec.Signature.Output.Type, "spec.signature.output.type")
	}
	for i, sm := range v.s.Spec.Capability.StateMutation {
		check(sm.ResourceType, fmt.Sprintf("spec.capability.state_mutation[%d].resource_type", i))
	}
	return issues
}

// checkToolsV03 requires every implementation tool and process target to
// be a registered tool (§9.6, enforced in v0.3).
func (v *validator) checkToolsV03(reg *types.Registry) Issues {
	var issues Issues
	need := func(name, location string) {
		if _, ok := reg.Tool(name); !ok {
			issues = append(issues, v.err("Chapter 9.6", fmt.Sprintf("%s: tool %q is not in the v%s tool registry", location, name, reg.Format)))
		}
	}
	for i, p := range v.s.Spec.Capability.Process {
		if p.Target != "" {
			need(p.Target, fmt.Sprintf("spec.capability.process[%d].target", i))
		}
	}
	for i, impl := range v.s.Spec.Implementation {
		if impl.Tool != "" {
			need(impl.Tool, fmt.Sprintf("spec.implementation[%d].tool", i))
		}
	}
	return issues
}

var builtinTypes = map[string]bool{"bool": true, "int": true, "string": true, "bytes": true, "float": true}

// namedTypes extracts the registry type references from a type expression
// such as "list<FilePath@1.x>" or "union<string, bytes>".
func namedTypes(expr string) []string {
	var out []string
	for _, tok := range strings.FieldsFunc(expr, func(r rune) bool { return r == '<' || r == '>' || r == ',' || r == ' ' }) {
		switch tok {
		case "list", "map", "enum", "union", "":
			continue
		}
		if builtinTypes[tok] || !strings.ContainsAny(tok[:1], "ABCDEFGHIJKLMNOPQRSTUVWXYZ") {
			continue // primitives and enum members
		}
		out = append(out, tok)
	}
	return out
}
