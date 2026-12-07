//go:build all || data_release_definition || resource_release_definition

package release

import (
	"context"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func releaseDefinitionDataSourceTestSchema(t *testing.T) datasourceschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewReleaseDefinitionDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	return resp.Schema
}

// TestReleaseDefinitionDataSource_schemaCoversTheDefinition: every attribute of the model is in the schema, the lookup
// keys are inputs and everything else is computed, the secrets stay sensitive and the delete flag is not exposed.
func TestReleaseDefinitionDataSource_schemaCoversTheDefinition(t *testing.T) {
	s := releaseDefinitionDataSourceTestSchema(t)

	modelType := reflect.TypeOf(releaseDefinitionDataModel{})
	tags := map[string]bool{}
	for i := 0; i < modelType.NumField(); i++ {
		tag := modelType.Field(i).Tag.Get("tfsdk")
		tags[tag] = true
		_, ok := s.Attributes[tag]
		assert.True(t, ok, "model attribute %s is not in the schema", tag)
	}
	for name := range s.Attributes {
		assert.True(t, tags[name], "schema attribute %s is not in the model", name)
	}

	for _, name := range []string{
		"artifact", "comment", "created_by", "created_on", "is_deleted", "is_disabled", "last_release_id",
		"modified_by", "modified_on", "properties", "revision", "source", "stages", "tags", "triggers", "variable_groups", "variables",
	} {
		a, ok := s.Attributes[name]
		require.True(t, ok, name)
		assert.True(t, a.IsComputed(), name)
		assert.False(t, a.IsOptional(), name)
		assert.False(t, a.IsRequired(), name)
	}
	assert.True(t, s.Attributes["project_id"].IsRequired())
	for _, name := range []string{"release_definition_id", "name", "path"} {
		assert.True(t, s.Attributes[name].IsOptional(), name)
		assert.True(t, s.Attributes[name].IsComputed(), name)
	}
	_, hasForceDelete := s.Attributes["force_delete"]
	assert.False(t, hasForceDelete)

	variables, ok := s.Attributes["variables"].(datasourceschema.MapNestedAttribute)
	require.True(t, ok)
	assert.True(t, variables.NestedObject.Attributes["value"].IsSensitive(), "a variable value stays sensitive")

	// A nested attribute is read-only all the way down: stages carry the step ids and the notification flag.
	stages, ok := s.Attributes["stages"].(datasourceschema.ListNestedAttribute)
	require.True(t, ok)
	approvals, ok := stages.NestedObject.Attributes["pre_deploy_approval"].(datasourceschema.ListNestedAttribute)
	require.True(t, ok)
	approver, ok := approvals.NestedObject.Attributes["approver"].(datasourceschema.ListNestedAttribute)
	require.True(t, ok)
	for _, name := range []string{"id", "is_notification_on", "step_id"} {
		a, ok := approver.NestedObject.Attributes[name]
		require.True(t, ok, name)
		assert.True(t, a.IsComputed(), name)
		assert.False(t, a.IsOptional(), name)
		assert.False(t, a.IsRequired(), name)
	}
}

func releaseDefinitionDataSourceFindFixture() []releaseapi.ReleaseDefinition {
	return []releaseapi.ReleaseDefinition{
		{Id: converter.Int(1), Name: converter.String("Deploy"), Path: converter.String(`\Alpha`)},
		{Id: converter.Int(2), Name: converter.String("Deploy"), Path: converter.String(`\Beta`)},
		{Id: converter.Int(3), Name: converter.String("Deploy web"), Path: converter.String(`\Alpha`)},
	}
}

// TestReleaseDefinitionDataSource_findByNameIsExactAndReadsEveryPage: the service is asked for an exact match in the
// folder, every page is read, and a lookalike name or another folder is not a match.
func TestReleaseDefinitionDataSource_findByNameIsExactAndReadsEveryPage(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	ctx := context.Background()
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	fixture := releaseDefinitionDataSourceFindFixture()

	var seen []releaseapi.GetReleaseDefinitionsArgs
	rc.EXPECT().GetReleaseDefinitions(ctx, gomock.Any()).DoAndReturn(
		func(_ context.Context, args releaseapi.GetReleaseDefinitionsArgs) (*releaseapi.GetReleaseDefinitionsResponseValue, error) {
			seen = append(seen, args)
			if args.ContinuationToken == nil {
				return &releaseapi.GetReleaseDefinitionsResponseValue{Value: fixture[:2], ContinuationToken: "next"}, nil
			}
			return &releaseapi.GetReleaseDefinitionsResponseValue{Value: fixture[2:]}, nil
		},
	).Times(4)

	ids, err := releaseDefinitionDataSourceFindByName(ctx, rc, "proj", "Deploy", "")
	require.NoError(t, err)
	assert.Equal(t, []int{1, 2}, ids, "both folders match without a path, the lookalike does not")
	require.Len(t, seen, 2)
	require.NotNil(t, seen[0].IsExactNameMatch)
	assert.True(t, *seen[0].IsExactNameMatch)
	assert.Nil(t, seen[0].Path)
	require.NotNil(t, seen[1].ContinuationToken)
	assert.Equal(t, "next", *seen[1].ContinuationToken)

	seen = nil
	ids, err = releaseDefinitionDataSourceFindByName(ctx, rc, "proj", "Deploy", "Beta/")
	require.NoError(t, err)
	assert.Equal(t, []int{2}, ids)
	require.NotNil(t, seen[0].Path)
	assert.Equal(t, "Beta/", *seen[0].Path)
}

