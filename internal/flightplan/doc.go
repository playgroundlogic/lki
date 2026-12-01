// Package flightplan parses, validates, and compiles LKI flight plans.
//
// A flight plan is the operator's structured contract with a cast — it
// declares what the agent should do, where it may operate, what it costs,
// and when to recall it. The compiler translates a flight plan into a
// cast plan, which the gauntlet runtime consumes.
//
// The flight plan format is specified in format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md.
// Format version 0.1 targets LKI format version 0.2.
//
// Primary entry point: Compile(path, specsDir, cfg) → CastPlan.
package flightplan
