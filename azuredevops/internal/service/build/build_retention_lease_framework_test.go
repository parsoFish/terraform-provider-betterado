//go:build all || build

package build

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var build03LeaseCreated = time.Date(2026, 7, 3, 6, 52, 2, 0, time.UTC)

// build03Lease is a lease as the API reports it, valid for `days` days from build03LeaseCreated.
func build03Lease(id int, owner string, days int, protect bool) build.RetentionLease {
	run, def := 129, 607
	created := azuredevops.Time{Time: build03LeaseCreated}
	until := azuredevops.Time{Time: build03LeaseCreated.AddDate(0, 0, days).Truncate(24 * time.Hour)}
	return build.RetentionLease{
		LeaseId: &id, OwnerId: &owner, RunId: &run, DefinitionId: &def, ProtectPipeline: &protect,
		CreatedOn: &created, ValidUntil: &until,
	}
}

func build03LeasePlan(days int64) buildRetentionLeaseModel {
	return buildRetentionLeaseModel{
		ID: types.StringUnknown(), ProjectID: types.StringValue("proj"), RunID: types.Int64Value(129), DefinitionID: types.Int64Value(607),
		OwnerID: types.StringValue("Terraform:test"), DaysValid: types.Int64Value(days), ProtectPipeline: types.BoolValue(false),
		CreatedOn: types.StringUnknown(), ValidUntil: types.StringUnknown(),
	}
}

func build03FastLeasePolling(t *testing.T) {
	t.Helper()
	interval, timeout := buildRetentionLeasePollInterval, buildRetentionLeasePollTimeout
	buildRetentionLeasePollInterval, buildRetentionLeasePollTimeout = time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { buildRetentionLeasePollInterval, buildRetentionLeasePollTimeout = interval, timeout })
}

// build03LeaseMissing is the answer the service gives for a lease it does not have.
func build03LeaseMissing() error { return build03Err(500, "NullReferenceException", "TF400898") }

func TestBuildRetentionLeaseResource_Schema(t *testing.T) {
	s := build03ResourceSchema(t, NewBuildRetentionLeaseResource())
	for _, n := range []string{"project_id", "run_id", "definition_id", "owner_id", "days_valid"} {
		assert.True(t, s.Attributes[n].IsRequired(), n)
	}
	assert.True(t, s.Attributes["protect_pipeline"].IsOptional())
	assert.True(t, s.Attributes["protect_pipeline"].IsComputed())
	for _, n := range []string{"id", "created_on", "valid_until"} {
		assert.True(t, s.Attributes[n].IsComputed(), n)
	}
}

func TestBuildRetentionLeaseDaysValid_IsTheNumberOfCalendarDays(t *testing.T) {
	created := time.Date(2026, 7, 3, 23, 59, 0, 0, time.UTC)
	assert.Equal(t, int64(30), buildRetentionLeaseDaysValid(created, time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC)))
}

func TestBuildRetentionLeaseParseID(t *testing.T) {
	project, id, err := buildRetentionLeaseParseID("my project/136")
	require.NoError(t, err)
	assert.Equal(t, "my project", project)
	assert.Equal(t, 136, id)
	for _, bad := range []string{"136", "/136", "proj/", "proj/abc", "proj/0"} {
		_, _, err := buildRetentionLeaseParseID(bad)
		assert.Error(t, err, bad)
	}
}

