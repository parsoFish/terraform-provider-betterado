//go:build all || work

package work

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTeamSettingsResource_Schema(t *testing.T) {
	t.Parallel()
	var resp resource.SchemaResponse
	NewTeamSettingsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	for _, name := range []string{"project_id", "team_id"} {
		assert.True(t, resp.Schema.Attributes[name].IsRequired(), name)
	}
	for _, name := range []string{"backlog_iteration_id", "backlog_visibilities", "bugs_behavior", "default_iteration_id", "default_iteration_macro", "working_days"} {
		a := resp.Schema.Attributes[name]
		assert.True(t, a.IsOptional() && a.IsComputed(), "%s is optional and computed", name)
	}
	for _, name := range []string{"id", "backlog_iteration_path", "backlog_iteration_name", "default_iteration_path", "default_iteration_name"} {
		a := resp.Schema.Attributes[name]
		assert.True(t, a.IsComputed() && !a.IsOptional(), "%s is computed only", name)
	}
}

func TestTeamSettingsResource_ConfigValidation(t *testing.T) {
	t.Parallel()
	h := newTeamSettingsHarness(t)
	str := teamSettingsStrVal

	assert.Empty(t, h.validate(h.config(map[string]tftypes.Value{
		"bugs_behavior":        str("asRequirements"),
		"working_days":         teamSettingsSetVal("monday", "sunday"),
		"backlog_iteration_id": str(teamSettingsTestRoot.String()),
		"default_iteration_id": str(teamSettingsTestIter1.String()),
	})))
	for _, behavior := range []string{"off", "asRequirements", "asTasks"} {
		assert.Empty(t, h.validate(h.config(map[string]tftypes.Value{"bugs_behavior": str(behavior)})), behavior)
	}

	assert.NotEmpty(t, h.validate(h.config(map[string]tftypes.Value{"bugs_behavior": str("AsTasks")})), "case matters")
	assert.NotEmpty(t, h.validate(h.config(map[string]tftypes.Value{"bugs_behavior": str("tasks")})))
	assert.NotEmpty(t, h.validate(h.config(map[string]tftypes.Value{"working_days": teamSettingsSetVal("monday", "funday")})))
	assert.NotEmpty(t, h.validate(h.config(map[string]tftypes.Value{"working_days": teamSettingsSetVal("Monday")})))
	assert.NotEmpty(t, h.validate(h.config(map[string]tftypes.Value{"backlog_iteration_id": str("root")})))
	assert.NotEmpty(t, h.validate(h.config(map[string]tftypes.Value{"default_iteration_id": str("Iteration 1")})))
	assert.NotEmpty(t, h.validate(h.config(map[string]tftypes.Value{"project_id": str("not-a-uuid")})))
	assert.NotEmpty(t, h.validate(h.config(map[string]tftypes.Value{"default_iteration_macro": str("")})))
	assert.NotEmpty(t, h.validate(h.config(map[string]tftypes.Value{
		"default_iteration_id":    str(teamSettingsTestIter1.String()),
		"default_iteration_macro": str("@currentIteration"),
	})), "the iteration and its macro exclude each other")
}

