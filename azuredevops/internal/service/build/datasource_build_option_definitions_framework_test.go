//go:build all || build

package build

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func build05OptionCatalogue() *[]build.BuildOptionDefinition {
	id1 := uuid.MustParse("5d58cc01-7c75-450c-be18-a388ddb129ec")
	id2 := uuid.MustParse("a9db38f9-9fdc-478c-b0f9-464221e58316")
	pick := build.BuildOptionInputTypeValues.PickList
	yes := true
	return &[]build.BuildOptionDefinition{
		{
			Id: &id1, Name: build05Str("Link work"), Description: build05Str("links"), Ordinal: build05Int(50),
			Groups: &[]build.BuildOptionGroupDefinition{{Name: build05Str("g"), DisplayName: build05Str("Group"), IsExpanded: &yes}},
			Inputs: &[]build.BuildOptionInputDefinition{{
				Name: build05Str("branchFilters"), Label: build05Str("Branches"), DefaultValue: build05Str(`["+refs/heads/*"]`),
				Type: &pick, Required: &yes, Options: &map[string]string{"a": "A"}, Help: &map[string]string{"markdown": "hi"},
			}},
		},
		{Id: &id2, Name: build05Str("Create work item"), Ordinal: build05Int(100)},
	}
}

func TestBuildOptionDefinitions_Schema(t *testing.T) {
	t.Parallel()
	s := build05Schema(t, NewBuildOptionDefinitionsDataSource())
	for _, name := range []string{"id", "project_id", "name", "options"} {
		assert.Contains(t, s.Attributes, name)
	}
	assert.True(t, s.Attributes["options"].IsComputed())
	assert.False(t, s.Attributes["project_id"].IsRequired(), "the options route takes an optional project")
}

func TestBuildOptionDefinitions_Metadata(t *testing.T) {
	t.Parallel()
	var resp datasource.MetadataResponse
	NewBuildOptionDefinitionsDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_build_option_definitions", resp.TypeName)
}

func TestBuildOptionDefinitions_ReadMapsEveryField(t *testing.T) {
	t.Parallel()
	env := build05NewEnv(t)
	env.mock.EXPECT().GetBuildOptionDefinitions(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetBuildOptionDefinitionsArgs) (*[]build.BuildOptionDefinition, error) {
			require.NotNil(t, args.Project)
			assert.Equal(t, "proj", *args.Project)
			return build05OptionCatalogue(), nil
		},
	)

	resp := build05DataSourceRead(t, &BuildOptionDefinitionsDataSource{client: env.client},
		&buildOptionDefinitionsModel{ID: types.StringNull(), ProjectID: types.StringValue("proj"), Name: types.StringNull()})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var out buildOptionDefinitionsModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())

	assert.Equal(t, "proj", out.ID.ValueString())
	require.Len(t, out.Options, 2)
	first := out.Options[0]
	assert.Equal(t, "5d58cc01-7c75-450c-be18-a388ddb129ec", first.ID.ValueString())
	assert.Equal(t, "Link work", first.Name.ValueString())
	assert.Equal(t, int64(50), first.Ordinal.ValueInt64())
	require.Len(t, first.Groups, 1)
	assert.Equal(t, "Group", first.Groups[0].DisplayName.ValueString())
	assert.True(t, first.Groups[0].IsExpanded.ValueBool())
	require.Len(t, first.Inputs, 1)
	in := first.Inputs[0]
	assert.Equal(t, "pickList", in.Type.ValueString())
	assert.True(t, in.Required.ValueBool())
	assert.Equal(t, `["+refs/heads/*"]`, in.DefaultValue.ValueString())
	assert.Equal(t, "A", in.Options.Elements()["a"].(types.String).ValueString())
	assert.Equal(t, "hi", in.Help.Elements()["markdown"].(types.String).ValueString())
	assert.Empty(t, out.Options[1].Inputs, "an option without inputs reads as an empty list")
	assert.True(t, out.Options[1].Description.IsNull())
}

func TestBuildOptionDefinitions_ReadWithoutProject(t *testing.T) {
	t.Parallel()
	env := build05NewEnv(t)
	env.mock.EXPECT().GetBuildOptionDefinitions(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetBuildOptionDefinitionsArgs) (*[]build.BuildOptionDefinition, error) {
			assert.Nil(t, args.Project)
			return build05OptionCatalogue(), nil
		},
	)
	resp := build05DataSourceRead(t, &BuildOptionDefinitionsDataSource{client: env.client},
		&buildOptionDefinitionsModel{ID: types.StringNull(), ProjectID: types.StringNull(), Name: types.StringNull()})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var out buildOptionDefinitionsModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())
	assert.Equal(t, buildOptionDefinitionsOrgID, out.ID.ValueString())
}

func TestBuildOptionDefinitions_NameFilter(t *testing.T) {
	t.Parallel()
	env := build05NewEnv(t)
	env.mock.EXPECT().GetBuildOptionDefinitions(gomock.Any(), gomock.Any()).Return(build05OptionCatalogue(), nil).Times(2)
	ds := &BuildOptionDefinitionsDataSource{client: env.client}

	resp := build05DataSourceRead(t, ds, &buildOptionDefinitionsModel{ID: types.StringNull(), ProjectID: types.StringNull(), Name: types.StringValue("Create work item")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var out buildOptionDefinitionsModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())
	require.Len(t, out.Options, 1)
	assert.Equal(t, "Create work item", out.Options[0].Name.ValueString())

	resp = build05DataSourceRead(t, ds, &buildOptionDefinitionsModel{ID: types.StringNull(), ProjectID: types.StringNull(), Name: types.StringValue("Nope")})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Build option not found")
}

func TestBuildOptionDefinitions_ReadError(t *testing.T) {
	t.Parallel()
	env := build05NewEnv(t)
	env.mock.EXPECT().GetBuildOptionDefinitions(gomock.Any(), gomock.Any()).Return(nil, build05Err(500, "Boom", "boom"))
	resp := build05DataSourceRead(t, &BuildOptionDefinitionsDataSource{client: env.client},
		&buildOptionDefinitionsModel{ID: types.StringNull(), ProjectID: types.StringNull(), Name: types.StringNull()})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Error reading build option definitions")
}

func TestBuildOptionDefinitions_EmptyCatalogueIsEmptyList(t *testing.T) {
	t.Parallel()
	env := build05NewEnv(t)
	env.mock.EXPECT().GetBuildOptionDefinitions(gomock.Any(), gomock.Any()).Return(&[]build.BuildOptionDefinition{}, nil)
	resp := build05DataSourceRead(t, &BuildOptionDefinitionsDataSource{client: env.client},
		&buildOptionDefinitionsModel{ID: types.StringNull(), ProjectID: types.StringNull(), Name: types.StringNull()})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var out buildOptionDefinitionsModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())
	assert.NotNil(t, out.Options)
	assert.Empty(t, out.Options)
}
