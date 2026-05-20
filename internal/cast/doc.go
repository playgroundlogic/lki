// Package cast implements the gauntlet cast execution runtime.
//
// A cast is one bounded agent execution. The gauntlet runs one cast
// at a time: it takes a cast plan, drives an Agent through a run loop,
// enforces Cedar policy on every stoop, emits a quill per stoop, and
// terminates per recall conditions.
//
// Key types:
//   Cast — one running cast instance
//   StoopRecord — per-stoop execution record
//   RecallReason — why a cast terminated
//
// Key functions:
//   NewCast — initialize a cast from a cast plan
//   Run — execute the cast loop (blocks until recalled)
package cast