func build03LeaseCreate(t *testing.T, env build03Env, plan buildRetentionLeaseModel) (*resource.CreateResponse, buildRetentionLeaseModel) {
	t.Helper()
	r := &BuildRetentionLeaseResource{client: env.client}
	s := build03ResourceSchema(t, r)
	resp := &resource.CreateResponse{State: build03EmptyState(s)}
	r.Create(context.Background(), resource.CreateRequest{Plan: build03Plan(t, s, &plan)}, resp)
	var out buildRetentionLeaseModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func TestBuildRetentionLeaseResource_CreateBuildsStateFromTheWriteResponse(t *testing.T) {
	env := build03NewEnv(t)
	lease := build03Lease(136, "Terraform:test", 30, false)
	env.mock.EXPECT().AddRetentionLeases(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.AddRetentionLeasesArgs) (*[]build.RetentionLease, error) {
			require.Len(t, *args.NewLeases, 1)
			n := (*args.NewLeases)[0]
			assert.Equal(t, 30, *n.DaysValid)
			assert.Equal(t, 129, *n.RunId)
			assert.Equal(t, 607, *n.DefinitionId)
			assert.Equal(t, "Terraform:test", *n.OwnerId)
			assert.False(t, *n.ProtectPipeline)
			return &[]build.RetentionLease{lease}, nil
		},
	)
	env.mock.EXPECT().GetRetentionLease(gomock.Any(), gomock.Any()).Return(&lease, nil)

	resp, got := build03LeaseCreate(t, env, build03LeasePlan(30))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "136", got.ID.ValueString())
	assert.Equal(t, int64(30), got.DaysValid.ValueInt64(), "days_valid stays as configured")
	assert.Equal(t, "2026-08-02T00:00:00Z", got.ValidUntil.ValueString())
	assert.Equal(t, "2026-07-03T06:52:02Z", got.CreatedOn.ValueString())
}

func TestBuildRetentionLeaseResource_CreateWaitsUntilTheLeaseIsServed(t *testing.T) {
	build03FastLeasePolling(t)
	env := build03NewEnv(t)
	lease := build03Lease(136, "Terraform:test", 30, false)
	env.mock.EXPECT().AddRetentionLeases(gomock.Any(), gomock.Any()).Return(&[]build.RetentionLease{lease}, nil)
	// The lease is missing on the first read (the service's 500 for an unknown lease, and the list of
	// its run does not hold it yet), then served.
	gomock.InOrder(
		env.mock.EXPECT().GetRetentionLease(gomock.Any(), gomock.Any()).Return(nil, build03LeaseMissing()),
		env.mock.EXPECT().GetRetentionLeasesForBuild(gomock.Any(), gomock.Any()).Return(&[]build.RetentionLease{}, nil),
		env.mock.EXPECT().GetRetentionLease(gomock.Any(), gomock.Any()).Return(&lease, nil),
	)

	resp, got := build03LeaseCreate(t, env, build03LeasePlan(30))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "136", got.ID.ValueString())
}

func TestBuildRetentionLeaseResource_CreateRejectsAnAnswerWithoutExactlyOneLease(t *testing.T) {
	env := build03NewEnv(t)
	env.mock.EXPECT().AddRetentionLeases(gomock.Any(), gomock.Any()).Return(&[]build.RetentionLease{}, nil)

	resp, _ := build03LeaseCreate(t, env, build03LeasePlan(30))
	require.True(t, resp.Diagnostics.HasError())
}

func build03LeaseRead(t *testing.T, env build03Env, state buildRetentionLeaseModel) (*resource.ReadResponse, buildRetentionLeaseModel) {
	t.Helper()
	r := &BuildRetentionLeaseResource{client: env.client}
	s := build03ResourceSchema(t, r)
	resp := &resource.ReadResponse{State: build03State(t, s, &state)}
	r.Read(context.Background(), resource.ReadRequest{State: build03State(t, s, &state)}, resp)
	var out buildRetentionLeaseModel
	if !resp.Diagnostics.HasError() && !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func build03LeaseState() buildRetentionLeaseModel {
	state := build03LeasePlan(30)
	state.ID = types.StringValue("136")
	state.CreatedOn = types.StringValue("2026-07-03T06:52:02Z")
	state.ValidUntil = types.StringValue("2026-08-02T00:00:00Z")
	return state
}

func TestBuildRetentionLeaseResource_ReadKeepsDaysValidWhenTheEndDateIsUnchanged(t *testing.T) {
	env := build03NewEnv(t)
	lease := build03Lease(136, "Terraform:test", 30, false)
	env.mock.EXPECT().GetRetentionLease(gomock.Any(), gomock.Any()).Return(&lease, nil)

	resp, got := build03LeaseRead(t, env, build03LeaseState())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, int64(30), got.DaysValid.ValueInt64())
}

func TestBuildRetentionLeaseResource_ReadDetectsAnEndDateChangedOutsideTerraform(t *testing.T) {
	env := build03NewEnv(t)
	lease := build03Lease(136, "Terraform:test", 90, true)
	env.mock.EXPECT().GetRetentionLease(gomock.Any(), gomock.Any()).Return(&lease, nil)

	resp, got := build03LeaseRead(t, env, build03LeaseState())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, int64(90), got.DaysValid.ValueInt64())
	assert.True(t, got.ProtectPipeline.ValueBool())
}