func TestTeamSettingsCreate_SetsWhatTheConfigurationNamesAndKeepsTheRest(t *testing.T) {
	t.Parallel()
	h := newTeamSettingsHarness(t)
	cfg := h.config(map[string]tftypes.Value{
		"bugs_behavior": teamSettingsStrVal("off"),
		"working_days":  teamSettingsSetVal("monday", "saturday"),
	})

	state, _, diags := h.apply(h.null(), nil, cfg)
	require.Empty(t, diags, teamSettingsDiagSummaries(diags))

	assert.Equal(t, teamSettingsTestProject.String()+"/"+teamSettingsTestTeam.String(), teamSettingsStrAttr(t, state, "id"))
	assert.Equal(t, "off", teamSettingsStrAttr(t, state, "bugs_behavior"))
	assert.Equal(t, []string{"monday", "saturday"}, teamSettingsSetAttr(t, state, "working_days"))
	assert.Equal(t, teamSettingsTestRoot.String(), teamSettingsStrAttr(t, state, "backlog_iteration_id"), "kept")
	assert.Equal(t, "Fabrikam", teamSettingsStrAttr(t, state, "backlog_iteration_name"))
	assert.Equal(t, "", teamSettingsStrAttr(t, state, "backlog_iteration_path"), "the root has an empty path")
	assert.Equal(t, teamSettingsTestIter1.String(), teamSettingsStrAttr(t, state, "default_iteration_id"))
	assert.Equal(t, `\Iteration 1`, teamSettingsStrAttr(t, state, "default_iteration_path"))
	assert.Equal(t, "Iteration 1", teamSettingsStrAttr(t, state, "default_iteration_name"))
	assert.Equal(t, "@currentIteration", teamSettingsStrAttr(t, state, "default_iteration_macro"))
	assert.Equal(t, map[string]bool{
		"Microsoft.EpicCategory": false, "Microsoft.FeatureCategory": true, "Microsoft.RequirementCategory": true,
	}, teamSettingsMapAttr(t, state, "backlog_visibilities"))

	require.Equal(t, 1, h.fake.patchCount())
	patch := h.fake.patches[0]
	assert.Nil(t, patch.BacklogIteration, "an attribute the configuration leaves out is not sent")
	assert.Nil(t, patch.DefaultIteration)
	assert.Nil(t, patch.DefaultIterationMacro)
	assert.Nil(t, patch.BacklogVisibilities)
	assert.Equal(t, work.BugsBehaviorValues.Off, *patch.BugsBehavior)
}

func TestTeamSettingsCreate_WithNothingConfiguredAdoptsWithoutAWrite(t *testing.T) {
	t.Parallel()
	h := newTeamSettingsHarness(t)

	state, private, diags := h.apply(h.null(), nil, h.config(nil))
	require.Empty(t, diags, teamSettingsDiagSummaries(diags))

	assert.Equal(t, 0, h.fake.patchCount())
	assert.Equal(t, "asTasks", teamSettingsStrAttr(t, state, "bugs_behavior"))
	assert.NotEmpty(t, private, "the prior settings are recorded even when nothing is written")
}

func TestTeamSettingsCreate_WaitsForAStaleReadBeforeSettingState(t *testing.T) {
	t.Parallel()
	h := newTeamSettingsHarness(t)
	h.fake.staleOn = 3 // the next three reads after the write still show the old settings

	cfg := h.config(map[string]tftypes.Value{"bugs_behavior": teamSettingsStrVal("asRequirements")})
	state, _, diags := h.apply(h.null(), nil, cfg)
	require.Empty(t, diags, teamSettingsDiagSummaries(diags))

	assert.Equal(t, "asRequirements", teamSettingsStrAttr(t, state, "bugs_behavior"), "state shows the write, not the stale read")
}

func TestTeamSettingsCreate_AServiceThatNeverShowsTheWriteIsAnError(t *testing.T) {
	t.Parallel()
	h := newTeamSettingsHarness(t)
	h.fake.staleOn = 1 << 20

	cfg := h.config(map[string]tftypes.Value{"bugs_behavior": teamSettingsStrVal("off")})
	_, _, diags := h.apply(h.null(), nil, cfg)

	require.NotEmpty(t, diags)
	assert.Contains(t, diags[0].Detail, "bugs_behavior is not yet off")
}

func TestTeamSettingsCreate_MissingTeamIsAnError(t *testing.T) {
	t.Parallel()
	h := newTeamSettingsHarness(t)
	h.fake.getErr = teamSettingsHTTPError(404)

	_, _, diags := h.apply(h.null(), nil, h.config(nil))

	require.NotEmpty(t, diags)
	assert.Equal(t, "Team not found", diags[0].Summary)
	assert.Equal(t, 0, h.fake.patchCount())
}

