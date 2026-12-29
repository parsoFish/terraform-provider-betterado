//go:build all || resource_release_definition

package release

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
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

const releaseDefinitionMetaProjectID = "00000000-0000-0000-0000-000000000001"

// releaseDefinitionMetaSchema returns the resource and its schema.
func releaseDefinitionMetaSchema(t *testing.T) (*releaseDefinitionFrameworkResource, resource.SchemaResponse) {
	t.Helper()
	ctx := context.Background()
	r := &releaseDefinitionFrameworkResource{}
	schemaResp := resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%s", schemaResp.Diagnostics)
	require.False(t, schemaResp.Schema.ValidateImplementation(ctx).HasError(), "schema implementation must validate")
	return r, schemaResp
}

// releaseDefinitionMetaImportedState is the placeholder state an import produces for definition 42.
func releaseDefinitionMetaImportedState(t *testing.T, r *releaseDefinitionFrameworkResource, schemaResp resource.SchemaResponse) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	resp := resource.ImportStateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}}
	r.ImportState(ctx, resource.ImportStateRequest{ID: releaseDefinitionMetaProjectID + "/42"}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	return resp.State
}

func releaseDefinitionMetaNotFound() error {
	status := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &status, Message: converter.String("VS402936: Release pipeline with ID 42 does not exist.")}
}

// TestReleaseDefinitionRead_notFoundRemovesFromState: a definition deleted outside Terraform answers 404 and
// leaves the state; any other failure is an error and keeps the resource.
func TestReleaseDefinitionRead_notFoundRemovesFromState(t *testing.T) {
	ctx := context.Background()
	r, schemaResp := releaseDefinitionMetaSchema(t)

	for name, tc := range map[string]struct {
		err        error
		wantRemove bool
		wantError  bool
	}{
		"404 removes":        {err: releaseDefinitionMetaNotFound(), wantRemove: true},
		"403 is an error":    {err: azuredevops.WrappedError{StatusCode: converter.Int(http.StatusForbidden)}, wantError: true},
		"plain error":        {err: assert.AnError, wantError: true},
		"400 is not removed": {err: azuredevops.WrappedError{StatusCode: converter.Int(http.StatusBadRequest)}, wantError: true},
	} {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()
			mockRelease := azdosdkmocks.NewMockReleaseClient(ctrl)
			mockRelease.EXPECT().GetReleaseDefinition(gomock.Any(), gomock.Any()).Return(nil, tc.err)
			r.client = &client.AggregatedClient{ReleaseClient: mockRelease}

			state := releaseDefinitionMetaImportedState(t, r, schemaResp)
			resp := resource.ReadResponse{State: state}
			r.Read(ctx, resource.ReadRequest{State: state}, &resp)

			assert.Equal(t, tc.wantError, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
			assert.Equal(t, tc.wantRemove, resp.State.Raw.IsNull(), "state removed")
		})
	}
}

// TestReleaseDefinitionDelete_passesForceDeleteAndComment: force_delete reaches the delete call, and the
// comment is recorded with the deletion; without them neither is sent.
func TestReleaseDefinitionDelete_passesForceDeleteAndComment(t *testing.T) {
	ctx := context.Background()
	r, schemaResp := releaseDefinitionMetaSchema(t)

	for name, tc := range map[string]struct {
		force   types.Bool
		comment types.String
		want    releaseapi.DeleteReleaseDefinitionArgs
	}{
		"force and comment": {types.BoolValue(true), types.StringValue("retired"), releaseapi.DeleteReleaseDefinitionArgs{ForceDelete: converter.Bool(true), Comment: converter.String("retired")}},
		"force only":        {types.BoolValue(true), types.StringNull(), releaseapi.DeleteReleaseDefinitionArgs{ForceDelete: converter.Bool(true)}},
		"force false":       {types.BoolValue(false), types.StringNull(), releaseapi.DeleteReleaseDefinitionArgs{}},
		"neither":           {types.BoolNull(), types.StringNull(), releaseapi.DeleteReleaseDefinitionArgs{}},
	} {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()
			mockRelease := azdosdkmocks.NewMockReleaseClient(ctrl)
			var got releaseapi.DeleteReleaseDefinitionArgs
			mockRelease.EXPECT().DeleteReleaseDefinition(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args releaseapi.DeleteReleaseDefinitionArgs) error {
					got = args
					return nil
				},
			)
			r.client = &client.AggregatedClient{ReleaseClient: mockRelease}

			state := releaseDefinitionMetaImportedState(t, r, schemaResp)
			var model releaseDefinitionModel
			require.False(t, state.Get(ctx, &model).HasError())
			model.ForceDelete = tc.force
			model.Comment = tc.comment
			require.False(t, state.Set(ctx, &model).HasError())

			resp := resource.DeleteResponse{State: state}
			r.Delete(ctx, resource.DeleteRequest{State: state}, &resp)
			require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

			assert.Equal(t, tc.want.ForceDelete, got.ForceDelete)
			assert.Equal(t, tc.want.Comment, got.Comment)
			require.NotNil(t, got.DefinitionId)
			assert.Equal(t, 42, *got.DefinitionId)
		})
	}
}