// TestReleaseDefinitionDataSource_findByNameStopsOnARepeatedToken: a service that keeps answering with the same token
// does not loop forever.
func TestReleaseDefinitionDataSource_findByNameStopsOnARepeatedToken(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	ctx := context.Background()
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	rc.EXPECT().GetReleaseDefinitions(ctx, gomock.Any()).Return(
		&releaseapi.GetReleaseDefinitionsResponseValue{Value: releaseDefinitionDataSourceFindFixture()[:1], ContinuationToken: "same"}, nil,
	).Times(2)
	ids, err := releaseDefinitionDataSourceFindByName(ctx, rc, "proj", "Deploy", "")
	require.NoError(t, err)
	assert.Equal(t, []int{1, 1}, ids)
}

func releaseDefinitionDataSourceTestConfig(t *testing.T, s datasourceschema.Schema, values map[string]tftypes.Value) tfsdk.Config {
	t.Helper()
	objType, ok := s.Type().TerraformType(context.Background()).(tftypes.Object)
	require.True(t, ok)
	raw := make(map[string]tftypes.Value, len(objType.AttributeTypes))
	for name, typ := range objType.AttributeTypes {
		raw[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range values {
		raw[name] = v
	}
	return tfsdk.Config{Schema: s, Raw: tftypes.NewValue(objType, raw)}
}

// TestReleaseDefinitionDataSource_readByNameReturnsTheDefinition: a lookup by name reads the full definition and its
// tags from the tag route and exposes every attribute asked for.
func TestReleaseDefinitionDataSource_readByNameReturnsTheDefinition(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	ctx := context.Background()
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	s := releaseDefinitionDataSourceTestSchema(t)

	rc.EXPECT().GetReleaseDefinitions(ctx, gomock.Any()).Return(
		&releaseapi.GetReleaseDefinitionsResponseValue{Value: releaseDefinitionDataSourceFindFixture()}, nil,
	)
	full := testReleaseDefinition
	full.Id = converter.Int(2)
	full.Name = converter.String("Deploy")
	full.Path = converter.String(`\Beta`)
	full.Comment = converter.String("a comment")
	full.IsDisabled = converter.Bool(true)
	full.CreatedBy = &webapi.IdentityRef{Id: converter.String("11111111-1111-1111-1111-111111111111"), DisplayName: converter.String("Ada")}
	full.Environments = &[]releaseapi.ReleaseDefinitionEnvironment{{
		Id: converter.Int(5), Name: converter.String("Prod"), Rank: converter.Int(1),
		PreDeployApprovals: &releaseapi.ReleaseDefinitionApprovals{Approvals: &[]releaseapi.ReleaseDefinitionApprovalStep{
			{Id: converter.Int(61), Rank: converter.Int(1), IsAutomated: converter.Bool(true), IsNotificationOn: converter.Bool(true)},
		}},
	}}
	rc.EXPECT().GetReleaseDefinition(ctx, gomock.Any()).DoAndReturn(
		func(_ context.Context, args releaseapi.GetReleaseDefinitionArgs) (*releaseapi.ReleaseDefinition, error) {
			require.Equal(t, 2, *args.DefinitionId)
			return &full, nil
		},
	)
	tags := []string{"blue", "green"}
	rc.EXPECT().GetDefinitionTags(ctx, gomock.Any()).Return(&tags, nil)

	d := &releaseDefinitionDataSource{client: &client.AggregatedClient{Ctx: ctx, ReleaseClient: rc}}
	req := datasource.ReadRequest{Config: releaseDefinitionDataSourceTestConfig(t, s, map[string]tftypes.Value{
		"project_id": tftypes.NewValue(tftypes.String, "proj"),
		"name":       tftypes.NewValue(tftypes.String, "Deploy"),
		"path":       tftypes.NewValue(tftypes.String, "Beta"),
	})}
	resp := datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}}
	d.Read(ctx, req, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	var got releaseDefinitionDataModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, "2", got.ID.ValueString())
	assert.Equal(t, int64(2), got.ReleaseDefinitionID.ValueInt64())
	assert.Equal(t, `\Beta`, got.Path.ValueString())
	assert.Equal(t, "a comment", got.Comment.ValueString())
	assert.True(t, got.IsDisabled.ValueBool())
	assert.Equal(t, int64(testReleaseDefinitionRevision), got.Revision.ValueInt64())
	assert.Equal(t, 1, len(got.Stages.Elements()))
	assert.Equal(t, 1, len(got.Artifact.Elements()))
	assert.Equal(t, "Ada", got.CreatedBy.Attributes()["display_name"].(types.String).ValueString())
	assert.Equal(t, 2, len(got.Tags.Elements()), "the tags come from the tag route")
	assert.Contains(t, got.Variables.Elements(), "MY_VAR")
	var stages []stageModel
	require.False(t, got.Stages.ElementsAs(ctx, &stages, false).HasError())
	var approvals []approvalModel
	require.False(t, stages[0].PreDeployApproval.ElementsAs(ctx, &approvals, false).HasError())
	var approvers []approverModel
	require.False(t, approvals[0].Approver.ElementsAs(ctx, &approvers, false).HasError())
	assert.Equal(t, int64(61), approvers[0].StepID.ValueInt64())
	assert.True(t, approvers[0].IsNotificationOn.ValueBool())
}

