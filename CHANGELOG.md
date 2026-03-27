# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- Initial release
- Schema-driven HCL generation via `terraform providers schema -json`
- Support for GitLab, Google Cloud, Cloudsmith, AWS, and Azure providers
- Auto-detection of provider and resource type from JSON field signatures
- `--no-schema` mode for offline use
- `--list-resources` to enumerate every resource and data source for a provider
- `--output-dir` to write one `.tf` file per resource type
- 24-hour schema cache at `~/.cache/tf-render/`
- OpenTofu (`tofu`) support alongside Terraform CLI
- Deterministic output: same input always produces byte-identical HCL
- camelCase → snake_case field name normalization
- Plural → singular block type name matching
- Per-provider field rename override tables

[Unreleased]: https://github.com/tf-render/tf-render/compare/HEAD
