//go:build all || resource_organization_properties

package accounts

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organization"
)

const (
	organizationPropertiesTestOrgID        = "00000000-0000-0000-0000-0000000000aa"
	organizationPropertiesTestCollectionID = "00000000-0000-0000-0000-0000000000bb"
	organizationPropertiesTestOrgURL       = "https://dev.azure.com/contoso"
)

// organizationPropertiesFake is an in-memory organization with the two records
// the service has: the parent organization record and the collection record. A
// write only shows on a record after staleReads further reads, as on the live
// service, and a record lists only the properties asked for, each wrapped as
// {"$type", "$value"}.
// The embedded interface stands in for the collection, avatar and logo routes the
// property resource never calls.
type organizationPropertiesFake struct {
	organization.Client
	props      map[organization.Scope]map[string]interface{}
	visible    map[organization.Scope]map[string]interface{}
	staleReads int
	pending    int
	patches    [][]organization.PropertyPatchOperation
	patchScope organization.Scope
	getErr     error
	patchErr   error
	gets       int
	// before is what the record showed before the latest write. script, once a write has been
	// made, says for each next read whether a replica that has the write answers (true) or one that
	// has not (false); after the script the write is shown.
	before  map[organization.Scope]map[string]interface{}
	script  []bool
	patched bool
}

func newOrganizationPropertiesFake(props map[string]interface{}) *organizationPropertiesFake {
	f := &organizationPropertiesFake{props: map[organization.Scope]map[string]interface{}{
		organization.ScopeOrganization: {},
		organization.ScopeCollection:   {},
	}}
	for k, v := range props {
		f.props[organization.ScopeOrganization][strings.ToUpper(k[:1])+k[1:]] = v
	}
	f.visible = f.snapshot()
	return f
}

func (f *organizationPropertiesFake) snapshot() map[organization.Scope]map[string]interface{} {
	out := map[organization.Scope]map[string]interface{}{}
	for scope, bag := range f.props {
		out[scope] = map[string]interface{}{}
		for k, v := range bag {
			out[scope][k] = v
		}
	}
	return out
}

func organizationPropertiesFakeID(scope organization.Scope) string {
	if scope == organization.ScopeCollection {
		return organizationPropertiesTestCollectionID
	}
	return organizationPropertiesTestOrgID
}

func (f *organizationPropertiesFake) GetOrganization(context.Context, string) (*organization.Organization, error) {
	return nil, errors.New("not used")
}

func (f *organizationPropertiesFake) GetRecord(_ context.Context, _ string, scope organization.Scope, names []string) (*organization.Record, error) {
	f.gets++
	if f.getErr != nil {
		return nil, f.getErr
	}
	view := f.visible
	if f.patched && len(f.script) > 0 {
		if !f.script[0] {
			view = f.before
		}
		f.script = f.script[1:]
	} else if f.pending > 0 {
		f.pending--
		if f.pending == 0 {
			f.visible = f.snapshot()
		}
		view = f.visible
	}
	id := organizationPropertiesFakeID(scope)
	shown := map[string]interface{}{}
	for _, n := range names {
		for stored, v := range view[scope] {
			if strings.EqualFold(stored, n) {
				shown[stored] = map[string]interface{}{"$type": "System.String", "$value": v}
			}
		}
	}
	return &organization.Record{Id: &id, Properties: shown}, nil
}

func (f *organizationPropertiesFake) UpdateProperties(_ context.Context, _ string, scope organization.Scope, id string, ops []organization.PropertyPatchOperation) error {
	if f.patchErr != nil {
		return f.patchErr
	}
	if id != organizationPropertiesFakeID(scope) {
		return fmt.Errorf("unexpected record id %q for scope %q", id, scope)
	}
	f.patches = append(f.patches, ops)
	f.patchScope = scope
	f.before, f.patched = f.visible, true
	bag := f.props[scope]
	for _, op := range ops {
		key := strings.NewReplacer("~1", "/", "~0", "~").Replace(strings.TrimPrefix(op.Path, "/"))
		// The service upper-cases the first letter of a stored name.
		key = strings.ToUpper(key[:1]) + key[1:]
		switch op.Op {
		case "add":
			bag[key] = op.Value
		case "remove":
			delete(bag, key)
		default:
			return fmt.Errorf("unexpected op %q", op.Op)
		}
	}
	if f.staleReads > 0 {
		f.pending = f.staleReads
	} else {
		f.visible = f.snapshot()
	}
	return nil
}

