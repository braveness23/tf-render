// Package writer renders ResourceData to valid, deterministic Terraform HCL
// using the official hclwrite library.
package writer

import (
	"bytes"
	"fmt"
	"sort"

	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/zclconf/go-cty/cty"

	"github.com/tf-render/tf-render/internal/mapper"
)

// Render converts a slice of ResourceData to a single deterministic HCL byte slice.
// Resources are sorted by (resource_type, label) for stable output.
func Render(resources []*mapper.ResourceData) ([]byte, error) {
	// Sort for determinism
	sorted := make([]*mapper.ResourceData, len(resources))
	copy(sorted, resources)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].ResourceType != sorted[j].ResourceType {
			return sorted[i].ResourceType < sorted[j].ResourceType
		}
		return sorted[i].Label < sorted[j].Label
	})

	f := hclwrite.NewEmptyFile()
	root := f.Body()

	for i, res := range sorted {
		if i > 0 {
			root.AppendNewline()
		}
		block := root.AppendNewBlock("resource", []string{res.ResourceType, res.Label})
		writeBlock(block.Body(), res.Block)
	}

	return f.Bytes(), nil
}

// RenderDataSource renders data sources (using "data" block type).
func RenderDataSource(resources []*mapper.ResourceData) ([]byte, error) {
	sorted := make([]*mapper.ResourceData, len(resources))
	copy(sorted, resources)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].ResourceType != sorted[j].ResourceType {
			return sorted[i].ResourceType < sorted[j].ResourceType
		}
		return sorted[i].Label < sorted[j].Label
	})

	f := hclwrite.NewEmptyFile()
	root := f.Body()

	for i, res := range sorted {
		if i > 0 {
			root.AppendNewline()
		}
		block := root.AppendNewBlock("data", []string{res.ResourceType, res.Label})
		writeBlock(block.Body(), res.Block)
	}

	return f.Bytes(), nil
}

// RenderToFiles groups resources by type and returns a map of filename → HCL.
// Each file is named "{resource_type}.tf".
func RenderToFiles(resources []*mapper.ResourceData) (map[string][]byte, error) {
	groups := make(map[string][]*mapper.ResourceData)
	for _, r := range resources {
		groups[r.ResourceType] = append(groups[r.ResourceType], r)
	}

	result := make(map[string][]byte, len(groups))
	for rtype, group := range groups {
		hcl, err := Render(group)
		if err != nil {
			return nil, fmt.Errorf("render %s: %w", rtype, err)
		}
		result[rtype+".tf"] = hcl
	}
	return result, nil
}

// writeBlock writes the attributes and nested blocks of a BlockData into an
// hclwrite.Body, maintaining alphabetical ordering for determinism.
func writeBlock(body *hclwrite.Body, data *mapper.BlockData) {
	if data == nil {
		return
	}

	// Write simple attributes first, sorted alphabetically
	attrNames := make([]string, 0, len(data.Attributes))
	for name := range data.Attributes {
		attrNames = append(attrNames, name)
	}
	sort.Strings(attrNames)

	for _, name := range attrNames {
		val := data.Attributes[name]
		if !val.IsKnown() || isEmptyCollection(val) {
			continue
		}
		// Protect against null values for non-nullable types
		if val.IsNull() {
			continue
		}
		body.SetAttributeValue(name, val)
	}

	// Write nested blocks, sorted alphabetically by block type name
	blockNames := make([]string, 0, len(data.Blocks))
	for name := range data.Blocks {
		blockNames = append(blockNames, name)
	}
	sort.Strings(blockNames)

	for _, name := range blockNames {
		instances := data.Blocks[name]
		for _, instance := range instances {
			body.AppendNewline()
			nested := body.AppendNewBlock(name, nil)
			writeBlock(nested.Body(), instance)
		}
	}
}

// isEmptyCollection returns true for empty lists, sets, and maps.
// We skip these to keep the output clean — Terraform treats absent and empty
// the same for optional collections.
func isEmptyCollection(v cty.Value) bool {
	t := v.Type()
	if !t.IsCollectionType() {
		return false
	}
	if !v.IsKnown() || v.IsNull() {
		return false
	}
	return v.LengthInt() == 0
}

// Format runs the hclwrite formatter over a raw HCL byte slice.
// This is useful when combining multiple rendered blocks.
func Format(src []byte) []byte {
	return bytes.TrimRight(hclwrite.Format(src), "\n")
}
