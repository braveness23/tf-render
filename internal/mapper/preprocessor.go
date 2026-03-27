package mapper

// Preprocess applies provider- and resource-type-specific transformations to
// a raw API JSON object before it reaches the schema-driven mapper. It returns
// a shallow copy of the input so callers keep their original map intact.
//
// This is the right place for structural reshaping that cannot be expressed as
// a plain field rename — e.g. extracting a scalar from a filtered array, or
// converting AWS tag arrays to the map format Terraform expects.
func Preprocess(provider, resourceType string, input map[string]interface{}) map[string]interface{} {
	out := shallowCopy(input)

	if provider == "aws" {
		normalizeAWSTags(out)
		switch resourceType {
		case "aws_dynamodb_table":
			preprocessDynamoDBTable(out)
		}
	}

	return out
}

// normalizeAWSTags converts the AWS tag array format
//
//	[{"Key": "k", "Value": "v"}, ...]
//
// to the map format Terraform expects:
//
//	{"k": "v", ...}
//
// Handles both "Tags" (most services) and "TagSet" (S3), normalising TagSet
// into Tags so downstream mapping always sees a single canonical field name.
func normalizeAWSTags(input map[string]interface{}) {
	// S3 uses "TagSet" instead of "Tags" — normalise it to "Tags" first so
	// the loop below converts it to a map under the standard key.
	if ts, ok := input["TagSet"]; ok {
		if _, hasTags := input["Tags"]; !hasTags {
			input["Tags"] = ts
		}
		delete(input, "TagSet")
	}

	for _, field := range []string{"Tags", "tags"} {
		v, ok := input[field]
		if !ok {
			continue
		}
		arr, ok := v.([]interface{})
		if !ok {
			continue
		}
		m := make(map[string]interface{}, len(arr))
		for _, item := range arr {
			tag, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			key, _ := tag["Key"].(string)
			val, _ := tag["Value"].(string)
			if key != "" {
				m[key] = val
			}
		}
		if len(m) > 0 {
			input[field] = m
		}
	}
}

// preprocessDynamoDBTable handles structural transforms for the DynamoDB
// DescribeTable response. The KeySchema field is an array of
// {"AttributeName": "...", "KeyType": "HASH"|"RANGE"} objects, but Terraform
// models these as scalar hash_key and range_key attributes. This function
// extracts those scalars so the schema-driven mapper can find them.
func preprocessDynamoDBTable(input map[string]interface{}) {
	ks, ok := input["KeySchema"].([]interface{})
	if !ok {
		return
	}
	for _, item := range ks {
		m, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		attrName, _ := m["AttributeName"].(string)
		keyType, _ := m["KeyType"].(string)
		switch keyType {
		case "HASH":
			if _, exists := input["hash_key"]; !exists {
				input["hash_key"] = attrName
			}
		case "RANGE":
			if _, exists := input["range_key"]; !exists {
				input["range_key"] = attrName
			}
		}
	}
}

func shallowCopy(m map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
