package testutils

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"

	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func projectsTestState(types map[string]string) *terraform.State {
	resources := map[string]*terraform.ResourceState{}
	for id, resourceType := range types {
		resources[resourceType+"."+id] = &terraform.ResourceState{Type: resourceType, Primary: &terraform.InstanceState{ID: id}}
	}
	return &terraform.State{Modules: []*terraform.ModuleState{{Path: []string{"root"}, Resources: resources}}}
}

func TestCheckProjectsGone_waitsForTheServiceToStopServingADeletedProject(t *testing.T) {
	calls := 0
	read := func(string) error {
		calls++
		if calls < 3 {
			return nil // still served: a project that was just soft-deleted
		}
		return errors.New("project does not exist")
	}
	err := checkProjectsGone(projectsTestState(map[string]string{"p1": "betterado_project"}), read, time.Second, time.Millisecond)
	if err != nil {
		t.Fatalf("check = %v, want nil once the service stops serving the project", err)
	}
	if calls != 3 {
		t.Fatalf("lookups = %d, want 3", calls)
	}
}

func TestCheckProjectsGone_failsWhenTheProjectIsNeverGone(t *testing.T) {
	err := checkProjectsGone(projectsTestState(map[string]string{"p1": "betterado_project"}),
		func(string) error { return nil }, 20*time.Millisecond, time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "project with ID p1 should not exist") {
		t.Fatalf("check = %v, want the project-still-exists error", err)
	}
}

func TestCheckProjectsGone_looksOnlyAtProjects(t *testing.T) {
	var asked []string
	err := checkProjectsGone(projectsTestState(map[string]string{"p1": "betterado_project", "g1": "betterado_group"}),
		func(id string) error { asked = append(asked, id); return errors.New("gone") }, 20*time.Millisecond, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || asked[0] != "p1" {
		t.Fatalf("looked up %v, want only the project", asked)
	}
}

func TestProjectLookupForDestroy(t *testing.T) {
	named := func(name string) func(string) (*core.TeamProject, error) {
		return func(string) (*core.TeamProject, error) { return &core.TeamProject{Name: &name}, nil }
	}
	gone := func(string) (*core.TeamProject, error) { return nil, errors.New("does not exist") }
	cases := []struct {
		label    string
		poolOn   bool
		lookup   func(string) (*core.TeamProject, error)
		wantGone bool
	}{
		{"released to a standing name, pool on", true, named(poolStandingName(3)), true},
		{"still leased under its fixture name, pool on", true, named("test-acc-abcdefghij"), false},
		{"standing name but the pool is off", false, named(poolStandingName(3)), false},
		{"deleted, pool on", true, gone, true},
		{"deleted, pool off", false, gone, true},
		{"live under a plain name", false, named("Fabrikam"), false},
	}
	for _, c := range cases {
		err := projectLookupForDestroy(c.poolOn, c.lookup)("p1")
		if (err != nil) != c.wantGone {
			t.Errorf("%s: lookup error = %v, want gone = %v", c.label, err, c.wantGone)
		}
	}
}
