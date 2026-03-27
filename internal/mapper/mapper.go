// Package mapper converts raw cloud provider API JSON into ResourceData,
// using a Terraform provider schema to determine which attributes to include
// and what types to use.
package mapper

import (
	"fmt"
	"log"
	"math/big"
	"strconv"
	"strings"

	tfjson "github.com/hashicorp/terraform-json"
	"github.com/zclconf/go-cty/cty"
)

// ResourceData holds the fully mapped content for a single Terraform resource
// or data source block.
type ResourceData struct {
	Provider     string
	ResourceType string
	Label        string
	Block        *BlockData
}

// BlockData holds the mapped attributes and nested blocks for one HCL block.
type BlockData struct {
	Attributes map[string]cty.Value
	Blocks     map[string][]*BlockData // block type name → instances
}

func newBlockData() *BlockData {
	return &BlockData{
		Attributes: make(map[string]cty.Value),
		Blocks:     make(map[string][]*BlockData),
	}
}

// Map converts a raw JSON object into a BlockData using the provided schema
// block definition. Unknown or computed-only attributes are silently skipped.
// overrides is a map of api_field_name → tf_attribute_name.
func Map(input map[string]interface{}, schema *tfjson.SchemaBlock, overrides map[string]string) *BlockData {
	data := newBlockData()
	if schema == nil {
		return data
	}

	index := BuildIndex(input, overrides)

	// ── Attributes ──────────────────────────────────────────────────────────
	for attrName, attrSchema := range schema.Attributes {
		// Skip purely computed (read-only) attributes
		if attrSchema.Computed && !attrSchema.Optional {
			continue
		}
		// Skip the "id" meta-argument — Terraform always manages it internally
		// and it is never valid to set in a resource config block, even when
		// the provider schema marks it Optional+Computed.
		if attrName == "id" {
			continue
		}

		val, found := FindInIndex(index, attrName)
		if !found || val == nil {
			continue
		}

		ctyVal, err := ToCtyValue(val, attrSchema.AttributeType)
		if err != nil {
			log.Printf("  skip %s: %v", attrName, err)
			continue
		}
		data.Attributes[attrName] = ctyVal
	}

	// ── Block types ──────────────────────────────────────────────────────────
	for blockName, blockType := range schema.NestedBlocks {
		rawVal, found := FindInIndex(index, blockName)
		if !found || rawVal == nil {
			continue
		}

		switch blockType.NestingMode {
		case tfjson.SchemaNestingModeSingle, tfjson.SchemaNestingModeGroup:
			m, ok := toMap(rawVal)
			if !ok {
				continue
			}
			child := Map(m, blockType.Block, overrides)
			if len(child.Attributes) > 0 || len(child.Blocks) > 0 {
				data.Blocks[blockName] = []*BlockData{child}
			}

		case tfjson.SchemaNestingModeList, tfjson.SchemaNestingModeSet:
			items := toSlice(rawVal)
			var children []*BlockData
			for _, item := range items {
				m, ok := toMap(item)
				if !ok {
					continue
				}
				child := Map(m, blockType.Block, overrides)
				if len(child.Attributes) > 0 || len(child.Blocks) > 0 {
					children = append(children, child)
				}
			}
			if len(children) > 0 {
				data.Blocks[blockName] = children
			}

		case tfjson.SchemaNestingModeMap:
			outerMap, ok := toMap(rawVal)
			if !ok {
				continue
			}
			var children []*BlockData
			for _, v := range outerMap {
				m, ok := toMap(v)
				if !ok {
					continue
				}
				child := Map(m, blockType.Block, overrides)
				children = append(children, child)
			}
			if len(children) > 0 {
				data.Blocks[blockName] = children
			}
		}
	}

	return data
}

