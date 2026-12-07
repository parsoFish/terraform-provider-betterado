//go:build all || data_release_definition_source_branches || data_release_definition_tags || data_release_deployment_resource || data_release_deployments || data_release_environment || data_release_environment_tasks

package release

import (
	"context"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasetracking"
)

// releaseTrackingFake is an in-memory releasetracking.Client. Each hook replaces the default (empty) answer;
// the arguments of every call are recorded.
type releaseTrackingFake struct {
	sourceBranches   func() ([]string, error)
	projectTags      func() ([]string, error)
	definitionTags   func() ([]string, error)
	deploymentRes    func() ([]byte, error)
	environmentTasks func() ([]releaseapi.ReleaseTask, error)

	sourceBranchesArgs []releasetracking.GetSourceBranchesArgs
	projectTagsArgs    []releasetracking.GetProjectTagsArgs
	definitionTagsArgs []releasetracking.GetDefinitionTagsArgs
	deploymentResArgs  []releasetracking.GetDeploymentResourceArgs
	tasksArgs          []releasetracking.GetEnvironmentTasksArgs
}

func (f *releaseTrackingFake) GetSourceBranches(_ context.Context, args releasetracking.GetSourceBranchesArgs) ([]string, error) {
	f.sourceBranchesArgs = append(f.sourceBranchesArgs, args)
	return f.sourceBranches()
}

func (f *releaseTrackingFake) GetProjectTags(_ context.Context, args releasetracking.GetProjectTagsArgs) ([]string, error) {
	f.projectTagsArgs = append(f.projectTagsArgs, args)
	return f.projectTags()
}

func (f *releaseTrackingFake) GetDefinitionTags(_ context.Context, args releasetracking.GetDefinitionTagsArgs) ([]string, error) {
	f.definitionTagsArgs = append(f.definitionTagsArgs, args)
	return f.definitionTags()
}

func (f *releaseTrackingFake) GetDeploymentResource(_ context.Context, args releasetracking.GetDeploymentResourceArgs) ([]byte, error) {
	f.deploymentResArgs = append(f.deploymentResArgs, args)
	return f.deploymentRes()
}

func (f *releaseTrackingFake) GetEnvironmentTasks(_ context.Context, args releasetracking.GetEnvironmentTasksArgs) ([]releaseapi.ReleaseTask, error) {
	f.tasksArgs = append(f.tasksArgs, args)
	return f.environmentTasks()
}

func releaseTrackingTestClient(fake releasetracking.Client, releaseClient releaseapi.Client) *client.AggregatedClient {
	return &client.AggregatedClient{Ctx: context.Background(), ReleaseTrackingClient: fake, ReleaseClient: releaseClient}
}

// releaseTrackingNotFound is the error the service answers for a release that does not exist.
func releaseTrackingNotFound() error {
	status := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &status, Message: converter.String("VS402939: Release with ID 1 does not exist.")}
}

// releaseTrackingRead runs a data source's Read against the configuration cfg (a pointer to its model)
// and returns the response; the state is read back into the same model type.
func releaseTrackingRead(t *testing.T, ds datasource.DataSource, cfg any) datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	require.False(t, schemaResp.Schema.ValidateImplementation(ctx).HasError())

	raw := tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)
	st := tfsdk.State{Schema: schemaResp.Schema, Raw: raw}
	require.False(t, st.Set(ctx, cfg).HasError())

	resp := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: raw}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: st.Raw}}, &resp)
	return resp
}
