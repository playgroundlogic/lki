// Package pdp wraps github.com/cedar-policy/cedar-go to provide a typed
// Cedar Policy Decision Point for LKI gauntlet use.
//
// Usage pattern:
//
//	schema, err := pdp.LoadSchema(schemaText)
//	policies, err := pdp.LoadPolicies(policyText)
//	decision, err := pdp.Evaluate(schema, policies, pdp.Query{...})
//	if decision.Allowed { ... }
//
// The package accepts Cedar schema and policy text as strings — the same
// format the cast plan stores them in (CedarPolicies.SafetyFloor,
// CedarPolicies.Baselines, CedarPolicies.TenantTemplate).
//
// Entities (principals, resources) are constructed from the query's Entity
// structs, which carry typed attributes. The caller is responsible for
// populating observed attributes at query time (is_within_working_dir,
// is_system_path, etc.).
//
// The Decision type includes DeterminingPolicies and Diagnostics fields
// for quill audit log emission — when a stoop is thwarted, the audit log
// records which policy caused the denial and why.
package pdp
