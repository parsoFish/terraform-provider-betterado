//go:build all || dashboard

package dashboard

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
)

// dashboardGroupTestStore is an in-memory stand-in for the framework's private state.
type dashboardGroupTestStore map[string][]byte

func (s dashboardGroupTestStore) GetKey(_ context.Context, key string) ([]byte, diag.Diagnostics) {
	return s[key], nil
}

func (s dashboardGroupTestStore) SetKey(_ context.Context, key string, v []byte) diag.Diagnostics {
	s[key] = v
	return nil
}

func TestDashboardGroupResource_CreateRecordsThePriorNamesAndPositionsOfTheManagedDashboards(t *testing.T) {
	fake := dashboardGroupTestFake()
	r := dashboardGroupTestResource(fake)
	store := dashboardGroupTestStore{}

	resp := &resource.CreateResponse{State: dashboardGroupTestEmptyState(t)}
	resp.Diagnostics.Append(r.create(context.Background(), dashboardGroupTestPlan(t, dashboardGroupTestList(
		t,
		dashboardGroupTestDesired(dashboardGroupTestIDA, "alpha-renamed", 2),
	)), store, &resp.State)...)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.JSONEq(t, `{"entries":[{"dashboard_id":"`+dashboardGroupTestIDA+`","name":"alpha","position":1}]}`,
		string(store[dashboardGroupPriorKey]), "only the dashboards the resource manages are recorded, as they were")
}

func TestDashboardGroupResource_CreateKeepsStateWhenTheServiceNeverShowsTheWrite(t *testing.T) {
	fake := dashboardGroupTestFake()
	fake.staleReads = 1 << 30
	r := dashboardGroupTestResource(fake)
	r.awaitTimeout = 30 * time.Millisecond
	store := dashboardGroupTestStore{}

	resp := &resource.CreateResponse{State: dashboardGroupTestEmptyState(t)}
	resp.Diagnostics.Append(r.create(context.Background(), dashboardGroupTestPlan(t, dashboardGroupTestList(
		t,
		dashboardGroupTestDesired(dashboardGroupTestIDA, "alpha-renamed", 2),
	)), store, &resp.State)...)

	require.True(t, resp.Diagnostics.HasError())
	require.NotEmpty(t, store[dashboardGroupPriorKey], "the record is saved before the wait")
	require.False(t, resp.State.Raw.IsNull(), "state is saved as soon as the write is accepted, so the record is not lost")
}

func TestDashboardGroupResource_CreateWithoutEntriesRecordsNothingToRestore(t *testing.T) {
	fake := dashboardGroupTestFake()
	r := dashboardGroupTestResource(fake)
	store := dashboardGroupTestStore{}
	resp := &resource.CreateResponse{State: dashboardGroupTestEmptyState(t)}
	resp.Diagnostics.Append(r.create(context.Background(), dashboardGroupTestPlan(t, dashboardGroupTestList(t)), store, &resp.State)...)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, fake.replaced)
	assert.JSONEq(t, `{"entries":[]}`, string(store[dashboardGroupPriorKey]))
}

func TestDashboardGroupResource_DeletePutsTheRecordedNamesAndPositionsBackAndReadsThemBack(t *testing.T) {
	fake := dashboardGroupTestFake() // alpha at 1, bravo at 2
	r := dashboardGroupTestResource(fake)
	store := dashboardGroupTestStore{}
	resp := &resource.CreateResponse{State: dashboardGroupTestEmptyState(t)}
	resp.Diagnostics.Append(r.create(context.Background(), dashboardGroupTestPlan(t, dashboardGroupTestList(
		t,
		dashboardGroupTestDesired(dashboardGroupTestIDA, "alpha-renamed", 2),
		dashboardGroupTestDesired(dashboardGroupTestIDB, "bravo-renamed", 1),
	)), store, &resp.State)...)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	diags := r.restore(context.Background(), dashboardGroupTestProject, dashboardGroupTestTeam, store)
	require.False(t, diags.HasError(), "%v", diags)
	require.Len(t, fake.replaced, 2)
	got := map[string]string{}
	for _, e := range *fake.group.DashboardEntries {
		got[e.Id.String()] = *e.Name
	}
	assert.Equal(t, "alpha", got[dashboardGroupTestIDA])
	assert.Equal(t, "bravo", got[dashboardGroupTestIDB])
}

func TestDashboardGroupResource_DeleteSkipsADashboardThatIsGone(t *testing.T) {
	fake := dashboardGroupTestFake()
	r := dashboardGroupTestResource(fake)
	store := dashboardGroupTestStore{dashboardGroupPriorKey: []byte(`{"entries":[{"dashboard_id":"` + dashboardGroupTestIDC + `","name":"gone","position":3}]}`)}
	diags := r.restore(context.Background(), dashboardGroupTestProject, dashboardGroupTestTeam, store)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Empty(t, fake.replaced, "a dashboard that no longer exists has nothing to restore")
}

