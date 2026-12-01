# v0.3 type catalog

The type and entity definitions for LKI format v0.3, one file per type version (`<Type>/<version>.lki.yaml`, entities under `entities/`). The file format is in `design/v0.3-registries.md`, which becomes Chapter 5 of `format/v0.3/LKI_FORMAT.md`. `internal/types` loads these files.

Pre-release: these files can change until the v0.3.0 tag and are immutable from it (#81). v0.2 specs don't use this directory; their definitions are inlined in `internal/projection`.