func organizationPropertiesTestResource(fake *organizationPropertiesFake) *organizationPropertiesResource {
	r := NewOrganizationPropertiesResource().(*organizationPropertiesResource)
	r.client = &client.AggregatedClient{OrganizationClient: fake, OrganizationURL: organizationPropertiesTestOrgURL}
	r.waiter = organizationPropertiesWaiter{timeout: 2 * time.Second, interval: time.Millisecond}
	return r
}

func organizationPropertiesTestSchema(t *testing.T, r resource.Resource) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func organizationPropertiesTestModel(id string, props map[string]string) organizationPropertiesModel {
	return organizationPropertiesTestScopedModel(id, organization.ScopeOrganization, props)
}

func organizationPropertiesTestScopedModel(id string, scope organization.Scope, props map[string]string) organizationPropertiesModel {
	m := organizationPropertiesModel{ID: types.StringUnknown(), Scope: types.StringValue(string(scope)), Properties: types.MapNull(types.StringType)}
	if id != "" {
		m.ID = types.StringValue(id)
	}
	if props != nil {
		state, err := organizationPropertiesState(id, scope, props)
		if err != nil {
			panic(err)
		}
		m.Properties = state.Properties
	}
	return m
}

func organizationPropertiesTestPlan(t *testing.T, s resource.SchemaResponse, m organizationPropertiesModel) tfsdk.Plan {
	t.Helper()
	plan := tfsdk.Plan{Schema: s.Schema, Raw: tftypes.NewValue(s.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan
}

func organizationPropertiesTestState(t *testing.T, s resource.SchemaResponse, m *organizationPropertiesModel) tfsdk.State {
	t.Helper()
	state := tfsdk.State{Schema: s.Schema, Raw: tftypes.NewValue(s.Schema.Type().TerraformType(context.Background()), nil)}
	if m != nil {
		require.False(t, state.Set(context.Background(), m).HasError())
	}
	return state
}

func organizationPropertiesGetModel(t *testing.T, state tfsdk.State) (organizationPropertiesModel, map[string]string) {
	t.Helper()
	var m organizationPropertiesModel
	require.False(t, state.Get(context.Background(), &m).HasError())
	props, diags := organizationPropertiesFromMap(context.Background(), m.Properties)
	require.False(t, diags.HasError())
	return m, props
}

func organizationPropertiesCreate(t *testing.T, r *organizationPropertiesResource, props map[string]string) (*resource.CreateResponse, tfsdk.State) {
	t.Helper()
	s := organizationPropertiesTestSchema(t, r)
	state := organizationPropertiesTestState(t, s, nil)
	resp := &resource.CreateResponse{State: state}
	organizationPropertiesInitPrivate(t, resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: organizationPropertiesTestPlan(t, s, organizationPropertiesTestModel("", props))}, resp)
	return resp, resp.State
}

func TestOrganizationProperties_Metadata(t *testing.T) {
	var resp resource.MetadataResponse
	NewOrganizationPropertiesResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_organization_properties", resp.TypeName)
}

func TestOrganizationProperties_Schema(t *testing.T) {
	s := organizationPropertiesTestSchema(t, NewOrganizationPropertiesResource())
	props, ok := s.Schema.Attributes["properties"]
	require.True(t, ok)
	assert.True(t, props.IsRequired())
	id, ok := s.Schema.Attributes["id"]
	require.True(t, ok)
	assert.True(t, id.IsComputed())
}

func TestOrganizationProperties_Create_PatchesAndStoresWhatTheRecordShows(t *testing.T) {
	fake := newOrganizationPropertiesFake(map[string]interface{}{"unmanaged": "keep"})
	r := organizationPropertiesTestResource(fake)

	resp, state := organizationPropertiesCreate(t, r, map[string]string{"team/a": "1", "b": "two"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	m, props := organizationPropertiesGetModel(t, state)
	assert.Equal(t, organizationPropertiesTestOrgID, m.ID.ValueString())
	assert.Equal(t, map[string]string{"team/a": "1", "b": "two"}, props, "the unmanaged property is not adopted")
	require.Len(t, fake.patches, 1)
	assert.Equal(t, []organization.PropertyPatchOperation{
		{Op: "add", Path: "/b", Value: "two"},
		{Op: "add", Path: "/team~1a", Value: "1"},
	}, fake.patches[0])
}

func TestOrganizationProperties_Create_WaitsOutAStaleRead(t *testing.T) {
	fake := newOrganizationPropertiesFake(nil)
	fake.staleReads = 3
	r := organizationPropertiesTestResource(fake)

	resp, state := organizationPropertiesCreate(t, r, map[string]string{"k": "v"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	_, props := organizationPropertiesGetModel(t, state)
	assert.Equal(t, map[string]string{"k": "v"}, props)
	assert.GreaterOrEqual(t, fake.gets, 4, "the write must not be trusted until the record shows it")
}

func TestOrganizationProperties_Create_FailsClearlyWhenTheRecordNeverShowsTheWrite(t *testing.T) {
	fake := newOrganizationPropertiesFake(nil)
	fake.staleReads = 1 << 30
	r := organizationPropertiesTestResource(fake)
	r.waiter = organizationPropertiesWaiter{timeout: 30 * time.Millisecond, interval: time.Millisecond}

	resp, _ := organizationPropertiesCreate(t, r, map[string]string{"k": "v"})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

func TestOrganizationProperties_Create_ReturnsThePatchError(t *testing.T) {
	fake := newOrganizationPropertiesFake(nil)
	fake.patchErr = errors.New("permission denied")
	r := organizationPropertiesTestResource(fake)

	resp, _ := organizationPropertiesCreate(t, r, map[string]string{"k": "v"})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "permission denied")
}

func TestOrganizationProperties_Update_AddsChangesAndRemoves(t *testing.T) {
	fake := newOrganizationPropertiesFake(map[string]interface{}{"keep": "1", "change": "old", "drop": "x", "unmanaged": "u"})
	fake.staleReads = 2
	r := organizationPropertiesTestResource(fake)
	s := organizationPropertiesTestSchema(t, r)

	prior := organizationPropertiesTestModel(organizationPropertiesTestOrgID, map[string]string{"keep": "1", "change": "old", "drop": "x"})
	plan := organizationPropertiesTestModel(organizationPropertiesTestOrgID, map[string]string{"keep": "1", "change": "new", "added": "a"})
	resp := &resource.UpdateResponse{State: organizationPropertiesTestState(t, s, &prior)}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  organizationPropertiesTestPlan(t, s, plan),
		State: organizationPropertiesTestState(t, s, &prior),
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	_, props := organizationPropertiesGetModel(t, resp.State)
	assert.Equal(t, map[string]string{"keep": "1", "change": "new", "added": "a"}, props)
	assert.Equal(t, []organization.PropertyPatchOperation{
		{Op: "add", Path: "/added", Value: "a"},
		{Op: "add", Path: "/change", Value: "new"},
		{Op: "remove", Path: "/drop"},
	}, fake.patches[0])
	assert.Contains(t, fake.props[organization.ScopeOrganization], "Unmanaged")
}

func TestOrganizationProperties_Read(t *testing.T) {
	read := func(t *testing.T, fake *organizationPropertiesFake, prior *organizationPropertiesModel) (*resource.ReadResponse, tfsdk.State) {
		t.Helper()
		r := organizationPropertiesTestResource(fake)
		s := organizationPropertiesTestSchema(t, r)
		resp := &resource.ReadResponse{State: organizationPropertiesTestState(t, s, prior)}
		r.Read(context.Background(), resource.ReadRequest{State: organizationPropertiesTestState(t, s, prior)}, resp)
		return resp, resp.State
	}
	prior := organizationPropertiesTestModel(organizationPropertiesTestOrgID, map[string]string{"a": "1", "b": "2"})

	t.Run("keeps only the managed names and reports drift", func(t *testing.T) {
		fake := newOrganizationPropertiesFake(map[string]interface{}{"a": "changed", "other": "x"})
		resp, state := read(t, fake, &prior)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		_, props := organizationPropertiesGetModel(t, state)
		assert.Equal(t, map[string]string{"a": "changed"}, props)
	})
	t.Run("renders non-string values as JSON", func(t *testing.T) {
		fake := newOrganizationPropertiesFake(map[string]interface{}{"a": float64(7), "b": true})
		resp, state := read(t, fake, &prior)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		_, props := organizationPropertiesGetModel(t, state)
		assert.Equal(t, map[string]string{"a": "7", "b": "true"}, props)
	})
	t.Run("removes the resource when every managed name is gone", func(t *testing.T) {
		resp, state := read(t, newOrganizationPropertiesFake(map[string]interface{}{"other": "x"}), &prior)
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, state.Raw.IsNull())
	})
	t.Run("removes the resource on 404", func(t *testing.T) {
		fake := newOrganizationPropertiesFake(nil)
		code := http.StatusNotFound
		fake.getErr = &azuredevops.WrappedError{StatusCode: &code}
		resp, state := read(t, fake, &prior)
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, state.Raw.IsNull())
	})
	t.Run("returns any other error", func(t *testing.T) {
		fake := newOrganizationPropertiesFake(nil)
		code := http.StatusInternalServerError
		fake.getErr = &azuredevops.WrappedError{StatusCode: &code}
		resp, _ := read(t, fake, &prior)
		require.True(t, resp.Diagnostics.HasError())
	})
	t.Run("refuses a state of another organization", func(t *testing.T) {
		other := organizationPropertiesTestModel("11111111-1111-1111-1111-111111111111", map[string]string{"a": "1"})
		resp, _ := read(t, newOrganizationPropertiesFake(map[string]interface{}{"a": "1"}), &other)
		require.True(t, resp.Diagnostics.HasError())
	})
}

func TestOrganizationProperties_ImportState(t *testing.T) {
	importWith := func(t *testing.T, id string) (*resource.ImportStateResponse, tfsdk.State) {
		t.Helper()
		r := organizationPropertiesTestResource(newOrganizationPropertiesFake(nil))
		s := organizationPropertiesTestSchema(t, r)
		resp := &resource.ImportStateResponse{State: organizationPropertiesTestState(t, s, nil)}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		return resp, resp.State
	}

	for scope, recordID := range map[organization.Scope]string{
		organization.ScopeOrganization: organizationPropertiesTestOrgID,
		organization.ScopeCollection:   organizationPropertiesTestCollectionID,
	} {
		resp, state := importWith(t, recordID+"/a,team.b")
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		m, props := organizationPropertiesGetModel(t, state)
		assert.Equal(t, recordID, m.ID.ValueString())
		assert.Equal(t, string(scope), m.Scope.ValueString(), "the record id decides the scope")
		assert.Equal(t, map[string]string{"a": "", "team.b": ""}, props, "the names are carried until Read fills the values")
	}

	for _, bad := range []string{organizationPropertiesTestOrgID, organizationPropertiesTestOrgID + "/", "someone-elses-record/a", organizationPropertiesTestOrgID + "/a,,b"} {
		resp, _ := importWith(t, bad)
		require.True(t, resp.Diagnostics.HasError(), "import id %q must be refused", bad)
	}
}

func TestOrganizationProperties_ReadAfterImportFillsTheValues(t *testing.T) {
	fake := newOrganizationPropertiesFake(map[string]interface{}{"a": "1", "b": "2", "unmanaged": "x"})
	r := organizationPropertiesTestResource(fake)
	s := organizationPropertiesTestSchema(t, r)
	imported := organizationPropertiesTestModel(organizationPropertiesTestOrgID, map[string]string{"a": "", "b": ""})

	resp := &resource.ReadResponse{State: organizationPropertiesTestState(t, s, &imported)}
	r.Read(context.Background(), resource.ReadRequest{State: organizationPropertiesTestState(t, s, &imported)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	_, props := organizationPropertiesGetModel(t, resp.State)
	assert.Equal(t, map[string]string{"a": "1", "b": "2"}, props)
}

func TestOrganizationProperties_CollectionScopeWritesTheCollectionRecord(t *testing.T) {
	fake := newOrganizationPropertiesFake(nil)
	r := organizationPropertiesTestResource(fake)
	s := organizationPropertiesTestSchema(t, r)

	plan := organizationPropertiesTestScopedModel("", organization.ScopeCollection, map[string]string{"k": "v"})
	resp := &resource.CreateResponse{State: organizationPropertiesTestState(t, s, nil)}
	organizationPropertiesInitPrivate(t, resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: organizationPropertiesTestPlan(t, s, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	m, props := organizationPropertiesGetModel(t, resp.State)
	assert.Equal(t, organizationPropertiesTestCollectionID, m.ID.ValueString())
	assert.Equal(t, "collection", m.Scope.ValueString())
	assert.Equal(t, map[string]string{"k": "v"}, props)
	assert.Equal(t, organization.ScopeCollection, fake.patchScope)
	assert.Empty(t, fake.props[organization.ScopeOrganization], "the parent organization record is left alone")
}

func TestOrganizationProperties_SchemaValidators(t *testing.T) {
	ctx := context.Background()
	s := organizationPropertiesTestSchema(t, NewOrganizationPropertiesResource())

	scope := s.Schema.Attributes["scope"].(rschema.StringAttribute)
	for value, valid := range map[string]bool{"organization": true, "collection": true, "project": false, "": false} {
		var resp validator.StringResponse
		for _, v := range scope.Validators {
			v.ValidateString(ctx, validator.StringRequest{Path: path.Root("scope"), ConfigValue: types.StringValue(value)}, &resp)
		}
		assert.Equal(t, valid, !resp.Diagnostics.HasError(), "scope %q", value)
	}

	props := s.Schema.Attributes["properties"].(rschema.MapAttribute)
	check := func(m map[string]string) bool {
		elems := map[string]attr.Value{}
		for k, v := range m {
			elems[k] = types.StringValue(v)
		}
		value, diags := types.MapValue(types.StringType, elems)
		require.False(t, diags.HasError())
		var resp validator.MapResponse
		for _, v := range props.Validators {
			v.ValidateMap(ctx, validator.MapRequest{Path: path.Root("properties"), ConfigValue: value}, &resp)
		}
		return !resp.Diagnostics.HasError()
	}
	assert.True(t, check(map[string]string{"Contoso.Owner": "x"}))
	assert.False(t, check(map[string]string{}), "at least one property")
	assert.False(t, check(map[string]string{"a,b": "x"}), "a comma cannot be read back")
	assert.False(t, check(map[string]string{"": "x"}), "an empty name")
	assert.False(t, check(map[string]string{"owner": "x", "Owner": "y"}), "names that differ only in case are one property")
}

func TestOrganizationPropertiesPatch(t *testing.T) {
	assert.Empty(t, organizationPropertiesPatch(map[string]string{"a": "1"}, map[string]string{"a": "1"}), "no change, no operation")
	assert.Equal(t, "/a~0b~1c", organizationPropertiesPointer("a~b/c"))
}

func TestOrganizationPropertiesName(t *testing.T) {
	for url, want := range map[string]string{
		"https://dev.azure.com/contoso":    "contoso",
		"https://dev.azure.com/contoso/":   "contoso",
		"https://contoso.visualstudio.com": "contoso",
	} {
		got, err := organizationPropertiesName(url)
		require.NoError(t, err)
		assert.Equal(t, want, got)
	}
	for _, bad := range []string{"", "https://dev.azure.com", "not a url"} {
		_, err := organizationPropertiesName(bad)
		assert.Error(t, err, bad)
	}
}

func TestOrganizationProperties_NotConfigured(t *testing.T) {
	r := NewOrganizationPropertiesResource().(*organizationPropertiesResource)
	s := organizationPropertiesTestSchema(t, r)
	resp := &resource.CreateResponse{State: organizationPropertiesTestState(t, s, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: organizationPropertiesTestPlan(t, s, organizationPropertiesTestModel("", map[string]string{"k": "v"}))}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

// A replica that has not seen the write may answer after one that has: a write counts as shown
// only once two reads in a row agree on it.
func TestOrganizationProperties_Create_WaitsOutAReplicaThatFlapsBackToTheOldValue(t *testing.T) {
	fake := newOrganizationPropertiesFake(nil)
	fake.script = []bool{true, false, true, true}
	r := organizationPropertiesTestResource(fake)

	resp, state := organizationPropertiesCreate(t, r, map[string]string{"k": "v"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	_, props := organizationPropertiesGetModel(t, state)
	assert.Equal(t, map[string]string{"k": "v"}, props)
	assert.Empty(t, fake.script, "the apply must read on until two reads in a row show the write")
}

// A refresh that reads one stale replica must not plan a change that was already made: the read
// goes on until two reads agree.
func TestOrganizationProperties_Read_SettlesOnTwoAgreeingReads(t *testing.T) {
	fake := newOrganizationPropertiesFake(map[string]interface{}{"a": "1"})
	require.NoError(t, fake.UpdateProperties(context.Background(), "contoso", organization.ScopeOrganization, organizationPropertiesTestOrgID,
		[]organization.PropertyPatchOperation{{Op: "add", Path: "/a", Value: "2"}}))
	fake.script = []bool{false, true, true}
	r := organizationPropertiesTestResource(fake)
	s := organizationPropertiesTestSchema(t, r)
	prior := organizationPropertiesTestModel(organizationPropertiesTestOrgID, map[string]string{"a": "1"})

	resp := &resource.ReadResponse{State: organizationPropertiesTestState(t, s, &prior)}
	r.Read(context.Background(), resource.ReadRequest{State: organizationPropertiesTestState(t, s, &prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	_, props := organizationPropertiesGetModel(t, resp.State)
	assert.Equal(t, map[string]string{"a": "2"}, props, "the stale first read is not the state")
	assert.Empty(t, fake.script)
}
