//go:build all || work

package work

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTeamSettingsParseImportID(t *testing.T) {
	t.Parallel()
	p, tm, err := teamSettingsParseImportID(teamSettingsTestProject.String() + "/" + teamSettingsTestTeam.String())
	require.NoError(t, err)
	assert.Equal(t, teamSettingsTestProject.String(), p)
	assert.Equal(t, teamSettingsTestTeam.String(), tm)
	for _, bad := range []string{"", "a", "a/b", "/", teamSettingsTestProject.String() + "/"} {
		_, _, err := teamSettingsParseImportID(bad)
		assert.Error(t, err, bad)
	}
}

func TestTeamSettingsFlatten_NilIsAnErrorAndAbsentPartsAreNull(t *testing.T) {
	t.Parallel()
	_, diags := teamSettingsFlatten(context.Background(), "p", "t", nil, nil)
	assert.True(t, diags.HasError())

	m, diags := teamSettingsFlatten(context.Background(), "p", "t", &work.TeamSetting{}, nil)
	require.False(t, diags.HasError())
	assert.True(t, m.BacklogIterationID.IsNull())
	assert.True(t, m.BugsBehavior.IsNull())
	assert.True(t, m.DefaultIterationMacro.IsNull())
	assert.True(t, m.DefaultIterationPath.IsNull())
	assert.False(t, m.BacklogVisibilities.IsNull(), "no levels is an empty map")
	assert.Empty(t, m.BacklogVisibilities.Elements())
	assert.False(t, m.WorkingDays.IsNull(), "no working days is an empty set")
	assert.Empty(t, m.WorkingDays.Elements())
	assert.Equal(t, "p/t", m.ID.ValueString())
}

func TestTeamSettingsFlatten_ManagedKeysLimitTheBacklogLevels(t *testing.T) {
	t.Parallel()
	s := newTeamSettingsFake().current
	m, diags := teamSettingsFlatten(context.Background(), "p", "t", &s, map[string]struct{}{"Microsoft.EpicCategory": {}, "Custom.Level": {}})
	require.False(t, diags.HasError())
	assert.Len(t, m.BacklogVisibilities.Elements(), 1, "a managed level the service does not report is not invented")
	assert.Equal(t, types.BoolValue(false), m.BacklogVisibilities.Elements()["Microsoft.EpicCategory"])
}

func TestTeamSettingsManagedKeys(t *testing.T) {
	t.Parallel()
	assert.Nil(t, teamSettingsManagedKeys(types.MapNull(types.BoolType)))
	assert.Nil(t, teamSettingsManagedKeys(types.MapUnknown(types.BoolType)))
	assert.Nil(t, teamSettingsManagedKeys(types.MapValueMust(types.BoolType, map[string]attr.Value{})))
	keys := teamSettingsManagedKeys(types.MapValueMust(types.BoolType, map[string]attr.Value{"a": types.BoolValue(true)}))
	assert.Contains(t, keys, "a")
}

func TestTeamSettingsExpandPatch_SendsOnlyWhatIsSet(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	empty := teamSettingsModel{
		BacklogIterationID: types.StringNull(), BugsBehavior: types.StringUnknown(), DefaultIterationID: types.StringNull(),
		DefaultIterationMacro: types.StringNull(), BacklogVisibilities: types.MapNull(types.BoolType), WorkingDays: types.SetNull(types.StringType),
	}
	patch, diags := teamSettingsExpandPatch(ctx, empty)
	require.False(t, diags.HasError())
	assert.True(t, teamSettingsPatchIsEmpty(patch), "null and unknown values are not sent")

	full := empty
	full.BacklogIterationID = types.StringValue(teamSettingsTestRoot.String())
	full.DefaultIterationMacro = types.StringValue("@currentIteration")
	full.BugsBehavior = types.StringValue("asTasks")
	full.WorkingDays = types.SetValueMust(types.StringType, []attr.Value{types.StringValue("sunday"), types.StringValue("monday")})
	full.BacklogVisibilities = types.MapValueMust(types.BoolType, map[string]attr.Value{"k": types.BoolValue(false)})
	patch, diags = teamSettingsExpandPatch(ctx, full)
	require.False(t, diags.HasError())
	assert.Equal(t, teamSettingsTestRoot, *patch.BacklogIteration)
	assert.Equal(t, "@currentIteration", *patch.DefaultIterationMacro)
	assert.Equal(t, work.BugsBehaviorValues.AsTasks, *patch.BugsBehavior)
	assert.Equal(t, []string{"monday", "sunday"}, *patch.WorkingDays)
	assert.Equal(t, map[string]bool{"k": false}, *patch.BacklogVisibilities)
	assert.Nil(t, patch.DefaultIteration)

	bad := empty
	bad.BacklogIterationID = types.StringValue("nope")
	_, diags = teamSettingsExpandPatch(ctx, bad)
	assert.True(t, diags.HasError())
}

