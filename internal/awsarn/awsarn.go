package awsarn

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
)

// ARN represents a parsed Amazon Resource Name.
type ARN struct {
	Partition    string
	Service      string
	Region       string
	AccountID    string
	ResourceType string // e.g. "table", "subnet", "identity"; empty for SNS, S3
	ResourceID   string // e.g. "gpx_waypoints", "braveness23@gmail.com"
}

// Parse parses an ARN string into its components.
// Supports both slash-separated (table/name) and colon-separated (function:name)
// resource fields, as well as bare resource IDs with no type prefix (SNS, S3).
func Parse(arn string) (*ARN, error) {
	parts := strings.SplitN(arn, ":", 6)
	if len(parts) != 6 || parts[0] != "arn" {
		return nil, fmt.Errorf("invalid ARN %q: expected arn:partition:service:region:account:resource", arn)
	}
	resource := parts[5]

	var resourceType, resourceID string
	if idx := strings.IndexAny(resource, "/:"); idx != -1 {
		resourceType = resource[:idx]
		resourceID = resource[idx+1:]
	} else {
		// No separator — the entire resource field is the identifier (e.g. SNS topics)
		resourceID = resource
	}

	return &ARN{
		Partition:    parts[1],
		Service:      parts[2],
		Region:       parts[3],
		AccountID:    parts[4],
		ResourceType: resourceType,
		ResourceID:   resourceID,
	}, nil
}

// Lookup returns the ARNSpec for the given ARN, or an error if the
// service/resource-type combination is not in the registry.
func Lookup(a *ARN) (*ARNSpec, error) {
	// Primary key: "service/resource-type"
	if a.ResourceType != "" {
		key := a.Service + "/" + a.ResourceType
		if spec, ok := Registry[key]; ok {
			return &spec, nil
		}
	}
	// Fallback key: just "service" — for ARNs with no resource-type prefix
	if spec, ok := Registry[a.Service]; ok {
		return &spec, nil
	}
	key := a.Service
	if a.ResourceType != "" {
		key = a.Service + "/" + a.ResourceType
	}
	return nil, fmt.Errorf(
		"no tf-render support for %q — use --provider/--resource with manual AWS CLI input\n"+
			"  Run 'tf-render --provider aws --list-resources' to see available resource types",
		key,
	)
}

// Fetch calls the AWS CLI to retrieve the resource JSON for the given ARN
// and returns a single JSON object ready for the schema-driven mapper.
//
// If spec.ResponseKey is set, it is passed as --query to unwrap the response
// (e.g. "Table", "Subnets[0]"). If spec.InjectField is set, the resource
// identifier from the ARN is injected under that key — needed for path-parameter
// APIs that don't echo the identifier back in the response body.
//
// Any SecondaryFetches in the spec are executed after the primary fetch and
// their response fields are merged into the primary result. Optional secondary
// fetches (e.g. tagging APIs) are silently skipped on error.
func Fetch(a *ARN, spec *ARNSpec) (map[string]interface{}, error) {
	// Resolve the effective resource ID once — used for all fetches.
	id := a.ResourceID
	if spec.UseLastIDSegment {
		if idx := strings.LastIndex(id, "/"); idx != -1 {
			id = id[idx+1:]
		}
	}

	item, err := fetchOne(id, a.Region, spec.CLIArgs, spec.IDFlag, spec.ResponseKey)
	if err != nil {
		return nil, err
	}

	// Inject the resource identifier when the API doesn't return it in the body.
	if spec.InjectField != "" {
		item[spec.InjectField] = id
	}

	// Merge secondary fetches (e.g. tagging APIs that live at a separate endpoint).
	for _, sf := range spec.SecondaryFetches {
		extra, err := fetchOne(id, a.Region, sf.CLIArgs, sf.IDFlag, sf.ResponseKey)
		if err != nil {
			if sf.Optional {
				continue
			}
			return nil, err
		}
		for k, v := range extra {
			if _, exists := item[k]; !exists {
				item[k] = v
			}
		}
	}

	return item, nil
}

func fetchOne(id, region string, cliArgs []string, idFlag, responseKey string) (map[string]interface{}, error) {
	args := append([]string{}, cliArgs...)
	args = append(args, idFlag, id)
	if region != "" {
		args = append(args, "--region", region)
	}
	args = append(args, "--output", "json")
	if responseKey != "" {
		args = append(args, "--query", responseKey)
	}

	out, err := exec.Command("aws", args...).Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("aws %s: %s",
				strings.Join(cliArgs, " "),
				strings.TrimSpace(string(exitErr.Stderr)),
			)
		}
		return nil, fmt.Errorf("aws %s: %w", strings.Join(cliArgs, " "), err)
	}

	var result map[string]interface{}
	if err := json.Unmarshal(out, &result); err != nil {
		return nil, fmt.Errorf("parse response from 'aws %s': %w", strings.Join(cliArgs, " "), err)
	}
	return result, nil
}
