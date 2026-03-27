# tf-render

[![CI](https://github.com/tf-render/tf-render/actions/workflows/ci.yml/badge.svg)](https://github.com/tf-render/tf-render/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/tf-render/tf-render?sort=semver)](https://github.com/tf-render/tf-render/releases)
[![Go Version](https://img.shields.io/github/go-mod/go-version/tf-render/tf-render)](go.mod)
[![Go Report Card](https://goreportcard.com/badge/github.com/tf-render/tf-render)](https://goreportcard.com/report/github.com/tf-render/tf-render)
[![License](https://img.shields.io/github/license/tf-render/tf-render)](LICENSE)

**Convert cloud provider API JSON to deterministic Terraform HCL — for any provider, every resource type.**

`tf-render` reads JSON exported from cloud provider APIs (GitLab, GCP, Cloudsmith, AWS, Azure, and any other Terraform provider) and renders valid, formatted Terraform HCL. Provider schemas are fetched directly from the [Terraform Registry](https://registry.terraform.io) via the Terraform CLI, giving complete coverage of every resource and data source without any hard-coded adapters.

```bash
# Pipe GitLab API output directly
curl -s "https://gitlab.example.com/api/v4/projects?owned=true&private_token=$TOKEN" | \
    tf-render --provider gitlab --resource gitlab_project

# From a gcloud export, write one .tf file per resource type
gcloud compute instances describe my-vm --format=json | \
    tf-render --provider google --output-dir ./terraform/

# Discover every resource type a provider supports
tf-render --provider aws --list-resources
```

---

## Features

- **Any provider** — fetches schema from the Terraform Registry; works with every provider that publishes there
- **Complete coverage** — every resource type and data source, not just a curated subset
- **Deterministic output** — same input always produces byte-identical HCL; safe for `git diff`
- **Schema-driven** — computed-only attributes (e.g. `id`, `arn`, `selfLink`) are automatically excluded
- **Smart field mapping** — handles `camelCase` → `snake_case`, plural→singular, and per-provider field renames
- **OpenTofu compatible** — works with both `terraform` and `tofu` binaries
- **Multiple input formats** — JSON array, single object, or newline-delimited JSON
- **`--no-schema` mode** — works offline without the Terraform CLI

---

## Installation

### Homebrew (macOS / Linux)

```bash
brew install tf-render/tap/tf-render
```

### go install

```bash
go install github.com/tf-render/tf-render@latest
```

### Download binary

Pre-built binaries for Linux, macOS, and Windows are available on the [Releases](https://github.com/tf-render/tf-render/releases) page.

```bash
# macOS (Apple Silicon)
curl -L https://github.com/tf-render/tf-render/releases/latest/download/tf-render_darwin_arm64.tar.gz | tar xz
sudo mv tf-render /usr/local/bin/

# Linux (amd64)
curl -L https://github.com/tf-render/tf-render/releases/latest/download/tf-render_linux_amd64.tar.gz | tar xz
sudo mv tf-render /usr/local/bin/
```

### Prerequisites

Schema fetching requires the [Terraform CLI](https://developer.hashicorp.com/terraform/install) (or [OpenTofu](https://opentofu.org/docs/intro/install/)) to be installed. Use `--no-schema` to skip this requirement.

---

## Usage

```
tf-render [flags] [input-files...]

Flags:
  -p, --provider string           Provider name (e.g. gitlab, google, cloudsmith, aws)
  -r, --resource string           Resource type (e.g. gitlab_project, google_compute_instance)
  -o, --output-dir string         Write one .tf file per resource type to this directory
      --provider-version string   Pin provider version for schema fetch (default: latest)
      --no-schema                 Skip schema fetch; render all input attributes as-is
      --list-resources            List all resource and data source types for a provider
  -v, --verbose                   Enable debug logging
  -h, --help                      Show help
      --version                   Show version
```

### Examples

```bash
# Auto-detect provider from input shape
tf-render < gcloud_compute_instance.json

# Short resource type (prefix is inferred)
tf-render --provider gitlab --resource project < projects.json

# Full resource type
tf-render --provider gitlab --resource gitlab_group < groups.json

# Multiple input files
tf-render --provider google instance1.json instance2.json

# Write to directory (one file per resource type)
tf-render --provider google --output-dir ./tf/ instances.json

# Pin provider version
tf-render --provider gitlab --provider-version "17.5.0" < projects.json

# List everything a provider supports
tf-render --provider aws --list-resources

# Offline mode (no terraform required)
tf-render --provider cloudsmith --no-schema repos.json

# Use OpenTofu instead of Terraform
TERRAFORM_RENDER_TF_PATH=/usr/bin/tofu tf-render --provider aws < instances.json
```

---

## How It Works

```
                ┌─────────────────────────────────────────────────────┐
                │                  tf-render                   │
                │                                                     │
  JSON input    │   ┌──────────┐   ┌──────────┐   ┌──────────────┐  │   HCL output
 (stdin/file) ──┼──▶│  detect  │──▶│  mapper  │──▶│  hclwrite    │──┼──▶ (stdout/file)
                │   └──────────┘   └────┬─────┘   └──────────────┘  │
                │                       │                             │
                │              ┌────────▼────────┐                   │
                │              │  provider schema │                   │
                │              │  (tfexec + cache)│                   │
                │              └─────────────────┘                   │
                └─────────────────────────────────────────────────────┘
                                        │
                              terraform providers schema -json
                              (downloads provider, caches 24h)
```

1. **Detect** — infers provider and resource type from JSON field signatures
2. **Schema** — runs `terraform providers schema -json` in a temp dir; caches to `~/.cache/tf-render/`
3. **Map** — matches input JSON fields to schema attributes using `camelCase→snake_case` normalization and per-provider override tables
4. **Render** — uses [`hclwrite`](https://pkg.go.dev/github.com/hashicorp/hcl/v2/hclwrite) (HashiCorp's official HCL writer) to produce formatted, valid HCL

### Field Mapping

Input field names are matched to Terraform attribute names in this priority order:

| Strategy | Example |
|---|---|
| Exact match | `name` → `name` |
| camelCase → snake_case | `machineType` → `machine_type` |
| Plural → singular | `networkInterfaces` → `network_interface` |
| Provider override | `visibility` → `visibility_level` (GitLab) |

---

## Supported Providers

`tf-render` works with **any** provider on the Terraform Registry. The following providers have curated field-rename override tables for best accuracy:

| Provider | Registry Source | Resources |
|---|---|---|
| GitLab | `gitlabhq/gitlab` | projects, groups, users |
| Google Cloud | `hashicorp/google` | compute, GKE, GCS, DNS, SQL |
| Cloudsmith | `cloudsmith/cloudsmith` | repositories, entitlements |
| AWS | `hashicorp/aws` | (camelCase normalization) |
| Azure | `hashicorp/azurerm` | (camelCase normalization) |

For providers not listed above, `tf-render` still works — it relies on camelCase normalization to match fields. You can improve accuracy by contributing override tables to [`internal/mapper/overrides.go`](internal/mapper/overrides.go).

---

## Environment Variables

| Variable | Description |
|---|---|
| `TERRAFORM_RENDER_TF_PATH` | Path to `terraform` or `tofu` binary (default: auto-detect from PATH) |
| `TERRAFORM_RENDER_CACHE` | Override the schema cache directory (default: `~/.cache/tf-render`) |

---

## Adding a Provider

1. Add the provider namespace to `KnownNamespaces` in [`internal/registry/client.go`](internal/registry/client.go)
2. Add detection logic to [`internal/detect/provider.go`](internal/detect/provider.go)
3. Add field rename overrides to [`internal/mapper/overrides.go`](internal/mapper/overrides.go)
4. Add a fixture JSON file to `testdata/` and write tests

See [CONTRIBUTING.md](CONTRIBUTING.md) for the full guide.

---

## Contributing

Contributions are welcome! See [CONTRIBUTING.md](CONTRIBUTING.md) for guidelines.

---

## Security

Please do not file public issues for security vulnerabilities. See [SECURITY.md](SECURITY.md).

---

## License

Apache 2.0 — see [LICENSE](LICENSE).
