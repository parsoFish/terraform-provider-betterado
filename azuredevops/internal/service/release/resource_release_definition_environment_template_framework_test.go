//go:build all || resource_release_definition_environment_template

package release

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func releaseEnvTemplateTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	(&releaseEnvTemplateResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	return resp
}

// releaseEnvTemplateTestEnvironment is a known stage object, as a flatten of an
// API stage produces it.
func releaseEnvTemplateTestEnvironment(t *testing.T, name string) types.Object {
	t.Helper()
	rank := 1
	stages, diags := flattenStagesFramework(context.Background(),
		[]releaseapi.ReleaseDefinitionEnvironment{{Name: &name, Rank: &rank}}, types.ListNull(releaseEnvTemplateEnvironmentType()), releaseEnvTemplateFlattenVariables)
	require.False(t, diags.HasError(), "%s", diags)
	env, diags := releaseEnvTemplateEnvironmentFromList(stages)
	require.False(t, diags.HasError(), "%s", diags)
	return env
}

func releaseEnvTemplateTestPlan(t *testing.T, model releaseEnvTemplateModel) tfsdk.Plan {
	t.Helper()
	plan := tfsdk.Plan{Schema: releaseEnvTemplateTestSchema(t).Schema}
	require.False(t, plan.Set(context.Background(), &model).HasError())
	return plan
}

func releaseEnvTemplateTestState(t *testing.T, model *releaseEnvTemplateModel) tfsdk.State {
	t.Helper()
	sch := releaseEnvTemplateTestSchema(t).Schema
	state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
	if model != nil {
		require.False(t, state.Set(context.Background(), model).HasError())
	}
	return state
}

// releaseEnvTemplateWithAgentPhase returns env with one configured deploy phase
// whose server-defaulted deployment_input is still unknown, as in a create plan.
func releaseEnvTemplateWithAgentPhase(t *testing.T, env types.Object) types.Object {
	t.Helper()
	phase := types.ObjectValueMust(deployPhaseAttrTypes, map[string]attr.Value{
		"name":             types.StringValue("Agent job"),
		"rank":             types.Int64Value(1),
		"phase_type":       types.StringValue("agentBasedDeployment"),
		"ref_name":         types.StringUnknown(),
		"deployment_input": types.ListUnknown(types.ObjectType{AttrTypes: deploymentInputAttrTypes}),
		"workflow_task":    types.ListValueMust(types.ObjectType{AttrTypes: workflowTaskAttrTypes}, nil),
	})
	attrs := env.Attributes()
	attrs["deploy_phase"] = types.ListValueMust(types.ObjectType{AttrTypes: deployPhaseAttrTypes}, []attr.Value{phase})
	return types.ObjectValueMust(stageAttrTypes, attrs)
}

// releaseEnvTemplateCreatePlan is the plan of a new template: configured values
// known, server-assigned ones unknown.
func releaseEnvTemplateCreatePlan(t *testing.T, name string) releaseEnvTemplateModel {
	return releaseEnvTemplateModel{
		ID:          types.StringUnknown(),
		ProjectID:   types.StringValue("proj-1"),
		Name:        types.StringValue(name),
		Description: types.StringValue("a description"),
		Category:    types.StringUnknown(),
		IconTaskID:  types.StringUnknown(),
		IconURI:     types.StringUnknown(),
		CanDelete:   types.BoolUnknown(),
		IsDeleted:   types.BoolUnknown(),
		Environment: releaseEnvTemplateWithAgentPhase(t, releaseEnvTemplateTestEnvironment(t, "")),
	}
}

func TestReleaseEnvTemplate_SchemaReusesTheStageSchema(t *testing.T) {
	resp := releaseEnvTemplateTestSchema(t)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())

	var stage resource.SchemaResponse
	(&releaseDefinitionFrameworkResource{}).Schema(context.Background(), resource.SchemaRequest{}, &stage)
	envAttrs := releaseEnvTemplateStageAttributes(context.Background())
	for _, want := range []string{"name", "rank", "deploy_phase", "pre_deploy_approval", "post_deploy_approval", "retention_policy", "environment_options"} {
		assert.Contains(t, envAttrs, want)
	}
	// The object type the template state uses is the stage object type.
	envType := resp.Schema.Attributes["environment"].GetType()
	assert.True(t, envType.Equal(releaseEnvTemplateEnvironmentType()), "environment type %s differs from the stage type", envType)
}