func TestBuildRetentionLeaseResource_ReadOfAMissingLeaseRemovesIt(t *testing.T) {
	env := build03NewEnv(t)
	gomock.InOrder(
		env.mock.EXPECT().GetRetentionLease(gomock.Any(), gomock.Any()).Return(nil, build03LeaseMissing()),
		env.mock.EXPECT().GetRetentionLeasesForBuild(gomock.Any(), gomock.Any()).Return(&[]build.RetentionLease{build03Lease(999, "other", 30, false)}, nil),
	)

	resp, _ := build03LeaseRead(t, env, build03LeaseState())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull())
}

func TestBuildRetentionLeaseResource_ReadFindsALeaseThatOnlyTheListServes(t *testing.T) {
	env := build03NewEnv(t)
	lease := build03Lease(136, "Terraform:test", 30, false)
	gomock.InOrder(
		env.mock.EXPECT().GetRetentionLease(gomock.Any(), gomock.Any()).Return(nil, build03LeaseMissing()),
		env.mock.EXPECT().GetRetentionLeasesForBuild(gomock.Any(), gomock.Any()).Return(&[]build.RetentionLease{lease}, nil),
	)

	resp, got := build03LeaseRead(t, env, build03LeaseState())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "136", got.ID.ValueString())
}

func TestBuildRetentionLeaseResource_ReadReturnsOtherErrorsAndKeepsTheResource(t *testing.T) {
	env := build03NewEnv(t)
	env.mock.EXPECT().GetRetentionLease(gomock.Any(), gomock.Any()).Return(nil, build03Err(503, "Unavailable", "try later"))

	resp, _ := build03LeaseRead(t, env, build03LeaseState())
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull())
}

func TestBuildRetentionLeaseResource_ReadOfAnImportedLeaseDerivesDaysValid(t *testing.T) {
	env := build03NewEnv(t)
	lease := build03Lease(136, "Terraform:test", 30, false)
	env.mock.EXPECT().GetRetentionLease(gomock.Any(), gomock.Any()).Return(&lease, nil)
	imported := buildRetentionLeaseModel{
		ID: types.StringValue("136"), ProjectID: types.StringValue("proj"), RunID: types.Int64Null(), DefinitionID: types.Int64Null(),
		OwnerID: types.StringNull(), DaysValid: types.Int64Null(), ProtectPipeline: types.BoolNull(),
		CreatedOn: types.StringNull(), ValidUntil: types.StringNull(),
	}

	resp, got := build03LeaseRead(t, env, imported)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, int64(30), got.DaysValid.ValueInt64())
	assert.Equal(t, int64(129), got.RunID.ValueInt64())
	assert.Equal(t, "Terraform:test", got.OwnerID.ValueString())
}

func TestBuildRetentionLeaseResource_UpdateSendsDaysAndProtectionAndWaitsForThem(t *testing.T) {
	build03FastLeasePolling(t)
	env := build03NewEnv(t)
	r := &BuildRetentionLeaseResource{client: env.client}
	s := build03ResourceSchema(t, r)
	old := build03Lease(136, "Terraform:test", 30, false)
	updated := build03Lease(136, "Terraform:test", 90, true)
	env.mock.EXPECT().UpdateRetentionLease(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.UpdateRetentionLeaseArgs) (*build.RetentionLease, error) {
			assert.Equal(t, 136, *args.LeaseId)
			assert.Equal(t, 90, *args.LeaseUpdate.DaysValid)
			assert.True(t, *args.LeaseUpdate.ProtectPipeline)
			return &updated, nil
		},
	)
	// The first read is stale and still shows the old end date.
	gomock.InOrder(
		env.mock.EXPECT().GetRetentionLease(gomock.Any(), gomock.Any()).Return(&old, nil),
		env.mock.EXPECT().GetRetentionLease(gomock.Any(), gomock.Any()).Return(&updated, nil),
	)
	state := build03LeaseState()
	plan := state
	plan.DaysValid = types.Int64Value(90)
	plan.ProtectPipeline = types.BoolValue(true)
	plan.ValidUntil = types.StringUnknown()

	resp := &resource.UpdateResponse{State: build03EmptyState(s)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: build03Plan(t, s, &plan), State: build03State(t, s, &state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got buildRetentionLeaseModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(90), got.DaysValid.ValueInt64())
	assert.True(t, got.ProtectPipeline.ValueBool())
	assert.Equal(t, "2026-10-01T00:00:00Z", got.ValidUntil.ValueString())
}