// releaseDefinitionMetaStage is the one stage of the plans below.
func releaseDefinitionMetaStage(t *testing.T) attr.Value {
	t.Helper()
	return releaseDefinitionObjectWith(t, stageAttrTypes, map[string]attr.Value{
		"name": types.StringValue("Prod"),
		"rank": types.Int64Value(1),
	})
}

// releaseDefinitionMetaPlanModel is a plan that configures the attributes of this change; the rest is unknown or default.
func releaseDefinitionMetaPlanModel(t *testing.T, comment string, props map[string]string, disabled bool, tags []string) releaseDefinitionModel {
	t.Helper()
	propElems := map[string]attr.Value{}
	for k, v := range props {
		propElems[k] = types.StringValue(v)
	}
	planTags := types.SetUnknown(types.StringType)
	if tags != nil {
		tagElems := make([]attr.Value, 0, len(tags))
		for _, tag := range tags {
			tagElems = append(tagElems, types.StringValue(tag))
		}
		planTags = types.SetValueMust(types.StringType, tagElems)
	}
	return releaseDefinitionModel{
		ID:                types.StringUnknown(),
		Name:              types.StringValue("def"),
		ProjectID:         types.StringValue(releaseDefinitionMetaProjectID),
		Path:              types.StringValue(`\`),
		Description:       types.StringValue(""),
		ReleaseNameFormat: types.StringValue("Release-$(rev:r)"),
		Tags:              planTags,
		Revision:          types.Int64Unknown(),
		Stages:            types.ListValueMust(types.ObjectType{AttrTypes: stageAttrTypes}, []attr.Value{releaseDefinitionMetaStage(t)}),
		Variables:         types.MapUnknown(types.ObjectType{AttrTypes: variableValueAttrTypes}),
		VariableGroups:    types.ListUnknown(types.Int64Type),
		Artifact:          types.ListUnknown(types.ObjectType{AttrTypes: artifactAttrTypes}),
		Triggers:          types.ListUnknown(types.ObjectType{AttrTypes: triggerAttrTypes}),
		Comment:           types.StringValue(comment),
		IsDisabled:        types.BoolValue(disabled),
		ForceDelete:       types.BoolValue(true),
		Properties:        types.MapValueMust(types.StringType, propElems),
		CreatedBy:         types.ObjectUnknown(releaseDefinitionIdentityAttrTypes),
		CreatedOn:         types.StringUnknown(),
		ModifiedBy:        types.ObjectUnknown(releaseDefinitionIdentityAttrTypes),
		ModifiedOn:        types.StringUnknown(),
		IsDeleted:         types.BoolUnknown(),
		LastReleaseID:     types.Int64Unknown(),
		Source:            types.StringUnknown(),
	}
}

// TestReleaseDefinitionCreate_metaAttributesSurviveStaleResponse: the service is eventually consistent after a
// write, so the write response may not carry what was just sent (no comment, not disabled, no properties). The
// state keeps what was planned, takes what the service assigned, and is fully known.
func TestReleaseDefinitionCreate_metaAttributesSurviveStaleResponse(t *testing.T) {
	ctx := context.Background()
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	r, schemaResp := releaseDefinitionMetaSchema(t)

	model := releaseDefinitionMetaPlanModel(t, "first save", map[string]string{"owner": "team-a"}, true, []string{"nightly", "release"})
	plan := tfsdk.Plan{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
	require.False(t, plan.Set(ctx, &model).HasError())

	defID, rev, envID := 42, 1, 5
	created := time.Date(2026, 12, 7, 11, 25, 26, 820000000, time.UTC)
	source := releaseapi.ReleaseDefinitionSourceValues.RestApi
	mockRelease := azdosdkmocks.NewMockReleaseClient(ctrl)
	var sent, saved *releaseapi.ReleaseDefinition
	mockRelease.EXPECT().CreateReleaseDefinition(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args releaseapi.CreateReleaseDefinitionArgs) (*releaseapi.ReleaseDefinition, error) {
			sent = args.ReleaseDefinition
			// Stale: nothing of comment, isDisabled or properties; the service-assigned fields are there.
			return &releaseapi.ReleaseDefinition{
				Id: &defID, Name: converter.String("def"), Revision: &rev, Source: &source,
				CreatedOn: &azuredevops.Time{Time: created}, ModifiedOn: &azuredevops.Time{Time: created},
				CreatedBy: &webapi.IdentityRef{Id: converter.String("u1"), DisplayName: converter.String("Ada"), UniqueName: converter.String("ada@contoso.example")},
				Environments: &[]releaseapi.ReleaseDefinitionEnvironment{{
					Id: &envID, Name: converter.String("Prod"), Rank: converter.Int(1),
					BadgeUrl: converter.String("https://vsrm.example/badge/5"),
				}},
			}, nil
		},
	)
	// The service ignores isDisabled on create: the definition is saved once more with it set. That response is
	// stale too (it still says enabled), which must not change what ends up in state.
	mockRelease.EXPECT().UpdateReleaseDefinition(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args releaseapi.UpdateReleaseDefinitionArgs) (*releaseapi.ReleaseDefinition, error) {
			saved = args.ReleaseDefinition
			updatedRev := 2
			return &releaseapi.ReleaseDefinition{
				Id: &defID, Name: converter.String("def"), Revision: &updatedRev, Source: &source,
				CreatedOn: &azuredevops.Time{Time: created}, ModifiedOn: &azuredevops.Time{Time: created},
				CreatedBy: &webapi.IdentityRef{Id: converter.String("u1"), DisplayName: converter.String("Ada"), UniqueName: converter.String("ada@contoso.example")},
				Environments: &[]releaseapi.ReleaseDefinitionEnvironment{{
					Id: &envID, Name: converter.String("Prod"), Rank: converter.Int(1),
					BadgeUrl: converter.String("https://vsrm.example/badge/5"),
				}},
			}, nil
		},
	)
	// The service stores no tag on create: they are written on their own route, which answers with the tags held.
	mockRelease.EXPECT().GetDefinitionTags(gomock.Any(), gomock.Any()).Return(&[]string{}, nil)
	var addedTags []string
	mockRelease.EXPECT().AddDefinitionTags(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args releaseapi.AddDefinitionTagsArgs) (*[]string, error) {
			addedTags = append(addedTags, *args.Tags...)
			return &[]string{"release", "nightly"}, nil
		},
	)
	r.client = &client.AggregatedClient{ReleaseClient: mockRelease}

	resp := resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	assert.ElementsMatch(t, []string{"nightly", "release"}, addedTags)

	// Sent: comment, disabled flag, wrapped properties.
	require.NotNil(t, sent)
	assert.Equal(t, "first save", converter.ToString(sent.Comment, ""))
	require.NotNil(t, sent.IsDisabled)
	assert.True(t, *sent.IsDisabled)
	require.NotNil(t, saved, "a definition to be disabled is saved once more")
	require.NotNil(t, saved.IsDisabled)
	assert.True(t, *saved.IsDisabled)
	require.NotNil(t, saved.Id)
	assert.Equal(t, 42, *saved.Id)
	require.NotNil(t, saved.Revision)
	assert.Equal(t, 1, *saved.Revision, "the save carries the revision the create returned")
	assert.Equal(t, map[string]interface{}{
		"owner": map[string]interface{}{"$type": "System.String", "$value": "team-a"},
	}, sent.Properties)

	var state releaseDefinitionModel
	require.False(t, resp.State.Get(ctx, &state).HasError())
	assert.Equal(t, "first save", state.Comment.ValueString())
	assert.True(t, state.IsDisabled.ValueBool())
	assert.Equal(t, map[string]attr.Value{"owner": types.StringValue("team-a")}, state.Properties.Elements())
	assert.ElementsMatch(t, []attr.Value{types.StringValue("nightly"), types.StringValue("release")}, state.Tags.Elements())
	assert.True(t, state.ForceDelete.ValueBool())
	assert.Equal(t, "restApi", state.Source.ValueString())
	assert.Equal(t, "2026-12-07T11:25:26.82Z", state.CreatedOn.ValueString())
	assert.Equal(t, "2026-12-07T11:25:26.82Z", state.ModifiedOn.ValueString())
	assert.False(t, state.IsDeleted.IsUnknown())
	assert.False(t, state.LastReleaseID.IsUnknown())
	assert.True(t, state.LastReleaseID.IsNull(), "a definition without releases has no last release")
	var createdBy struct {
		ID          types.String `tfsdk:"id"`
		DisplayName types.String `tfsdk:"display_name"`
		UniqueName  types.String `tfsdk:"unique_name"`
	}
	require.False(t, state.CreatedBy.As(ctx, &createdBy, basetypes.ObjectAsOptions{}).HasError())
	assert.Equal(t, "Ada", createdBy.DisplayName.ValueString())
	assert.Equal(t, "u1", createdBy.ID.ValueString())
	assert.True(t, state.ModifiedBy.IsNull())

	var stages []stageModel
	require.False(t, state.Stages.ElementsAs(ctx, &stages, false).HasError())
	assert.Equal(t, "https://vsrm.example/badge/5", stages[0].BadgeURL.ValueString())
	assert.True(t, resp.State.Raw.IsFullyKnown(), "Create must not leave an unknown value in state")
}

// TestReleaseDefinitionUpdate_metaAttributesSurviveStaleResponse: an update whose response still shows the old
// comment, flag and properties ends with the planned values, and a property the configuration no longer manages
// stays out of state.
func TestReleaseDefinitionUpdate_metaAttributesSurviveStaleResponse(t *testing.T) {
	ctx := context.Background()
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	r, schemaResp := releaseDefinitionMetaSchema(t)

	state := releaseDefinitionMetaImportedState(t, r, schemaResp)
	var prior releaseDefinitionModel
	require.False(t, state.Get(ctx, &prior).HasError())
	prior.Revision = types.Int64Value(1)
	require.False(t, state.Set(ctx, &prior).HasError())

	model := releaseDefinitionMetaPlanModel(t, "second save", map[string]string{"owner": "team-b"}, false, []string{"release", "stable"})
	model.ID = types.StringValue("42")
	plan := tfsdk.Plan{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
	require.False(t, plan.Set(ctx, &model).HasError())

	defID, rev, envID := 42, 2, 5
	mockRelease := azdosdkmocks.NewMockReleaseClient(ctrl)
	mockRelease.EXPECT().GetReleaseDefinition(gomock.Any(), gomock.Any()).Return(&releaseapi.ReleaseDefinition{Id: &defID, Revision: &rev}, nil)
	var sent *releaseapi.ReleaseDefinition
	mockRelease.EXPECT().UpdateReleaseDefinition(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args releaseapi.UpdateReleaseDefinitionArgs) (*releaseapi.ReleaseDefinition, error) {
			sent = args.ReleaseDefinition
			return &releaseapi.ReleaseDefinition{
				Id: &defID, Name: converter.String("def"), Revision: &rev,
				Comment: converter.String("first save"), IsDisabled: converter.Bool(true),
				Properties: map[string]interface{}{
					"owner":   map[string]interface{}{"$type": "System.String", "$value": "team-a"},
					"removed": map[string]interface{}{"$type": "System.String", "$value": "still-there"},
				},
				Environments: &[]releaseapi.ReleaseDefinitionEnvironment{{Id: &envID, Name: converter.String("Prod"), Rank: converter.Int(1)}},
			}, nil
		},
	)
	// The definition holds release and nightly: stable is added, nightly removed.
	mockRelease.EXPECT().GetDefinitionTags(gomock.Any(), gomock.Any()).Return(&[]string{"release", "nightly"}, nil)
	mockRelease.EXPECT().AddDefinitionTags(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args releaseapi.AddDefinitionTagsArgs) (*[]string, error) {
			assert.Equal(t, []string{"stable"}, *args.Tags)
			return &[]string{"release", "nightly", "stable"}, nil
		},
	)
	mockRelease.EXPECT().DeleteDefinitionTag(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args releaseapi.DeleteDefinitionTagArgs) (*[]string, error) {
			assert.Equal(t, "nightly", *args.Tag)
			return &[]string{"release", "stable"}, nil
		},
	)
	r.client = &client.AggregatedClient{ReleaseClient: mockRelease}

	resp := resource.UpdateResponse{State: state}
	r.Update(ctx, resource.UpdateRequest{Plan: plan, State: state}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	require.NotNil(t, sent)
	assert.Equal(t, "second save", converter.ToString(sent.Comment, ""))
	require.NotNil(t, sent.IsDisabled)
	assert.False(t, *sent.IsDisabled, "re-enabling must be sent, not omitted")

	var got releaseDefinitionModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, "second save", got.Comment.ValueString())
	assert.False(t, got.IsDisabled.ValueBool())
	assert.Equal(t, map[string]attr.Value{"owner": types.StringValue("team-b")}, got.Properties.Elements())
	assert.ElementsMatch(t, []attr.Value{types.StringValue("release"), types.StringValue("stable")}, got.Tags.Elements())
	assert.True(t, resp.State.Raw.IsFullyKnown(), "Update must not leave an unknown value in state")
}

// TestReleaseDefinitionFlattenMeta: what the service returns is mapped to the computed attributes; properties come
// back in full when the configuration manages none and are limited to the managed keys when it does.
func TestReleaseDefinitionFlattenMeta(t *testing.T) {
	ctx := context.Background()
	modified := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	lastRelease := 68
	source := releaseapi.ReleaseDefinitionSourceValues.UserInterface
	def := &releaseapi.ReleaseDefinition{
		Comment:     converter.String("saved by hand"),
		IsDisabled:  converter.Bool(true),
		IsDeleted:   converter.Bool(false),
		Source:      &source,
		ModifiedOn:  &azuredevops.Time{Time: modified},
		ModifiedBy:  &webapi.IdentityRef{Id: converter.String("u2"), DisplayName: converter.String("Grace")},
		LastRelease: &releaseapi.ReleaseReference{Id: &lastRelease},
		Properties: map[string]interface{}{
			"a": map[string]interface{}{"$type": "System.String", "$value": "1"},
			"b": map[string]interface{}{"$type": "System.Int32", "$value": float64(5)},
		},
	}

	t.Run("unmanaged properties come back in full", func(t *testing.T) {
		model := releaseDefinitionModel{Properties: types.MapUnknown(types.StringType)}
		diags := releaseDefinitionFlattenMeta(ctx, def, &model)
		require.False(t, diags.HasError(), "%s", diags)
		assert.Equal(t, "saved by hand", model.Comment.ValueString())
		assert.True(t, model.IsDisabled.ValueBool())
		assert.False(t, model.IsDeleted.ValueBool())
		assert.Equal(t, "userInterface", model.Source.ValueString())
		assert.Equal(t, "2026-12-08T09:00:00Z", model.ModifiedOn.ValueString())
		assert.True(t, model.CreatedOn.IsNull())
		assert.True(t, model.CreatedBy.IsNull())
		assert.Equal(t, int64(68), model.LastReleaseID.ValueInt64())
		assert.Equal(t, map[string]attr.Value{"a": types.StringValue("1"), "b": types.StringValue("5")}, model.Properties.Elements())
	})

	t.Run("managed properties limit the read-back", func(t *testing.T) {
		model := releaseDefinitionModel{Properties: types.MapValueMust(types.StringType, map[string]attr.Value{"a": types.StringValue("0")})}
		diags := releaseDefinitionFlattenMeta(ctx, def, &model)
		require.False(t, diags.HasError(), "%s", diags)
		assert.Equal(t, map[string]attr.Value{"a": types.StringValue("1")}, model.Properties.Elements())
	})

	t.Run("an empty service answer is empty or null", func(t *testing.T) {
		model := releaseDefinitionModel{Properties: types.MapNull(types.StringType)}
		diags := releaseDefinitionFlattenMeta(ctx, &releaseapi.ReleaseDefinition{}, &model)
		require.False(t, diags.HasError(), "%s", diags)
		assert.True(t, model.Comment.IsNull())
		assert.False(t, model.IsDisabled.ValueBool())
		assert.True(t, model.LastReleaseID.IsNull())
		assert.True(t, model.Source.IsNull())
		assert.Empty(t, model.Properties.Elements())
	})
}

// TestReleaseDefinitionProjectSettingsStatus_rejectsTrue: the service has no option to publish deployment status
// to the project settings page, so true can never take effect and is rejected; false stays accepted.
func TestReleaseDefinitionProjectSettingsStatus_rejectsTrue(t *testing.T) {
	ctx := context.Background()
	_, schemaResp := releaseDefinitionMetaSchema(t)

	stages, ok := schemaResp.Schema.Attributes["stages"].(schema.ListNestedAttribute)
	require.True(t, ok)
	options, ok := stages.NestedObject.Attributes["environment_options"].(schema.ListNestedAttribute)
	require.True(t, ok)
	status, ok := options.NestedObject.Attributes["publish_deployment_status_to_devops_project_settings"].(schema.BoolAttribute)
	require.True(t, ok)
	assert.NotEmpty(t, status.DeprecationMessage, "the attribute is deprecated")
	// The validators are the ones wired into the schema attribute.
	validators := status.Validators
	require.Len(t, validators, 1)

	for name, tc := range map[string]struct {
		value     types.Bool
		wantError bool
	}{
		"true rejected":  {types.BoolValue(true), true},
		"false accepted": {types.BoolValue(false), false},
		"null accepted":  {types.BoolNull(), false},
		"unknown":        {types.BoolUnknown(), false},
	} {
		t.Run(name, func(t *testing.T) {
			resp := validator.BoolResponse{}
			validators[0].ValidateBool(ctx, validator.BoolRequest{ConfigValue: tc.value}, &resp)
			assert.Equal(t, tc.wantError, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
		})
	}
}

// TestReleaseDefinitionSchema_metaAttributes: the new top-level attributes are present with the intended
// shape (writable and computed), and the attributes that exist already are untouched.
func TestReleaseDefinitionSchema_metaAttributes(t *testing.T) {
	_, schemaResp := releaseDefinitionMetaSchema(t)
	attrs := schemaResp.Schema.Attributes
	for _, name := range []string{"comment", "is_disabled", "force_delete", "properties"} {
		a, ok := attrs[name]
		require.True(t, ok, name)
		assert.True(t, a.IsOptional(), "%s is writable", name)
	}
	for _, name := range []string{"created_by", "created_on", "modified_by", "modified_on", "is_deleted", "last_release_id", "source"} {
		a, ok := attrs[name]
		require.True(t, ok, name)
		assert.True(t, a.IsComputed() && !a.IsOptional(), "%s is computed only", name)
	}
	for _, name := range []string{"id", "name", "project_id", "path", "description", "release_name_format", "tags", "revision", "stages", "variables", "variable_groups", "artifact", "triggers"} {
		_, ok := attrs[name]
		assert.True(t, ok, "%s kept", name)
	}
}

// TestReleaseDefinitionRead_tagsComeFromTheTagRoute: the definition never carries its tags, so a read takes them from the tag
// route: a tag added outside Terraform shows up, and the tags the state held are not kept when the service has none.
func TestReleaseDefinitionRead_tagsComeFromTheTagRoute(t *testing.T) {
	ctx := context.Background()
	r, schemaResp := releaseDefinitionMetaSchema(t)

	for name, tc := range map[string]struct {
		prior []string
		held  []string
	}{
		"added outside":      {prior: []string{"stable"}, held: []string{"stable", "hotfix"}},
		"none held":          {prior: []string{"stable"}, held: []string{}},
		"imported, no prior": {prior: nil, held: []string{"stable"}},
	} {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()
			defID, rev := 42, 3
			mockRelease := azdosdkmocks.NewMockReleaseClient(ctrl)
			mockRelease.EXPECT().GetReleaseDefinition(gomock.Any(), gomock.Any()).Return(
				&releaseapi.ReleaseDefinition{Id: &defID, Name: converter.String("def"), Revision: &rev, Tags: &[]string{}}, nil,
			)
			mockRelease.EXPECT().GetDefinitionTags(gomock.Any(), gomock.Any()).Return(&tc.held, nil)
			r.client = &client.AggregatedClient{ReleaseClient: mockRelease}

			state := releaseDefinitionMetaImportedState(t, r, schemaResp)
			var model releaseDefinitionModel
			require.False(t, state.Get(ctx, &model).HasError())
			if tc.prior != nil {
				prior, d := releaseDefinitionTagSet(tc.prior)
				require.False(t, d.HasError())
				model.Tags = prior
				require.False(t, state.Set(ctx, &model).HasError())
			}

			resp := resource.ReadResponse{State: state}
			r.Read(ctx, resource.ReadRequest{State: state}, &resp)
			require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
			var got releaseDefinitionModel
			require.False(t, resp.State.Get(ctx, &got).HasError())
			want := make([]attr.Value, 0, len(tc.held))
			for _, tag := range tc.held {
				want = append(want, types.StringValue(tag))
			}
			assert.ElementsMatch(t, want, got.Tags.Elements())
			assert.False(t, got.Tags.IsNull())
		})
	}

	t.Run("a failing tag read is an error", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		defID := 42
		mockRelease := azdosdkmocks.NewMockReleaseClient(ctrl)
		mockRelease.EXPECT().GetReleaseDefinition(gomock.Any(), gomock.Any()).Return(&releaseapi.ReleaseDefinition{Id: &defID, Name: converter.String("def")}, nil)
		mockRelease.EXPECT().GetDefinitionTags(gomock.Any(), gomock.Any()).Return(nil, assert.AnError)
		r.client = &client.AggregatedClient{ReleaseClient: mockRelease}
		state := releaseDefinitionMetaImportedState(t, r, schemaResp)
		resp := resource.ReadResponse{State: state}
		r.Read(ctx, resource.ReadRequest{State: state}, &resp)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

// TestReleaseDefinitionApplyTags: the configured tags are added and the others removed; a tag list the configuration does
// not manage is left alone; a stale read of the current tags costs redundant calls only.
func TestReleaseDefinitionApplyTags(t *testing.T) {
	ctx := context.Background()
	tagSet := func(tags ...string) types.Set {
		set, d := releaseDefinitionTagSet(tags)
		require.False(t, d.HasError())
		return set
	}

	t.Run("unmanaged tags are left alone", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mockRelease := azdosdkmocks.NewMockReleaseClient(ctrl)
		mockRelease.EXPECT().GetDefinitionTags(gomock.Any(), gomock.Any()).Return(&[]string{"x"}, nil).Times(2)
		for _, configured := range []types.Set{types.SetNull(types.StringType), types.SetUnknown(types.StringType)} {
			got, err := releaseDefinitionApplyTags(ctx, mockRelease, releaseDefinitionMetaProjectID, 42, configured)
			require.NoError(t, err)
			assert.Equal(t, []string{"x"}, got)
		}
	})

	t.Run("nothing to change makes no write", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mockRelease := azdosdkmocks.NewMockReleaseClient(ctrl)
		mockRelease.EXPECT().GetDefinitionTags(gomock.Any(), gomock.Any()).Return(&[]string{"a", "b"}, nil)
		got, err := releaseDefinitionApplyTags(ctx, mockRelease, releaseDefinitionMetaProjectID, 42, tagSet("b", "a"))
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{"a", "b"}, got)
	})

	t.Run("an empty configuration removes every tag", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mockRelease := azdosdkmocks.NewMockReleaseClient(ctrl)
		mockRelease.EXPECT().GetDefinitionTags(gomock.Any(), gomock.Any()).Return(&[]string{"a", "b"}, nil)
		removed := map[string]bool{}
		mockRelease.EXPECT().DeleteDefinitionTag(gomock.Any(), gomock.Any()).Times(2).DoAndReturn(
			func(_ context.Context, args releaseapi.DeleteDefinitionTagArgs) (*[]string, error) {
				removed[*args.Tag] = true
				if len(removed) == 2 {
					return &[]string{}, nil
				}
				return &[]string{"b"}, nil
			},
		)
		got, err := releaseDefinitionApplyTags(ctx, mockRelease, releaseDefinitionMetaProjectID, 42, tagSet())
		require.NoError(t, err)
		assert.Empty(t, got)
		assert.Equal(t, map[string]bool{"a": true, "b": true}, removed)
	})

	t.Run("a write error is returned", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mockRelease := azdosdkmocks.NewMockReleaseClient(ctrl)
		mockRelease.EXPECT().GetDefinitionTags(gomock.Any(), gomock.Any()).Return(&[]string{}, nil)
		mockRelease.EXPECT().AddDefinitionTags(gomock.Any(), gomock.Any()).Return(nil, assert.AnError)
		_, err := releaseDefinitionApplyTags(ctx, mockRelease, releaseDefinitionMetaProjectID, 42, tagSet("a"))
		require.Error(t, err)
		assert.ErrorIs(t, err, assert.AnError)
	})
}

// TestReleaseDefinitionCreate_failedFollowUpKeepsTheDefinitionInState: when the definition was created but a follow-up write
// fails, the definition stays in state (Terraform taints it) rather than being orphaned on the service.
func TestReleaseDefinitionCreate_failedFollowUpKeepsTheDefinitionInState(t *testing.T) {
	ctx := context.Background()
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	r, schemaResp := releaseDefinitionMetaSchema(t)

	model := releaseDefinitionMetaPlanModel(t, "", nil, true, nil)
	plan := tfsdk.Plan{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
	require.False(t, plan.Set(ctx, &model).HasError())

	defID, rev, envID := 42, 1, 5
	mockRelease := azdosdkmocks.NewMockReleaseClient(ctrl)
	mockRelease.EXPECT().CreateReleaseDefinition(gomock.Any(), gomock.Any()).Return(&releaseapi.ReleaseDefinition{
		Id: &defID, Name: converter.String("def"), Revision: &rev,
		Environments: &[]releaseapi.ReleaseDefinitionEnvironment{{Id: &envID, Name: converter.String("Prod"), Rank: converter.Int(1)}},
	}, nil)
	mockRelease.EXPECT().UpdateReleaseDefinition(gomock.Any(), gomock.Any()).Return(nil, assert.AnError)
	r.client = &client.AggregatedClient{ReleaseClient: mockRelease}

	resp := resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "the created definition is recorded")
	var got releaseDefinitionModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, "42", got.ID.ValueString())
	assert.True(t, resp.State.Raw.IsFullyKnown())
}

// TestReleaseDefinitionSchema_commentRejectsEmpty: the service reads an empty comment back as none, so an empty
// configured comment could never match and is rejected.
func TestReleaseDefinitionSchema_commentRejectsEmpty(t *testing.T) {
	ctx := context.Background()
	_, schemaResp := releaseDefinitionMetaSchema(t)
	comment, ok := schemaResp.Schema.Attributes["comment"].(schema.StringAttribute)
	require.True(t, ok)
	require.NotEmpty(t, comment.Validators)
	for value, wantError := range map[string]bool{"": true, "retired": false} {
		resp := validator.StringResponse{}
		for _, v := range comment.Validators {
			v.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(value)}, &resp)
		}
		assert.Equal(t, wantError, resp.Diagnostics.HasError(), "comment %q", value)
	}
}
