//go:build all || dashboard

package dashboard

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/dashboardgroup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	dashboardGroupTestProject = "6ddb680c-093d-4953-9561-2266eb7af800"
	dashboardGroupTestTeam    = "27e08fe0-c65a-4c0c-80df-5388bc3e1414"
)

// dashboardGroupFake is the dashboard group API: a write changes the group at once, but the next
// staleReads reads still answer the group as it was before the write.
type dashboardGroupFake struct {
	group      *azdodashboard.DashboardGroup
	previous   *azdodashboard.DashboardGroup
	staleReads int
	staleLeft  int
	getErr     error
	replaceErr error
	replaced   []*azdodashboard.DashboardGroup
	gets       int
}

func (f *dashboardGroupFake) GetDashboardGroup(context.Context, dashboardgroup.GetDashboardGroupArgs) (*azdodashboard.DashboardGroup, error) {
	f.gets++
	if f.getErr != nil {
		return nil, f.getErr
	}
	if f.staleLeft > 0 {
		f.staleLeft--
		return f.previous, nil
	}
	return f.group, nil
}

func (f *dashboardGroupFake) ReplaceDashboardGroup(_ context.Context, args dashboardgroup.ReplaceDashboardGroupArgs) (*azdodashboard.DashboardGroup, error) {
	if f.replaceErr != nil {
		return nil, f.replaceErr
	}
	f.replaced = append(f.replaced, args.Group)
	f.previous = f.group
	f.group = args.Group
	f.staleLeft = f.staleReads
	return args.Group, nil
}

func dashboardGroupTestResource(fake *dashboardGroupFake) *DashboardGroupResource {
	return &DashboardGroupResource{
		client:        &client.AggregatedClient{DashboardGroupClient: fake, Ctx: context.Background()},
		awaitInterval: time.Millisecond,
		awaitTimeout:  time.Second,
	}
}

func dashboardGroupTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewDashboardGroupResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return resp
}

func dashboardGroupTestList(t *testing.T, entries ...dashboardGroupEntryModel) types.List {
	t.Helper()
	list, diags := types.ListValueFrom(context.Background(), types.ObjectType{AttrTypes: dashboardGroupEntryAttrTypes}, entries)
	require.False(t, diags.HasError())
	return list
}

func dashboardGroupTestPlan(t *testing.T, entries types.List) tfsdk.Plan {
	t.Helper()
	s := dashboardGroupTestSchema(t).Schema
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	diags := plan.Set(context.Background(), &dashboardGroupResourceModel{
		ID:                      types.StringUnknown(),
		ProjectID:               types.StringValue(dashboardGroupTestProject),
		TeamID:                  types.StringValue(dashboardGroupTestTeam),
		TeamDashboardPermission: types.StringUnknown(),
		DashboardEntries:        entries,
	})
	require.False(t, diags.HasError(), "%v", diags)
	return plan
}

func dashboardGroupTestEmptyState(t *testing.T) tfsdk.State {
	t.Helper()
	s := dashboardGroupTestSchema(t).Schema
	return tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
}

func dashboardGroupTestState(t *testing.T, entries types.List) tfsdk.State {
	t.Helper()
	state := dashboardGroupTestEmptyState(t)
	diags := state.Set(context.Background(), &dashboardGroupResourceModel{
		ID:                      types.StringValue(dashboardGroupID(dashboardGroupTestProject, dashboardGroupTestTeam)),
		ProjectID:               types.StringValue(dashboardGroupTestProject),
		TeamID:                  types.StringValue(dashboardGroupTestTeam),
		TeamDashboardPermission: types.StringValue("read"),
		DashboardEntries:        entries,
	})
	require.False(t, diags.HasError(), "%v", diags)
	return state
}

func dashboardGroupTestModel(t *testing.T, state tfsdk.State) dashboardGroupResourceModel {
	t.Helper()
	var model dashboardGroupResourceModel
	require.False(t, state.Get(context.Background(), &model).HasError())
	return model
}

// dashboardGroupTestCreate runs Create's logic with an in-memory private state (the framework's own
// type cannot be built outside the framework).
func dashboardGroupTestCreate(r *DashboardGroupResource, ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	resp.Diagnostics.Append(r.create(ctx, req.Plan, dashboardGroupTestStore{}, &resp.State)...)
}

func dashboardGroupTestFake() *dashboardGroupFake {
	return &dashboardGroupFake{group: dashboardGroupTestGroup(
		dashboardGroupTestEntry(dashboardGroupTestIDA, "alpha", 1),
		dashboardGroupTestEntry(dashboardGroupTestIDB, "bravo", 2),
	)}
}