func releaseEnvTemplateFastSettle(t *testing.T, timeout time.Duration) {
	t.Helper()
	prevTimeout, prevInterval := releaseEnvTemplateSettleTimeout, releaseEnvTemplateSettleInterval
	releaseEnvTemplateSettleTimeout, releaseEnvTemplateSettleInterval = timeout, time.Millisecond
	t.Cleanup(func() { releaseEnvTemplateSettleTimeout, releaseEnvTemplateSettleInterval = prevTimeout, prevInterval })
}

// releaseEnvTemplateStored is the template as the service stores it: the stage
// gains server defaults the POST response does not show.
func releaseEnvTemplateStored(posted *releaseapi.ReleaseDefinitionEnvironmentTemplate) *releaseapi.ReleaseDefinitionEnvironmentTemplate {
	stored := *posted
	env := *posted.Environment
	env.Owner = nil
	phase := map[string]interface{}{
		"name": "Agent job", "rank": float64(1), "phaseType": "agentBasedDeployment",
		"deploymentInput": map[string]interface{}{"queueId": float64(1917), "agentSpecification": map[string]interface{}{"identifier": "windows-2025"}},
	}
	env.DeployPhases = &[]interface{}{phase}
	stored.Environment = &env
	return &stored
}

func TestReleaseEnvTemplate_CreateTakesServerDefaultsFromTheStoredTemplate(t *testing.T) {
	releaseEnvTemplateFastSettle(t, 2*time.Second)
	id := uuid.New()
	var posted *releaseapi.ReleaseDefinitionEnvironmentTemplate
	fake := &releaseEnvTemplateFake{}
	fake.put = func(in *releaseapi.ReleaseDefinitionEnvironmentTemplate) (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
		posted = releaseEnvTemplateServerReply(id, in)
		return posted, nil
	}
	fake.get = func() (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
		switch fake.getCalls {
		case 1:
			return nil, releaseEnvTemplateNotFound() // not visible yet
		case 2:
			stale := releaseEnvTemplateStored(posted)
			stale.Name = converter.String("an older name") // visible, not yet as written
			return stale, nil
		}
		return releaseEnvTemplateStored(posted), nil
	}
	r := releaseEnvTemplateTestResource(fake)

	req := resource.CreateRequest{Plan: releaseEnvTemplateTestPlan(t, releaseEnvTemplateCreatePlan(t, "tpl-one"))}
	resp := resource.CreateResponse{State: releaseEnvTemplateTestState(t, nil)}
	r.Create(context.Background(), req, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	require.Len(t, fake.puts, 1)
	sent := fake.puts[0]
	assert.Nil(t, sent.Id, "a create must not send an id")
	assert.Equal(t, "tpl-one", *sent.Name)
	assert.Equal(t, "a description", *sent.Description)
	assert.Nil(t, sent.Category, "the service sets the category itself")
	assert.Nil(t, sent.IconTaskId, "the service sets the icon task itself")
	require.NotNil(t, sent.Environment)
	assert.Equal(t, 3, fake.getCalls, "the template is read back until it shows as written")

	var got releaseEnvTemplateModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, id.String(), got.ID.ValueString())
	assert.Equal(t, "tpl-one", got.Name.ValueString())
	assert.Equal(t, "497d490f-eea7-4f2b-ab94-48d9c1acdcb1", got.IconTaskID.ValueString())
	assert.Equal(t, "https://example.invalid/icon.png", got.IconURI.ValueString())
	assert.True(t, got.CanDelete.ValueBool())
	assert.False(t, got.IsDeleted.ValueBool())
	assert.True(t, resp.State.Raw.IsFullyKnown(), "state must hold no unknown value")

	// The stage's defaults come from the stored template, not the POST response.
	var env stageModel
	require.False(t, got.Environment.As(context.Background(), &env, basetypes.ObjectAsOptions{}).HasError())
	var phases []deployPhaseModel
	require.False(t, env.DeployPhase.ElementsAs(context.Background(), &phases, false).HasError())
	require.Len(t, phases, 1)
	var inputs []deploymentInputModel
	require.False(t, phases[0].DeploymentInput.ElementsAs(context.Background(), &inputs, false).HasError())
	require.Len(t, inputs, 1)
	assert.Equal(t, int64(1917), inputs[0].QueueID.ValueInt64())
}

