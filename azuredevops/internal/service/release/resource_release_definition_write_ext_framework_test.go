//go:build all || resource_release_definition

package release

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// releaseDefinitionUnknownOf returns an unknown value of the given attribute type.
func releaseDefinitionUnknownOf(t *testing.T, typ attr.Type) attr.Value {
	t.Helper()
	v, err := typ.ValueFromTerraform(context.Background(), tftypes.NewValue(typ.TerraformType(context.Background()), tftypes.UnknownValue))
	require.NoError(t, err)
	return v
}

// releaseDefinitionObjectWith builds an object of the given type whose attributes are all unknown
// except the overrides.
func releaseDefinitionObjectWith(t *testing.T, attrTypes map[string]attr.Type, overrides map[string]attr.Value) types.Object {
	t.Helper()
	values := make(map[string]attr.Value, len(attrTypes))
	for name, typ := range attrTypes {
		values[name] = releaseDefinitionUnknownOf(t, typ)
	}
	for name, v := range overrides {
		values[name] = v
	}
	return types.ObjectValueMust(attrTypes, values)
}

// TestReleaseDefinitionCreate_keepsPlannedValuesOnStaleResponse: the service is eventually
// consistent after a write, so the write response may not yet carry what was just sent. The
// attributes added for phase reference names, image ids, per-artifact download control and
// parallel continue-on-error must come out of Create as planned, and the attributes the service
// assigns (here: absent from the stale response) must end up known, never "unknown after apply".
func TestReleaseDefinitionCreate_keepsPlannedValuesOnStaleResponse(t *testing.T) {
	ctx := context.Background()
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	// Plan: one stage, one agent phase with the new attributes configured.
	download := releaseDefinitionDownloadInputsObject(map[string]attr.Value{
		"alias":                  types.StringValue("_build"),
		"artifact_download_mode": types.StringValue("Skip"),
		"artifact_items":         releaseDefinitionUnknownOf(t, types.ListType{ElemType: types.StringType}),
		"artifact_type":          types.StringUnknown(),
	})
	deploymentInput := releaseDefinitionObjectWith(t, deploymentInputAttrTypes, map[string]attr.Value{
		"queue_id":                 types.Int64Value(7),
		"condition":                types.StringValue("succeeded()"),
		"image_id":                 types.Int64Value(123),
		"artifacts_download_input": download,
		"parallel_execution": types.ListValueMust(types.ObjectType{AttrTypes: parallelExecutionAttrTypes}, []attr.Value{
			types.ObjectValueMust(parallelExecutionAttrTypes, map[string]attr.Value{
				"type":                 types.StringValue("multiConfiguration"),
				"max_number_of_agents": types.Int64Value(2),
				"multipliers":          releaseDefinitionStringList("Configuration"),
				"continue_on_error":    types.BoolValue(true),
			}),
		}),
	})
	phase := releaseDefinitionObjectWith(t, deployPhaseAttrTypes, map[string]attr.Value{
		"name":             types.StringValue("Agent job"),
		"rank":             types.Int64Value(1),
		"phase_type":       types.StringValue(releaseDefinitionPhaseTypeAgent),
		"ref_name":         types.StringValue("myphase"),
		"deployment_input": types.ListValueMust(types.ObjectType{AttrTypes: deploymentInputAttrTypes}, []attr.Value{deploymentInput}),
	})
	stage := releaseDefinitionObjectWith(t, stageAttrTypes, map[string]attr.Value{
		"name":         types.StringValue("Prod"),
		"rank":         types.Int64Value(1),
		"deploy_phase": types.ListValueMust(types.ObjectType{AttrTypes: deployPhaseAttrTypes}, []attr.Value{phase}),
	})
	model := releaseDefinitionModel{
		ID:                types.StringUnknown(),
		Name:              types.StringValue("def"),
		ProjectID:         types.StringValue("00000000-0000-0000-0000-000000000001"),
		Path:              types.StringValue(`\`),
		Description:       types.StringValue(""),
		ReleaseNameFormat: types.StringValue("Release-$(rev:r)"),
		Tags:              types.SetUnknown(types.StringType),
		Revision:          types.Int64Unknown(),
		Stages:            types.ListValueMust(types.ObjectType{AttrTypes: stageAttrTypes}, []attr.Value{stage}),
		Variables:         types.MapUnknown(types.ObjectType{AttrTypes: variableValueAttrTypes}),
		VariableGroups:    types.ListUnknown(types.Int64Type),
		Artifact:          types.ListUnknown(types.ObjectType{AttrTypes: artifactAttrTypes}),
		Triggers:          types.ListUnknown(types.ObjectType{AttrTypes: triggerAttrTypes}),
		Properties:        types.MapUnknown(types.StringType),
		CreatedBy:         types.ObjectUnknown(releaseDefinitionIdentityAttrTypes),
		ModifiedBy:        types.ObjectUnknown(releaseDefinitionIdentityAttrTypes),
		Comment:           types.StringNull(),
		IsDisabled:        types.BoolValue(false),
		ForceDelete:       types.BoolNull(),
		CreatedOn:         types.StringUnknown(),
		ModifiedOn:        types.StringUnknown(),
		IsDeleted:         types.BoolUnknown(),
		LastReleaseID:     types.Int64Unknown(),
		Source:            types.StringUnknown(),
	}

	r := &releaseDefinitionFrameworkResource{}
	schemaResp := resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%s", schemaResp.Diagnostics)
	require.False(t, schemaResp.Schema.ValidateImplementation(ctx).HasError(), "schema implementation must validate")

	plan := tfsdk.Plan{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
	require.False(t, plan.Set(ctx, &model).HasError())

	// The write response is stale: the phase comes back without the attributes just written.
	defID, rev := 99, 1
	envID := 5
	stalePhases := []interface{}{map[string]interface{}{
		"name": "Agent job", "rank": float64(1), "phaseType": releaseDefinitionPhaseTypeAgent,
		"deploymentInput": map[string]interface{}{"queueId": float64(7), "condition": "succeeded()"},
	}}
	mockRelease := azdosdkmocks.NewMockReleaseClient(ctrl)
	var sent *releaseapi.ReleaseDefinition
	mockRelease.EXPECT().CreateReleaseDefinition(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args releaseapi.CreateReleaseDefinitionArgs) (*releaseapi.ReleaseDefinition, error) {
			sent = args.ReleaseDefinition
			return &releaseapi.ReleaseDefinition{
				Id: &defID, Name: converter.String("def"), Revision: &rev,
				Environments: &[]releaseapi.ReleaseDefinitionEnvironment{{
					Id: &envID, Name: converter.String("Prod"), Rank: converter.Int(1), DeployPhases: &stalePhases,
				}},
			}, nil
		},
	)
	mockRelease.EXPECT().GetDefinitionTags(gomock.Any(), gomock.Any()).Return(&[]string{}, nil)
	r.client = &client.AggregatedClient{ReleaseClient: mockRelease, Ctx: ctx}

	resp := resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	// What was sent carries the new attributes.
	require.NotNil(t, sent)
	sentPhase := (*(*sent.Environments)[0].DeployPhases)[0].(map[string]interface{})
	assert.Equal(t, "myphase", sentPhase["refName"])
	sentInput := sentPhase["deploymentInput"].(map[string]interface{})
	assert.Equal(t, 123, sentInput["imageId"])
	assert.Equal(t, map[string]interface{}{"downloadInputs": []interface{}{
		map[string]interface{}{"alias": "_build", "artifactDownloadMode": "Skip"},
	}}, sentInput["artifactsDownloadInput"])
	assert.Equal(t, true, sentInput["parallelExecution"].(map[string]interface{})["continueOnError"])

	// The state keeps what was planned, whatever the stale response said, and is fully known.
	var state releaseDefinitionModel
	require.False(t, resp.State.Get(ctx, &state).HasError())
	var stages []stageModel
	require.False(t, state.Stages.ElementsAs(ctx, &stages, false).HasError())
	var phases []deployPhaseModel
	require.False(t, stages[0].DeployPhase.ElementsAs(ctx, &phases, false).HasError())
	assert.Equal(t, "myphase", phases[0].RefName.ValueString())
	var inputs []deploymentInputModel
	require.False(t, phases[0].DeploymentInput.ElementsAs(ctx, &inputs, false).HasError())
	assert.Equal(t, int64(123), inputs[0].ImageID.ValueInt64())
	assert.False(t, inputs[0].ArtifactsDownloadInput.IsUnknown())
	var pe []parallelExecutionModel
	require.False(t, inputs[0].ParallelExecution.ElementsAs(ctx, &pe, false).HasError())
	assert.True(t, pe[0].ContinueOnError.ValueBool())
	assert.True(t, resp.State.Raw.IsFullyKnown(), "Create must not leave an unknown value in state")
}
