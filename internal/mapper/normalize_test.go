package mapper

import (
	"testing"
)

func TestCamelToSnake(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"machineType", "machine_type"},
		{"MachineType", "machine_type"},
		{"vmID", "vm_id"},
		{"networkInterfaces", "network_interfaces"},
		{"already_snake", "already_snake"},
		{"name", "name"},
		{"IPv4", "i_pv4"},
		{"selfLink", "self_link"},
		{"autoCreateSubnetworks", "auto_create_subnetworks"},
	}
	for _, c := range cases {
		got := CamelToSnake(c.in)
		if got != c.want {
			t.Errorf("CamelToSnake(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestSingular(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"network_interfaces", "network_interface"},
		{"network_interface", "network_interface"},
		{"disks", "disk"},
		{"class", "class"}, // ends in 'ss' equivalent
		{"tags", "tag"},
		{"items", "item"},
	}
	for _, c := range cases {
		got := Singular(c.in)
		if got != c.want {
			t.Errorf("Singular(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestBuildIndex(t *testing.T) {
	input := map[string]interface{}{
		"machineType": "n2-standard-2",
		"selfLink":    "https://example.com",
		"name":        "my-vm",
	}
	overrides := map[string]string{
		"visibility": "visibility_level",
	}
	index := BuildIndex(input, overrides)

	// Original keys preserved
	if index["machineType"] != "n2-standard-2" {
		t.Error("expected original key preserved")
	}
	// Snake case added
	if index["machine_type"] != "n2-standard-2" {
		t.Error("expected snake_case key added")
	}
	// Singular of snake
	if index["self_link"] != "https://example.com" {
		t.Error("expected self_link in index")
	}
}

func TestBuildIndexOverrides(t *testing.T) {
	input := map[string]interface{}{
		"visibility": "private",
	}
	overrides := map[string]string{
		"visibility": "visibility_level",
	}
	index := BuildIndex(input, overrides)

	if index["visibility_level"] != "private" {
		t.Errorf("expected override to create visibility_level, got %v", index["visibility_level"])
	}
}

func TestFindInIndex(t *testing.T) {
	index := map[string]interface{}{
		"machine_type":       "n2-standard-2",
		"network_interfaces": []interface{}{},
	}

	val, found := FindInIndex(index, "machine_type")
	if !found || val != "n2-standard-2" {
		t.Error("expected to find machine_type")
	}

	// Singular lookup: network_interface → finds network_interfaces
	val, found = FindInIndex(index, "network_interface")
	if !found {
		t.Error("expected singular lookup to find network_interfaces via network_interface")
	}
	_ = val
}
