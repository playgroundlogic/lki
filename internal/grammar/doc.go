// Package grammar is the reference parser for the LKI v0.3 grammars:
// expressions, interpolation templates, conditional cases and
// parameter_mapping iteration (design/v0.3-grammar.md, #151).
//
// The package is pure. It parses, type-checks against an Env that the
// caller supplies (parameter types and registry attributes), resolves
// references through a Values the caller supplies, and evaluates. It
// knows nothing about specs, registries or execution. Evaluation fails
// closed: any error is returned, never treated as false.
//
// v0.2 specs don't use this package; their code paths are frozen.
package grammar
