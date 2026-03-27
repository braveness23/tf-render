// Package registry queries the Terraform Registry API to resolve provider
// namespaces and latest versions.
package registry

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

const baseURL = "https://registry.terraform.io"

// KnownNamespaces maps common provider short names to their registry namespace.
// For providers not listed here, Lookup() queries the Registry API.
var KnownNamespaces = map[string]string{
	"aws":        "hashicorp",
	"azurerm":    "hashicorp",
	"google":     "hashicorp",
	"kubernetes": "hashicorp",
	"helm":       "hashicorp",
	"tls":        "hashicorp",
	"random":     "hashicorp",
	"null":       "hashicorp",
	"local":      "hashicorp",
	"gitlab":     "gitlabhq",
	"github":     "integrations",
	"cloudsmith": "cloudsmith",
	"datadog":    "DataDog",
	"newrelic":   "newrelic",
	"pagerduty":  "PagerDuty",
	"vault":      "hashicorp",
	"consul":     "hashicorp",
	"nomad":      "hashicorp",
	"boundary":   "hashicorp",
	"okta":       "okta",
	"auth0":      "auth0",
}

var httpClient = &http.Client{Timeout: 15 * time.Second}

type providerV1 struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Version   string `json:"version"`
	Source    string `json:"source"`
}

// Source returns the full registry source string for a provider, e.g.
// "gitlabhq/gitlab" or "hashicorp/google".
func Source(provider string) (string, error) {
	ns, err := Namespace(provider)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s/%s", ns, provider), nil
}

// Namespace returns the registry namespace for the given provider name.
func Namespace(provider string) (string, error) {
	if ns, ok := KnownNamespaces[provider]; ok {
		return ns, nil
	}
	// Fall back to Registry search
	ns, err := lookupNamespace(provider)
	if err != nil {
		// Last resort: assume HashiCorp
		return "hashicorp", nil
	}
	return ns, nil
}

// LatestVersion returns the latest published version of a provider.
func LatestVersion(provider string) (string, error) {
	ns, err := Namespace(provider)
	if err != nil {
		return "", err
	}
	url := fmt.Sprintf("%s/v1/providers/%s/%s", baseURL, ns, provider)
	resp, err := httpClient.Get(url)
	if err != nil {
		return "", fmt.Errorf("registry request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("registry returned %d for %s/%s", resp.StatusCode, ns, provider)
	}
	var p providerV1
	if err := json.NewDecoder(resp.Body).Decode(&p); err != nil {
		return "", fmt.Errorf("decode registry response: %w", err)
	}
	return p.Version, nil
}

type searchResult struct {
	Meta struct {
		Limit         int `json:"limit"`
		CurrentOffset int `json:"current_offset"`
		NextOffset    int `json:"next_offset"`
	} `json:"meta"`
	Providers []providerV1 `json:"providers"`
}

func lookupNamespace(provider string) (string, error) {
	url := fmt.Sprintf("%s/v1/providers/search?q=%s&limit=5", baseURL, provider)
	resp, err := httpClient.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var sr searchResult
	if err := json.NewDecoder(resp.Body).Decode(&sr); err != nil {
		return "", err
	}
	for _, p := range sr.Providers {
		if p.Name == provider {
			return p.Namespace, nil
		}
	}
	return "", fmt.Errorf("provider %q not found in registry search", provider)
}