func TestTeamSettingsCreate_WriteFailureIsAnError(t *testing.T) {
	t.Parallel()
	h := newTeamSettingsHarness(t)
	h.fake.patchErr = errTeamSettingsBoom

	_, _, diags := h.apply(h.null(), nil, h.config(map[string]tftypes.Value{"bugs_behavior": teamSettingsStrVal("off")}))

	require.NotEmpty(t, diags)
	assert.Contains(t, diags[0].Detail, "boom")
}

func TestTeamSettingsCreate_OnlyTheNamedBacklogLevelsAreManaged(t *testing.T) {
	t.Parallel()
	h := newTeamSettingsHarness(t)
	cfg := h.config(map[string]tftypes.Value{"backlog_visibilities": teamSettingsMapVal(map[string]bool{"Microsoft.EpicCategory": true})})

	state, _, diags := h.apply(h.null(), nil, cfg)
	require.Empty(t, diags, teamSettingsDiagSummaries(diags))

	assert.Equal(t, map[string]bool{"Microsoft.EpicCategory": true}, teamSettingsMapAttr(t, state, "backlog_visibilities"))
	assert.True(t, (*h.fake.current.BacklogVisibilities)["Microsoft.RequirementCategory"], "a level not named keeps its value")
	assert.True(t, (*h.fake.current.BacklogVisibilities)["Microsoft.EpicCategory"])

	// A read keeps to the managed level, and sees it changed outside Terraform.
	(*h.fake.current.BacklogVisibilities)["Microsoft.EpicCategory"] = false
	(*h.fake.current.BacklogVisibilities)["Microsoft.FeatureCategory"] = false
	read, rdiags := h.read(state, nil)
	require.Empty(t, rdiags)
	assert.Equal(t, map[string]bool{"Microsoft.EpicCategory": false}, teamSettingsMapAttr(t, read, "backlog_visibilities"))
}

func TestTeamSettingsUpdate_ChangesOnlyWhatTheConfigurationNames(t *testing.T) {
	t.Parallel()
	h := newTeamSettingsHarness(t)
	state, private, diags := h.apply(h.null(), nil, h.config(map[string]tftypes.Value{"bugs_behavior": teamSettingsStrVal("off")}))
	require.Empty(t, diags)

	h.fake.staleOn = 2
	next := h.config(map[string]tftypes.Value{
		"bugs_behavior":        teamSettingsStrVal("off"),
		"working_days":         teamSettingsSetVal("tuesday"),
		"backlog_iteration_id": teamSettingsStrVal(teamSettingsTestIter2.String()),
	})
	updated, _, udiags := h.apply(state, private, next)
	require.Empty(t, udiags, teamSettingsDiagSummaries(udiags))

	assert.Equal(t, []string{"tuesday"}, teamSettingsSetAttr(t, updated, "working_days"))
	assert.Equal(t, teamSettingsTestIter2.String(), teamSettingsStrAttr(t, updated, "backlog_iteration_id"))
	assert.Equal(t, "Iteration 2", teamSettingsStrAttr(t, updated, "backlog_iteration_name"))
	assert.Equal(t, `\Iteration 2`, teamSettingsStrAttr(t, updated, "backlog_iteration_path"))
	assert.Equal(t, "off", teamSettingsStrAttr(t, updated, "bugs_behavior"))
}

func TestTeamSettingsUpdate_SwitchingTheDefaultIterationFromMacroToIteration(t *testing.T) {
	t.Parallel()
	h := newTeamSettingsHarness(t)
	state, private, diags := h.apply(h.null(), nil, h.config(map[string]tftypes.Value{
		"default_iteration_macro": teamSettingsStrVal("@currentIteration"),
	}))
	require.Empty(t, diags, teamSettingsDiagSummaries(diags))
	assert.Equal(t, teamSettingsTestIter1.String(), teamSettingsStrAttr(t, state, "default_iteration_id"))

	updated, _, udiags := h.apply(state, private, h.config(map[string]tftypes.Value{
		"default_iteration_id": teamSettingsStrVal(teamSettingsTestIter2.String()),
	}))
	require.Empty(t, udiags, teamSettingsDiagSummaries(udiags))

	assert.Equal(t, teamSettingsTestIter2.String(), teamSettingsStrAttr(t, updated, "default_iteration_id"))
	assert.Equal(t, "Iteration 2", teamSettingsStrAttr(t, updated, "default_iteration_name"))
	assert.Equal(t, "", teamSettingsStrAttr(t, updated, "default_iteration_macro"), "the macro is cleared when an iteration is chosen")
	last := h.fake.patches[len(h.fake.patches)-1]
	assert.Nil(t, last.DefaultIterationMacro, "the iteration and the macro are never sent together")
}

