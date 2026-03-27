package mapper

import (
	"testing"

	tfjson "github.com/hashicorp/terraform-json"
	"github.com/zclconf/go-cty/cty"
)

func TestToCtyValue(t *testing.T) {
	cases := []struct {
		name    string
		input   interface{}
		ctyType cty.Type
		check   func(cty.Value) bool
	}{
		{
			name:    "string",
			input:   "hello",
			ctyType: cty.String,
			check:   func(v cty.Value) bool { return v.AsString() == "hello" },
		},
		{
			name:    "float64 to string",
			input:   float64(42),
			ctyType: cty.String,
			check:   func(v cty.Value) bool { return v.AsString() == "42" },
		},
		{
			name:    "bool true",
			input:   true,
			ctyType: cty.Bool,
			check:   func(v cty.Value) bool { return v.True() },
		},
		{
			name:    "bool false",
			input:   false,
			ctyType: cty.Bool,
			check:   func(v cty.Value) bool { return !v.True() },
		},
		{
			name:    "string true to bool",
			input:   "true",
			ctyType: cty.Bool,
			check:   func(v cty.Value) bool { return v.True() },
		},
		{
			name:    "number",
			input:   float64(42),
			ctyType: cty.Number,
			check: func(v cty.Value) bool {
				bf, _ := v.AsBigFloat().Float64()
				return bf == 42
			},
		},
		{
			name:    "list of strings",
			input:   []interface{}{"a", "b", "c"},
			ctyType: cty.List(cty.String),
			check: func(v cty.Value) bool {
				return v.LengthInt() == 3
			},
		},
		{
			name:    "empty list",
			input:   []interface{}{},
			ctyType: cty.List(cty.String),
			check: func(v cty.Value) bool {
				return v.LengthInt() == 0
			},
		},
		{
			name:    "map of strings",
			input:   map[string]interface{}{"key": "val"},
			ctyType: cty.Map(cty.String),
			check: func(v cty.Value) bool {
				return v.LengthInt() == 1
			},
		},
		{
			name:    "nil gives null",
			input:   nil,
			ctyType: cty.String,
			check:   func(v cty.Value) bool { return v.IsNull() },
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ToCtyValue(c.input, c.ctyType)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !c.check(got) {
				t.Errorf("check failed for input %v (type %s), got %s", c.input, c.ctyType.FriendlyName(), got.GoString())
			}
		})
	}
}

func TestMapAttributes(t *testing.T) {
	block := &tfjson.SchemaBlock{
		Attributes: map[string]*tfjson.SchemaAttribute{
			"name": {
				AttributeType: cty.String,
				Optional:      true,
			},
			"archived": {
				AttributeType: cty.Bool,
				Optional:      true,
			},
			"computed_only": {
				AttributeType: cty.String,
				Computed:      true,
			},
		},
	}

	input := map[string]interface{}{
		"name":     "my-project",
		"archived": false,
		"computed_only": "should-be-skipped",
	}

	data := Map(input, block, nil)

	if _, ok := data.Attributes["name"]; !ok {
		t.Error("expected 'name' in attributes")
	}
	if _, ok := data.Attributes["archived"]; !ok {
		t.Error("expected 'archived' in attributes")
	}
	if _, ok := data.Attributes["computed_only"]; ok {
		t.Error("computed-only attribute should be skipped")
	}
}

func TestMapCamelCaseInput(t *testing.T) {
	block := &tfjson.SchemaBlock{
		Attributes: map[string]*tfjson.SchemaAttribute{
			"machine_type": {
				AttributeType: cty.String,
				Optional:      true,
			},
		},
	}

	input := map[string]interface{}{
		"machineType": "n2-standard-2",
	}

	data := Map(input, block, nil)

	val, ok := data.Attributes["machine_type"]
	if !ok {
		t.Fatal("expected machine_type to be mapped from machineType")
	}
	if val.AsString() != "n2-standard-2" {
		t.Errorf("expected n2-standard-2, got %s", val.AsString())
	}
}

func TestMapOverride(t *testing.T) {
	block := &tfjson.SchemaBlock{
		Attributes: map[string]*tfjson.SchemaAttribute{
			"visibility_level": {
				AttributeType: cty.String,
				Optional:      true,
			},
		},
	}

	input := map[string]interface{}{
		"visibility": "private",
	}

	overrides := map[string]string{
		"visibility": "visibility_level",
	}

	data := Map(input, block, overrides)

	val, ok := data.Attributes["visibility_level"]
	if !ok {
		t.Fatal("expected visibility_level to be mapped via override")
	}
	if val.AsString() != "private" {
		t.Errorf("expected 'private', got %s", val.AsString())
	}
}

func TestMapNoSchema(t *testing.T) {
	input := map[string]interface{}{
		"name":        "my-project",
		"description": "A project",
		"archived":    false,
		"nested": map[string]interface{}{
			"key": "value",
		},
	}

	data := MapNoSchema(input, nil)

	if _, ok := data.Attributes["name"]; !ok {
		t.Error("expected name in no-schema output")
	}
	if _, ok := data.Blocks["nested"]; !ok {
		t.Error("expected nested dict to become a block")
	}
}
