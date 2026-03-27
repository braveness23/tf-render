// Package schema handles fetching and caching Terraform provider schemas.
package schema

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	tfjson "github.com/hashicorp/terraform-json"
)

const cacheTTL = 24 * time.Hour

// cacheDir returns the platform-appropriate cache directory.
func cacheDir() string {
	if d := os.Getenv("TF_RENDER_CACHE"); d != "" {
		return d
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".cache", "tf-render")
	}
	return filepath.Join(os.TempDir(), "tf-render-cache")
}

func cachePath(provider, version string) string {
	return filepath.Join(cacheDir(), fmt.Sprintf("%s-%s.json", provider, version))
}

func loadCache(provider, version string) (*tfjson.ProviderSchemas, error) {
	path := cachePath(provider, version)
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if time.Since(info.ModTime()) > cacheTTL {
		return nil, fmt.Errorf("cache expired")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var schemas tfjson.ProviderSchemas
	if err := json.Unmarshal(data, &schemas); err != nil {
		return nil, fmt.Errorf("corrupt cache: %w", err)
	}
	return &schemas, nil
}

func saveCache(provider, version string, schemas *tfjson.ProviderSchemas) error {
	dir := cacheDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(schemas)
	if err != nil {
		return err
	}
	return os.WriteFile(cachePath(provider, version), data, 0o644)
}
