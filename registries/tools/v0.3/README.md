# v0.3 tool registry

`tools.lki.yaml` lists every tool a v0.3 implementation may run or spawn: its executable, end-of-options support, version probe, and GNU/BSD variants with their features. The file format is in `design/v0.3-registries.md`. A v0.3 spec that names an unregistered tool fails validation (§9.6).

Pre-release: this file can change until the v0.3.0 tag and is immutable from it (#81).