func TestDashboardGroupResource_SchemaIsValid(t *testing.T) {
	resp := dashboardGroupTestSchema(t)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	assert.True(t, resp.Schema.Attributes["team_dashboard_permission"].IsComputed())
	assert.False(t, resp.Schema.Attributes["team_dashboard_permission"].IsOptional(), "the service ignores a write of the permission, so it is read-only")
}

func TestDashboardGroupResource_CreateWritesNameAndPositionAndKeepsUnlistedDashboards(t *testing.T) {
	fake := dashboardGroupTestFake()
	fake.group = dashboardGroupTestGroup(
		dashboardGroupTestEntry(dashboardGroupTestIDA, "alpha", 1),
		dashboardGroupTestEntry(dashboardGroupTestIDB, "bravo", 2),
		dashboardGroupTestEntry(dashboardGroupTestIDC, "charlie", 3),
	)
	r := dashboardGroupTestResource(fake)

	resp := &resource.CreateResponse{State: dashboardGroupTestEmptyState(t)}
	dashboardGroupTestCreate(r, context.Background(), resource.CreateRequest{Plan: dashboardGroupTestPlan(t, dashboardGroupTestList(
		t,
		dashboardGroupTestDesired(dashboardGroupTestIDA, "alpha-renamed", 2),
		dashboardGroupTestDesired(dashboardGroupTestIDB, "bravo", 1),
	))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, fake.replaced, 1)
	assert.Len(t, *fake.replaced[0].DashboardEntries, 3, "the unlisted dashboard goes back with the write so the service does not remove it")

	model := dashboardGroupTestModel(t, resp.State)
	assert.Equal(t, dashboardGroupTestProject+"/"+dashboardGroupTestTeam, model.ID.ValueString())
	assert.Equal(t, "read", model.TeamDashboardPermission.ValueString())
	var entries []dashboardGroupEntryModel
	require.False(t, model.DashboardEntries.ElementsAs(context.Background(), &entries, false).HasError())
	require.Len(t, entries, 2, "only the listed dashboards are managed")
	assert.Equal(t, "alpha-renamed", entries[0].Name.ValueString())
	assert.EqualValues(t, 2, entries[0].Position.ValueInt64())
}

func TestDashboardGroupResource_CreateWaitsOutAStaleReadAfterTheWrite(t *testing.T) {
	fake := dashboardGroupTestFake()
	fake.staleReads = 3
	r := dashboardGroupTestResource(fake)

	resp := &resource.CreateResponse{State: dashboardGroupTestEmptyState(t)}
	dashboardGroupTestCreate(r, context.Background(), resource.CreateRequest{Plan: dashboardGroupTestPlan(t, dashboardGroupTestList(
		t,
		dashboardGroupTestDesired(dashboardGroupTestIDA, "alpha-renamed", 2),
	))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var entries []dashboardGroupEntryModel
	require.False(t, dashboardGroupTestModel(t, resp.State).DashboardEntries.ElementsAs(context.Background(), &entries, false).HasError())
	require.Len(t, entries, 1)
	assert.Equal(t, "alpha-renamed", entries[0].Name.ValueString(), "the state shows the written name, not the stale read")
	assert.EqualValues(t, 2, entries[0].Position.ValueInt64())
	assert.Equal(t, 1+3+1, fake.gets, "one read before the write, three stale reads, one that shows it")
}

func TestDashboardGroupResource_CreateTimesOutWhenTheServiceNeverShowsTheWrite(t *testing.T) {
	fake := dashboardGroupTestFake()
	fake.staleReads = 1 << 30
	r := dashboardGroupTestResource(fake)
	r.awaitTimeout = 30 * time.Millisecond

	resp := &resource.CreateResponse{State: dashboardGroupTestEmptyState(t)}
	dashboardGroupTestCreate(r, context.Background(), resource.CreateRequest{Plan: dashboardGroupTestPlan(t, dashboardGroupTestList(
		t,
		dashboardGroupTestDesired(dashboardGroupTestIDA, "alpha-renamed", 2),
	))}, resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "still does not show what was written")
}

func TestDashboardGroupResource_CreateWithoutEntriesWritesNothingAndReportsEveryDashboard(t *testing.T) {
	fake := dashboardGroupTestFake()
	r := dashboardGroupTestResource(fake)

	resp := &resource.CreateResponse{State: dashboardGroupTestEmptyState(t)}
	dashboardGroupTestCreate(r, context.Background(), resource.CreateRequest{Plan: dashboardGroupTestPlan(t, types.ListUnknown(types.ObjectType{AttrTypes: dashboardGroupEntryAttrTypes}))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Empty(t, fake.replaced, "nothing is managed, so nothing is written")
	assert.Len(t, dashboardGroupTestModel(t, resp.State).DashboardEntries.Elements(), 2)
}

func TestDashboardGroupResource_CreateErrors(t *testing.T) {
	plan := func(t *testing.T) tfsdk.Plan {
		return dashboardGroupTestPlan(t, dashboardGroupTestList(t, dashboardGroupTestDesired(dashboardGroupTestIDA, "x", 1)))
	}

	t.Run("a dashboard that is not in the group", func(t *testing.T) {
		fake := dashboardGroupTestFake()
		resp := &resource.CreateResponse{State: dashboardGroupTestEmptyState(t)}
		dashboardGroupTestCreate(dashboardGroupTestResource(fake), context.Background(), resource.CreateRequest{Plan: dashboardGroupTestPlan(t, dashboardGroupTestList(t,
			dashboardGroupTestDesired(dashboardGroupTestIDC, "x", 1)))}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Empty(t, fake.replaced)
	})
	t.Run("the read fails", func(t *testing.T) {
		fake := dashboardGroupTestFake()
		fake.getErr = errors.New("boom")
		resp := &resource.CreateResponse{State: dashboardGroupTestEmptyState(t)}
		dashboardGroupTestCreate(dashboardGroupTestResource(fake), context.Background(), resource.CreateRequest{Plan: plan(t)}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
	})
	t.Run("the write fails", func(t *testing.T) {
		fake := dashboardGroupTestFake()
		fake.replaceErr = errors.New("refused")
		resp := &resource.CreateResponse{State: dashboardGroupTestEmptyState(t)}
		dashboardGroupTestCreate(dashboardGroupTestResource(fake), context.Background(), resource.CreateRequest{Plan: plan(t)}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "refused")
	})
}

func TestDashboardGroupResource_UpdateDropsAnEntryFromManagementWithoutTouchingTheDashboard(t *testing.T) {
	fake := dashboardGroupTestFake()
	r := dashboardGroupTestResource(fake)

	state := dashboardGroupTestState(t, dashboardGroupTestList(
		t,
		dashboardGroupTestDesired(dashboardGroupTestIDA, "alpha", 1),
		dashboardGroupTestDesired(dashboardGroupTestIDB, "bravo", 2),
	))
	resp := &resource.UpdateResponse{State: state}
	r.Update(context.Background(), resource.UpdateRequest{
		State: state,
		Plan:  dashboardGroupTestPlan(t, dashboardGroupTestList(t, dashboardGroupTestDesired(dashboardGroupTestIDA, "alpha", 5))),
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, fake.replaced, 1)
	written := *fake.replaced[0].DashboardEntries
	require.Len(t, written, 2)
	assert.Equal(t, 5, *written[0].Position)
	assert.Equal(t, 2, *written[1].Position, "the dashboard that is no longer listed keeps its position")
	assert.Len(t, dashboardGroupTestModel(t, resp.State).DashboardEntries.Elements(), 1)
}

func TestDashboardGroupResource_ReadKeepsTheManagedEntriesAndReportsDrift(t *testing.T) {
	fake := dashboardGroupTestFake()
	r := dashboardGroupTestResource(fake)
	// someone renamed alpha in the portal and added a dashboard
	fake.group = dashboardGroupTestGroup(
		dashboardGroupTestEntry(dashboardGroupTestIDA, "renamed in the portal", 1),
		dashboardGroupTestEntry(dashboardGroupTestIDB, "bravo", 2),
		dashboardGroupTestEntry(dashboardGroupTestIDC, "charlie", 3),
	)

	state := dashboardGroupTestState(t, dashboardGroupTestList(t, dashboardGroupTestDesired(dashboardGroupTestIDA, "alpha", 1)))
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	require.False(t, resp.Diagnostics.HasError())

	var entries []dashboardGroupEntryModel
	require.False(t, dashboardGroupTestModel(t, resp.State).DashboardEntries.ElementsAs(context.Background(), &entries, false).HasError())
	require.Len(t, entries, 1)
	assert.Equal(t, "renamed in the portal", entries[0].Name.ValueString())
}

func TestDashboardGroupResource_ReadAfterImportReportsEveryDashboard(t *testing.T) {
	fake := dashboardGroupTestFake()
	r := dashboardGroupTestResource(fake)

	state := dashboardGroupTestState(t, types.ListNull(types.ObjectType{AttrTypes: dashboardGroupEntryAttrTypes}))
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Len(t, dashboardGroupTestModel(t, resp.State).DashboardEntries.Elements(), 2)
}

func TestDashboardGroupResource_ReadRemovesTheResourceOnlyWhenTheGroupIsGone(t *testing.T) {
	state := dashboardGroupTestState(t, dashboardGroupTestList(t))

	gone := dashboardGroupTestFake()
	gone.getErr = dashboardGroupTestNotFound()
	resp := &resource.ReadResponse{State: state}
	dashboardGroupTestResource(gone).Read(context.Background(), resource.ReadRequest{State: state}, resp)
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a 404 means the team is gone: the resource leaves the state")

	broken := dashboardGroupTestFake()
	broken.getErr = errors.New("service unavailable")
	resp = &resource.ReadResponse{State: state}
	dashboardGroupTestResource(broken).Read(context.Background(), resource.ReadRequest{State: state}, resp)
	require.True(t, resp.Diagnostics.HasError(), "any other error is an error, never 'gone'")
	assert.False(t, resp.State.Raw.IsNull())
}

func TestDashboardGroupResource_ImportState(t *testing.T) {
	r := NewDashboardGroupResource().(*DashboardGroupResource)

	resp := &resource.ImportStateResponse{State: dashboardGroupTestEmptyState(t)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: dashboardGroupTestProject + "/" + dashboardGroupTestTeam}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	model := dashboardGroupTestModel(t, resp.State)
	assert.Equal(t, dashboardGroupTestProject, model.ProjectID.ValueString())
	assert.Equal(t, dashboardGroupTestTeam, model.TeamID.ValueString())
	assert.True(t, model.DashboardEntries.IsNull())

	for _, bad := range []string{"", "only-one", "a/b/c"} {
		resp = &resource.ImportStateResponse{State: dashboardGroupTestEmptyState(t)}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, resp)
		assert.True(t, resp.Diagnostics.HasError(), "%q", bad)
	}
}

func TestDashboardGroupDataSource_ReadsTheGroup(t *testing.T) {
	fake := dashboardGroupTestFake()
	d := &DashboardGroupDataSource{client: &client.AggregatedClient{DashboardGroupClient: fake, Ctx: context.Background()}}

	var schemaResp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	require.False(t, schemaResp.Schema.ValidateImplementation(context.Background()).HasError())

	tfType := schemaResp.Schema.Type().TerraformType(context.Background())
	config := tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(tfType, nil)}
	state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(tfType, nil)}
	require.False(t, state.Set(context.Background(), &dashboardGroupDataSourceModel{
		ID:                      types.StringNull(),
		ProjectID:               types.StringValue(dashboardGroupTestProject),
		TeamID:                  types.StringValue(dashboardGroupTestTeam),
		TeamDashboardPermission: types.StringNull(),
		DashboardEntries:        types.ListNull(types.ObjectType{AttrTypes: dashboardGroupDataEntryAttrTypes}),
	}).HasError())
	config.Raw = state.Raw

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(tfType, nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: config}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model dashboardGroupDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, dashboardGroupTestProject+"/"+dashboardGroupTestTeam, model.ID.ValueString())
	assert.Equal(t, "read", model.TeamDashboardPermission.ValueString())
	assert.Len(t, model.DashboardEntries.Elements(), 2)

	fake.getErr = errors.New("boom")
	resp = &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(tfType, nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: config}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestDashboardGroupNameValidators(t *testing.T) {
	check := func(value string) bool {
		var resp validator.StringResponse
		for _, v := range dashboardGroupNameValidators() {
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, &resp)
		}
		return !resp.Diagnostics.HasError()
	}

	assert.True(t, check("a"))
	assert.True(t, check(strings.Repeat("x", 32)))
	assert.False(t, check(""))
	assert.False(t, check(strings.Repeat("x", 33)), "the service refuses a name over 32 characters (VS402422)")
}

func TestDashboardGroupIDValidators(t *testing.T) {
	check := func(value string) bool {
		var resp validator.StringResponse
		for _, v := range dashboardGroupIDValidators() {
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, &resp)
		}
		return !resp.Diagnostics.HasError()
	}

	assert.True(t, check(dashboardGroupTestIDA))
	assert.True(t, check("9C6C9082-95A8-48B7-B7CA-9B1405C22A00"))
	assert.False(t, check(""))
	assert.False(t, check("not-a-uuid"))
	assert.False(t, check(dashboardGroupTestIDA+"/x"))
}