func TestBuildRetentionLeaseResource_DeleteRemovesTheLeaseAndToleratesAMissingOne(t *testing.T) {
	env := build03NewEnv(t)
	r := &BuildRetentionLeaseResource{client: env.client}
	s := build03ResourceSchema(t, r)
	state := build03LeaseState()

	env.mock.EXPECT().DeleteRetentionLeasesById(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.DeleteRetentionLeasesByIdArgs) error {
			assert.Equal(t, []int{136}, *args.Ids)
			return nil
		},
	)
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: build03State(t, s, &state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	env.mock.EXPECT().DeleteRetentionLeasesById(gomock.Any(), gomock.Any()).Return(build03NotFound())
	resp = &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: build03State(t, s, &state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	env.mock.EXPECT().DeleteRetentionLeasesById(gomock.Any(), gomock.Any()).Return(build03Err(503, "Unavailable", "try later"))
	resp = &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: build03State(t, s, &state)}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

// ── data source ──────────────────────────────────────────────────────────────

func build03LeaseDSConfig() buildRetentionLeaseDataSourceModel {
	return buildRetentionLeaseDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"), LeaseID: types.Int64Null(), BuildID: types.Int64Null(),
		OwnerID: types.StringNull(), UserID: types.StringNull(), DefinitionID: types.Int64Null(), RunID: types.Int64Null(),
	}
}

func build03LeaseDSRead(t *testing.T, env build03Env, cfg buildRetentionLeaseDataSourceModel) (*datasource.ReadResponse, buildRetentionLeaseDataSourceModel) {
	t.Helper()
	d := &BuildRetentionLeaseDataSource{client: env.client}
	s := build03DataSourceSchema(t, d)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: build03DataSourceConfig(t, s, &cfg)}, resp)
	var out buildRetentionLeaseDataSourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func TestBuildRetentionLeaseDataSource_ConfigValidators(t *testing.T) {
	d := &BuildRetentionLeaseDataSource{}
	s := build03DataSourceSchema(t, d)
	rejected := func(cfg buildRetentionLeaseDataSourceModel) bool {
		failed := false
		for _, v := range d.ConfigValidators(context.Background()) {
			resp := &datasource.ValidateConfigResponse{}
			v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: build03DataSourceConfig(t, s, &cfg)}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}

	none := build03LeaseDSConfig()
	assert.True(t, rejected(none), "a selector is required")

	byLease := build03LeaseDSConfig()
	byLease.LeaseID = types.Int64Value(1)
	assert.False(t, rejected(byLease))

	two := byLease
	two.OwnerID = types.StringValue("o")
	assert.True(t, rejected(two), "exactly one selector")

	leaseAndRun := byLease
	leaseAndRun.RunID = types.Int64Value(1)
	assert.True(t, rejected(leaseAndRun), "a lease ID needs no narrowing")

	byOwner := build03LeaseDSConfig()
	byOwner.OwnerID = types.StringValue("o")
	byOwner.DefinitionID = types.Int64Value(607)
	byOwner.RunID = types.Int64Value(129)
	assert.False(t, rejected(byOwner))
}

func TestBuildRetentionLeaseDataSource_ByLeaseID(t *testing.T) {
	env := build03NewEnv(t)
	lease := build03Lease(136, "o", 30, false)
	env.mock.EXPECT().GetRetentionLease(gomock.Any(), gomock.Any()).Return(&lease, nil)
	cfg := build03LeaseDSConfig()
	cfg.LeaseID = types.Int64Value(136)

	resp, got := build03LeaseDSRead(t, env, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "proj/lease/136", got.ID.ValueString())
	require.Len(t, got.Leases, 1)
	assert.Equal(t, int64(136), got.Leases[0].LeaseID.ValueInt64())
	assert.Equal(t, int64(607), got.Leases[0].DefinitionID.ValueInt64())
	assert.Equal(t, "2026-08-02T00:00:00Z", got.Leases[0].ValidUntil.ValueString())
}

