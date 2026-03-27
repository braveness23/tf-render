package mapper

import (
	"strings"
	"unicode"
)

// CamelToSnake converts camelCase and PascalCase identifiers to snake_case.
//
//	"machineType"      → "machine_type"
//	"MachineType"      → "machine_type"
//	"vmID"             → "vm_id"
//	"IPv4Address"      → "i_pv4_address"  (best-effort for acronyms)
//	"already_snake"    → "already_snake"
func CamelToSnake(s string) string {
	runes := []rune(s)
	n := len(runes)
	if n == 0 {
		return s
	}
	var b strings.Builder
	for i, r := range runes {
		if !unicode.IsUpper(r) {
			b.WriteRune(r)
			continue
		}
		// Upper rune: insert underscore unless:
		//   - it's the first character
		//   - previous char was already an underscore
		if i > 0 && runes[i-1] != '_' {
			// Insert underscore if:
			//   (a) prev char is lower-case: "xY" → "x_y"
			//   (b) next char is lower-case and prev is upper: "XMLParser" → "xml_parser"
			prevLower := unicode.IsLower(runes[i-1])
			nextLower := i+1 < n && unicode.IsLower(runes[i+1])
			if prevLower || (nextLower && unicode.IsUpper(runes[i-1])) {
				b.WriteRune('_')
			}
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// Singular strips a trailing 's' from a snake_case word to help match
// plural API field names to singular Terraform block type names.
// e.g. "network_interfaces" → "network_interface"
// Only strips when the result is ≥3 chars and doesn't end in 'ss'.
func Singular(s string) string {
	if len(s) > 3 && strings.HasSuffix(s, "s") && !strings.HasSuffix(s, "ss") {
		return s[:len(s)-1]
	}
	return s
}

// BuildIndex creates a lookup map from an input JSON object so that any
// schema attribute name (snake_case) can be resolved to an input value.
//
// For each key k in input, the index contains entries for:
//   - k itself
//   - CamelToSnake(k)
//   - Singular(CamelToSnake(k))
//
// Additionally:
//   - Nested map values are indexed one level deep (no-overwrite) so that
//     wrapper objects like BillingModeSummary.BillingMode are reachable as
//     just billing_mode without a per-resource override.
//   - If no "name" key is present, the first top-level string field whose
//     snake_case form ends in "_name" is also indexed as "name". This handles
//     the AWS convention of TableName, FunctionName, BucketName, etc.
//   - Override renames are applied: if the input contains the "from" key,
//     the value is also stored under the "to" key.
func BuildIndex(input map[string]interface{}, overrides map[string]string) map[string]interface{} {
	index := make(map[string]interface{}, len(input)*3)

	for k, v := range input {
		index[k] = v
		snake := CamelToSnake(k)
		index[snake] = v
		sing := Singular(snake)
		if sing != snake {
			index[sing] = v
		}

		// Recurse one level into nested maps so that wrapper objects like
		// BillingModeSummary are transparent: their children are indexed
		// under their own snake_case names. Top-level entries take
		// precedence (no-overwrite policy).
		if nested, ok := v.(map[string]interface{}); ok {
			for nk, nv := range nested {
				nSnake := CamelToSnake(nk)
				if _, exists := index[nSnake]; !exists {
					index[nSnake] = nv
				}
				nSing := Singular(nSnake)
				if nSing != nSnake {
					if _, exists := index[nSing]; !exists {
						index[nSing] = nv
					}
				}
			}
		}
	}

	// Apply provider-specific overrides: make the value accessible under
	// the Terraform attribute name even when the API uses a different name.
	for from, to := range overrides {
		if v, ok := input[from]; ok {
			index[to] = v
		}
		// Also try snake_case version of the "from" key
		snakeFrom := CamelToSnake(from)
		if v, ok := input[snakeFrom]; ok {
			index[to] = v
		}
	}

	// FooName heuristic: AWS APIs consistently use resource-prefixed name
	// fields (TableName, FunctionName, BucketName) while Terraform always
	// uses "name". If "name" is not already in the index, promote the first
	// top-level string field whose snake_case form ends in "_name".
	if _, hasName := index["name"]; !hasName {
		for k, v := range input {
			snake := CamelToSnake(k)
			if strings.HasSuffix(snake, "_name") {
				if s, ok := v.(string); ok && s != "" {
					index["name"] = s
					break
				}
			}
		}
	}

	return index
}

// FindInIndex looks up a schema attribute name (snake_case) in the pre-built
// index. Returns the value and true if found.
//
// Tries, in order:
//  1. Exact match
//  2. Plural form (schema: "network_interface", index: "network_interfaces")
//  3. Singular form (schema: "disks", index: "disk")
func FindInIndex(index map[string]interface{}, attrName string) (interface{}, bool) {
	if v, ok := index[attrName]; ok {
		return v, true
	}
	// Try plural: schema block type "network_interface" ← input "network_interfaces"
	plural := attrName + "s"
	if v, ok := index[plural]; ok {
		return v, true
	}
	// Try singular: schema attribute "disk" ← input "disks"
	sing := Singular(attrName)
	if sing != attrName {
		if v, ok := index[sing]; ok {
			return v, true
		}
	}
	return nil, false
}