// ToCtyValue converts a Go value (from JSON unmarshalling) to a cty.Value of
// the given type. Returns an error if conversion is not possible.
func ToCtyValue(v interface{}, t cty.Type) (cty.Value, error) {
	if v == nil {
		return cty.NullVal(t), nil
	}

	switch {
	case t == cty.String:
		return cty.StringVal(toString(v)), nil

	case t == cty.Bool:
		switch b := v.(type) {
		case bool:
			return cty.BoolVal(b), nil
		case string:
			s := strings.ToLower(b)
			return cty.BoolVal(s == "true" || s == "1" || s == "yes"), nil
		case float64:
			return cty.BoolVal(b != 0), nil
		}
		return cty.NilVal, fmt.Errorf("cannot convert %T to bool", v)

	case t == cty.Number:
		switch n := v.(type) {
		case float64:
			return cty.NumberVal(new(big.Float).SetFloat64(n)), nil
		case int:
			return cty.NumberIntVal(int64(n)), nil
		case int64:
			return cty.NumberIntVal(n), nil
		case string:
			f, err := strconv.ParseFloat(n, 64)
			if err != nil {
				return cty.NilVal, fmt.Errorf("cannot parse %q as number: %w", n, err)
			}
			return cty.NumberVal(new(big.Float).SetFloat64(f)), nil
		}
		return cty.NilVal, fmt.Errorf("cannot convert %T to number", v)

	case t == cty.DynamicPseudoType:
		return toDynamic(v), nil

	case t.IsListType():
		return toListValue(v, t.ElementType())

	case t.IsSetType():
		return toSetValue(v, t.ElementType())

	case t.IsMapType():
		return toMapValue(v, t.ElementType())

	case t.IsObjectType():
		return toObjectValue(v, t.AttributeTypes())

	case t.IsTupleType():
		return toDynamic(v), nil
	}

	return cty.NilVal, fmt.Errorf("unsupported cty type: %s", t.FriendlyName())
}

// ── collection helpers ───────────────────────────────────────────────────────

func toListValue(v interface{}, elem cty.Type) (cty.Value, error) {
	items := toSlice(v)
	if len(items) == 0 {
		return cty.ListValEmpty(elem), nil
	}
	vals := make([]cty.Value, 0, len(items))
	for _, item := range items {
		cv, err := ToCtyValue(item, elem)
		if err != nil {
			continue
		}
		vals = append(vals, cv)
	}
	if len(vals) == 0 {
		return cty.ListValEmpty(elem), nil
	}
	return cty.ListVal(vals), nil
}

func toSetValue(v interface{}, elem cty.Type) (cty.Value, error) {
	items := toSlice(v)
	if len(items) == 0 {
		return cty.SetValEmpty(elem), nil
	}
	vals := make([]cty.Value, 0, len(items))
	for _, item := range items {
		cv, err := ToCtyValue(item, elem)
		if err != nil {
			continue
		}
		vals = append(vals, cv)
	}
	if len(vals) == 0 {
		return cty.SetValEmpty(elem), nil
	}
	return cty.SetVal(vals), nil
}

func toMapValue(v interface{}, elem cty.Type) (cty.Value, error) {
	m, ok := toMap(v)
	if !ok {
		return cty.NilVal, fmt.Errorf("expected object for map, got %T", v)
	}
	if len(m) == 0 {
		return cty.MapValEmpty(elem), nil
	}
	vals := make(map[string]cty.Value, len(m))
	for k, item := range m {
		cv, err := ToCtyValue(item, elem)
		if err != nil {
			continue
		}
		vals[k] = cv
	}
	if len(vals) == 0 {
		return cty.MapValEmpty(elem), nil
	}
	return cty.MapVal(vals), nil
}

func toObjectValue(v interface{}, attrTypes map[string]cty.Type) (cty.Value, error) {
	m, ok := toMap(v)
	if !ok {
		return cty.NilVal, fmt.Errorf("expected object, got %T", v)
	}
	vals := make(map[string]cty.Value, len(attrTypes))
	index := BuildIndex(m, nil)
	for attrName, attrType := range attrTypes {
		raw, found := FindInIndex(index, attrName)
		if !found {
			vals[attrName] = cty.NullVal(attrType)
			continue
		}
		cv, err := ToCtyValue(raw, attrType)
		if err != nil {
			vals[attrName] = cty.NullVal(attrType)
			continue
		}
		vals[attrName] = cv
	}
	return cty.ObjectVal(vals), nil
}