func TestReleaseEnvTemplate_CreateKeepsTheResourceAndReportsWhenTheTemplateNeverSettles(t *testing.T) {
	releaseEnvTemplateFastSettle(t, 50*time.Millisecond)
	id := uuid.New()
	fake := &releaseEnvTemplateFake{
		put: func(in *releaseapi.ReleaseDefinitionEnvironmentTemplate) (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
			return releaseEnvTemplateServerReply(id, in), nil
		},
		get: func() (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
			return nil, releaseEnvTemplateNotFound()
		},
	}
	r := releaseEnvTemplateTestResource(fake)

	req := resource.CreateRequest{Plan: releaseEnvTemplateTestPlan(t, releaseEnvTemplateCreatePlan(t, "tpl-never"))}
	resp := resource.CreateResponse{State: releaseEnvTemplateTestState(t, nil)}
	r.Create(context.Background(), req, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
	assert.False(t, resp.State.Raw.IsNull(), "the created template must stay in state (tainted), not be orphaned")
	var got releaseEnvTemplateModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, id.String(), got.ID.ValueString())
}

func TestReleaseEnvTemplate_CreateFailsOnAReadErrorOtherThanNotFound(t *testing.T) {
	releaseEnvTemplateFastSettle(t, time.Second)
	id := uuid.New()
	fake := &releaseEnvTemplateFake{
		put: func(in *releaseapi.ReleaseDefinitionEnvironmentTemplate) (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
			return releaseEnvTemplateServerReply(id, in), nil
		},
		get: func() (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
			return nil, errors.New("read failed")
		},
	}
	r := releaseEnvTemplateTestResource(fake)
	req := resource.CreateRequest{Plan: releaseEnvTemplateTestPlan(t, releaseEnvTemplateCreatePlan(t, "tpl-readerr"))}
	resp := resource.CreateResponse{State: releaseEnvTemplateTestState(t, nil)}
	r.Create(context.Background(), req, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "read failed")
	assert.Equal(t, 1, fake.getCalls, "an error other than 404 stops the polling")
}

