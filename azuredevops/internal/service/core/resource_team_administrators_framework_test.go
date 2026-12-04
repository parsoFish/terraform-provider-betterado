//go:build all || core

package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	resourceschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestTeamAdministratorsFromACL(t *testing.T) {
	t.Parallel()
	t.Run("add mode reports only the managed administrators the service still lists", func(t *testing.T) {
		got := teamAdministratorsFromACL("add", []string{"a", "b"}, []string{"b", "c"}, false)
		assert.Equal(t, []string{"b"}, got)
	})
	t.Run("overwrite mode reports every listed administrator", func(t *testing.T) {
		got := teamAdministratorsFromACL("overwrite", []string{"a"}, []string{"b", "c"}, false)
		assert.Equal(t, []string{"b", "c"}, got)
	})
	t.Run("an import adopts every listed administrator", func(t *testing.T) {
		got := teamAdministratorsFromACL("add", nil, []string{"b", "c"}, true)
		assert.Equal(t, []string{"b", "c"}, got)
	})
	t.Run("every managed administrator removed outside Terraform is reported as none", func(t *testing.T) {
		for _, mode := range []string{"add", "overwrite"} {
			got := teamAdministratorsFromACL(mode, []string{"a", "b"}, []string{}, false)
			require.NotNil(t, got, "a nil slice would build a null set")
			assert.Empty(t, got, mode)
		}
	})
}

func TestParseTeamAdministratorsImportID(t *testing.T) {
	t.Parallel()
	project, team := uuid.NewString(), uuid.NewString()

	p, tm, mode, err := parseTeamAdministratorsImportID(project + "/" + team)
	require.NoError(t, err)
	assert.Equal(t, []string{project, team, "add"}, []string{p, tm, mode})

	_, _, mode, err = parseTeamAdministratorsImportID(project + "/" + team + "/Overwrite")
	require.NoError(t, err)
	assert.Equal(t, "overwrite", mode)

	for _, bad := range []string{"", project, project + "/not-a-uuid", "x/" + team, project + "/" + team + "/replace", project + "/" + team + "/add/extra"} {
		_, _, _, err := parseTeamAdministratorsImportID(bad)
		assert.Errorf(t, err, "%q must be rejected", bad)
	}
}

func TestTeamAdministratorsSettled(t *testing.T) {
	t.Parallel()
	assert.True(t, teamAdministratorsSettled("add", []string{"a"}, nil, []string{"a", "z"}), "add mode ignores unmanaged administrators")
	assert.False(t, teamAdministratorsSettled("add", []string{"a"}, nil, []string{"z"}), "a wanted administrator is not listed yet")
	assert.False(t, teamAdministratorsSettled("add", []string{"a"}, []string{"b"}, []string{"a", "b"}), "a removed administrator is still listed")
	assert.True(t, teamAdministratorsSettled("overwrite", []string{"a"}, nil, []string{"a"}))
	assert.False(t, teamAdministratorsSettled("overwrite", []string{"a"}, nil, []string{"a", "z"}), "overwrite requires an exact match")
}

var fastTeamAdministratorsConverge = teamConvergeConfig{timeout: time.Second, interval: time.Millisecond, stableReads: 2}

func TestWaitForTeamAdministrators_StaleReadsAreWaitedOut(t *testing.T) {
	t.Parallel()
	reads := [][]string{{}, {"a"}, {}, {"a"}, {"a"}}
	calls := 0
	err := waitForTeamAdministrators(context.Background(), "add", []string{"a"}, nil, func() ([]string, error) {
		got := reads[calls]
		calls++
		return got, nil
	}, fastTeamAdministratorsConverge)
	require.NoError(t, err)
	assert.Equal(t, len(reads), calls, "a flapping read resets the stable count")
}

func TestWaitForTeamAdministrators_TimesOutWithAClearError(t *testing.T) {
	t.Parallel()
	cfg := teamConvergeConfig{timeout: 20 * time.Millisecond, interval: time.Millisecond, stableReads: 2}
	err := waitForTeamAdministrators(context.Background(), "add", []string{"a"}, nil, func() ([]string, error) {
		return []string{}, nil
	}, cfg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not list the written administrators")
}

func TestWaitForTeamAdministrators_ReadErrorAndCancellationStopIt(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	err := waitForTeamAdministrators(context.Background(), "add", []string{"a"}, nil, func() ([]string, error) { return nil, boom }, fastTeamAdministratorsConverge)
	assert.ErrorIs(t, err, boom)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = waitForTeamAdministrators(ctx, "add", []string{"a"}, nil, func() ([]string, error) { return []string{}, nil },
		teamConvergeConfig{timeout: time.Minute, interval: 10 * time.Millisecond, stableReads: 1})
	assert.ErrorIs(t, err, context.Canceled)
}

func teamAdministratorsStateOf(t *testing.T, s resourceschema.Schema, projectID, teamID uuid.UUID) tftypes.Value {
	t.Helper()
	model := teamAdministratorsModel{
		ID:             types.StringValue(projectID.String() + "/" + teamID.String()),
		ProjectID:      types.StringValue(projectID.String()),
		TeamID:         types.StringValue(teamID.String()),
		Mode:           types.StringValue("add"),
		Administrators: types.SetValueMust(types.StringType, []attr.Value{types.StringValue("vssgp.a")}),
	}
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), &model).HasError())
	return state.Raw
}

func TestTeamAdministratorsResource_DeleteToleratesAGoneTeam(t *testing.T) {
	t.Parallel()
	mock := azdosdkmocks.NewMockCoreClient(gomock.NewController(t))
	mock.EXPECT().GetTeam(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
	r := &TeamAdministratorsResource{client: &client.AggregatedClient{CoreClient: mock, Ctx: context.Background()}}

	schemaResp := &resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, schemaResp)
	raw := teamAdministratorsStateOf(t, schemaResp.Schema, testProjectID, testTeamID)

	resp := &resource.DeleteResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: raw}}
	r.Delete(context.Background(), resource.DeleteRequest{State: tfsdk.State{Schema: schemaResp.Schema, Raw: raw}}, resp)
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestTeamAdministratorsResource_DeleteReturnsOtherErrors(t *testing.T) {
	t.Parallel()
	mock := azdosdkmocks.NewMockCoreClient(gomock.NewController(t))
	mock.EXPECT().GetTeam(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	r := &TeamAdministratorsResource{client: &client.AggregatedClient{CoreClient: mock, Ctx: context.Background()}}

	schemaResp := &resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, schemaResp)
	raw := teamAdministratorsStateOf(t, schemaResp.Schema, testProjectID, testTeamID)

	resp := &resource.DeleteResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: raw}}
	r.Delete(context.Background(), resource.DeleteRequest{State: tfsdk.State{Schema: schemaResp.Schema, Raw: raw}}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestTeamAdministratorsResource_ReadRemovesAGoneTeam(t *testing.T) {
	t.Parallel()
	mock := azdosdkmocks.NewMockCoreClient(gomock.NewController(t))
	mock.EXPECT().GetTeam(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
	r := &TeamAdministratorsResource{client: &client.AggregatedClient{CoreClient: mock, Ctx: context.Background()}}

	schemaResp := &resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, schemaResp)
	raw := teamAdministratorsStateOf(t, schemaResp.Schema, testProjectID, testTeamID)

	resp := &resource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: raw}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: schemaResp.Schema, Raw: raw}}, resp)
	assert.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}
