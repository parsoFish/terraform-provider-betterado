//go:build all || core

package core

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func projectPipelineSettingsDataTestSetup(t *testing.T) (*ProjectPipelineSettingsDataSource, *azdosdkmocks.MockBuildClient, dsschema.Schema) {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockBuildClient(ctrl)
	d := &ProjectPipelineSettingsDataSource{client: &client.AggregatedClient{BuildClient: mock, Ctx: context.Background()}}
	var resp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return d, mock, resp.Schema
}

func projectPipelineSettingsDataConfig(t *testing.T, s dsschema.Schema, project string) tfsdk.Config {
	t.Helper()
	ctx := context.Background()
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	require.False(t, state.SetAttribute(ctx, path.Root("project_id"), types.StringValue(project)).HasError())
	return tfsdk.Config{Schema: s, Raw: state.Raw}
}

func TestProjectPipelineSettingsDataSource_Schema(t *testing.T) {
	_, _, s := projectPipelineSettingsDataTestSetup(t)
	pid, ok := s.Attributes["project_id"]
	require.True(t, ok)
	assert.True(t, pid.IsRequired())
	for _, f := range projectPipelineSettingsFields {
		a, ok := s.Attributes[f.name]
		require.Truef(t, ok, "%s must be an attribute of the data source", f.name)
		assert.True(t, a.IsComputed(), f.name)
		assert.False(t, a.IsOptional(), f.name)
		assert.False(t, a.IsRequired(), f.name)
	}
}

func TestProjectPipelineSettingsDataSource_Read(t *testing.T) {
	d, mock, s := projectPipelineSettingsDataTestSetup(t)
	served := projectPipelineSettingsServed(true)
	served.ForkProtectionEnabled = nil // a setting the service does not report is null
	served.RestrictEolNodeVersions = nil
	mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a build.GetBuildGeneralSettingsArgs) (*build.PipelineGeneralSettings, error) {
			assert.Equal(t, projectPipelineSettingsTestProject, *a.Project)
			return served, nil
		})

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: projectPipelineSettingsDataConfig(t, s, projectPipelineSettingsTestProject)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got projectPipelineSettingsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, projectPipelineSettingsTestProject, got.ID.ValueString())
	assert.Equal(t, projectPipelineSettingsTestProject, got.ProjectID.ValueString())
	assert.True(t, got.EnforceJobScope.ValueBool())
	assert.True(t, got.IsCommentRequiredForPullRequest.ValueBool())
	assert.True(t, got.ForkProtectionEnabled.IsNull())
	assert.True(t, got.RestrictEolNodeVersions.IsNull())
}

func TestProjectPipelineSettingsDataSource_Read_ErrorsAreReturned(t *testing.T) {
	d, mock, s := projectPipelineSettingsDataTestSetup(t)
	mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: projectPipelineSettingsDataConfig(t, s, projectPipelineSettingsTestProject)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