// toDynamic converts a Go value to a cty.Value with a best-effort type.
func toDynamic(v interface{}) cty.Value {
	switch t := v.(type) {
	case string:
		return cty.StringVal(t)
	case bool:
		return cty.BoolVal(t)
	case float64:
		return cty.NumberVal(new(big.Float).SetFloat64(t))
	case int:
		return cty.NumberIntVal(int64(t))
	case int64:
		return cty.NumberIntVal(t)
	case []interface{}:
		if len(t) == 0 {
			return cty.ListValEmpty(cty.String)
		}
		vals := make([]cty.Value, 0, len(t))
		for _, item := range t {
			vals = append(vals, toDynamic(item))
		}
		// All strings? Emit a list.
		if allSameType(vals, cty.String) {
			return cty.ListVal(vals)
		}
		return cty.TupleVal(vals)
	case map[string]interface{}:
		if len(t) == 0 {
			return cty.EmptyObjectVal
		}
		vals := make(map[string]cty.Value, len(t))
		for k, item := range t {
			vals[k] = toDynamic(item)
		}
		return cty.ObjectVal(vals)
	case nil:
		return cty.NullVal(cty.String)
	default:
		return cty.StringVal(fmt.Sprintf("%v", v))
	}
}

// ── type utilities ───────────────────────────────────────────────────────────

func toMap(v interface{}) (map[string]interface{}, bool) {
	m, ok := v.(map[string]interface{})
	return m, ok
}

func toSlice(v interface{}) []interface{} {
	switch t := v.(type) {
	case []interface{}:
		return t
	case map[string]interface{}:
		// Single map wrapped as a slice
		return []interface{}{t}
	}
	return nil
}

func toString(v interface{}) string {
	switch s := v.(type) {
	case string:
		return s
	case bool:
		if s {
			return "true"
		}
		return "false"
	case float64:
		if s == float64(int64(s)) {
			return strconv.FormatInt(int64(s), 10)
		}
		return strconv.FormatFloat(s, 'f', -1, 64)
	default:
		return fmt.Sprintf("%v", v)
	}
}

// MapNoSchema converts a raw JSON object to BlockData using only field name
// normalization and overrides, without a Terraform schema. All non-nil values
// are included. This is the fallback when terraform is not installed.
//
// Each original input key produces exactly one output key (no duplicates):
// override names take precedence over normalized names.
func MapNoSchema(input map[string]interface{}, overrides map[string]string) *BlockData {
	data := newBlockData()

	for k, v := range input {
		if v == nil {
			continue
		}

		// Determine canonical output key.
		outKey := CamelToSnake(k)
		if to, ok := overrides[k]; ok {
			outKey = to
		} else if to, ok := overrides[outKey]; ok {
			outKey = to
		}

		// Avoid overwriting a key already written (e.g. from a prior iteration).
		if _, exists := data.Attributes[outKey]; exists {
			continue
		}
		if _, exists := data.Blocks[outKey]; exists {
			continue
		}

		switch val := v.(type) {
		case map[string]interface{}:
			child := MapNoSchema(val, overrides)
			if len(child.Attributes) > 0 || len(child.Blocks) > 0 {
				data.Blocks[outKey] = []*BlockData{child}
			}
		case []interface{}:
			if len(val) == 0 {
				continue
			}
			if _, isObj := val[0].(map[string]interface{}); isObj {
				var children []*BlockData
				for _, item := range val {
					if m, ok := item.(map[string]interface{}); ok {
						children = append(children, MapNoSchema(m, overrides))
					}
				}
				if len(children) > 0 {
					data.Blocks[outKey] = children
				}
			} else {
				data.Attributes[outKey] = toDynamic(val)
			}
		default:
			data.Attributes[outKey] = toDynamic(v)
		}
	}
	return data
}

func allSameType(vals []cty.Value, t cty.Type) bool {
	for _, v := range vals {
		if v.Type() != t {
			return false
		}
	}
	return true
}
