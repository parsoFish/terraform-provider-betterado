//go:build all || data_release_definitions

package release

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const releaseDefinitionsTestProject = "00000000-0000-0000-0000-0000000000aa"

func releaseDefinitionsTestSetup(t *testing.T) (*releaseDefinitionsDataSource, *azdosdkmocks.MockReleaseClient, dsschema.Schema) {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockReleaseClient(ctrl)
	d := &releaseDefinitionsDataSource{client: &client.AggregatedClient{ReleaseClient: mock, Ctx: context.Background()}}
	var resp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return d, mock, resp.Schema
}

// releaseDefinitionsTestConfig builds a config with project_id and the given extra attributes set.
func releaseDefinitionsTestConfig(t *testing.T, s dsschema.Schema, extra map[string]attr.Value) tfsdk.Config {
	t.Helper()
	ctx := context.Background()
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	require.False(t, state.SetAttribute(ctx, path.Root("project_id"), types.StringValue(releaseDefinitionsTestProject)).HasError())
	for k, v := range extra {
		require.False(t, state.SetAttribute(ctx, path.Root(k), v).HasError(), k)
	}
	return tfsdk.Config{Schema: s, Raw: state.Raw}
}

func releaseDefinitionsTestRead(t *testing.T, d *releaseDefinitionsDataSource, s dsschema.Schema, extra map[string]attr.Value) (*datasource.ReadResponse, releaseDefinitionsDataModel) {
	t.Helper()
	ctx := context.Background()
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}}
	d.Read(ctx, datasource.ReadRequest{Config: releaseDefinitionsTestConfig(t, s, extra)}, resp)
	var got releaseDefinitionsDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(ctx, &got).HasError())
	}
	return resp, got
}

