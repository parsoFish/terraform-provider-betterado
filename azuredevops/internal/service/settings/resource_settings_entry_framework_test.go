//go:build all || settings

package settings

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adosettings "github.com/microsoft/azure-devops-go-api/azuredevops/v7/settings"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const settingsEntryTestProject = "00000000-0000-0000-0000-0000000000a1"

// settingsEntryFakeClient is an in-memory settings store. A read made within
// staleReads reads of a write still sees the store as it was before the write,
// the way the service answers straight after a change.
type settingsEntryFakeClient struct {
	mu         sync.Mutex
	entries    map[string]interface{} // "<scope>|<full key>" -> value
	previous   map[string]interface{}
	staleReads int
	staleLeft  int
	reads      int
	failRead   error
	failSet    error
	failRemove error
}

func newSettingsEntryFake() *settingsEntryFakeClient {
	return &settingsEntryFakeClient{entries: map[string]interface{}{}}
}

func settingsEntryFakeScope(name, value string) string { return name + "/" + value }

func (f *settingsEntryFakeClient) snapshotLocked() {
	f.previous = make(map[string]interface{}, len(f.entries))
	for k, v := range f.entries {
		f.previous[k] = v
	}
	f.staleLeft = f.staleReads
}

func (f *settingsEntryFakeClient) list(scope, prefix string) *map[string]interface{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	source := f.entries
	if f.staleLeft > 0 {
		source = f.previous
		f.staleLeft--
	}
	out := map[string]interface{}{}
	for k, v := range source {
		s, full, _ := strings.Cut(k, "|")
		if s != scope {
			continue
		}
		if prefix == "" {
			out[full] = v
		} else if rest, ok := strings.CutPrefix(full, prefix+"/"); ok {
			out[rest] = v
		}
	}
	return &out
}

func (f *settingsEntryFakeClient) GetEntries(_ context.Context, a adosettings.GetEntriesArgs) (*map[string]interface{}, error) {
	if f.failRead != nil {
		return nil, f.failRead
	}
	return f.list(*a.UserScope, *a.Key), nil
}

func (f *settingsEntryFakeClient) GetEntriesForScope(_ context.Context, a adosettings.GetEntriesForScopeArgs) (*map[string]interface{}, error) {
	if f.failRead != nil {
		return nil, f.failRead
	}
	return f.list(*a.UserScope+"@"+settingsEntryFakeScope(*a.ScopeName, *a.ScopeValue), *a.Key), nil
}

func (f *settingsEntryFakeClient) set(scope string, entries map[string]interface{}) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failSet != nil {
		return f.failSet
	}
	f.snapshotLocked()
	for k, v := range entries {
		f.entries[scope+"|"+k] = v
	}
	return nil
}

func (f *settingsEntryFakeClient) SetEntries(_ context.Context, a adosettings.SetEntriesArgs) error {
	return f.set(*a.UserScope, *a.Entries)
}

func (f *settingsEntryFakeClient) SetEntriesForScope(_ context.Context, a adosettings.SetEntriesForScopeArgs) error {
	return f.set(*a.UserScope+"@"+settingsEntryFakeScope(*a.ScopeName, *a.ScopeValue), *a.Entries)
}

func (f *settingsEntryFakeClient) remove(scope, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failRemove != nil {
		return f.failRemove
	}
	f.snapshotLocked()
	for k := range f.entries {
		if k == scope+"|"+key || strings.HasPrefix(k, scope+"|"+key+"/") {
			delete(f.entries, k)
		}
	}
	return nil
}

func (f *settingsEntryFakeClient) RemoveEntries(_ context.Context, a adosettings.RemoveEntriesArgs) error {
	return f.remove(*a.UserScope, *a.Key)
}

func (f *settingsEntryFakeClient) RemoveEntriesForScope(_ context.Context, a adosettings.RemoveEntriesForScopeArgs) error {
	return f.remove(*a.UserScope+"@"+settingsEntryFakeScope(*a.ScopeName, *a.ScopeValue), *a.Key)
}