func TestTeamSettingsRestorePatch_DefaultIterationGoesBackAsMacroOrIteration(t *testing.T) {
	t.Parallel()
	withMacro := newTeamSettingsFake().current
	p := teamSettingsRestorePatch(&withMacro)
	assert.Equal(t, "@currentIteration", *p.DefaultIterationMacro)
	assert.Nil(t, p.DefaultIteration, "never both: the service refuses it")

	withMacro.DefaultIterationMacro = nil
	p = teamSettingsRestorePatch(&withMacro)
	assert.Nil(t, p.DefaultIterationMacro)
	assert.Equal(t, teamSettingsTestIter1, *p.DefaultIteration)

	assert.True(t, teamSettingsPatchIsEmpty(teamSettingsRestorePatch(nil)))
}

func TestTeamSettingsDifference(t *testing.T) {
	t.Parallel()
	got := newTeamSettingsFake().current
	off := work.BugsBehaviorValues.Off
	days := []string{"friday", "monday"}
	iter2 := teamSettingsTestIter2
	macro := "@currentIteration"

	assert.NotEmpty(t, teamSettingsDifference(&work.TeamSettingsPatch{}, nil))
	assert.Empty(t, teamSettingsDifference(&work.TeamSettingsPatch{}, &got))
	assert.Empty(t, teamSettingsDifference(&work.TeamSettingsPatch{DefaultIterationMacro: &macro}, &got))
	assert.Contains(t, teamSettingsDifference(&work.TeamSettingsPatch{BugsBehavior: &off}, &got), "bugs_behavior")
	assert.Contains(t, teamSettingsDifference(&work.TeamSettingsPatch{WorkingDays: &days}, &got), "working_days")
	assert.Contains(t, teamSettingsDifference(&work.TeamSettingsPatch{BacklogIteration: &iter2}, &got), "backlog_iteration_id")
	assert.Contains(t, teamSettingsDifference(&work.TeamSettingsPatch{DefaultIteration: &iter2}, &got), "default_iteration_id")
	assert.Contains(t, teamSettingsDifference(&work.TeamSettingsPatch{BacklogVisibilities: &map[string]bool{"Microsoft.EpicCategory": true}}, &got), "backlog_visibilities")
	assert.Empty(t, teamSettingsDifference(&work.TeamSettingsPatch{BacklogVisibilities: &map[string]bool{"Microsoft.EpicCategory": false}}, &got))
}

func TestTeamSettingsFlatten_ATeamThatNeverChoseAnIterationHasNullIterations(t *testing.T) {
	t.Parallel()
	nilID := uuid.Nil
	s := newTeamSettingsFake().current
	s.BacklogIteration = &work.TeamSettingsIteration{Id: &nilID}
	s.DefaultIteration = nil

	m, diags := teamSettingsFlatten(context.Background(), "p", "t", &s, nil)
	require.False(t, diags.HasError())
	assert.True(t, m.BacklogIterationID.IsNull(), "the nil UUID is no iteration")
	assert.True(t, m.BacklogIterationName.IsNull())
	assert.True(t, m.BacklogIterationPath.IsNull())
	assert.True(t, m.DefaultIterationID.IsNull())
	assert.True(t, m.DefaultIterationName.IsNull())
	assert.Equal(t, "@currentIteration", m.DefaultIterationMacro.ValueString())

	restore := teamSettingsRestorePatch(&s)
	assert.Nil(t, restore.BacklogIteration, "the nil UUID is refused by the service and is not sent back")
	assert.NotNil(t, restore.BugsBehavior)
}
