# Contributing to tf-render

Thank you for your interest in contributing! This document covers everything you need to get started.

## Table of Contents

- [Code of Conduct](#code-of-conduct)
- [Ways to Contribute](#ways-to-contribute)
- [Development Setup](#development-setup)
- [Project Structure](#project-structure)
- [Making Changes](#making-changes)
- [Adding Provider Support](#adding-provider-support)
- [Testing](#testing)
- [Submitting a Pull Request](#submitting-a-pull-request)
- [Release Process](#release-process)

---

## Code of Conduct

This project follows the [Contributor Covenant Code of Conduct](CODE_OF_CONDUCT.md). By participating you agree to uphold it.

---

## Ways to Contribute

- **Bug reports** — file an issue using the [bug report template](.github/ISSUE_TEMPLATE/bug_report.yml)
- **Feature requests** — file an issue using the [feature request template](.github/ISSUE_TEMPLATE/feature_request.yml)
- **Provider support** — add or improve field mapping for a Terraform provider
- **Documentation** — improve the README, add examples, fix typos
- **Tests** — add test fixtures for real-world API responses
- **Code** — fix bugs, add features, improve performance

---

## Development Setup

### Prerequisites

- [Go 1.22+](https://go.dev/dl/)
- [Terraform CLI](https://developer.hashicorp.com/terraform/install) or [OpenTofu](https://opentofu.org) (for schema integration tests)
- [golangci-lint](https://golangci-lint.run/usage/install/) (for linting)
- [GoReleaser](https://goreleaser.com/install/) (for release builds, optional)

### Clone and Build

```bash
git clone https://github.com/tf-render/tf-render.git
cd tf-render
go mod download
make build
```

### Run Tests

```bash
make test          # run all unit tests
make lint          # run golangci-lint
make test-cover    # tests with coverage report
```

### Run Locally

```bash
# Build and run directly
go run . --provider gitlab --no-schema testdata/gitlab_project.json

# Or install to $GOPATH/bin
make install
tf-render --provider gitlab --no-schema testdata/gitlab_project.json
```

---

## Project Structure

```
tf-render/
├── main.go                          # Entry point
├── cmd/root.go                      # CLI (Cobra) — flags, input parsing, orchestration
├── internal/
│   ├── registry/client.go           # Terraform Registry API — namespace + version lookup
│   ├── schema/
│   │   ├── fetcher.go               # terraform providers schema -json via tfexec
│   │   └── cache.go                 # 24h disk cache (~/.cache/tf-render/)
│   ├── mapper/
│   │   ├── normalize.go             # camelCase→snake_case, plural↔singular, index builder
│   │   ├── overrides.go             # Per-provider field rename tables  ← start here for provider work
│   │   └── mapper.go                # Schema-driven + no-schema mapping → BlockData
│   ├── writer/hcl.go                # hclwrite-based deterministic HCL renderer
│   └── detect/provider.go           # Auto-detect provider + resource type from JSON
└── testdata/                        # Real-world API response fixtures
```

---

## Making Changes

1. Fork the repository
2. Create a branch: `git checkout -b feat/my-feature` or `fix/issue-123`
3. Make your changes (see guidance below)
4. Run `make test lint` and ensure everything passes
5. Commit using [Conventional Commits](https://www.conventionalcommits.org/) format:
   - `feat: add support for azurerm_virtual_machine`
   - `fix: correctly map GCP disk sourceImage`
   - `docs: add example for AWS EC2`
   - `test: add cloudsmith entitlement fixtures`
6. Open a pull request against `main`

---

## Adding Provider Support

Provider support lives in two places. For the best result, update both.

### 1. Field Rename Overrides (`internal/mapper/overrides.go`)

Add entries for fields that can't be resolved by camelCase normalization alone:

```go
var ProviderOverrides = map[string]map[string]map[string]string{
    "myprovider": {
        "*": {
            // wildcard: applies to all resource types
            "someApiField": "terraform_attribute_name",
        },
        "myprovider_resource": {
            // resource-specific overrides
            "legacyName": "modern_name",
        },
    },
}
```

### 2. Provider Detection (`internal/detect/provider.go`)

Add a detector function that recognizes your provider's JSON signature:

```go
func detectMyProvider(input map[string]interface{}) Result {
    // Look for fields unique to this provider's API responses
    _, hasMyField := input["my_unique_field"]
    if hasMyField {
        return Result{Provider: "myprovider", ResourceType: "myprovider_resource", Confidence: 0.90}
    }
    return Result{}
}
```

Register it in the `detectors` slice.

### 3. Add to Known Namespaces (`internal/registry/client.go`)

```go
var KnownNamespaces = map[string]string{
    "myprovider": "my-registry-namespace",
    // ...
}
```

### 4. Add Test Fixtures

Add a real (or realistic) API response to `testdata/myprovider_resource.json` and write tests covering:
- Detection
- Field mapping
- Override application
- HCL output format

See `internal/mapper/mapper_test.go` for examples.

---

## Testing

### Unit Tests

```bash
go test ./...
```

### With Coverage

```bash
go test ./... -coverprofile=coverage.out
go tool cover -html=coverage.out
```

### With Race Detector

```bash
go test -race ./...
```

### Integration Tests

Integration tests that call `terraform providers schema -json` are skipped unless `TERRAFORM_RENDER_INTEGRATION=1` is set and terraform is installed:

```bash
TERRAFORM_RENDER_INTEGRATION=1 go test ./...
```

---

## Submitting a Pull Request

- Keep PRs focused: one feature or fix per PR
- Include tests for all new behavior
- Update `CHANGELOG.md` under `[Unreleased]`
- Ensure `make test lint` passes locally before pushing
- Fill in the pull request template

A maintainer will review your PR within a few business days. Please be patient and responsive to feedback.

---

## Release Process

Releases are handled by maintainers using [GoReleaser](https://goreleaser.com) triggered by pushing a version tag:

```bash
git tag v0.2.0
git push origin v0.2.0
```

This triggers the [release workflow](.github/workflows/release.yml), which builds binaries for all platforms and publishes a GitHub Release with auto-generated changelog notes.