func settingsEntryNotFound() error {
	status := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &status}
}

func settingsEntryTestResource(fake *settingsEntryFakeClient) *SettingsEntryResource {
	return &SettingsEntryResource{client: &client.AggregatedClient{SettingsClient: fake, Ctx: context.Background()}}
}

func settingsEntryTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	resp := resource.SchemaResponse{}
	NewSettingsEntryResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	return resp
}

func settingsEntryTestState(t *testing.T, model *settingsEntryModel) tfsdk.State {
	t.Helper()
	schemaResp := settingsEntryTestSchema(t)
	state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}
	if model != nil {
		require.False(t, state.Set(context.Background(), model).HasError())
	}
	return state
}

func settingsEntryTestModel(key, value string) settingsEntryModel {
	return settingsEntryModel{
		ID:         types.StringUnknown(),
		Key:        types.StringValue(key),
		Value:      types.StringValue(value),
		UserScope:  types.StringValue("host"),
		ScopeName:  types.StringNull(),
		ScopeValue: types.StringNull(),
	}
}

func settingsEntryTestScoped(model settingsEntryModel) settingsEntryModel {
	model.ScopeName = types.StringValue("project")
	model.ScopeValue = types.StringValue(settingsEntryTestProject)
	return model
}

func settingsEntryTestCreate(t *testing.T, r *SettingsEntryResource, model settingsEntryModel) (*resource.CreateResponse, settingsEntryModel) {
	t.Helper()
	plan := settingsEntryTestState(t, &model)
	resp := &resource.CreateResponse{State: settingsEntryTestState(t, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: plan.Schema, Raw: plan.Raw}}, resp)
	var out settingsEntryModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func settingsEntryFastPolling(t *testing.T) {
	t.Helper()
	interval, timeout := settingsEntryPollInterval, settingsEntryPollTimeout
	settingsEntryPollInterval, settingsEntryPollTimeout = time.Millisecond, 200*time.Millisecond
	t.Cleanup(func() { settingsEntryPollInterval, settingsEntryPollTimeout = interval, timeout })
}

// The tests that change the polling variables cannot run in parallel with each other.

func TestSettingsEntryCreateHost(t *testing.T) {
	settingsEntryFastPolling(t)
	fake := newSettingsEntryFake()
	resp, out := settingsEntryTestCreate(t, settingsEntryTestResource(fake), settingsEntryTestModel("Contoso/Reports/Flag", `{"on": true}`))
	require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
	assert.Equal(t, "host///Contoso/Reports/Flag", out.ID.ValueString())
	assert.Equal(t, `{"on": true}`, out.Value.ValueString(), "state keeps the planned rendering")
	assert.Equal(t, map[string]interface{}{"on": true}, fake.entries["host|Contoso/Reports/Flag"])
}

func TestSettingsEntryCreateScoped(t *testing.T) {
	settingsEntryFastPolling(t)
	fake := newSettingsEntryFake()
	model := settingsEntryTestScoped(settingsEntryTestModel("Contoso/Flag", `"x"`))
	resp, out := settingsEntryTestCreate(t, settingsEntryTestResource(fake), model)
	require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
	assert.Equal(t, "host/project/"+settingsEntryTestProject+"/Contoso/Flag", out.ID.ValueString())
	assert.Equal(t, "x", fake.entries["host@project/"+settingsEntryTestProject+"|Contoso/Flag"])
	assert.Empty(t, fake.list("host", ""), "nothing is written at organisation scope")
}

// A read straight after the write still returns the old store: Create waits for it.
func TestSettingsEntryCreateWaitsForStaleRead(t *testing.T) {
	settingsEntryFastPolling(t)
	fake := newSettingsEntryFake()
	fake.staleReads = 3
	resp, _ := settingsEntryTestCreate(t, settingsEntryTestResource(fake), settingsEntryTestModel("Contoso/Flag", `true`))
	require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
	assert.GreaterOrEqual(t, fake.reads, 1+3+settingsEntryStableReads, "one check before the write, three stale polls and a stable run")
}