func TestBuildRetentionLeaseDataSource_MissingLeaseIDIsAnError(t *testing.T) {
	env := build03NewEnv(t)
	env.mock.EXPECT().GetRetentionLease(gomock.Any(), gomock.Any()).Return(nil, build03LeaseMissing())
	cfg := build03LeaseDSConfig()
	cfg.LeaseID = types.Int64Value(1)

	resp, _ := build03LeaseDSRead(t, env, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "has no retention lease 1")
}

func TestBuildRetentionLeaseDataSource_ByBuild(t *testing.T) {
	env := build03NewEnv(t)
	a, b := build03Lease(1, "o1", 30, false), build03Lease(2, "o2", 30, true)
	env.mock.EXPECT().GetRetentionLeasesForBuild(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetRetentionLeasesForBuildArgs) (*[]build.RetentionLease, error) {
			assert.Equal(t, 129, *args.BuildId)
			return &[]build.RetentionLease{a, b}, nil
		},
	)
	cfg := build03LeaseDSConfig()
	cfg.BuildID = types.Int64Value(129)

	resp, got := build03LeaseDSRead(t, env, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "proj/build/129", got.ID.ValueString())
	require.Len(t, got.Leases, 2)
	assert.True(t, got.Leases[1].ProtectPipeline.ValueBool())
}

func TestBuildRetentionLeaseDataSource_ByOwnerNarrowedToARunUsesTheMinimalLookup(t *testing.T) {
	env := build03NewEnv(t)
	lease := build03Lease(137, "Pipeline:607", 30, false)
	env.mock.EXPECT().GetRetentionLeasesByMinimalRetentionLeases(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetRetentionLeasesByMinimalRetentionLeasesArgs) (*[]build.RetentionLease, error) {
			require.Len(t, *args.LeasesToFetch, 1)
			m := (*args.LeasesToFetch)[0]
			assert.Equal(t, "Pipeline:607", *m.OwnerId)
			assert.Equal(t, 607, *m.DefinitionId)
			assert.Equal(t, 129, *m.RunId)
			return &[]build.RetentionLease{lease}, nil
		},
	)
	cfg := build03LeaseDSConfig()
	cfg.OwnerID = types.StringValue("Pipeline:607")
	cfg.DefinitionID = types.Int64Value(607)
	cfg.RunID = types.Int64Value(129)

	resp, got := build03LeaseDSRead(t, env, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, got.Leases, 1)
}

func TestBuildRetentionLeaseDataSource_ByOwnerAlone(t *testing.T) {
	env := build03NewEnv(t)
	env.mock.EXPECT().GetRetentionLeasesByOwnerId(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetRetentionLeasesByOwnerIdArgs) (*[]build.RetentionLease, error) {
			assert.Equal(t, "o", *args.OwnerId)
			assert.Nil(t, args.DefinitionId)
			assert.Nil(t, args.RunId)
			return &[]build.RetentionLease{}, nil
		},
	)
	cfg := build03LeaseDSConfig()
	cfg.OwnerID = types.StringValue("o")

	resp, got := build03LeaseDSRead(t, env, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.NotNil(t, got.Leases)
	assert.Empty(t, got.Leases)
}

func TestBuildRetentionLeaseDataSource_ByUser(t *testing.T) {
	env := build03NewEnv(t)
	const user = "49e26c2f-ec33-6e72-b494-dedb0aee09e1"
	env.mock.EXPECT().GetRetentionLeasesByUserId(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetRetentionLeasesByUserIdArgs) (*[]build.RetentionLease, error) {
			assert.Equal(t, user, args.UserOwnerId.String())
			assert.Equal(t, 607, *args.DefinitionId)
			return &[]build.RetentionLease{build03Lease(5, "u", 30, false)}, nil
		},
	)
	cfg := build03LeaseDSConfig()
	cfg.UserID = types.StringValue(user)
	cfg.DefinitionID = types.Int64Value(607)

	resp, got := build03LeaseDSRead(t, env, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "proj/user/"+user, got.ID.ValueString())
	assert.Len(t, got.Leases, 1)
}
