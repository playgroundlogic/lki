// Package gauntlet exposes Surface A — the LKI agent integration contract,
// specified in contract/v0.1/INTEGRATION_CONTRACT.md.
//
// Surface A is five operations:
//
//	StartSession(SessionConfig) → (*Session, error)
//	ToolManifest(*Session) → []ToolDefinition
//	Stoop(*Session, intentName, params) → (StoopOutcome, error)
//	ReportUsage(*Session, Usage) → (RecallReason, error)
//	EndSession(*Session, RecallReason) → (SessionSummary, error)
//
// Sessions take a compiled plan (LoadPlan or ParsePlan): a cast plan for a
// bounded cast, or a guard plan for an always-on guard session. They also
// take an Executor: NewResolverExecutor for real execution, NewStubExecutor for
// tests, or the framework's own implementation. Every type the contract
// uses is exported here; examples/adapter is a separate module that builds
// against this package alone.
//
// Any agent framework integrates with LKI by:
//  1. Translating ToolManifest into the framework's native tool format
//  2. Routing tool invocations through Stoop
//  3. Reporting each model turn's usage with ReportUsage, so the cast
//     budget is enforced (the gauntlet sees stoops, not model calls)
//  4. Honoring the Recalled session status and budget recalls
//  5. Calling EndSession when the cast is done
//
// The host-drives path (internal/cast.Run with a scripted agent, used by
// gauntlet cast) is an internal testing seam. Surface A is the published
// contract for external frameworks.
//
// This package is the public surface of the lki module for framework adapters.
// Import path: github.com/playgroundlogic/lki/gauntlet
package gauntlet
