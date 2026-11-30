# Changelog

All notable changes to the LKI tooling are documented here. The format
follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and
releases use 0.x [semantic versioning](https://semver.org/).

Software versions are independent of the LKI format version and of
intent spec versions. Each release states which format version it
implements.

## [Unreleased]

Targets 0.1.0, the first release. Implements LKI format v0.2.

### Added
- LKI format v0.2 specification, and the seven v2.0.0 CLI intent specs (v1.0.0 kept for pinning)
- Generated Cedar projections for all seven v2.0.0 intents
- `cedar-from-lki`, `lki-validate`, `tools-from-lki`, `flightplan-compile`
- Cast runtime: Cedar PDP enforcement, quill audit log, recall
- `gauntlet` package (Surface A), `gauntlet` CLI with quill viewer, and the `lki-agent` reference agent
- Resolver pipeline for real intent execution (not yet wired into the binaries)
- Project tracking on GitHub: findings are issues; the Finding issue form
