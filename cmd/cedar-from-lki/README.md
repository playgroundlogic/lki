# cedar-from-lki

Project LKI specs to Cedar artifacts.

## What this tool does

Given a directory of LKI v0.2 specs, the tool writes three files under
`<output>/<intent>/v<version>/` for each spec.

- `schema.cedarschema` declares Cedar entities and actions.
- `policies.cedar` contains the safety floor, baseline, and tenant template.
- `pdp-query.yaml` shows the expected policy request shape.

The projection rules are documented in **Chapter 9 of the format
specification** (`format/v0.2/LKI_FORMAT.md`). Reference projections for
all seven v2.0.0 intents are under `projections/`.

## Success criterion

Running `cedar-from-lki specs/cli` produces output byte-identical to the
committed projections for all seven v2.0.0 intents under `projections/`.
`cedar-from-lki --check specs/cli` verifies that without writing; CI runs
it.

The fetch_url and commit_changes projections also serve as golden files
for the tool's test suite.

## Usage

```
cedar-from-lki [flags] <specs-dir>

Flags:
  -o <dir>                   Output directory (default: ./projections)
  --format-version=0.2       Target format version
  --check                    Compare with the files in the output directory instead
                             of writing; exit 1 and list the files that differ
  --diff                     Like --check, and print a unified diff for each
  --version                  Print tool and LKI format versions
```

Registry flags (`--type-registry`, `--tool-registry`) will arrive with the
type catalog and tool registry extraction (#78); until then, entity types
and tools are defined inline by the projection rules.

## Implementation notes

The projection algorithm in Chapter 9.9 of the format spec is:

1. Walk type registries, emit Cedar entity type declarations
2. Walk tool registry, emit Tool entity declarations with attributes
3. Walk specs; for each capability declaration, identify
   `(category, operation, specifier)` and emit action type if new
4. Validate cross-spec consistency (action context schemas match
   across specs that contribute to the same action)
5. For each spec, generate the three-tier policy templates per
   Chapter 9.8
6. Emit schema and policies in alphabetical order within each category
   for stable diffs across runs

The tool should be deterministic — same input produces byte-identical
output across runs.

## Dependencies

- `gopkg.in/yaml.v3` for YAML parsing
- Cedar Go bindings TBD (verifying via `cedar-go` when emission becomes
  schema-aware; v1 of the tool can emit Cedar text without round-tripping
  through the schema-aware library)