// TestReleaseDefinitionDataSource_readByNameFailures: a lookup with neither key, with no match and with two matches
// is an error that says why.
func TestReleaseDefinitionDataSource_readByNameFailures(t *testing.T) {
	ctx := context.Background()
	s := releaseDefinitionDataSourceTestSchema(t)
	cases := []struct {
		name    string
		values  map[string]tftypes.Value
		list    []releaseapi.ReleaseDefinition
		message string
	}{
		{"no key", map[string]tftypes.Value{}, nil, "one of release_definition_id or name"},
		{"no match", map[string]tftypes.Value{"name": tftypes.NewValue(tftypes.String, "Nothing")}, releaseDefinitionDataSourceFindFixture(), "no release definition with name"},
		{"ambiguous", map[string]tftypes.Value{"name": tftypes.NewValue(tftypes.String, "Deploy")}, releaseDefinitionDataSourceFindFixture(), "set path or release_definition_id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()
			rc := azdosdkmocks.NewMockReleaseClient(ctrl)
			if tc.list != nil {
				rc.EXPECT().GetReleaseDefinitions(ctx, gomock.Any()).Return(&releaseapi.GetReleaseDefinitionsResponseValue{Value: tc.list}, nil)
			}
			values := map[string]tftypes.Value{"project_id": tftypes.NewValue(tftypes.String, "proj")}
			for k, v := range tc.values {
				values[k] = v
			}
			d := &releaseDefinitionDataSource{client: &client.AggregatedClient{Ctx: ctx, ReleaseClient: rc}}
			resp := datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}}
			d.Read(ctx, datasource.ReadRequest{Config: releaseDefinitionDataSourceTestConfig(t, s, values)}, &resp)
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tc.message)
		})
	}
}

// TestReleaseDefinitionDataSource_readByIDRejectsAnotherFolder: a configured path that is not the definition's folder is
// an error rather than a result that contradicts the configuration.
func TestReleaseDefinitionDataSource_readByIDRejectsAnotherFolder(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	ctx := context.Background()
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	s := releaseDefinitionDataSourceTestSchema(t)
	rc.EXPECT().GetReleaseDefinition(ctx, gomock.Any()).Return(
		&releaseapi.ReleaseDefinition{Id: converter.Int(9), Name: converter.String("Deploy"), Path: converter.String(`\Alpha`)}, nil,
	)
	d := &releaseDefinitionDataSource{client: &client.AggregatedClient{Ctx: ctx, ReleaseClient: rc}}
	resp := datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}}
	d.Read(ctx, datasource.ReadRequest{Config: releaseDefinitionDataSourceTestConfig(t, s, map[string]tftypes.Value{
		"project_id":            tftypes.NewValue(tftypes.String, "proj"),
		"release_definition_id": tftypes.NewValue(tftypes.Number, 9),
		"path":                  tftypes.NewValue(tftypes.String, `\Beta`),
	})}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "is in folder")
}

func TestReleaseDefinitionDataSource_samePath(t *testing.T) {
	assert.True(t, releaseDefinitionSamePath(`\Alpha`, "Alpha"))
	assert.True(t, releaseDefinitionSamePath(`\Alpha\Sub`, "Alpha/Sub/"))
	assert.True(t, releaseDefinitionSamePath(`\`, ""))
	assert.False(t, releaseDefinitionSamePath(`\Alpha`, `\Beta`))
}