func TestTeamSettingsRead_TeamGoneRemovesTheResource(t *testing.T) {
	t.Parallel()
	h := newTeamSettingsHarness(t)
	state, _, diags := h.apply(h.null(), nil, h.config(nil))
	require.Empty(t, diags)

	h.fake.getErr = teamSettingsHTTPError(404)
	resp, err := h.server.ReadResource(context.Background(), readRequest(h, state))
	require.NoError(t, err)
	require.Empty(t, resp.Diagnostics)
	newState, err := resp.NewState.Unmarshal(h.objType)
	require.NoError(t, err)
	assert.True(t, newState.IsNull(), "a team deleted outside Terraform removes the resource")
}

func TestTeamSettingsRead_OtherErrorsAreReturned(t *testing.T) {
	t.Parallel()
	h := newTeamSettingsHarness(t)
	state, _, diags := h.apply(h.null(), nil, h.config(nil))
	require.Empty(t, diags)

	for _, status := range []int{400, 403, 500} {
		h.fake.getErr = teamSettingsHTTPError(status)
		_, rdiags := h.read(state, nil)
		assert.NotEmpty(t, rdiags, "status %d is not 'gone'", status)
	}
}

func TestTeamSettingsRead_DetectsDriftOutsideTerraform(t *testing.T) {
	t.Parallel()
	h := newTeamSettingsHarness(t)
	state, _, diags := h.apply(h.null(), nil, h.config(map[string]tftypes.Value{"bugs_behavior": teamSettingsStrVal("off")}))
	require.Empty(t, diags)

	h.fake.current.WorkingDays = &[]string{"monday"}
	read, rdiags := h.read(state, nil)
	require.Empty(t, rdiags)
	assert.Equal(t, []string{"monday"}, teamSettingsSetAttr(t, read, "working_days"))
}

func TestTeamSettingsDelete_PutsTheSettingsBackToWhatTheyWere(t *testing.T) {
	t.Parallel()
	h := newTeamSettingsHarness(t)
	original := teamSettingsCopy(h.fake.current)

	state, private, diags := h.apply(h.null(), nil, h.config(map[string]tftypes.Value{
		"bugs_behavior":        teamSettingsStrVal("off"),
		"working_days":         teamSettingsSetVal("saturday"),
		"backlog_iteration_id": teamSettingsStrVal(teamSettingsTestIter2.String()),
		"default_iteration_id": teamSettingsStrVal(teamSettingsTestIter2.String()),
		"backlog_visibilities": teamSettingsMapVal(map[string]bool{"Microsoft.EpicCategory": true, "Microsoft.FeatureCategory": false, "Microsoft.RequirementCategory": true}),
	}))
	require.Empty(t, diags, teamSettingsDiagSummaries(diags))
	require.NotEqual(t, *original.BugsBehavior, *h.fake.current.BugsBehavior)

	require.Empty(t, h.destroy(state, private))

	assert.Equal(t, *original.BugsBehavior, *h.fake.current.BugsBehavior)
	assert.Equal(t, *original.WorkingDays, *h.fake.current.WorkingDays)
	assert.Equal(t, *original.BacklogVisibilities, *h.fake.current.BacklogVisibilities)
	assert.Equal(t, *original.BacklogIteration.Id, *h.fake.current.BacklogIteration.Id)
	assert.Equal(t, "@currentIteration", *h.fake.current.DefaultIterationMacro, "the default iteration goes back as its macro")
	assert.Equal(t, *original.DefaultIteration.Id, *h.fake.current.DefaultIteration.Id)
}

