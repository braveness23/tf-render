// Package cmd implements the tf-render CLI.
package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	tfjson "github.com/hashicorp/terraform-json"

	"github.com/tf-render/tf-render/internal/awsarn"
	"github.com/tf-render/tf-render/internal/detect"
	"github.com/tf-render/tf-render/internal/mapper"
	"github.com/tf-render/tf-render/internal/schema"
	"github.com/tf-render/tf-render/internal/writer"
)

var (
	flagProvider        string
	flagResource        string
	flagOutputDir       string
	flagProviderVersion string
	flagNoSchema        bool
	flagVerbose         bool
	flagListResources   bool
	flagARN             string
)

var rootCmd = &cobra.Command{
	Use:   "tf-render [flags] [input-files...]",
	Short: "Convert cloud provider API JSON to Terraform HCL",
	Long: `tf-render converts JSON exported from cloud provider APIs into
deterministic Terraform HCL configuration files.

Provider schema is fetched via the Terraform CLI (terraform providers schema -json),
giving complete coverage of every resource and data source for any provider.

Examples:

  # Pipe GitLab API output directly
  curl -s "https://gitlab.example.com/api/v4/projects" | \
      tf-render --provider gitlab --resource gitlab_project

  # From a file, write to a directory
  tf-render --provider google --output-dir ./tf/ instances.json

  # Auto-detect provider from input shape
  tf-render < gcloud_compute_instance.json

  # List all resource types available for a provider
  tf-render --provider aws --list-resources

  # Skip schema fetch (renders all input attributes as-is)
  tf-render --provider gitlab --no-schema projects.json
`,
	SilenceErrors: true,
	SilenceUsage:  true,
	RunE:          run,
}

// Execute is the entry point called from main.
func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func init() {
	rootCmd.Flags().StringVarP(&flagProvider, "provider", "p", "", "Provider name (e.g. gitlab, google, cloudsmith, aws)")
	rootCmd.Flags().StringVarP(&flagResource, "resource", "r", "", "Resource type (e.g. gitlab_project, google_compute_instance)")
	rootCmd.Flags().StringVarP(&flagOutputDir, "output-dir", "o", "", "Write one .tf file per resource type to this directory (default: stdout)")
	rootCmd.Flags().StringVar(&flagProviderVersion, "provider-version", "", "Pin provider version for schema fetch (default: latest)")
	rootCmd.Flags().BoolVar(&flagNoSchema, "no-schema", false, "Skip Terraform Registry schema fetch; render all input attributes")
	rootCmd.Flags().BoolVarP(&flagVerbose, "verbose", "v", false, "Enable debug logging")
	rootCmd.Flags().BoolVar(&flagListResources, "list-resources", false, "List all resource types for the provider and exit")
	rootCmd.Flags().StringVar(&flagARN, "arn", "", "AWS ARN to fetch and convert (e.g. arn:aws:dynamodb:us-east-1:123456789012:table/my-table)")
}

