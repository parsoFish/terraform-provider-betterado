//go:build all || core

package core

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func projectsDataSourceListRef(name string) core.TeamProjectReference {
	vis := core.ProjectVisibilityValues.Private
	state := core.ProjectStateValues.WellFormed
	return core.TeamProjectReference{
		Id: &testProjectID, Name: converter.String(name), Url: converter.String("https://example.invalid/_apis/projects/" + name),
		State: &state, Visibility: &vis,
		Description:         converter.String("about " + name),
		Abbreviation:        converter.String("ABB"),
		DefaultTeamImageUrl: converter.String(testImageURL),
		Revision:            converter.UInt64(7),
		LastUpdateTime:      &azuredevops.Time{Time: testUpdateTime},
	}
}

func TestProjectRefFromAPI(t *testing.T) {
	t.Run("a full list element exposes every field the list returns", func(t *testing.T) {
		got := projectRefFromAPI(projectsDataSourceListRef("demo"))
		assert.Equal(t, "demo", got.Name.ValueString())
		assert.Equal(t, testProjectID.String(), got.ProjectID.ValueString())
		assert.Equal(t, "https://example.invalid/_apis/projects/demo", got.ProjectURL.ValueString())
		assert.Equal(t, "wellFormed", got.State.ValueString())
		assert.Equal(t, "about demo", got.Description.ValueString())
		assert.Equal(t, "private", got.Visibility.ValueString())
		assert.Equal(t, "ABB", got.Abbreviation.ValueString())
		assert.Equal(t, testImageURL, got.DefaultTeamImageURL.ValueString())
		assert.Equal(t, "2026-12-04T05:57:33.247Z", got.LastUpdateTime.ValueString())
		assert.Equal(t, int64(7), got.Revision.ValueInt64())
	})

	t.Run("what the list omits is null, except an abbreviation which is empty as on data.betterado_project", func(t *testing.T) {
		got := projectRefFromAPI(core.TeamProjectReference{Id: &testProjectID, Name: converter.String("bare")})
		assert.True(t, got.Description.IsNull())
		assert.True(t, got.Visibility.IsNull())
		assert.False(t, got.Abbreviation.IsNull())
		assert.Equal(t, "", got.Abbreviation.ValueString())
		assert.True(t, got.DefaultTeamImageURL.IsNull())
		assert.True(t, got.LastUpdateTime.IsNull())
		assert.True(t, got.Revision.IsNull())
	})
}

func projectsDataSourceRead(t *testing.T, mock *azdosdkmocks.MockCoreClient, cfg map[string]tftypes.Value) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	ds := &ProjectsDataSource{client: &client.AggregatedClient{CoreClient: mock, Ctx: ctx}}

	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	objType, ok := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)

	vals := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		vals[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range cfg {
		vals[name] = v
	}
	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, vals)}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(ctx, req, resp)
	return resp
}

func TestProjectsDataSource_Read_ExposesTheListFieldsAndAsksForTheImageURL(t *testing.T) {
	mock := azdosdkmocks.NewMockCoreClient(gomock.NewController(t))
	mock.EXPECT().GetProjects(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args core.GetProjectsArgs) (*core.GetProjectsResponseValue, error) {
			require.NotNil(t, args.GetDefaultTeamImageUrl)
			assert.True(t, *args.GetDefaultTeamImageUrl, "the default team image URL must be requested")
			return &core.GetProjectsResponseValue{Value: []core.TeamProjectReference{projectsDataSourceListRef("demo")}}, nil
		},
	)

	resp := projectsDataSourceRead(t, mock, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var projects types.List
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("projects"), &projects).HasError())
	require.Len(t, projects.Elements(), 1)
	first := projects.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("about demo"), first["description"])
	assert.Equal(t, types.StringValue("private"), first["visibility"])
	assert.Equal(t, types.StringValue("ABB"), first["abbreviation"])
	assert.Equal(t, types.StringValue(testImageURL), first["default_team_image_url"])
	assert.Equal(t, types.StringValue("2026-12-04T05:57:33.247Z"), first["last_update_time"])
	assert.Equal(t, types.Int64Value(7), first["revision"])
}

func TestProjectsDataSource_Read_ReturnsTheListError(t *testing.T) {
	mock := azdosdkmocks.NewMockCoreClient(gomock.NewController(t))
	mock.EXPECT().GetProjects(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))

	resp := projectsDataSourceRead(t, mock, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
}