// A read that shows the new value once and the old value on the next read is not yet visible.
func TestSettingsEntryAwaitNeedsStableReads(t *testing.T) {
	settingsEntryFastPolling(t)
	fake := newSettingsEntryFake()
	fake.entries["host|Flag"] = "new"
	calls := 0
	flapping := &settingsEntryFlapClient{settingsEntryFakeClient: fake, flap: func() bool { calls++; return calls == 2 }}
	addr := settingsEntryAddress{userScope: "host", key: "Flag"}
	err := settingsEntryAwait(context.Background(), flapping, addr, "show new", func(v interface{}, found bool) bool { return found && v == "new" })
	require.NoError(t, err)
	assert.GreaterOrEqual(t, calls, 2+settingsEntryStableReads, "the flap restarts the count")
}

// settingsEntryFlapClient answers one read with an empty store when flap says so.
type settingsEntryFlapClient struct {
	*settingsEntryFakeClient
	flap func() bool
}

func (c *settingsEntryFlapClient) GetEntries(ctx context.Context, a adosettings.GetEntriesArgs) (*map[string]interface{}, error) {
	if c.flap() {
		return &map[string]interface{}{}, nil
	}
	return c.settingsEntryFakeClient.GetEntries(ctx, a)
}

func TestSettingsEntryCreateTimesOutWhenReadStaysStale(t *testing.T) {
	settingsEntryFastPolling(t)
	fake := newSettingsEntryFake()
	fake.staleReads = 1 << 20
	resp, _ := settingsEntryTestCreate(t, settingsEntryTestResource(fake), settingsEntryTestModel("Contoso/Flag", `true`))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "still did not show the value written")
}

func TestSettingsEntryCreateRefusesAnExistingEntry(t *testing.T) {
	settingsEntryFastPolling(t)
	fake := newSettingsEntryFake()
	fake.entries["host|Contoso/Flag"] = "platform"
	resp, _ := settingsEntryTestCreate(t, settingsEntryTestResource(fake), settingsEntryTestModel("Contoso/Flag", `"mine"`))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "host///Contoso/Flag")
	assert.Equal(t, "platform", fake.entries["host|Contoso/Flag"], "the existing value is untouched")
}

func TestSettingsEntryCreateReportsErrors(t *testing.T) {
	settingsEntryFastPolling(t)
	fake := newSettingsEntryFake()
	fake.failSet = errors.New("boom")
	resp, _ := settingsEntryTestCreate(t, settingsEntryTestResource(fake), settingsEntryTestModel("Contoso/Flag", `true`))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")

	fake = newSettingsEntryFake()
	fake.failRead = errors.New("denied")
	resp, _ = settingsEntryTestCreate(t, settingsEntryTestResource(fake), settingsEntryTestModel("Contoso/Flag", `true`))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
}