func run(cmd *cobra.Command, args []string) error {
	if !flagVerbose {
		log.SetOutput(io.Discard)
	}

	ctx := context.Background()

	// ── List resources mode ──────────────────────────────────────────────────
	if flagListResources {
		return listResources(ctx)
	}

	// ── ARN mode ─────────────────────────────────────────────────────────────
	if flagARN != "" {
		return runFromARN(ctx)
	}

	// ── Load input ───────────────────────────────────────────────────────────
	items, err := loadInput(args)
	if err != nil {
		return fmt.Errorf("reading input: %w", err)
	}
	if len(items) == 0 {
		return fmt.Errorf("no input: provide a file or pipe JSON to stdin")
	}

	// ── Resolve provider ─────────────────────────────────────────────────────
	provider := flagProvider
	if provider == "" {
		first, ok := items[0].(map[string]interface{})
		if !ok {
			return fmt.Errorf("input must be a JSON object or array of objects")
		}
		result := detect.Provider(first)
		if result.Provider == "" {
			return fmt.Errorf("cannot auto-detect provider — use --provider")
		}
		provider = result.Provider
		fmt.Fprintf(os.Stderr, "detected provider: %s\n", provider)
	}

	// ── Fetch schema ─────────────────────────────────────────────────────────
	var providerSchemas *tfjson.ProviderSchemas
	if !flagNoSchema {
		s, err := schema.Get(ctx, provider, flagProviderVersion)
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: schema fetch failed (%v) — falling back to --no-schema mode\n", err)
		} else {
			providerSchemas = s
		}
	}

	// ── Resolve resource type ─────────────────────────────────────────────────
	resourceType := flagResource
	if resourceType != "" && !strings.Contains(resourceType, "_") {
		// Short name given (e.g. "project") — prepend provider prefix
		resourceType = provider + "_" + resourceType
	}

	// ── Map + render each item ────────────────────────────────────────────────
	var resources []*mapper.ResourceData

	for _, rawItem := range items {
		item, ok := rawItem.(map[string]interface{})
		if !ok {
			continue
		}

		rt := resourceType
		if rt == "" {
			if providerSchemas != nil {
				rt = detect.ResourceTypeFromSchema(item, providerSchemas)
			}
			if rt == "" {
				d := detect.Provider(item)
				rt = d.ResourceType
			}
			if rt == "" {
				rt = provider + "_resource"
			}
		}

		preprocessed := mapper.Preprocess(provider, rt, item)
		label := deriveLabel(preprocessed, rt)
		overrides := mapper.GetOverrides(provider, rt)

		var block *mapper.BlockData
		if providerSchemas != nil {
			schBlock := schema.ResourceSchema(providerSchemas, rt)
			block = mapper.Map(preprocessed, schBlock, overrides)
		} else {
			block = mapper.MapNoSchema(preprocessed, overrides)
		}

		resources = append(resources, &mapper.ResourceData{
			Provider:     provider,
			ResourceType: rt,
			Label:        label,
			Block:        block,
		})
	}

	if len(resources) == 0 {
		return fmt.Errorf("no resources produced from input")
	}

	// ── Output ────────────────────────────────────────────────────────────────
	if flagOutputDir != "" {
		return writeToDir(resources, flagOutputDir)
	}

	hcl, err := writer.Render(resources)
	if err != nil {
		return fmt.Errorf("render: %w", err)
	}
	_, err = os.Stdout.Write(hcl)
	return err
}

// runFromARN handles the --arn flag: parses the ARN, fetches the resource JSON
// via the AWS CLI, and renders one HCL block per Terraform resource type
// registered for that ARN's service/resource-type combination.
func runFromARN(ctx context.Context) error {
	a, err := awsarn.Parse(flagARN)
	if err != nil {
		return err
	}
	spec, err := awsarn.Lookup(a)
	if err != nil {
		return err
	}
	item, err := awsarn.Fetch(a, spec)
	if err != nil {
		return fmt.Errorf("fetch %s: %w", flagARN, err)
	}

	var providerSchemas *tfjson.ProviderSchemas
	if !flagNoSchema {
		s, schErr := schema.Get(ctx, "aws", flagProviderVersion)
		if schErr != nil {
			fmt.Fprintf(os.Stderr, "warning: schema fetch failed (%v) — falling back to --no-schema mode\n", schErr)
		} else {
			providerSchemas = s
		}
	}

	var resources []*mapper.ResourceData
	for _, rt := range spec.ResourceTypes {
		preprocessed := mapper.Preprocess("aws", rt, item)
		label := deriveLabel(preprocessed, rt)
		if label == "resource" {
			label = slugify(a.ResourceID)
		}
		overrides := mapper.GetOverrides("aws", rt)

		var block *mapper.BlockData
		if providerSchemas != nil {
			schBlock := schema.ResourceSchema(providerSchemas, rt)
			block = mapper.Map(preprocessed, schBlock, overrides)
		} else {
			block = mapper.MapNoSchema(preprocessed, overrides)
		}

		resources = append(resources, &mapper.ResourceData{
			Provider:     "aws",
			ResourceType: rt,
			Label:        label,
			Block:        block,
		})
	}

	if len(resources) == 0 {
		return fmt.Errorf("no resources produced from %s", flagARN)
	}

	if flagOutputDir != "" {
		return writeToDir(resources, flagOutputDir)
	}
	hcl, err := writer.Render(resources)
	if err != nil {
		return fmt.Errorf("render: %w", err)
	}
	_, err = os.Stdout.Write(hcl)
	return err
}

