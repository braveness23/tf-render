package writer

import (
	"strings"
	"testing"

	"github.com/zclconf/go-cty/cty"

	"github.com/tf-render/tf-render/internal/mapper"
)

func TestRenderSimpleResource(t *testing.T) {
	resources := []*mapper.ResourceData{
		{
			Provider:     "gitlab",
			ResourceType: "gitlab_project",
			Label:        "my_project",
			Block: &mapper.BlockData{
				Attributes: map[string]cty.Value{
					"name":             cty.StringVal("my-project"),
					"description":      cty.StringVal("A project"),
					"archived":         cty.BoolVal(false),
					"visibility_level": cty.StringVal("private"),
				},
				Blocks: map[string][]*mapper.BlockData{},
			},
		},
	}

	hcl, err := Render(resources)
	if err != nil {
		t.Fatalf("render error: %v", err)
	}

	out := string(hcl)
	assertContains(t, out, `resource "gitlab_project" "my_project"`)
	assertContains(t, out, `name`)
	assertContains(t, out, `"my-project"`)
	assertContains(t, out, `archived`)
	assertContains(t, out, `false`)
}

func TestRenderDeterministic(t *testing.T) {
	resources := []*mapper.ResourceData{
		{
			Provider:     "gitlab",
			ResourceType: "gitlab_project",
			Label:        "proj_b",
			Block: &mapper.BlockData{
				Attributes: map[string]cty.Value{
					"name": cty.StringVal("b"),
				},
				Blocks: map[string][]*mapper.BlockData{},
			},
		},
		{
			Provider:     "gitlab",
			ResourceType: "gitlab_project",
			Label:        "proj_a",
			Block: &mapper.BlockData{
				Attributes: map[string]cty.Value{
					"name": cty.StringVal("a"),
				},
				Blocks: map[string][]*mapper.BlockData{},
			},
		},
	}

	hcl1, _ := Render(resources)
	hcl2, _ := Render(resources)

	if string(hcl1) != string(hcl2) {
		t.Error("render is not deterministic")
	}

	// proj_a should come before proj_b (sorted by label)
	out := string(hcl1)
	posA := strings.Index(out, `"proj_a"`)
	posB := strings.Index(out, `"proj_b"`)
	if posA >= posB {
		t.Errorf("expected proj_a before proj_b, posA=%d posB=%d", posA, posB)
	}
}

func TestRenderSortsByTypeFirst(t *testing.T) {
	resources := []*mapper.ResourceData{
		{ResourceType: "gitlab_project", Label: "p", Block: &mapper.BlockData{Attributes: map[string]cty.Value{"name": cty.StringVal("p")}, Blocks: map[string][]*mapper.BlockData{}}},
		{ResourceType: "gitlab_group", Label: "g", Block: &mapper.BlockData{Attributes: map[string]cty.Value{"name": cty.StringVal("g")}, Blocks: map[string][]*mapper.BlockData{}}},
	}

	hcl, _ := Render(resources)
	out := string(hcl)

	groupPos := strings.Index(out, "gitlab_group")
	projectPos := strings.Index(out, "gitlab_project")
	if groupPos >= projectPos {
		t.Error("expected gitlab_group to appear before gitlab_project (alphabetical order)")
	}
}

func TestRenderNestedBlock(t *testing.T) {
	resources := []*mapper.ResourceData{
		{
			ResourceType: "google_compute_instance",
			Label:        "vm",
			Block: &mapper.BlockData{
				Attributes: map[string]cty.Value{
					"name":         cty.StringVal("my-vm"),
					"machine_type": cty.StringVal("n2-standard-2"),
				},
				Blocks: map[string][]*mapper.BlockData{
					"network_interface": {
						{
							Attributes: map[string]cty.Value{
								"network":    cty.StringVal("default"),
								"subnetwork": cty.StringVal("default"),
							},
							Blocks: map[string][]*mapper.BlockData{},
						},
					},
				},
			},
		},
	}

	hcl, err := Render(resources)
	if err != nil {
		t.Fatalf("render error: %v", err)
	}
	out := string(hcl)
	assertContains(t, out, "network_interface {")
	assertContains(t, out, `network`)
}

func TestRenderToFiles(t *testing.T) {
	resources := []*mapper.ResourceData{
		{ResourceType: "gitlab_project", Label: "a", Block: &mapper.BlockData{Attributes: map[string]cty.Value{"name": cty.StringVal("a")}, Blocks: map[string][]*mapper.BlockData{}}},
		{ResourceType: "gitlab_group", Label: "b", Block: &mapper.BlockData{Attributes: map[string]cty.Value{"name": cty.StringVal("b")}, Blocks: map[string][]*mapper.BlockData{}}},
		{ResourceType: "gitlab_project", Label: "c", Block: &mapper.BlockData{Attributes: map[string]cty.Value{"name": cty.StringVal("c")}, Blocks: map[string][]*mapper.BlockData{}}},
	}

	files, err := RenderToFiles(resources)
	if err != nil {
		t.Fatalf("render error: %v", err)
	}

	if _, ok := files["gitlab_project.tf"]; !ok {
		t.Error("expected gitlab_project.tf")
	}
	if _, ok := files["gitlab_group.tf"]; !ok {
		t.Error("expected gitlab_group.tf")
	}
	// gitlab_project.tf should contain both a and c
	projectTF := string(files["gitlab_project.tf"])
	assertContains(t, projectTF, `"a"`)
	assertContains(t, projectTF, `"c"`)
}

func assertContains(t *testing.T, s, substr string) {
	t.Helper()
	if !strings.Contains(s, substr) {
		t.Errorf("expected output to contain %q\ngot:\n%s", substr, s)
	}
}