func settingsEntryTestRead(t *testing.T, r *SettingsEntryResource, model settingsEntryModel) (*resource.ReadResponse, settingsEntryModel) {
	t.Helper()
	state := settingsEntryTestState(t, &model)
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	var out settingsEntryModel
	if !resp.Diagnostics.HasError() && !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func TestSettingsEntryReadKeepsAnEquivalentValue(t *testing.T) {
	t.Parallel()
	fake := newSettingsEntryFake()
	fake.entries["host|Contoso/Flag"] = map[string]interface{}{"a": 1.0, "b": []interface{}{"x"}}
	model := settingsEntryTestModel("Contoso/Flag", `{ "b": ["x"], "a": 1 }`)
	model.ID = types.StringValue("host///Contoso/Flag")
	resp, out := settingsEntryTestRead(t, settingsEntryTestResource(fake), model)
	require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
	assert.Equal(t, `{ "b": ["x"], "a": 1 }`, out.Value.ValueString())
}

func TestSettingsEntryReadReportsDrift(t *testing.T) {
	t.Parallel()
	fake := newSettingsEntryFake()
	fake.entries["host|Top"] = "changed"
	model := settingsEntryTestModel("Top", `"original"`)
	model.ID = types.StringValue("host///Top")
	resp, out := settingsEntryTestRead(t, settingsEntryTestResource(fake), model)
	require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
	assert.Equal(t, `"changed"`, out.Value.ValueString())
}

func TestSettingsEntryReadRemovesAMissingEntry(t *testing.T) {
	t.Parallel()
	model := settingsEntryTestModel("Contoso/Gone", `1`)
	model.ID = types.StringValue("host///Contoso/Gone")
	resp, _ := settingsEntryTestRead(t, settingsEntryTestResource(newSettingsEntryFake()), model)
	require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "an entry removed outside Terraform leaves the state")

	// So does an entry whose scope is gone (404).
	fake := newSettingsEntryFake()
	fake.failRead = settingsEntryNotFound()
	resp, _ = settingsEntryTestRead(t, settingsEntryTestResource(fake), settingsEntryTestScoped(model))
	require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull())
}

func TestSettingsEntryReadReturnsOtherErrors(t *testing.T) {
	t.Parallel()
	fake := newSettingsEntryFake()
	fake.failRead = errors.New("service unavailable")
	model := settingsEntryTestModel("Contoso/Flag", `1`)
	resp, _ := settingsEntryTestRead(t, settingsEntryTestResource(fake), model)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "an error is not a deletion")
}

func TestSettingsEntryUpdateWaitsForStaleRead(t *testing.T) {
	settingsEntryFastPolling(t)
	fake := newSettingsEntryFake()
	fake.entries["host|Contoso/Flag"] = "old"
	fake.staleReads = 2
	r := settingsEntryTestResource(fake)
	plan := settingsEntryTestModel("Contoso/Flag", `"new"`)
	plan.ID = types.StringValue("host///Contoso/Flag")
	planState := settingsEntryTestState(t, &plan)
	resp := &resource.UpdateResponse{State: settingsEntryTestState(t, nil)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: tfsdk.Plan{Schema: planState.Schema, Raw: planState.Raw}}, resp)
	require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
	assert.Equal(t, "new", fake.entries["host|Contoso/Flag"])
	var out settingsEntryModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())
	assert.Equal(t, `"new"`, out.Value.ValueString())
}

func TestSettingsEntryDelete(t *testing.T) {
	settingsEntryFastPolling(t)
	fake := newSettingsEntryFake()
	fake.entries["host|Contoso/Flag"] = "x"
	fake.entries["host|Contoso/Other"] = "keep"
	fake.staleReads = 2
	model := settingsEntryTestModel("Contoso/Flag", `"x"`)
	model.ID = types.StringValue("host///Contoso/Flag")
	state := settingsEntryTestState(t, &model)
	resp := &resource.DeleteResponse{State: state}
	settingsEntryTestResource(fake).Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
	_, gone := fake.entries["host|Contoso/Flag"]
	assert.False(t, gone)
	assert.Equal(t, "keep", fake.entries["host|Contoso/Other"], "a sibling stays")
}

func TestSettingsEntryDeleteToleratesAMissingEntryAndReportsErrors(t *testing.T) {
	settingsEntryFastPolling(t)
	model := settingsEntryTestModel("Contoso/Flag", `"x"`)
	state := settingsEntryTestState(t, &model)
	resp := &resource.DeleteResponse{State: state}
	fake := newSettingsEntryFake()
	fake.failRemove = settingsEntryNotFound()
	settingsEntryTestResource(fake).Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
	assert.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)

	fake = newSettingsEntryFake()
	fake.failRemove = errors.New("forbidden")
	resp = &resource.DeleteResponse{State: state}
	settingsEntryTestResource(fake).Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "forbidden")
}