func releaseDefinitionsTestDef(id int, name string) releaseapi.ReleaseDefinition {
	return releaseapi.ReleaseDefinition{Id: converter.Int(id), Name: converter.String(name), Path: converter.String(`\`)}
}

func TestReleaseDefinitionsDataSource_Schema(t *testing.T) {
	_, _, s := releaseDefinitionsTestSetup(t)

	for _, name := range []string{
		"top", "continuation_token", "query_order", "expand", "artifact_type", "artifact_source_id",
		"is_exact_name_match", "tag_filter", "property_filters", "definition_id_filter", "is_deleted",
		"search_text_contains_folder_name",
	} {
		a, ok := s.Attributes[name]
		require.Truef(t, ok, "%s must be an attribute", name)
		assert.Truef(t, a.IsOptional(), "%s is an input", name)
		assert.Falsef(t, a.IsComputed(), "%s is not computed", name)
	}
	next, ok := s.Attributes["next_continuation_token"]
	require.True(t, ok)
	assert.True(t, next.IsComputed())

	list, ok := s.Attributes["release_definitions"].(dsschema.ListNestedAttribute)
	require.True(t, ok)
	for _, name := range []string{
		"id", "name", "path", "revision", "description", "release_name_format", "created_by", "created_on",
		"modified_by", "modified_on", "is_deleted", "is_disabled", "source", "tags", "last_release_id",
		"environments", "artifacts", "triggers", "variables",
	} {
		a, ok := list.NestedObject.Attributes[name]
		require.Truef(t, ok, "release_definitions[].%s must be an attribute", name)
		assert.Truef(t, a.IsComputed(), "release_definitions[].%s is computed", name)
		assert.Falsef(t, a.IsOptional(), "release_definitions[].%s is not optional", name)
	}
}

func TestReleaseDefinitionsDataSource_Read_Flattens(t *testing.T) {
	d, mock, s := releaseDefinitionsTestSetup(t)
	created := time.Date(2026, 6, 18, 21, 52, 44, 0, time.UTC)
	def := releaseDefinitionsTestDef(7, "Showcase")
	def.Revision = converter.Int(3)
	def.Description = converter.String("a description")
	def.ReleaseNameFormat = converter.String("Release-$(rev:r)")
	def.CreatedBy = &webapi.IdentityRef{DisplayName: converter.String("Ada")}
	def.CreatedOn = &azuredevops.Time{Time: created}
	def.ModifiedBy = &webapi.IdentityRef{DisplayName: converter.String("Grace")}
	def.ModifiedOn = &azuredevops.Time{Time: created.Add(time.Hour)}
	def.IsDeleted = converter.Bool(false)
	def.IsDisabled = converter.Bool(true)
	source := releaseapi.ReleaseDefinitionSourceValues.RestApi
	def.Source = &source
	def.Tags = &[]string{"b", "a"}
	def.LastRelease = &releaseapi.ReleaseReference{Id: converter.Int(99)}
	def.Environments = &[]releaseapi.ReleaseDefinitionEnvironment{{Id: converter.Int(15), Name: converter.String("Staging"), Rank: converter.Int(1)}}
	def.Artifacts = &[]releaseapi.Artifact{{Alias: converter.String("_build"), Type: converter.String("Build"), IsPrimary: converter.Bool(true), SourceId: converter.String("p:79")}}
	def.Triggers = &[]interface{}{
		map[string]interface{}{"triggerType": "artifactSource", "artifactAlias": "_build"},
		map[string]interface{}{"triggerType": "schedule"},
	}
	def.Variables = &map[string]releaseapi.ConfigurationVariableValue{
		"Plain":  {Value: converter.String("v"), AllowOverride: converter.Bool(true)},
		"Secret": {IsSecret: converter.Bool(true)},
	}
	mock.EXPECT().GetReleaseDefinitions(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a releaseapi.GetReleaseDefinitionsArgs) (*releaseapi.GetReleaseDefinitionsResponseValue, error) {
			assert.Equal(t, releaseDefinitionsTestProject, *a.Project)
			require.NotNil(t, a.Expand, "every nested attribute is populated by default, so everything is expanded")
			assert.Equal(t, "artifacts,environments,lastRelease,tags,triggers,variables", string(*a.Expand))
			return &releaseapi.GetReleaseDefinitionsResponseValue{Value: []releaseapi.ReleaseDefinition{def}}, nil
		})

	resp, got := releaseDefinitionsTestRead(t, d, s, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, got.ReleaseDefinitions, 1)
	item := got.ReleaseDefinitions[0]
	assert.Equal(t, "7", item.ID.ValueString())
	assert.Equal(t, int64(3), item.Revision.ValueInt64())
	assert.Equal(t, "a description", item.Description.ValueString())
	assert.Equal(t, "Release-$(rev:r)", item.ReleaseNameFormat.ValueString())
	assert.Equal(t, "Ada", item.CreatedBy.ValueString())
	assert.Equal(t, "2026-06-18T21:52:44Z", item.CreatedOn.ValueString())
	assert.Equal(t, "Grace", item.ModifiedBy.ValueString())
	assert.Equal(t, "2026-06-18T22:52:44Z", item.ModifiedOn.ValueString())
	assert.False(t, item.IsDeleted.ValueBool())
	assert.True(t, item.IsDisabled.ValueBool())
	assert.Equal(t, "restApi", item.Source.ValueString())
	assert.Equal(t, []string{"a", "b"}, item.Tags, "tags are sorted so the state is stable")
	assert.Equal(t, int64(99), item.LastReleaseID.ValueInt64())
	require.Len(t, item.Environments, 1)
	assert.Equal(t, int64(15), item.Environments[0].ID.ValueInt64())
	assert.Equal(t, "Staging", item.Environments[0].Name.ValueString())
	assert.Equal(t, int64(1), item.Environments[0].Rank.ValueInt64())
	require.Len(t, item.Artifacts, 1)
	assert.Equal(t, "_build", item.Artifacts[0].Alias.ValueString())
	assert.Equal(t, "Build", item.Artifacts[0].Type.ValueString())
	assert.True(t, item.Artifacts[0].IsPrimary.ValueBool())
	assert.Equal(t, "p:79", item.Artifacts[0].SourceID.ValueString())
	require.Len(t, item.Triggers, 2)
	assert.Equal(t, "artifactSource", item.Triggers[0].TriggerType.ValueString())
	assert.Equal(t, "schedule", item.Triggers[1].TriggerType.ValueString())
	require.Len(t, item.Variables, 2)
	assert.Equal(t, "v", item.Variables["Plain"].Value.ValueString())
	assert.True(t, item.Variables["Plain"].AllowOverride.ValueBool())
	assert.True(t, item.Variables["Secret"].IsSecret.ValueBool())
	assert.True(t, item.Variables["Secret"].Value.IsNull(), "a secret value is never served")
	assert.True(t, got.NextContinuationToken.IsNull())
}

func TestReleaseDefinitionsDataSource_Read_AbsentFieldsAreNull(t *testing.T) {
	d, mock, s := releaseDefinitionsTestSetup(t)
	mock.EXPECT().GetReleaseDefinitions(gomock.Any(), gomock.Any()).
		Return(&releaseapi.GetReleaseDefinitionsResponseValue{Value: []releaseapi.ReleaseDefinition{releaseDefinitionsTestDef(1, "bare")}}, nil)

	resp, got := releaseDefinitionsTestRead(t, d, s, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	item := got.ReleaseDefinitions[0]
	assert.True(t, item.Revision.IsNull())
	assert.True(t, item.CreatedOn.IsNull())
	assert.True(t, item.LastReleaseID.IsNull())
	assert.True(t, item.IsDisabled.IsNull())
	assert.Nil(t, item.Environments)
	assert.Nil(t, item.Variables)
}

// A project with more definitions than one page holds must come back whole: the
// continuation token is followed until the service stops returning one.
func TestReleaseDefinitionsDataSource_Read_FollowsContinuationToken(t *testing.T) {
	d, mock, s := releaseDefinitionsTestSetup(t)
	gomock.InOrder(
		mock.EXPECT().GetReleaseDefinitions(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, a releaseapi.GetReleaseDefinitionsArgs) (*releaseapi.GetReleaseDefinitionsResponseValue, error) {
				assert.Nil(t, a.ContinuationToken, "first page carries no token")
				return &releaseapi.GetReleaseDefinitionsResponseValue{
					Value:             []releaseapi.ReleaseDefinition{releaseDefinitionsTestDef(1, "one"), releaseDefinitionsTestDef(2, "two")},
					ContinuationToken: "2",
				}, nil
			}),
		mock.EXPECT().GetReleaseDefinitions(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, a releaseapi.GetReleaseDefinitionsArgs) (*releaseapi.GetReleaseDefinitionsResponseValue, error) {
				require.NotNil(t, a.ContinuationToken)
				assert.Equal(t, "2", *a.ContinuationToken)
				return &releaseapi.GetReleaseDefinitionsResponseValue{
					Value:             []releaseapi.ReleaseDefinition{releaseDefinitionsTestDef(3, "three")},
					ContinuationToken: "3",
				}, nil
			}),
		mock.EXPECT().GetReleaseDefinitions(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, a releaseapi.GetReleaseDefinitionsArgs) (*releaseapi.GetReleaseDefinitionsResponseValue, error) {
				assert.Equal(t, "3", *a.ContinuationToken)
				return &releaseapi.GetReleaseDefinitionsResponseValue{Value: []releaseapi.ReleaseDefinition{releaseDefinitionsTestDef(4, "four")}}, nil
			}),
	)

	resp, got := releaseDefinitionsTestRead(t, d, s, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, got.ReleaseDefinitions, 4)
	assert.Equal(t, "4", got.ReleaseDefinitions[3].ID.ValueString())
	assert.True(t, got.NextContinuationToken.IsNull(), "everything was read, so there is no next page")
}

func TestReleaseDefinitionsDataSource_Read_RepeatedTokenIsAnError(t *testing.T) {
	d, mock, s := releaseDefinitionsTestSetup(t)
	mock.EXPECT().GetReleaseDefinitions(gomock.Any(), gomock.Any()).
		Return(&releaseapi.GetReleaseDefinitionsResponseValue{ContinuationToken: "5"}, nil).Times(2)

	resp, _ := releaseDefinitionsTestRead(t, d, s, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "continuation token")
}

// With top set the caller is paging: one page, and the token for the next one is exposed.
func TestReleaseDefinitionsDataSource_Read_TopReturnsOnePage(t *testing.T) {
	d, mock, s := releaseDefinitionsTestSetup(t)
	mock.EXPECT().GetReleaseDefinitions(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a releaseapi.GetReleaseDefinitionsArgs) (*releaseapi.GetReleaseDefinitionsResponseValue, error) {
			require.NotNil(t, a.Top)
			assert.Equal(t, 2, *a.Top)
			require.NotNil(t, a.ContinuationToken)
			assert.Equal(t, "10", *a.ContinuationToken)
			return &releaseapi.GetReleaseDefinitionsResponseValue{
				Value:             []releaseapi.ReleaseDefinition{releaseDefinitionsTestDef(11, "a"), releaseDefinitionsTestDef(12, "b")},
				ContinuationToken: "12",
			}, nil
		})

	resp, got := releaseDefinitionsTestRead(t, d, s, map[string]attr.Value{
		"top":                types.Int64Value(2),
		"continuation_token": types.StringValue("10"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Len(t, got.ReleaseDefinitions, 2)
	assert.Equal(t, "12", got.NextContinuationToken.ValueString())
}

func TestReleaseDefinitionsDataSource_Read_PassesFilters(t *testing.T) {
	d, mock, s := releaseDefinitionsTestSetup(t)
	mock.EXPECT().GetReleaseDefinitions(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a releaseapi.GetReleaseDefinitionsArgs) (*releaseapi.GetReleaseDefinitionsResponseValue, error) {
			assert.Equal(t, releaseapi.ReleaseDefinitionQueryOrderValues.NameDescending, *a.QueryOrder)
			require.NotNil(t, a.Expand)
			assert.Equal(t, "tags,variables", string(*a.Expand))
			assert.Equal(t, "Build", *a.ArtifactType)
			assert.Equal(t, "p:79", *a.ArtifactSourceId)
			assert.True(t, *a.IsExactNameMatch)
			assert.Equal(t, []string{"a", "b"}, *a.TagFilter)
			assert.Equal(t, []string{"p1"}, *a.PropertyFilters)
			assert.Equal(t, []string{"3", "7"}, *a.DefinitionIdFilter)
			assert.True(t, *a.IsDeleted)
			assert.True(t, *a.SearchTextContainsFolderName)
			assert.Equal(t, "Showcase", *a.SearchText)
			return &releaseapi.GetReleaseDefinitionsResponseValue{}, nil
		})

	strSet := func(v ...string) attr.Value {
		vals := make([]attr.Value, 0, len(v))
		for _, x := range v {
			vals = append(vals, types.StringValue(x))
		}
		return types.SetValueMust(types.StringType, vals)
	}
	resp, got := releaseDefinitionsTestRead(t, d, s, map[string]attr.Value{
		"name":                             types.StringValue("Showcase"),
		"query_order":                      types.StringValue("nameDescending"),
		"expand":                           strSet("variables", "tags"),
		"artifact_type":                    types.StringValue("Build"),
		"artifact_source_id":               types.StringValue("p:79"),
		"is_exact_name_match":              types.BoolValue(true),
		"tag_filter":                       strSet("b", "a"),
		"property_filters":                 strSet("p1"),
		"definition_id_filter":             types.SetValueMust(types.Int64Type, []attr.Value{types.Int64Value(7), types.Int64Value(3)}),
		"is_deleted":                       types.BoolValue(true),
		"search_text_contains_folder_name": types.BoolValue(true),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, got.ReleaseDefinitions)
}

func TestReleaseDefinitionsDataSource_Read_IDIsStableAndTracksFilters(t *testing.T) {
	read := func(extra map[string]attr.Value) string {
		d, mock, s := releaseDefinitionsTestSetup(t)
		mock.EXPECT().GetReleaseDefinitions(gomock.Any(), gomock.Any()).
			Return(&releaseapi.GetReleaseDefinitionsResponseValue{}, nil)
		resp, got := releaseDefinitionsTestRead(t, d, s, extra)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		return got.ID.ValueString()
	}
	plain := read(nil)
	assert.Equal(t, plain, read(nil))
	assert.NotEqual(t, plain, read(map[string]attr.Value{"is_deleted": types.BoolValue(true)}))
	// The id of a config that uses none of the newer filters is the id it always had.
	assert.Equal(t, "release-definitions#JCsQGrg7tu2KOr8Ne69Plp43BKs=", plain)
}

func TestReleaseDefinitionsDataSource_Read_ErrorsAreReturned(t *testing.T) {
	d, mock, s := releaseDefinitionsTestSetup(t)
	mock.EXPECT().GetReleaseDefinitions(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp, _ := releaseDefinitionsTestRead(t, d, s, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestReleaseDefinitionsDataSource_Read_LaterPageErrorIsReturned(t *testing.T) {
	d, mock, s := releaseDefinitionsTestSetup(t)
	gomock.InOrder(
		mock.EXPECT().GetReleaseDefinitions(gomock.Any(), gomock.Any()).
			Return(&releaseapi.GetReleaseDefinitionsResponseValue{Value: []releaseapi.ReleaseDefinition{releaseDefinitionsTestDef(1, "one")}, ContinuationToken: "1"}, nil),
		mock.EXPECT().GetReleaseDefinitions(gomock.Any(), gomock.Any()).Return(nil, errors.New("page two failed")),
	)

	resp, _ := releaseDefinitionsTestRead(t, d, s, nil)
	require.True(t, resp.Diagnostics.HasError(), "a truncated list must never be returned as if it were whole")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "page two failed")
}
