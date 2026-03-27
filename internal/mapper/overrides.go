package mapper

// ProviderOverrides maps provider name → resource type → (api_field → tf_attribute).
// These handle known field renames that cannot be resolved by CamelToSnake alone.
var ProviderOverrides = map[string]map[string]map[string]string{
	"gitlab": {
		// Applies to all gitlab_* resources
		"*": {
			"visibility": "visibility_level",
		},
		"gitlab_project": {
			"import_url":     "import_url",
			"default_branch": "default_branch",
		},
		"gitlab_group": {
			"parent_id": "parent_id",
		},
		"gitlab_user": {
			"is_admin": "is_admin",
		},
	},
	"google": {
		"google_compute_instance": {
			// GCP uses camelCase for nested keys too
			"machineType":        "machine_type",
			"networkInterfaces":  "network_interface",
			"serviceAccounts":    "service_account",
			"schedulingOnHostMaintenance": "on_host_maintenance",
		},
		"google_container_cluster": {
			"nodePools":         "node_pool",
			"resourceLabels":    "resource_labels",
			"initialNodeCount":  "initial_node_count",
		},
		"google_storage_bucket": {
			"storageClass":       "storage_class",
			"iamConfiguration":   "uniform_bucket_level_access",
		},
		"google_dns_managed_zone": {
			"dnsName": "dns_name",
		},
		"google_compute_network": {
			"autoCreateSubnetworks": "auto_create_subnetworks",
		},
		"google_compute_subnetwork": {
			"ipCidrRange":           "ip_cidr_range",
			"privateIpGoogleAccess": "private_ip_google_access",
		},
	},
	"cloudsmith": {
		"cloudsmith_repository": {
			"is_private":       "is_private",
			"repository_type":  "repository_type",
			"slug_perm":        "slug",
		},
	},
	"aws": {
		"*": {
			// AWS API uses PascalCase everywhere; CamelToSnake handles most cases
		},
		"aws_dynamodb_table": {
			// AttributeDefinitions is the API name for the "attribute" block array.
			// CamelToSnake gives "attribute_definitions" which doesn't match the TF
			// block name "attribute", so we map it explicitly.
			"AttributeDefinitions": "attribute",
			// Within each attribute block, AttributeType → type. The _name heuristic
			// in BuildIndex handles AttributeName → name automatically.
			"AttributeType": "type",
		},
		// SESv2: FeedbackForwardingStatus is a bool status field in the API but TF
		// models it as email_forwarding_enabled — a semantic rename CamelToSnake
		// cannot resolve on its own.
		"aws_sesv2_email_identity_feedback_attributes": {
			"FeedbackForwardingStatus": "email_forwarding_enabled",
		},
		// KMS: semantic renames that CamelToSnake cannot resolve.
		"aws_kms_key": {
			"Enabled":            "is_enabled",
			"KeyRotationEnabled": "enable_key_rotation",
		},
	},
}

// GetOverrides returns the merged overrides for a specific provider + resource type.
// It merges the "*" (wildcard) overrides with the resource-specific overrides,
// with resource-specific taking precedence.
func GetOverrides(provider, resourceType string) map[string]string {
	result := make(map[string]string)

	providerMap, ok := ProviderOverrides[provider]
	if !ok {
		return result
	}

	// Apply wildcard overrides first
	for k, v := range providerMap["*"] {
		result[k] = v
	}

	// Apply resource-specific overrides (may overwrite wildcard)
	for k, v := range providerMap[resourceType] {
		result[k] = v
	}

	return result
}
