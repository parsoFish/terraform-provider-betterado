//go:build all || resource_release_folder

package release

import (
	"context"
	"testing"

	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/upgradetest"
	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"
)

// releaseFolderUpgradeCase is a 2.0.2 release folder: the four attributes 2.0.2 had, and the
// configuration that made it. force_destroy, created_by, created_on, last_changed_by and
// last_changed_date did not exist.
func releaseFolderUpgradeCase(t *testing.T) upgradetest.Case {
	t.Helper()
	rc := azdosdkmocks.NewMockReleaseClient(gomock.NewController(t))
	rc.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(&[]releaseapi.Folder{{
		Path: converter.String(`\upgraded`), Description: converter.String("a folder"),
	}}, nil).AnyTimes()
	return upgradetest.Case{
		NewResource: NewReleaseFolderResource,
		Client:      &client.AggregatedClient{ReleaseClient: rc, Ctx: context.Background()},
		State: map[string]any{
			"id": `\upgraded`, "project_id": releaseFolderTestProject, "path": `\upgraded`, "description": "a folder",
		},
		Config: map[string]any{
			"project_id": releaseFolderTestProject, "path": `\upgraded`, "description": "a folder",
		},
	}
}

// force_destroy is a flag of the provider (the service holds no such value): the upgraded state
// has none, and the plan must not offer to add it as an update.
func TestReleaseFolderUpgrade_firstPlanIsEmpty(t *testing.T) {
	r := upgradetest.AssertEmptyPlan(t, releaseFolderUpgradeCase(t))
	forceDestroy, set := r.RefreshedBool(t, "force_destroy")
	assert.True(t, set, "Read gives a flag only the provider knows the value a new folder has")
	assert.False(t, forceDestroy)
}
