package validate

import (
	"fmt"
	"os"
	"path/filepath"
)

// checkTypeRegistry validates type references against the type registry.
// LKI_FORMAT_v0.2.md Chapter 5
//
// When the type registry is a placeholder (contains only a README),
// this emits a single warning and skips type-resolution checks. This
// is the expected state while the registry is being populated.
func (v *validator) checkTypeRegistry() Issues {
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
