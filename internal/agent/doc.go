// Package agent defines the Agent interface that the gauntlet runtime drives.
//
// The Agent interface is the seam between the gauntlet and LLM backends.
// Session 3 provides ScriptedAgent (predetermined tool-call sequences for
// testing). Session 4 provides AnthropicAgent (real Claude API calls).
//
// Both implementations satisfy the same Agent interface, so the gauntlet
// is unaware of which backend is in use.
package agent
