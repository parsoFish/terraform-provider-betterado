//go:build all || work

package work

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func teamSettingsDataSourceRead(t *testing.T, h *teamSettingsHarness) (*tfprotov6.ReadDataSourceResponse, tftypes.Object) {
	t.Helper()
	ctx := context.Background()
	schemaResp, err := h.server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	require.NoError(t, err)
	dsSchema, ok := schemaResp.DataSourceSchemas[teamSettingsTestTypeName]
	require.True(t, ok)
	dsType := dsSchema.ValueType().(tftypes.Object)
	vals := map[string]tftypes.Value{}
	for name, typ := range dsType.AttributeTypes {
		vals[name] = tftypes.NewValue(typ, nil)
	}
	vals["project_id"] = teamSettingsStrVal(teamSettingsTestProject.String())
	vals["team_id"] = teamSettingsStrVal(teamSettingsTestTeam.String())
	cfg, err := tfprotov6.NewDynamicValue(dsType, tftypes.NewValue(dsType, vals))
	require.NoError(t, err)
	resp, err := h.server.ReadDataSource(ctx, &tfprotov6.ReadDataSourceRequest{TypeName: teamSettingsTestTypeName, Config: &cfg})
	require.NoError(t, err)
	return resp, dsType
}

func TestTeamSettingsDataSource_Schema(t *testing.T) {
	t.Parallel()
	var resp datasource.SchemaResponse
	NewTeamSettingsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	for _, name := range []string{"project_id", "team_id"} {
		assert.True(t, resp.Schema.Attributes[name].IsRequired(), name)
	}
	for name, attr := range resp.Schema.Attributes {
		if name != "project_id" && name != "team_id" {
			assert.True(t, attr.IsComputed(), "%s is computed", name)
		}
	}
}

func TestTeamSettingsDataSource_ReadsEveryAttribute(t *testing.T) {
	t.Parallel()
	h := newTeamSettingsHarness(t)

	resp, dsType := teamSettingsDataSourceRead(t, h)
	require.Empty(t, resp.Diagnostics, teamSettingsDiagSummaries(resp.Diagnostics))
	state, err := resp.State.Unmarshal(dsType)
	require.NoError(t, err)

	assert.Equal(t, teamSettingsTestProject.String()+"/"+teamSettingsTestTeam.String(), teamSettingsStrAttr(t, state, "id"))
	assert.Equal(t, "asTasks", teamSettingsStrAttr(t, state, "bugs_behavior"))
	assert.Equal(t, []string{"friday", "monday", "thursday", "tuesday", "wednesday"}, teamSettingsSetAttr(t, state, "working_days"))
	assert.Equal(t, teamSettingsTestRoot.String(), teamSettingsStrAttr(t, state, "backlog_iteration_id"))
	assert.Equal(t, "Fabrikam", teamSettingsStrAttr(t, state, "backlog_iteration_name"))
	assert.Equal(t, "", teamSettingsStrAttr(t, state, "backlog_iteration_path"))
	assert.Equal(t, teamSettingsTestIter1.String(), teamSettingsStrAttr(t, state, "default_iteration_id"))
	assert.Equal(t, "Iteration 1", teamSettingsStrAttr(t, state, "default_iteration_name"))
	assert.Equal(t, `\Iteration 1`, teamSettingsStrAttr(t, state, "default_iteration_path"))
	assert.Equal(t, "@currentIteration", teamSettingsStrAttr(t, state, "default_iteration_macro"))
	assert.Len(t, teamSettingsMapAttr(t, state, "backlog_visibilities"), 3)
}

func TestTeamSettingsDataSource_Errors(t *testing.T) {
	t.Parallel()
	h := newTeamSettingsHarness(t)

	h.fake.getErr = teamSettingsHTTPError(404)
	resp, _ := teamSettingsDataSourceRead(t, h)
	require.NotEmpty(t, resp.Diagnostics)
	assert.Equal(t, "Team not found", resp.Diagnostics[0].Summary)

	h.fake.getErr = errTeamSettingsBoom
	resp, _ = teamSettingsDataSourceRead(t, h)
	require.NotEmpty(t, resp.Diagnostics)
	assert.Contains(t, resp.Diagnostics[0].Detail, "boom")
}
