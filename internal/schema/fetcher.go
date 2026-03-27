package schema

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/hashicorp/terraform-exec/tfexec"
	tfjson "github.com/hashicorp/terraform-json"

	"github.com/tf-render/tf-render/internal/registry"
)

// Get returns the full ProviderSchemas for the given provider.
// It first tries the disk cache; on a miss it runs terraform init +
// terraform providers schema -json in a temporary directory.
//
// version may be empty, in which case the latest version is resolved from
// the Terraform Registry.
func Get(ctx context.Context, provider, version string) (*tfjson.ProviderSchemas, error) {
	if version == "" {
		v, err := registry.LatestVersion(provider)
		if err != nil {
			log.Printf("warning: could not resolve latest version for %s: %v — using 'latest'", provider, err)
			version = "latest"
		} else {
			version = v
		}
	}

	// Cache hit?
	if cached, err := loadCache(provider, version); err == nil {
		log.Printf("schema cache hit: %s@%s", provider, version)
		return cached, nil
	}

	log.Printf("fetching schema for %s@%s via terraform...", provider, version)
	schemas, err := fetchFromTerraform(ctx, provider, version)
	if err != nil {
		return nil, err
	}

	// Persist to cache (best-effort)
	if err := saveCache(provider, version, schemas); err != nil {
		log.Printf("warning: could not save schema cache: %v", err)
	}

	return schemas, nil
}

// ResourceSchema returns the schema block for a specific resource type within
// the provider schemas. Returns nil if not found.
func ResourceSchema(schemas *tfjson.ProviderSchemas, resourceType string) *tfjson.SchemaBlock {
	for _, ps := range schemas.Schemas {
		if rs, ok := ps.ResourceSchemas[resourceType]; ok {
			return rs.Block
		}
	}
	return nil
}

// DataSourceSchema returns the schema block for a specific data source.
func DataSourceSchema(schemas *tfjson.ProviderSchemas, dataSourceType string) *tfjson.SchemaBlock {
	for _, ps := range schemas.Schemas {
		if ds, ok := ps.DataSourceSchemas[dataSourceType]; ok {
			return ds.Block
		}
	}
	return nil
}

// AllResourceTypes returns a sorted list of all resource types in the schema.
func AllResourceTypes(schemas *tfjson.ProviderSchemas) []string {
	seen := map[string]bool{}
	for _, ps := range schemas.Schemas {
		for rt := range ps.ResourceSchemas {
			seen[rt] = true
		}
	}
	result := make([]string, 0, len(seen))
	for rt := range seen {
		result = append(result, rt)
	}
	return result
}

// AllDataSourceTypes returns all data source types in the schema.
func AllDataSourceTypes(schemas *tfjson.ProviderSchemas) []string {
	seen := map[string]bool{}
	for _, ps := range schemas.Schemas {
		for dt := range ps.DataSourceSchemas {
			seen[dt] = true
		}
	}
	result := make([]string, 0, len(seen))
	for dt := range seen {
		result = append(result, dt)
	}
	return result
}

// fetchFromTerraform downloads the provider and extracts its schema using the
// Terraform CLI.
func fetchFromTerraform(ctx context.Context, provider, version string) (*tfjson.ProviderSchemas, error) {
	tfPath, err := findTerraform()
	if err != nil {
		return nil, fmt.Errorf("terraform binary not found: %w\n"+
			"Install Terraform from https://developer.hashicorp.com/terraform/install", err)
	}

	workDir, err := os.MkdirTemp("", "tf-render-schema-*")
	if err != nil {
		return nil, fmt.Errorf("create temp dir: %w", err)
	}
	defer os.RemoveAll(workDir)

	source, err := registry.Source(provider)
	if err != nil {
		return nil, fmt.Errorf("resolve provider source: %w", err)
	}

	versionConstraint := ">= 0.0.0"
	if version != "latest" && version != "" {
		versionConstraint = version
	}

	versionsContent := fmt.Sprintf(`terraform {
  required_providers {
    %s = {
      source  = %q
      version = %q
    }
  }
}
`, provider, source, versionConstraint)

	versionsPath := filepath.Join(workDir, "versions.tf")
	if err := os.WriteFile(versionsPath, []byte(versionsContent), 0o644); err != nil {
		return nil, fmt.Errorf("write versions.tf: %w", err)
	}

	tf, err := tfexec.NewTerraform(workDir, tfPath)
	if err != nil {
		return nil, fmt.Errorf("init tfexec: %w", err)
	}

	// Suppress terraform output unless verbose
	if log.Writer() != os.Stderr {
		tf.SetStdout(nil)
		tf.SetStderr(nil)
	}

	log.Printf("running terraform init in %s", workDir)
	if err := tf.Init(ctx, tfexec.Upgrade(false)); err != nil {
		return nil, fmt.Errorf("terraform init: %w", err)
	}

	log.Printf("running terraform providers schema")
	schemas, err := tf.ProvidersSchema(ctx)
	if err != nil {
		return nil, fmt.Errorf("terraform providers schema: %w", err)
	}

	return schemas, nil
}

// findTerraform locates the terraform binary. Checks TF_RENDER_TF_PATH
// env var first, then PATH.
func findTerraform() (string, error) {
	if p := os.Getenv("TF_RENDER_TF_PATH"); p != "" {
		return p, nil
	}
	// Try common names: terraform, tofu (OpenTofu)
	for _, name := range []string{"terraform", "tofu"} {
		if path, err := exec.LookPath(name); err == nil {
			return path, nil
		}
	}
	return "", fmt.Errorf("neither 'terraform' nor 'tofu' found in PATH")
}
