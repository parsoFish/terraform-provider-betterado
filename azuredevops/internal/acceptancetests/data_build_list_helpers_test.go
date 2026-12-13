//go:build all || data_builds || data_build_tags

package acceptancetests

import (
	"context"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
)

// dataBuildsTagLatestBuild adds a tag to the newest build of the named definition, so the test
// can select exactly that build with tag_filters.
func dataBuildsTagLatestBuild(t *testing.T, projectID, definitionName, tag string) {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("dataBuildsTagLatestBuild: client: %v", err)
	}
	defs, err := clients.BuildClient.GetDefinitions(context.Background(), build.GetDefinitionsArgs{Project: &projectID, Name: &definitionName})
	if err != nil || defs == nil || len(defs.Value) != 1 || defs.Value[0].Id == nil {
		t.Fatalf("dataBuildsTagLatestBuild: looking up definition %q: %v (%v)", definitionName, err, defs)
	}
	top := 1
	builds, err := clients.BuildClient.GetBuilds(context.Background(), build.GetBuildsArgs{
		Project: &projectID, Definitions: &[]int{*defs.Value[0].Id}, Top: &top,
	})
	if err != nil || builds == nil || len(builds.Value) != 1 || builds.Value[0].Id == nil {
		t.Fatalf("dataBuildsTagLatestBuild: listing builds of %q: %v (%v)", definitionName, err, builds)
	}
	if _, err := clients.BuildClient.AddBuildTag(context.Background(), build.AddBuildTagArgs{
		Project: &projectID, BuildId: builds.Value[0].Id, Tag: &tag,
	}); err != nil {
		t.Fatalf("dataBuildsTagLatestBuild: tagging build %d: %v", *builds.Value[0].Id, err)
	}
}