// ── helpers ───────────────────────────────────────────────────────────────────

func listResources(ctx context.Context) error {
	if flagProvider == "" {
		return fmt.Errorf("--provider is required with --list-resources")
	}
	schemas, err := schema.Get(ctx, flagProvider, flagProviderVersion)
	if err != nil {
		return fmt.Errorf("fetch schema: %w", err)
	}
	resources := schema.AllResourceTypes(schemas)
	dataSources := schema.AllDataSourceTypes(schemas)

	fmt.Printf("Provider: %s\n\nResources (%d):\n", flagProvider, len(resources))
	for _, r := range sortedStrings(resources) {
		fmt.Printf("  %s\n", r)
	}
	fmt.Printf("\nData Sources (%d):\n", len(dataSources))
	for _, d := range sortedStrings(dataSources) {
		fmt.Printf("  %s\n", d)
	}
	return nil
}

func writeToDir(resources []*mapper.ResourceData, dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create output dir: %w", err)
	}
	files, err := writer.RenderToFiles(resources)
	if err != nil {
		return err
	}
	for filename, content := range files {
		path := filepath.Join(dir, filename)
		if err := os.WriteFile(path, content, 0o644); err != nil {
			return fmt.Errorf("write %s: %w", path, err)
		}
		fmt.Fprintf(os.Stderr, "wrote %s\n", path)
	}
	return nil
}

func loadInput(files []string) ([]interface{}, error) {
	if len(files) > 0 {
		var all []interface{}
		for _, f := range files {
			data, err := os.ReadFile(f)
			if err != nil {
				return nil, err
			}
			items, err := parseJSON(data)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", f, err)
			}
			all = append(all, items...)
		}
		return all, nil
	}
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		return nil, err
	}
	return parseJSON(data)
}

// parseJSON handles a JSON array, a single object, or newline-delimited JSON.
func parseJSON(data []byte) ([]interface{}, error) {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return nil, nil
	}

	if trimmed[0] == '[' {
		var arr []interface{}
		if err := json.Unmarshal([]byte(trimmed), &arr); err != nil {
			return nil, err
		}
		return arr, nil
	}

	if trimmed[0] == '{' {
		var obj interface{}
		if err := json.Unmarshal([]byte(trimmed), &obj); err == nil {
			return []interface{}{obj}, nil
		}
	}

	// Newline-delimited JSON
	var items []interface{}
	for _, line := range strings.Split(trimmed, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var obj interface{}
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			continue
		}
		items = append(items, obj)
	}
	if len(items) > 0 {
		return items, nil
	}

	return nil, fmt.Errorf("input is not valid JSON (array, object, or newline-delimited)")
}

func deriveLabel(item map[string]interface{}, resourceType string) string {
	for _, field := range []string{"name", "slug", "Name"} {
		if v, ok := item[field].(string); ok && v != "" {
			return slugify(v)
		}
	}
	if id := item["id"]; id != nil {
		prefix := "r"
		if resourceType != "" {
			prefix = string([]rune(resourceType)[0])
		}
		return slugify(fmt.Sprintf("%s_%v", prefix, id))
	}
	return "resource"
}

func slugify(s string) string {
	var b strings.Builder
	prev := '_'
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prev = r
		} else if prev != '_' {
			b.WriteRune('_')
			prev = '_'
		}
	}
	result := strings.Trim(b.String(), "_")
	if result == "" {
		return "resource"
	}
	if result[0] >= '0' && result[0] <= '9' {
		result = "r" + result
	}
	return result
}

func sortedStrings(ss []string) []string {
	sorted := make([]string, len(ss))
	copy(sorted, ss)
	for i := 1; i < len(sorted); i++ {
		for j := i; j > 0 && sorted[j] < sorted[j-1]; j-- {
			sorted[j], sorted[j-1] = sorted[j-1], sorted[j]
		}
	}
	return sorted
}
