// Package detect infers the Terraform provider and resource type from the
// shape of a raw JSON object.
package detect

import (
	"strings"

	tfjson "github.com/hashicorp/terraform-json"
)

// Result holds the detected provider and resource type.
type Result struct {
	Provider     string
	ResourceType string
	Confidence   float64 // 0..1
}

// Provider attempts to identify which Terraform provider produced the given
// JSON object. Returns the best match or an empty Result.
func Provider(input map[string]interface{}) Result {
	best := Result{}
	for _, d := range detectors {
		r := d(input)
		if r.Confidence > best.Confidence {
			best = r
		}
	}
	return best
}

// ResourceTypeFromSchema picks the most likely resource type from the provider
// schema by scoring each resource type against the input fields.
// It returns the resource type with the highest overlap between input keys
// (normalized) and schema attribute names.
func ResourceTypeFromSchema(input map[string]interface{}, schemas *tfjson.ProviderSchemas) string {
	if schemas == nil {
		return ""
	}
	inputKeys := normalizedKeys(input)

	bestType := ""
	bestScore := 0

	for _, ps := range schemas.Schemas {
		for rtype, rschema := range ps.ResourceSchemas {
			if rschema.Block == nil {
				continue
			}
			score := scoreSchema(inputKeys, rschema.Block)
			if score > bestScore {
				bestScore = score
				bestType = rtype
			}
		}
	}
	return bestType
}

// ── detectors ────────────────────────────────────────────────────────────────

type detectorFunc func(map[string]interface{}) Result

var detectors = []detectorFunc{
	detectGCP,
	detectGitLab,
	detectCloudsmith,
	detectAWS,
	detectAzure,
}

func detectGCP(input map[string]interface{}) Result {
	kind, _ := input["kind"].(string)
	selfLink, _ := input["selfLink"].(string)

	if strings.Contains(selfLink, "googleapis.com") {
		rt := kindToResourceType(kind)
		return Result{Provider: "google", ResourceType: rt, Confidence: 0.95}
	}
	if strings.Contains(kind, "#") {
		rt := kindToResourceType(kind)
		return Result{Provider: "google", ResourceType: rt, Confidence: 0.90}
	}
	return Result{}
}

func detectGitLab(input map[string]interface{}) Result {
	webURL, _ := input["web_url"].(string)
	_, hasNS := input["namespace"]
	_, hasUsername := input["username"]
	_, hasFullPath := input["full_path"]

	if strings.Contains(webURL, "gitlab") || hasNS || hasUsername || hasFullPath {
		rt := gitlabResourceType(input)
		return Result{Provider: "gitlab", ResourceType: rt, Confidence: 0.85}
	}
	return Result{}
}

func detectCloudsmith(input map[string]interface{}) Result {
	_, hasSlugPerm := input["slug_perm"]
	cdnURL, _ := input["cdn_url"].(string)
	_, hasRepoType := input["repository_type"]

	if hasSlugPerm || strings.Contains(cdnURL, "cloudsmith") || hasRepoType {
		return Result{Provider: "cloudsmith", ResourceType: "cloudsmith_repository", Confidence: 0.90}
	}
	return Result{}
}

func detectAWS(input map[string]interface{}) Result {
	arn, _ := input["Arn"].(string)
	if arn == "" {
		arn, _ = input["ARN"].(string)
	}
	_, hasRegion := input["Region"]
	_, hasOwnerID := input["OwnerId"]

	if strings.HasPrefix(arn, "arn:aws:") || (hasRegion && hasOwnerID) {
		return Result{Provider: "aws", Confidence: 0.80}
	}
	return Result{}
}

func detectAzure(input map[string]interface{}) Result {
	id, _ := input["id"].(string)
	t, _ := input["type"].(string)

	if strings.HasPrefix(id, "/subscriptions/") && strings.Contains(t, "/") {
		return Result{Provider: "azurerm", Confidence: 0.80}
	}
	return Result{}
}

// ── helpers ───────────────────────────────────────────────────────────────────

// GCP kind → Terraform resource type
var gcpKindMap = map[string]string{
	"compute#instance":   "google_compute_instance",
	"compute#network":    "google_compute_network",
	"compute#subnetwork": "google_compute_subnetwork",
	"compute#disk":       "google_compute_disk",
	"compute#firewall":   "google_compute_firewall",
	"compute#address":    "google_compute_address",
	"container#cluster":  "google_container_cluster",
	"container#nodePool": "google_container_node_pool",
	"storage#bucket":     "google_storage_bucket",
	"dns#managedZone":    "google_dns_managed_zone",
	"sql#instance":       "google_sql_database_instance",
}

func kindToResourceType(kind string) string {
	if rt, ok := gcpKindMap[kind]; ok {
		return rt
	}
	// Best effort: "compute#instance" → "google_compute_instance"
	parts := strings.SplitN(kind, "#", 2)
	if len(parts) == 2 {
		service := parts[0]
		resource := camelToSnake(parts[1])
		return "google_" + service + "_" + resource
	}
	return "google_resource"
}

func gitlabResourceType(input map[string]interface{}) string {
	_, hasUsername := input["username"]
	_, hasState := input["state"]
	_, hasNS := input["namespace"]

	switch {
	case hasUsername && hasState:
		return "gitlab_user"
	case hasNS:
		return "gitlab_project"
	default:
		return "gitlab_group"
	}
}

// scoreSchema counts how many schema attribute names match the normalized input keys.
func scoreSchema(inputKeys map[string]bool, block *tfjson.SchemaBlock) int {
	score := 0
	for attrName := range block.Attributes {
		if inputKeys[attrName] {
			score++
		}
	}
	return score
}

func normalizedKeys(input map[string]interface{}) map[string]bool {
	keys := make(map[string]bool, len(input))
	for k := range input {
		keys[k] = true
		keys[camelToSnake(k)] = true
	}
	return keys
}

// camelToSnake is a local copy to avoid an import cycle.
func camelToSnake(s string) string {
	var b strings.Builder
	runes := []rune(s)
	for i, r := range runes {
		if i > 0 && r >= 'A' && r <= 'Z' {
			b.WriteRune('_')
		}
		if r >= 'A' && r <= 'Z' {
			b.WriteRune(r + 32)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
