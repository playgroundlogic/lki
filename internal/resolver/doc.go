// Package resolver implements the LKI intent execution pipeline per
// LKI_FORMAT Chapter 11.
//
// The pipeline stages:
//  1. Parameter validation (types, constraints)
//  2. Resolver constraints
//  3. Cross-parameter constraints (skipped in v1; F-042 noted grammar gap)
//  4. Conditional capability resolution (done by internal/cast before this)
//  5. Capability expansion (done by internal/cast before this)
//     6-7. PDP construction and evaluation (done by internal/cast before this)
//  8. Implementation selection (tool availability, priority ordering)
//  9. Template substitution (interpolation grammar from Chapter 6)
//  10. Execution (subprocess with timeout, env scrub, output capture)
//  11. Audit log emission (done by internal/cast after this)
//
// Stages 4-7 and 11 are handled by internal/cast before and after calling
// the resolver. This package implements stages 1-3 and 8-10.
//
// The resolver implements the intentstub.IntentExecutor interface, replacing
// Session 3's StubExecutor. Swapping StubExecutor for Resolver in internal/cast
// is a constructor-level change.
//
// Security note: the resolver executes pre-vetted, policy-authorized commands.
// It does not add execution-time isolation (namespaces, chroot, cgroups).
// See findings/v0.2.md F-051 for the rationale and future-work note.
package resolver