func TestReleaseEnvTemplate_CreateRejectsAResponseWithoutAnID(t *testing.T) {
	fake := &releaseEnvTemplateFake{
		put: func(in *releaseapi.ReleaseDefinitionEnvironmentTemplate) (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
			return in, nil
		},
	}
	r := releaseEnvTemplateTestResource(fake)
	req := resource.CreateRequest{Plan: releaseEnvTemplateTestPlan(t, releaseEnvTemplateCreatePlan(t, "tpl-noid"))}
	resp := resource.CreateResponse{State: releaseEnvTemplateTestState(t, nil)}
	r.Create(context.Background(), req, &resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestReleaseEnvTemplate_CreateSurfacesTheServiceError(t *testing.T) {
	fake := &releaseEnvTemplateFake{
		put: func(*releaseapi.ReleaseDefinitionEnvironmentTemplate) (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
			return nil, errors.New("boom")
		},
	}
	r := releaseEnvTemplateTestResource(fake)
	req := resource.CreateRequest{Plan: releaseEnvTemplateTestPlan(t, releaseEnvTemplateCreatePlan(t, "tpl-err"))}
	resp := resource.CreateResponse{State: releaseEnvTemplateTestState(t, nil)}
	r.Create(context.Background(), req, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

// releaseEnvTemplatePriorState is the state of an existing template.
func releaseEnvTemplatePriorState(t *testing.T) releaseEnvTemplateModel {
	prior := releaseEnvTemplateCreatePlan(t, "tpl-old")
	prior.ID = types.StringValue(uuid.NewString())
	prior.Category = types.StringValue("Custom")
	prior.IconTaskID = types.StringValue("00000000-0000-0000-0000-000000000000")
	prior.IconURI = types.StringValue("")
	prior.CanDelete = types.BoolValue(true)
	prior.IsDeleted = types.BoolValue(false)
	return prior
}

func releaseEnvTemplateModifyPlan(t *testing.T, state, plan releaseEnvTemplateModel) resource.ModifyPlanResponse {
	t.Helper()
	r := releaseEnvTemplateTestResource(&releaseEnvTemplateFake{})
	planValue := releaseEnvTemplateTestPlan(t, plan)
	resp := resource.ModifyPlanResponse{Plan: planValue}
	r.ModifyPlan(context.Background(), resource.ModifyPlanRequest{
		Plan:  planValue,
		State: releaseEnvTemplateTestState(t, &state),
	}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	return resp
}

func TestReleaseEnvTemplate_ModifyPlanSnapsAComputedOnlyDiffBackToState(t *testing.T) {
	state := releaseEnvTemplatePriorState(t)
	plan := state
	plan.ID, plan.IconURI, plan.CanDelete = types.StringUnknown(), types.StringUnknown(), types.BoolUnknown()

	resp := releaseEnvTemplateModifyPlan(t, state, plan)
	assert.Empty(t, resp.RequiresReplace)
	assert.True(t, resp.Plan.Raw.Equal(releaseEnvTemplateTestState(t, &state).Raw), "a plan with only computed unknowns must equal prior state")
}

func TestReleaseEnvTemplate_ModifyPlanReplacesOnAnyRealChange(t *testing.T) {
	state := releaseEnvTemplatePriorState(t)

	renamed := state
	renamed.Name = types.StringValue("tpl-new")
	renamed.ID = types.StringUnknown()
	resp := releaseEnvTemplateModifyPlan(t, state, renamed)
	assert.Equal(t, path.Paths{path.Root("name")}, resp.RequiresReplace)

	described := state
	described.Description = types.StringValue("changed")
	resp = releaseEnvTemplateModifyPlan(t, state, described)
	assert.Equal(t, path.Paths{path.Root("description")}, resp.RequiresReplace)

	retained := state
	rank := 1
	days := 45
	envName := ""
	stages, diags := flattenStagesFramework(context.Background(), []releaseapi.ReleaseDefinitionEnvironment{{
		Name: &envName, Rank: &rank, RetentionPolicy: &releaseapi.EnvironmentRetentionPolicy{DaysToKeep: &days},
	}}, types.ListNull(releaseEnvTemplateEnvironmentType()), releaseEnvTemplateFlattenVariables)
	require.False(t, diags.HasError())
	env, diags := releaseEnvTemplateEnvironmentFromList(stages)
	require.False(t, diags.HasError())
	retained.Environment = env
	resp = releaseEnvTemplateModifyPlan(t, state, retained)
	assert.Equal(t, path.Paths{path.Root("environment")}, resp.RequiresReplace)
}

func TestReleaseEnvTemplate_UpdateIsRefused(t *testing.T) {
	r := releaseEnvTemplateTestResource(&releaseEnvTemplateFake{})
	resp := resource.UpdateResponse{}
	r.Update(context.Background(), resource.UpdateRequest{}, &resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestReleaseEnvTemplate_ReadDropsAMissingOrDeletedTemplate(t *testing.T) {
	id := uuid.New()
	state := releaseEnvTemplateCreatePlan(t, "tpl-gone")
	state.ID = types.StringValue(id.String())
	state.IconTaskID = types.StringValue("")
	state.IconURI = types.StringValue("")
	state.CanDelete = types.BoolValue(true)
	state.IsDeleted = types.BoolValue(false)

	cases := map[string]func() (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error){
		"404": func() (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
			return nil, releaseEnvTemplateNotFound()
		},
		"soft-deleted": func() (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
			return &releaseapi.ReleaseDefinitionEnvironmentTemplate{Id: &id, Name: converter.String("tpl-gone"), IsDeleted: converter.Bool(true)}, nil
		},
	}
	for name, get := range cases {
		t.Run(name, func(t *testing.T) {
			r := releaseEnvTemplateTestResource(&releaseEnvTemplateFake{get: get})
			st := releaseEnvTemplateTestState(t, &state)
			resp := resource.ReadResponse{State: st}
			r.Read(context.Background(), resource.ReadRequest{State: st}, &resp)
			require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
			assert.True(t, resp.State.Raw.IsNull(), "the template must be removed from state")
		})
	}
}

func TestReleaseEnvTemplate_ReadReturnsOtherErrors(t *testing.T) {
	id := uuid.New()
	state := releaseEnvTemplateCreatePlan(t, "tpl-err")
	state.ID = types.StringValue(id.String())
	state.IconTaskID, state.IconURI = types.StringValue(""), types.StringValue("")
	state.CanDelete, state.IsDeleted = types.BoolValue(true), types.BoolValue(false)

	status := http.StatusInternalServerError
	r := releaseEnvTemplateTestResource(&releaseEnvTemplateFake{get: func() (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
		return nil, azuredevops.WrappedError{StatusCode: &status, Message: converter.String("server error")}
	}})
	st := releaseEnvTemplateTestState(t, &state)
	resp := resource.ReadResponse{State: st}
	r.Read(context.Background(), resource.ReadRequest{State: st}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "an error other than 404 must not drop the resource")
}

func TestReleaseEnvTemplate_ReadRefreshesFromTheService(t *testing.T) {
	id := uuid.New()
	state := releaseEnvTemplateCreatePlan(t, "tpl-read")
	state.ID = types.StringValue(id.String())
	state.IconTaskID, state.IconURI = types.StringValue(""), types.StringValue("")
	state.CanDelete, state.IsDeleted = types.BoolValue(true), types.BoolValue(false)

	env := releaseapi.ReleaseDefinitionEnvironment{Name: converter.String("Production"), Rank: converter.Int(1)}
	remote := releaseEnvTemplateServerReply(id, &releaseapi.ReleaseDefinitionEnvironmentTemplate{
		Name: converter.String("renamed-remotely"), Description: converter.String("remote"), Category: converter.String("Deployment"), Environment: &env,
	})
	r := releaseEnvTemplateTestResource(&releaseEnvTemplateFake{get: func() (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error) { return remote, nil }})
	st := releaseEnvTemplateTestState(t, &state)
	resp := resource.ReadResponse{State: st}
	r.Read(context.Background(), resource.ReadRequest{State: st}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	var got releaseEnvTemplateModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "renamed-remotely", got.Name.ValueString())
	assert.Equal(t, "remote", got.Description.ValueString())
	assert.Equal(t, "https://example.invalid/icon.png", got.IconURI.ValueString())
}

func TestReleaseEnvTemplate_DeleteTreatsNotFoundAsDone(t *testing.T) {
	id := uuid.New()
	state := releaseEnvTemplateCreatePlan(t, "tpl-del")
	state.ID = types.StringValue(id.String())
	state.IconTaskID, state.IconURI = types.StringValue(""), types.StringValue("")
	state.CanDelete, state.IsDeleted = types.BoolValue(true), types.BoolValue(false)

	status := http.StatusInternalServerError
	cases := map[string]struct {
		err     error
		wantErr bool
	}{
		"ok":        {nil, false},
		"not found": {releaseEnvTemplateNotFound(), false},
		"failure":   {azuredevops.WrappedError{StatusCode: &status, Message: converter.String("server error")}, true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			fake := &releaseEnvTemplateFake{deleted: func() error { return tc.err }}
			r := releaseEnvTemplateTestResource(fake)
			resp := resource.DeleteResponse{State: releaseEnvTemplateTestState(t, &state)}
			r.Delete(context.Background(), resource.DeleteRequest{State: releaseEnvTemplateTestState(t, &state)}, &resp)
			assert.Equal(t, tc.wantErr, resp.Diagnostics.HasError())
			assert.Equal(t, []uuid.UUID{id}, fake.deletes)
		})
	}
}

func TestReleaseEnvTemplate_ImportStateParsesProjectAndTemplate(t *testing.T) {
	id := uuid.New()
	r := releaseEnvTemplateTestResource(&releaseEnvTemplateFake{})

	resp := resource.ImportStateResponse{State: releaseEnvTemplateTestState(t, nil)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "proj-9/" + id.String()}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	var got releaseEnvTemplateModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "proj-9", got.ProjectID.ValueString())
	assert.Equal(t, id.String(), got.ID.ValueString())

	for _, bad := range []string{"", "no-slash", "/" + id.String(), "proj/", "proj/not-a-uuid"} {
		resp := resource.ImportStateResponse{State: releaseEnvTemplateTestState(t, nil)}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, &resp)
		assert.True(t, resp.Diagnostics.HasError(), "import id %q must be rejected", bad)
	}
}

func TestReleaseEnvTemplate_ExpandSendsNameDescriptionAndStageOnly(t *testing.T) {
	plan := releaseEnvTemplateCreatePlan(t, "tpl-expand")
	tpl, err := expandReleaseEnvTemplate(context.Background(), &plan)
	require.NoError(t, err)
	assert.Nil(t, tpl.Id)
	assert.Equal(t, "tpl-expand", *tpl.Name)
	assert.Equal(t, "a description", *tpl.Description)
	assert.Nil(t, tpl.Category)
	assert.Nil(t, tpl.IconTaskId)
	require.NotNil(t, tpl.Environment)

	plan.Environment = types.ObjectNull(stageAttrTypes)
	_, err = expandReleaseEnvTemplate(context.Background(), &plan)
	assert.Error(t, err, "a template without a stage must be rejected")
}