func TestSettingsEntryImportState(t *testing.T) {
	t.Parallel()
	r := settingsEntryTestResource(newSettingsEntryFake())
	for id, want := range map[string]settingsEntryModel{
		"host///Contoso/Flag": {Key: types.StringValue("Contoso/Flag"), ScopeName: types.StringNull(), ScopeValue: types.StringNull()},
		"host/project/" + settingsEntryTestProject + "/Contoso/Flag": {
			Key: types.StringValue("Contoso/Flag"), ScopeName: types.StringValue("project"), ScopeValue: types.StringValue(settingsEntryTestProject),
		},
	} {
		resp := &resource.ImportStateResponse{State: settingsEntryTestState(t, nil)}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
		var got settingsEntryModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, id, got.ID.ValueString())
		assert.Equal(t, want.Key, got.Key)
		assert.Equal(t, want.ScopeName, got.ScopeName)
		assert.Equal(t, want.ScopeValue, got.ScopeValue)
		assert.Equal(t, "host", got.UserScope.ValueString())
		assert.True(t, got.Value.IsNull(), "Read fills the value in")
	}

	resp := &resource.ImportStateResponse{State: settingsEntryTestState(t, nil)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "Contoso/Flag"}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func settingsEntryTestValidate(t *testing.T, v validator.String, value string) bool {
	t.Helper()
	resp := &validator.StringResponse{}
	v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
	return !resp.Diagnostics.HasError()
}

func TestSettingsEntryAttributeValidators(t *testing.T) {
	t.Parallel()
	assert.True(t, settingsEntryTestValidate(t, settingsEntryKeyValidator{}, "Contoso/Flag"))
	assert.False(t, settingsEntryTestValidate(t, settingsEntryKeyValidator{}, "Contoso//Flag"))
	assert.False(t, settingsEntryTestValidate(t, settingsEntryKeyValidator{}, "Pipelines/General/Settings"))
	assert.True(t, settingsEntryTestValidate(t, settingsEntryValueValidator{}, `{"a":1}`))
	assert.False(t, settingsEntryTestValidate(t, settingsEntryValueValidator{}, `null`))
	assert.False(t, settingsEntryTestValidate(t, settingsEntryValueValidator{}, `plain text`))

	// Unknown values (a key built from another resource) wait for apply.
	resp := &validator.StringResponse{}
	settingsEntryKeyValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringUnknown()}, resp)
	assert.False(t, resp.Diagnostics.HasError())
}

func TestSettingsEntryUserScopeRejectsMe(t *testing.T) {
	t.Parallel()
	attr := settingsEntryTestSchema(t).Schema.Attributes["user_scope"]
	validators := attr.(interface{ StringValidators() []validator.String }).StringValidators()
	require.NotEmpty(t, validators)
	for _, v := range validators {
		assert.False(t, settingsEntryTestValidate(t, v, "me"))
		assert.True(t, settingsEntryTestValidate(t, v, "host"))
	}
}

func TestSettingsEntryValidateConfigScopeValue(t *testing.T) {
	t.Parallel()
	r := NewSettingsEntryResource().(*SettingsEntryResource)
	run := func(name, value string) bool {
		model := settingsEntryTestModel("Contoso/Flag", `1`)
		model.ScopeName, model.ScopeValue = types.StringValue(name), types.StringValue(value)
		state := settingsEntryTestState(t, &model)
		resp := &resource.ValidateConfigResponse{}
		r.ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: state.Schema, Raw: state.Raw}}, resp)
		return !resp.Diagnostics.HasError()
	}
	assert.True(t, run("project", settingsEntryTestProject))
	assert.False(t, run("project", "demo"))
	assert.False(t, run("team", "not-a-uuid"))
	assert.True(t, run("collection", "anything"))
}