func TestDashboardGroupResource_DeleteRefusedRestoreReturnsTheAPIMessage(t *testing.T) {
	fake := dashboardGroupTestFake()
	fake.replaceErr = errors.New("name already taken by the service")
	r := dashboardGroupTestResource(fake)
	store := dashboardGroupTestStore{dashboardGroupPriorKey: []byte(`{"entries":[{"dashboard_id":"` + dashboardGroupTestIDA + `","name":"older","position":1}]}`)}
	diags := r.restore(context.Background(), dashboardGroupTestProject, dashboardGroupTestTeam, store)
	require.True(t, diags.HasError())
	assert.Contains(t, diags.Errors()[0].Detail(), "name already taken by the service")
}

func TestDashboardGroupResource_DeleteOfAnImportedResourceLeavesTheDashboards(t *testing.T) {
	fake := dashboardGroupTestFake()
	r := dashboardGroupTestResource(fake)
	diags := r.restore(context.Background(), dashboardGroupTestProject, dashboardGroupTestTeam, dashboardGroupTestStore{})
	require.False(t, diags.HasError(), "%v", diags)
	assert.Empty(t, fake.replaced)
	assert.Zero(t, fake.gets)
}

// dashboardGroupFailingStore refuses to save a record.
type dashboardGroupFailingStore struct{ dashboardGroupTestStore }

func (dashboardGroupFailingStore) SetKey(context.Context, string, []byte) diag.Diagnostics {
	var d diag.Diagnostics
	d.AddError("private state", "the record cannot be saved")
	return d
}

func TestDashboardGroupResource_ARecordThatCannotBeSavedStopsTheWrite(t *testing.T) {
	fake := dashboardGroupTestFake()
	r := dashboardGroupTestResource(fake)
	resp := &resource.CreateResponse{State: dashboardGroupTestEmptyState(t)}
	resp.Diagnostics.Append(r.create(context.Background(), dashboardGroupTestPlan(t, dashboardGroupTestList(
		t, dashboardGroupTestDesired(dashboardGroupTestIDA, "alpha-renamed", 2),
	)), dashboardGroupFailingStore{dashboardGroupTestStore{}}, &resp.State)...)
	require.True(t, resp.Diagnostics.HasError())
	assert.Empty(t, fake.replaced, "nothing is written when the record could not be saved")
}

// An update that starts managing a dashboard adopts it: the record is extended with the name and
// position the group has for it, so destroy puts those back.
func TestDashboardGroupResource_UpdateExtendsTheRecordWithADashboardItStartsToManage(t *testing.T) {
	fake := dashboardGroupTestFake() // alpha at 1, bravo at 2
	r := dashboardGroupTestResource(fake)
	store := dashboardGroupTestStore{}
	created := &resource.CreateResponse{State: dashboardGroupTestEmptyState(t)}
	created.Diagnostics.Append(r.create(context.Background(), dashboardGroupTestPlan(t, dashboardGroupTestList(
		t, dashboardGroupTestDesired(dashboardGroupTestIDA, "alpha-renamed", 2),
	)), store, &created.State)...)
	require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)

	both := dashboardGroupTestList(t,
		dashboardGroupTestDesired(dashboardGroupTestIDA, "alpha-renamed", 2),
		dashboardGroupTestDesired(dashboardGroupTestIDB, "bravo-renamed", 1))
	oldState := dashboardGroupTestList(t, dashboardGroupTestDesired(dashboardGroupTestIDA, "alpha-renamed", 2))
	req := resource.UpdateRequest{Plan: dashboardGroupTestPlan(t, both), State: dashboardGroupTestState(t, oldState)}
	resp := &resource.UpdateResponse{State: dashboardGroupTestState(t, oldState)}
	private := dashboardGroupInitPrivate(t, resp, store)
	r.Update(context.Background(), req, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	raw, d := private.GetKey(context.Background(), dashboardGroupPriorKey)
	require.False(t, d.HasError())
	assert.JSONEq(t, `{"entries":[{"dashboard_id":"`+dashboardGroupTestIDA+`","name":"alpha","position":1},{"dashboard_id":"`+dashboardGroupTestIDB+`","name":"bravo","position":2}]}`,
		string(raw), "the dashboard the update started to manage is recorded as the group had it")

	diags := r.restore(context.Background(), dashboardGroupTestProject, dashboardGroupTestTeam, private)
	require.False(t, diags.HasError(), "%v", diags)
	got := map[string]string{}
	for _, e := range *fake.group.DashboardEntries {
		got[e.Id.String()] = *e.Name
	}
	assert.Equal(t, "alpha", got[dashboardGroupTestIDA])
	assert.Equal(t, "bravo", got[dashboardGroupTestIDB])
}

// dashboardGroupInitPrivate gives a response the private state the framework would hand it (its
// type is internal, so it is built by reflection), seeded from store.
func dashboardGroupInitPrivate(t *testing.T, resp *resource.UpdateResponse, store dashboardGroupTestStore) adoption.Store {
	t.Helper()
	field := reflect.ValueOf(resp).Elem().FieldByName("Private")
	require.True(t, field.IsValid())
	field.Set(reflect.New(field.Type().Elem()))
	private, ok := field.Interface().(adoption.Store)
	require.True(t, ok)
	for k, v := range store {
		require.False(t, private.SetKey(context.Background(), k, v).HasError())
	}
	return private
}
