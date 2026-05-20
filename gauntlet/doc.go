// Package gauntlet exposes Surface A — the LKI agent integration contract.
//
// Surface A is four operations:
//
//	StartSession(SessionConfig) → (*Session, error)
//	ToolManifest(*Session) → []ToolDefinition
//	Stoop(*Session, intentName, params) → (StoopOutcome, error)
//	EndSession(*Session) → (SessionSummary, error)
//
// Any agent framework integrates with LKI by:
//  1. Translating ToolManifest into the framework's native tool format
//  2. Routing tool invocations through Stoop
//  3. Honoring the Recalled session status
//  4. Calling EndSession when the cast is done
//
// Session 3's Model-1 host-drives path (internal/cast.Run with ScriptedAgent)
// remains available as an internal testing seam. Surface A is the published
// contract for external frameworks.
//
// This package is the public surface of the lki module for framework adapters.
// Import path: github.com/playgroundlogic/lki/gauntlet
package gauntlet