func TestTeamSettingsDelete_RecordSurvivesAnUpdate(t *testing.T) {
	t.Parallel()
	h := newTeamSettingsHarness(t)
	state, private, diags := h.apply(h.null(), nil, h.config(map[string]tftypes.Value{"bugs_behavior": teamSettingsStrVal("off")}))
	require.Empty(t, diags)
	state, private, diags = h.apply(state, private, h.config(map[string]tftypes.Value{"bugs_behavior": teamSettingsStrVal("asRequirements")}))
	require.Empty(t, diags)

	require.Empty(t, h.destroy(state, private))

	assert.Equal(t, work.BugsBehaviorValues.AsTasks, *h.fake.current.BugsBehavior, "back to what it was before the resource, not before the update")
}

func TestTeamSettingsDelete_WithoutARecordLeavesTheSettingsAsTheyAre(t *testing.T) {
	t.Parallel()
	h := newTeamSettingsHarness(t)
	state, _, diags := h.apply(h.null(), nil, h.config(map[string]tftypes.Value{"bugs_behavior": teamSettingsStrVal("off")}))
	require.Empty(t, diags)
	patches := h.fake.patchCount()

	require.Empty(t, h.destroy(state, nil), "an imported resource has no record")

	assert.Equal(t, patches, h.fake.patchCount())
	assert.Equal(t, work.BugsBehaviorValues.Off, *h.fake.current.BugsBehavior)
}

func TestTeamSettingsDelete_TeamAlreadyGoneSucceeds(t *testing.T) {
	t.Parallel()
	h := newTeamSettingsHarness(t)
	state, private, diags := h.apply(h.null(), nil, h.config(map[string]tftypes.Value{"bugs_behavior": teamSettingsStrVal("off")}))
	require.Empty(t, diags)

	h.fake.patchErr = teamSettingsHTTPError(404)
	assert.Empty(t, h.destroy(state, private))

	h.fake.patchErr = errTeamSettingsBoom
	assert.NotEmpty(t, h.destroy(state, private), "any other failure to restore is reported")
}

func TestTeamSettingsImportState_ParsesTheCompositeID(t *testing.T) {
	t.Parallel()
	h := newTeamSettingsHarness(t)
	id := teamSettingsTestProject.String() + "/" + teamSettingsTestTeam.String()

	resp, err := h.server.ImportResourceState(context.Background(), importRequest(id))
	require.NoError(t, err)
	require.Empty(t, resp.Diagnostics, teamSettingsDiagSummaries(resp.Diagnostics))
	require.Len(t, resp.ImportedResources, 1)
	imported, err := resp.ImportedResources[0].State.Unmarshal(h.objType)
	require.NoError(t, err)
	assert.Equal(t, id, teamSettingsStrAttr(t, imported, "id"))
	assert.Equal(t, teamSettingsTestProject.String(), teamSettingsStrAttr(t, imported, "project_id"))
	assert.Equal(t, teamSettingsTestTeam.String(), teamSettingsStrAttr(t, imported, "team_id"))

	read, rdiags := h.read(imported, nil)
	require.Empty(t, rdiags)
	assert.Equal(t, "asTasks", teamSettingsStrAttr(t, read, "bugs_behavior"))
	assert.Len(t, teamSettingsMapAttr(t, read, "backlog_visibilities"), 3, "an import reports every backlog level")
}

func TestTeamSettingsImportState_RejectsMalformedIDs(t *testing.T) {
	t.Parallel()
	h := newTeamSettingsHarness(t)
	for _, id := range []string{"", "x", "a/b", teamSettingsTestProject.String(), teamSettingsTestProject.String() + "/" + teamSettingsTestTeam.String() + "/x"} {
		resp, err := h.server.ImportResourceState(context.Background(), importRequest(id))
		require.NoError(t, err)
		assert.NotEmpty(t, resp.Diagnostics, "id %q", id)
	}
}
