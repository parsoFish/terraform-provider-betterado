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

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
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
	organizationPropertiesTestOrgID  = "00000000-0000-0000-0000-0000000000aa"
	organizationPropertiesTestOrgURL = "https://dev.azure.com/contoso"
)

// organizationPropertiesFake is an in-memory organization. A write only shows on
// the record after staleReads further reads, as on the live service.
type organizationPropertiesFake struct {
	props      map[string]interface{}
	visible    map[string]interface{}
	staleReads int
	pending    int
	patches    [][]organization.PropertyPatchOperation
	getErr     error
	patchErr   error
	gets       int
}

func newOrganizationPropertiesFake(props map[string]interface{}) *organizationPropertiesFake {
	f := &organizationPropertiesFake{props: map[string]interface{}{}}
	for k, v := range props {
		f.props[k] = v
	}
	f.visible = f.snapshot()
	return f
}

func (f *organizationPropertiesFake) snapshot() map[string]interface{} {
	out := map[string]interface{}{}
	for k, v := range f.props {
		out[k] = v
	}
	return out
}

func (f *organizationPropertiesFake) GetOrganization(context.Context, string) (*organization.Organization, error) {
	return nil, errors.New("not used")
}

func (f *organizationPropertiesFake) GetParentOrganization(_ context.Context, _ string) (*organization.ParentOrganization, error) {
	f.gets++
	if f.getErr != nil {
		return nil, f.getErr
	}
	if f.pending > 0 {
		f.pending--
		if f.pending == 0 {
			f.visible = f.snapshot()
		}
	}
	id := organizationPropertiesTestOrgID
	return &organization.ParentOrganization{Id: &id, Properties: f.visibleCopy()}, nil
}

func (f *organizationPropertiesFake) visibleCopy() map[string]interface{} {
	out := map[string]interface{}{}
	for k, v := range f.visible {
		out[k] = v
	}
	return out
}

func (f *organizationPropertiesFake) UpdateOrganizationProperties(_ context.Context, _, orgID string, ops []organization.PropertyPatchOperation) error {
	if f.patchErr != nil {
		return f.patchErr
	}
	if orgID != organizationPropertiesTestOrgID {
		return fmt.Errorf("unexpected organization id %q", orgID)
	}
	f.patches = append(f.patches, ops)
	for _, op := range ops {
		key := strings.NewReplacer("~1", "/", "~0", "~").Replace(strings.TrimPrefix(op.Path, "/"))
		switch op.Op {
		case "add":
			f.props[key] = op.Value
		case "remove":
			if _, ok := f.props[key]; !ok {
				return fmt.Errorf("remove of missing property %q", key)
			}
			delete(f.props, key)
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
	m := organizationPropertiesModel{ID: types.StringUnknown(), Properties: types.MapNull(types.StringType)}
	if id != "" {
		m.ID = types.StringValue(id)
	}
	if props != nil {
		state, err := organizationPropertiesState(id, props)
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
	assert.Contains(t, fake.props, "unmanaged")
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

func TestOrganizationProperties_Delete_RemovesOnlyWhatIsManagedAndPresent(t *testing.T) {
	fake := newOrganizationPropertiesFake(map[string]interface{}{"a": "1", "unmanaged": "u"})
	fake.staleReads = 2
	r := organizationPropertiesTestResource(fake)
	s := organizationPropertiesTestSchema(t, r)
	prior := organizationPropertiesTestModel(organizationPropertiesTestOrgID, map[string]string{"a": "1", "already-gone": "2"})

	resp := &resource.DeleteResponse{State: organizationPropertiesTestState(t, s, &prior)}
	r.Delete(context.Background(), resource.DeleteRequest{State: organizationPropertiesTestState(t, s, &prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, []organization.PropertyPatchOperation{{Op: "remove", Path: "/a"}}, fake.patches[0])
	assert.Equal(t, map[string]interface{}{"unmanaged": "u"}, fake.props)
}

func TestOrganizationProperties_Delete_WithNothingLeftSendsNothing(t *testing.T) {
	fake := newOrganizationPropertiesFake(nil)
	r := organizationPropertiesTestResource(fake)
	s := organizationPropertiesTestSchema(t, r)
	prior := organizationPropertiesTestModel(organizationPropertiesTestOrgID, map[string]string{"a": "1"})

	resp := &resource.DeleteResponse{State: organizationPropertiesTestState(t, s, &prior)}
	r.Delete(context.Background(), resource.DeleteRequest{State: organizationPropertiesTestState(t, s, &prior)}, resp)
	require.False(t, resp.Diagnostics.HasError())
	assert.Empty(t, fake.patches)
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

	resp, state := importWith(t, organizationPropertiesTestOrgID)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var id types.String
	require.False(t, state.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, organizationPropertiesTestOrgID, id.ValueString())

	resp, _ = importWith(t, "someone-elses-organization")
	require.True(t, resp.Diagnostics.HasError(), "an id that is not this organization's must be refused")
}

func TestOrganizationProperties_ReadAfterImportAdoptsTheWholeBag(t *testing.T) {
	fake := newOrganizationPropertiesFake(map[string]interface{}{"a": "1", "b": "2"})
	r := organizationPropertiesTestResource(fake)
	s := organizationPropertiesTestSchema(t, r)
	imported := organizationPropertiesTestModel(organizationPropertiesTestOrgID, nil)
	imported.Properties = types.MapNull(types.StringType)

	resp := &resource.ReadResponse{State: organizationPropertiesTestState(t, s, &imported)}
	r.Read(context.Background(), resource.ReadRequest{State: organizationPropertiesTestState(t, s, &imported)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	_, props := organizationPropertiesGetModel(t, resp.State)
	assert.Equal(t, map[string]string{"a": "1", "b": "2"}, props)
}

func TestOrganizationPropertiesPatch(t *testing.T) {
	assert.Empty(t, organizationPropertiesPatch(map[string]string{"a": "1"}, map[string]string{"a": "1"}), "no change, no operation")
	assert.Equal(t, "/a~0b~1c", organizationPropertiesPointer("a~b/c"))
}

func TestOrganizationPropertiesName(t *testing.T) {
	for url, want := range map[string]string{
		"https://dev.azure.com/contoso":  "contoso",
		"https://dev.azure.com/contoso/": "contoso",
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
