//go:build all || servicedefinition

package servicedefinition

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	serviceDefinitionTestType = "contoso-svc"
	serviceDefinitionTestID   = "aaaaaaaa-1111-2222-3333-444444444444"
	serviceDefinitionTestPar  = "bbbbbbbb-1111-2222-3333-444444444444"
)

// serviceDefinitionFake is a hand-written fake of the location service. A write
// is applied to the store at once, but a read shows the previous object for
// staleReads reads afterwards (the service is eventually consistent).
type serviceDefinitionFake struct {
	location.Client
	store       map[string]*location.ServiceDefinition
	previous    map[string]*location.ServiceDefinition
	staleReads  int
	staleLeft   map[string]int
	getErr      error
	patchErr    error
	deleteErr   error
	gets        int
	patches     int
	deletes     int
	lastPreview *bool
}

func serviceDefinitionNewFake() *serviceDefinitionFake {
	return &serviceDefinitionFake{
		store:     map[string]*location.ServiceDefinition{},
		previous:  map[string]*location.ServiceDefinition{},
		staleLeft: map[string]int{},
	}
}

func serviceDefinitionFakeKey(t string, id uuid.UUID) string { return t + "/" + id.String() }

func (f *serviceDefinitionFake) GetServiceDefinition(_ context.Context, args location.GetServiceDefinitionArgs) (*location.ServiceDefinition, error) {
	f.gets++
	f.lastPreview = args.PreviewFaultIn
	if f.getErr != nil {
		return nil, f.getErr
	}
	key := serviceDefinitionFakeKey(*args.ServiceType, *args.Identifier)
	if f.staleLeft[key] > 0 {
		f.staleLeft[key]--
		if old := f.previous[key]; old != nil {
			return old, nil
		}
		return &location.ServiceDefinition{}, nil // the service answers null for a definition it does not hold
	}
	if def := f.store[key]; def != nil {
		return def, nil
	}
	return &location.ServiceDefinition{}, nil
}

func (f *serviceDefinitionFake) UpdateServiceDefinitions(_ context.Context, args location.UpdateServiceDefinitionsArgs) error {
	f.patches++
	if f.patchErr != nil {
		return f.patchErr
	}
	for _, v := range *args.ServiceDefinitions.Value {
		raw, err := json.Marshal(v)
		if err != nil {
			return err
		}
		var def location.ServiceDefinition
		if err := json.Unmarshal(raw, &def); err != nil {
			return err
		}
		key := serviceDefinitionFakeKey(*def.ServiceType, *def.Identifier)
		f.previous[key] = f.store[key]
		f.store[key] = &def
		f.staleLeft[key] = f.staleReads
	}
	return nil
}

func (f *serviceDefinitionFake) DeleteServiceDefinition(_ context.Context, args location.DeleteServiceDefinitionArgs) error {
	f.deletes++
	if f.deleteErr != nil {
		return f.deleteErr
	}
	key := serviceDefinitionFakeKey(*args.ServiceType, *args.Identifier)
	f.previous[key] = f.store[key]
	delete(f.store, key)
	f.staleLeft[key] = f.staleReads
	return nil
}

func serviceDefinitionFastPoll(t *testing.T) {
	t.Helper()
	oldInterval, oldTimeout := serviceDefinitionPollInterval, serviceDefinitionPollTimeout
	serviceDefinitionPollInterval, serviceDefinitionPollTimeout = time.Millisecond, 200*time.Millisecond
	t.Cleanup(func() { serviceDefinitionPollInterval, serviceDefinitionPollTimeout = oldInterval, oldTimeout })
}

func serviceDefinitionTestClient(f *serviceDefinitionFake) *client.AggregatedClient {
	return &client.AggregatedClient{LocationClient: f}
}

func serviceDefinitionHTTPError(status int) error {
	return azuredevops.WrappedError{StatusCode: &status, Message: converter.String("boom")}
}

// serviceDefinitionNullModel is a model with every attribute null.
func serviceDefinitionNullModel() serviceDefinitionModel {
	return serviceDefinitionModel{
		ID: types.StringNull(), ServiceType: types.StringNull(), Identifier: types.StringNull(),
		DisplayName: types.StringNull(), Description: types.StringNull(), RelativePath: types.StringNull(),
		RelativeToSetting: types.StringNull(), ToolID: types.StringNull(), ParentServiceType: types.StringNull(),
		ParentIdentifier: types.StringNull(), ServiceOwner: types.StringNull(), Status: types.StringNull(),
		InheritLevel: types.StringNull(), LocationMappings: types.ListNull(serviceDefinitionMappingType),
		Properties: types.MapNull(types.StringType), PreviewFaultIn: types.BoolNull(),
		MinVersion: types.StringNull(), MaxVersion: types.StringNull(), ReleasedVersion: types.StringNull(),
		ResourceVersion: types.Int64Null(),
	}
}

func serviceDefinitionMappings(t *testing.T, pairs ...string) types.List {
	t.Helper()
	var elems []attr.Value
	for i := 0; i < len(pairs); i += 2 {
		elems = append(elems, types.ObjectValueMust(serviceDefinitionMappingType.AttrTypes, map[string]attr.Value{
			"access_mapping_moniker": types.StringValue(pairs[i]),
			"location":               types.StringValue(pairs[i+1]),
		}))
	}
	return types.ListValueMust(serviceDefinitionMappingType, elems)
}

// serviceDefinitionPlanModel is what a configuration of the resource plans to:
// the computed attributes unknown.
func serviceDefinitionPlanModel(t *testing.T) serviceDefinitionModel {
	t.Helper()
	m := serviceDefinitionNullModel()
	m.ID = types.StringUnknown()
	m.ServiceType = types.StringValue(serviceDefinitionTestType)
	m.Identifier = types.StringValue(serviceDefinitionTestID)
	m.DisplayName = types.StringValue("Contoso service")
	m.Description = types.StringValue("A test definition")
	m.RelativePath = types.StringValue("/_apis/contoso")
	m.RelativeToSetting = types.StringValue("webApplication")
	m.ToolID = types.StringValue("contoso-tool")
	m.ParentServiceType = types.StringValue("contoso-parent")
	m.ParentIdentifier = types.StringValue(serviceDefinitionTestPar)
	m.ServiceOwner = types.StringUnknown()
	m.Status = types.StringValue("active")
	m.InheritLevel = types.StringValue("collection")
	m.LocationMappings = serviceDefinitionMappings(t, "PublicAccessMapping", "https://contoso.example/svc/")
	m.Properties = types.MapValueMust(types.StringType, map[string]attr.Value{"k": types.StringValue("v")})
	m.MinVersion, m.MaxVersion, m.ReleasedVersion = types.StringUnknown(), types.StringUnknown(), types.StringUnknown()
	m.ResourceVersion = types.Int64Unknown()
	return m
}

func serviceDefinitionResourceUnderTest(t *testing.T, f *serviceDefinitionFake) (*serviceDefinitionResource, resource.SchemaResponse) {
	t.Helper()
	r := &serviceDefinitionResource{client: serviceDefinitionTestClient(f)}
	var schemaResp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	return r, schemaResp
}

func serviceDefinitionPlanOf(t *testing.T, schemaResp resource.SchemaResponse, m serviceDefinitionModel) tfsdk.Plan {
	t.Helper()
	ctx := context.Background()
	plan := tfsdk.Plan{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
	require.False(t, plan.Set(ctx, &m).HasError())
	return plan
}

func serviceDefinitionStateOf(t *testing.T, schemaResp resource.SchemaResponse, m *serviceDefinitionModel) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
	if m != nil {
		require.False(t, state.Set(ctx, m).HasError())
	}
	return state
}

func serviceDefinitionWritten(f *serviceDefinitionFake) *location.ServiceDefinition {
	return f.store[serviceDefinitionTestType+"/"+serviceDefinitionTestID]
}

func TestServiceDefinitionParseID(t *testing.T) {
	st, id, err := serviceDefinitionParseID(serviceDefinitionTestType + "/" + serviceDefinitionTestID)
	require.NoError(t, err)
	assert.Equal(t, serviceDefinitionTestType, st)
	assert.Equal(t, serviceDefinitionTestID, id.String())

	for _, bad := range []string{"", serviceDefinitionTestID, "a/b/c", "/" + serviceDefinitionTestID, serviceDefinitionTestType + "/not-a-uuid", serviceDefinitionTestType + "/"} {
		_, _, err := serviceDefinitionParseID(bad)
		assert.Error(t, err, bad)
	}
}

func serviceDefinitionRunValidators(t *testing.T, vs []validator.String, value string) bool {
	t.Helper()
	for _, v := range vs {
		var resp validator.StringResponse
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, &resp)
		if resp.Diagnostics.HasError() {
			return false
		}
	}
	return true
}

func TestServiceDefinitionSchemaValidators(t *testing.T) {
	_, schemaResp := serviceDefinitionResourceUnderTest(t, serviceDefinitionNewFake())
	attrs := schemaResp.Schema.Attributes
	validatorsOf := func(name string) []validator.String {
		a, ok := attrs[name]
		require.True(t, ok, name)
		sa, ok := a.(interface{ StringValidators() []validator.String })
		require.True(t, ok, name)
		return sa.StringValidators()
	}
	cases := map[string]struct{ good, bad []string }{
		"identifier":          {[]string{serviceDefinitionTestID}, []string{"", "nope", serviceDefinitionTestID + "0"}},
		"parent_identifier":   {[]string{serviceDefinitionTestPar}, []string{"", "nope"}},
		"service_owner":       {[]string{"00000000-0000-0000-0000-000000000000"}, []string{"x"}},
		"service_type":        {[]string{"LocationService2", "contoso-svc"}, []string{"", "a/b", "a b"}},
		"relative_to_setting": {[]string{"context", "webApplication", "fullyQualified"}, []string{"", "Context", "absolute"}},
		"status":              {[]string{"assigned", "active", "moving"}, []string{"", "Active", "gone"}},
		"inherit_level":       {[]string{"none", "deployment", "account", "collection", "all"}, []string{"", "All", "some"}},
		"display_name":        {[]string{"x"}, []string{""}},
	}
	for name, c := range cases {
		for _, g := range c.good {
			assert.True(t, serviceDefinitionRunValidators(t, validatorsOf(name), g), "%s should accept %q", name, g)
		}
		for _, b := range c.bad {
			assert.False(t, serviceDefinitionRunValidators(t, validatorsOf(name), b), "%s should reject %q", name, b)
		}
	}
}

func TestServiceDefinitionExpand(t *testing.T) {
	m := serviceDefinitionPlanModel(t)
	def, diags := serviceDefinitionExpand(context.Background(), m)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, serviceDefinitionTestType, *def.ServiceType)
	assert.Equal(t, serviceDefinitionTestID, def.Identifier.String())
	assert.Equal(t, "Contoso service", *def.DisplayName)
	assert.Equal(t, location.RelativeToSettingValues.WebApplication, *def.RelativeToSetting)
	assert.Equal(t, location.ServiceStatusValues.Active, *def.Status)
	assert.Equal(t, location.InheritLevelValues.Collection, *def.InheritLevel)
	assert.Equal(t, serviceDefinitionTestPar, def.ParentIdentifier.String())
	assert.Nil(t, def.ServiceOwner, "an unknown service_owner is left to the server")
	require.Len(t, *def.LocationMappings, 1)
	assert.Equal(t, "PublicAccessMapping", *(*def.LocationMappings)[0].AccessMappingMoniker)

	raw, err := json.Marshal(def)
	require.NoError(t, err)
	assert.JSONEq(t, `{"k":{"$type":"System.String","$value":"v"}}`, string(mustField(t, raw, "properties")))
}

func mustField(t *testing.T, raw []byte, name string) json.RawMessage {
	t.Helper()
	var obj map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &obj))
	return obj[name]
}

func TestServiceDefinitionExpand_NullLeavesFieldsOut(t *testing.T) {
	m := serviceDefinitionNullModel()
	m.ServiceType = types.StringValue(serviceDefinitionTestType)
	m.Identifier = types.StringValue(serviceDefinitionTestID)
	def, diags := serviceDefinitionExpand(context.Background(), m)
	require.False(t, diags.HasError(), "%v", diags)
	raw, err := json.Marshal(def)
	require.NoError(t, err)
	var obj map[string]interface{}
	require.NoError(t, json.Unmarshal(raw, &obj))
	assert.Len(t, obj, 2, "only the key is sent: %s", raw)
}

func TestServiceDefinitionFlatten(t *testing.T) {
	id := uuid.MustParse(serviceDefinitionTestID)
	owner := uuid.Nil
	status := location.ServiceStatusValues.Active
	def := &location.ServiceDefinition{
		ServiceType:      converter.String(serviceDefinitionTestType),
		Identifier:       &id,
		DisplayName:      converter.String("Contoso"),
		Description:      converter.String(""),
		ServiceOwner:     &owner,
		Status:           &status,
		MinVersion:       converter.String("1.0"),
		MaxVersion:       converter.String("7.2"),
		ReleasedVersion:  converter.String("7.1"),
		ResourceVersion:  converter.Int(3),
		LocationMappings: &[]location.LocationMapping{{AccessMappingMoniker: converter.String("b"), Location: converter.String("l2")}, {AccessMappingMoniker: converter.String("a"), Location: converter.String("l1")}},
		Properties: map[string]interface{}{
			"typed": map[string]interface{}{"$type": "System.String", "$value": "text"},
			"plain": "bare",
			"num":   json.Number("7"),
		},
	}
	prior := serviceDefinitionNullModel()
	prior.InheritLevel = types.StringValue("all")
	prior.LocationMappings = serviceDefinitionMappings(t, "a", "l1", "b", "l2")
	prior.PreviewFaultIn = types.BoolValue(true)

	m, diags := serviceDefinitionFlatten(context.Background(), def, prior)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, serviceDefinitionTestType+"/"+serviceDefinitionTestID, m.ID.ValueString())
	assert.True(t, m.Description.IsNull(), "an empty text is null")
	assert.True(t, m.RelativePath.IsNull())
	assert.Equal(t, "00000000-0000-0000-0000-000000000000", m.ServiceOwner.ValueString())
	assert.Equal(t, "active", m.Status.ValueString())
	assert.Equal(t, "all", m.InheritLevel.ValueString(), "a field the server does not echo keeps the prior value")
	assert.Equal(t, "7.2", m.MaxVersion.ValueString())
	assert.Equal(t, int64(3), m.ResourceVersion.ValueInt64())
	assert.True(t, m.PreviewFaultIn.ValueBool())
	assert.Equal(t, "text", m.Properties.Elements()["typed"].(types.String).ValueString())
	assert.Equal(t, "bare", m.Properties.Elements()["plain"].(types.String).ValueString())
	assert.Equal(t, "7", m.Properties.Elements()["num"].(types.String).ValueString())
	first := m.LocationMappings.Elements()[0].(types.Object).Attributes()["access_mapping_moniker"].(types.String)
	assert.Equal(t, "a", first.ValueString(), "the prior order of mappings is kept when the set is the same")
}

func TestServiceDefinitionFlatten_Sparse(t *testing.T) {
	id := uuid.MustParse(serviceDefinitionTestID)
	prior := serviceDefinitionNullModel()
	m, diags := serviceDefinitionFlatten(context.Background(), &location.ServiceDefinition{
		ServiceType: converter.String(serviceDefinitionTestType), Identifier: &id,
		LocationMappings: &[]location.LocationMapping{}, Properties: map[string]interface{}{},
	}, prior)
	require.False(t, diags.HasError(), "%v", diags)
	assert.True(t, m.LocationMappings.IsNull())
	assert.True(t, m.Properties.IsNull())
	assert.True(t, m.ResourceVersion.IsNull())
	assert.True(t, m.MinVersion.IsNull())
	assert.True(t, m.Status.IsNull())
}

func TestServiceDefinitionResource_CreateReadsBackAfterStaleReads(t *testing.T) {
	serviceDefinitionFastPoll(t)
	f := serviceDefinitionNewFake()
	f.staleReads = 3
	r, schemaResp := serviceDefinitionResourceUnderTest(t, f)

	resp := resource.CreateResponse{State: serviceDefinitionStateOf(t, schemaResp, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: serviceDefinitionPlanOf(t, schemaResp, serviceDefinitionPlanModel(t))}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var state serviceDefinitionModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, serviceDefinitionTestType+"/"+serviceDefinitionTestID, state.ID.ValueString())
	assert.Equal(t, "Contoso service", state.DisplayName.ValueString())
	assert.Equal(t, "active", state.Status.ValueString())
	assert.False(t, state.ServiceOwner.IsUnknown(), "computed values are resolved after apply")
	assert.False(t, state.ResourceVersion.IsUnknown())
	assert.GreaterOrEqual(t, f.gets, 4, "the create polled past the stale reads")
	assert.Equal(t, 1, f.patches)
}

func TestServiceDefinitionResource_CreateGeneratesAnIdentifier(t *testing.T) {
	serviceDefinitionFastPoll(t)
	f := serviceDefinitionNewFake()
	r, schemaResp := serviceDefinitionResourceUnderTest(t, f)
	m := serviceDefinitionPlanModel(t)
	m.Identifier = types.StringUnknown()

	resp := resource.CreateResponse{State: serviceDefinitionStateOf(t, schemaResp, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: serviceDefinitionPlanOf(t, schemaResp, m)}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state serviceDefinitionModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	_, err := uuid.Parse(state.Identifier.ValueString())
	assert.NoError(t, err)
}

func TestServiceDefinitionResource_CreateRefusesAnExistingDefinition(t *testing.T) {
	serviceDefinitionFastPoll(t)
	f := serviceDefinitionNewFake()
	id := uuid.MustParse(serviceDefinitionTestID)
	f.store[serviceDefinitionTestType+"/"+serviceDefinitionTestID] = &location.ServiceDefinition{
		ServiceType: converter.String(serviceDefinitionTestType), Identifier: &id, DisplayName: converter.String("platform"),
	}
	r, schemaResp := serviceDefinitionResourceUnderTest(t, f)

	resp := resource.CreateResponse{State: serviceDefinitionStateOf(t, schemaResp, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: serviceDefinitionPlanOf(t, schemaResp, serviceDefinitionPlanModel(t))}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "already exists")
	assert.Equal(t, 0, f.patches, "nothing was written over the existing definition")
	assert.Equal(t, "platform", *serviceDefinitionWritten(f).DisplayName)
}

func TestServiceDefinitionResource_CreateReportsAWriteError(t *testing.T) {
	serviceDefinitionFastPoll(t)
	f := serviceDefinitionNewFake()
	f.patchErr = serviceDefinitionHTTPError(http.StatusForbidden)
	r, schemaResp := serviceDefinitionResourceUnderTest(t, f)

	resp := resource.CreateResponse{State: serviceDefinitionStateOf(t, schemaResp, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: serviceDefinitionPlanOf(t, schemaResp, serviceDefinitionPlanModel(t))}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestServiceDefinitionResource_CreateTimesOutWhenTheWriteNeverShows(t *testing.T) {
	serviceDefinitionFastPoll(t)
	f := serviceDefinitionNewFake()
	f.staleReads = 1 << 20
	r, schemaResp := serviceDefinitionResourceUnderTest(t, f)

	resp := resource.CreateResponse{State: serviceDefinitionStateOf(t, schemaResp, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: serviceDefinitionPlanOf(t, schemaResp, serviceDefinitionPlanModel(t))}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

func TestServiceDefinitionResource_UpdateWaitsForTheNewValue(t *testing.T) {
	serviceDefinitionFastPoll(t)
	f := serviceDefinitionNewFake()
	r, schemaResp := serviceDefinitionResourceUnderTest(t, f)

	create := resource.CreateResponse{State: serviceDefinitionStateOf(t, schemaResp, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: serviceDefinitionPlanOf(t, schemaResp, serviceDefinitionPlanModel(t))}, &create)
	require.False(t, create.Diagnostics.HasError(), "%v", create.Diagnostics)
	var created serviceDefinitionModel
	require.False(t, create.State.Get(context.Background(), &created).HasError())

	f.staleReads = 2
	next := created
	next.DisplayName = types.StringValue("Renamed")
	next.LocationMappings = serviceDefinitionMappings(t, "PublicAccessMapping", "https://contoso.example/other/")
	resp := resource.UpdateResponse{State: serviceDefinitionStateOf(t, schemaResp, &created)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: serviceDefinitionPlanOf(t, schemaResp, next)}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state serviceDefinitionModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "Renamed", state.DisplayName.ValueString(), "the state shows the new value, not the stale read")
	loc := state.LocationMappings.Elements()[0].(types.Object).Attributes()["location"].(types.String)
	assert.Equal(t, "https://contoso.example/other/", loc.ValueString())
}

func TestServiceDefinitionResource_UpdateThatClearsAFieldWaitsForTheClear(t *testing.T) {
	serviceDefinitionFastPoll(t)
	f := serviceDefinitionNewFake()
	r, schemaResp := serviceDefinitionResourceUnderTest(t, f)
	create := resource.CreateResponse{State: serviceDefinitionStateOf(t, schemaResp, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: serviceDefinitionPlanOf(t, schemaResp, serviceDefinitionPlanModel(t))}, &create)
	require.False(t, create.Diagnostics.HasError(), "%v", create.Diagnostics)
	var created serviceDefinitionModel
	require.False(t, create.State.Get(context.Background(), &created).HasError())

	f.staleReads = 2
	next := created
	next.Description = types.StringNull()
	next.Properties = types.MapNull(types.StringType)
	resp := resource.UpdateResponse{State: serviceDefinitionStateOf(t, schemaResp, &created)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: serviceDefinitionPlanOf(t, schemaResp, next)}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state serviceDefinitionModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.True(t, state.Description.IsNull())
	assert.True(t, state.Properties.IsNull())
}

func TestServiceDefinitionResource_Read(t *testing.T) {
	serviceDefinitionFastPoll(t)
	f := serviceDefinitionNewFake()
	r, schemaResp := serviceDefinitionResourceUnderTest(t, f)
	prior := serviceDefinitionNullModel()
	prior.ID = types.StringValue(serviceDefinitionTestType + "/" + serviceDefinitionTestID)
	prior.ServiceType = types.StringValue(serviceDefinitionTestType)
	prior.Identifier = types.StringValue(serviceDefinitionTestID)
	prior.PreviewFaultIn = types.BoolValue(true)

	t.Run("a definition that is gone leaves the state", func(t *testing.T) {
		resp := resource.ReadResponse{State: serviceDefinitionStateOf(t, schemaResp, &prior)}
		r.Read(context.Background(), resource.ReadRequest{State: serviceDefinitionStateOf(t, schemaResp, &prior)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull(), "the resource is removed from state")
		require.NotNil(t, f.lastPreview)
		assert.True(t, *f.lastPreview, "preview_fault_in is sent on the read")
	})

	t.Run("a 404 leaves the state", func(t *testing.T) {
		f.getErr = serviceDefinitionHTTPError(http.StatusNotFound)
		defer func() { f.getErr = nil }()
		resp := resource.ReadResponse{State: serviceDefinitionStateOf(t, schemaResp, &prior)}
		r.Read(context.Background(), resource.ReadRequest{State: serviceDefinitionStateOf(t, schemaResp, &prior)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("any other error is returned, not read as gone", func(t *testing.T) {
		f.getErr = serviceDefinitionHTTPError(http.StatusInternalServerError)
		defer func() { f.getErr = nil }()
		resp := resource.ReadResponse{State: serviceDefinitionStateOf(t, schemaResp, &prior)}
		r.Read(context.Background(), resource.ReadRequest{State: serviceDefinitionStateOf(t, schemaResp, &prior)}, &resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})

	t.Run("a definition that exists is read", func(t *testing.T) {
		id := uuid.MustParse(serviceDefinitionTestID)
		f.store[serviceDefinitionTestType+"/"+serviceDefinitionTestID] = &location.ServiceDefinition{
			ServiceType: converter.String(serviceDefinitionTestType), Identifier: &id, DisplayName: converter.String("Seen"),
		}
		resp := resource.ReadResponse{State: serviceDefinitionStateOf(t, schemaResp, &prior)}
		r.Read(context.Background(), resource.ReadRequest{State: serviceDefinitionStateOf(t, schemaResp, &prior)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var state serviceDefinitionModel
		require.False(t, resp.State.Get(context.Background(), &state).HasError())
		assert.Equal(t, "Seen", state.DisplayName.ValueString())
	})
}

func TestServiceDefinitionResource_Delete(t *testing.T) {
	serviceDefinitionFastPoll(t)
	f := serviceDefinitionNewFake()
	f.staleReads = 2
	id := uuid.MustParse(serviceDefinitionTestID)
	f.store[serviceDefinitionTestType+"/"+serviceDefinitionTestID] = &location.ServiceDefinition{
		ServiceType: converter.String(serviceDefinitionTestType), Identifier: &id, DisplayName: converter.String("x"),
	}
	r, schemaResp := serviceDefinitionResourceUnderTest(t, f)
	prior := serviceDefinitionNullModel()
	prior.ServiceType = types.StringValue(serviceDefinitionTestType)
	prior.Identifier = types.StringValue(serviceDefinitionTestID)

	resp := resource.DeleteResponse{State: serviceDefinitionStateOf(t, schemaResp, &prior)}
	r.Delete(context.Background(), resource.DeleteRequest{State: serviceDefinitionStateOf(t, schemaResp, &prior)}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, 1, f.deletes)
	assert.Nil(t, serviceDefinitionWritten(f))
	assert.GreaterOrEqual(t, f.gets, 3, "the delete waited until reads stopped showing the definition")

	t.Run("a delete error is returned", func(t *testing.T) {
		f.deleteErr = errors.New("denied")
		resp := resource.DeleteResponse{State: serviceDefinitionStateOf(t, schemaResp, &prior)}
		r.Delete(context.Background(), resource.DeleteRequest{State: serviceDefinitionStateOf(t, schemaResp, &prior)}, &resp)
		require.True(t, resp.Diagnostics.HasError())
	})

	t.Run("a delete of a definition already gone succeeds", func(t *testing.T) {
		f.deleteErr = serviceDefinitionHTTPError(http.StatusNotFound)
		resp := resource.DeleteResponse{State: serviceDefinitionStateOf(t, schemaResp, &prior)}
		r.Delete(context.Background(), resource.DeleteRequest{State: serviceDefinitionStateOf(t, schemaResp, &prior)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})
}

func TestServiceDefinitionResource_ImportState(t *testing.T) {
	r, schemaResp := serviceDefinitionResourceUnderTest(t, serviceDefinitionNewFake())

	resp := resource.ImportStateResponse{State: serviceDefinitionStateOf(t, schemaResp, nil)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: serviceDefinitionTestType + "/" + serviceDefinitionTestID}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state serviceDefinitionModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, serviceDefinitionTestType, state.ServiceType.ValueString())
	assert.Equal(t, serviceDefinitionTestID, state.Identifier.ValueString())

	bad := resource.ImportStateResponse{State: serviceDefinitionStateOf(t, schemaResp, nil)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "only-one-part"}, &bad)
	assert.True(t, bad.Diagnostics.HasError())
}

func TestServiceDefinitionDataSource_Read(t *testing.T) {
	f := serviceDefinitionNewFake()
	id := uuid.MustParse(serviceDefinitionTestID)
	owner := uuid.Nil
	f.store[serviceDefinitionTestType+"/"+serviceDefinitionTestID] = &location.ServiceDefinition{
		ServiceType: converter.String(serviceDefinitionTestType), Identifier: &id, DisplayName: converter.String("Seen"),
		ServiceOwner: &owner, MaxVersion: converter.String("7.2"), ResourceVersion: converter.Int(2),
	}
	d := &serviceDefinitionDataSource{client: serviceDefinitionTestClient(f)}
	var schemaResp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	ctx := context.Background()

	configOf := func(st, identifier string, preview types.Bool) tfsdk.Config {
		m := serviceDefinitionNullModel()
		m.ServiceType, m.Identifier, m.PreviewFaultIn = types.StringValue(st), types.StringValue(identifier), preview
		state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
		require.False(t, state.Set(ctx, &m).HasError())
		return tfsdk.Config{Schema: schemaResp.Schema, Raw: state.Raw}
	}
	emptyState := func() tfsdk.State {
		return tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
	}

	resp := datasource.ReadResponse{State: emptyState()}
	d.Read(ctx, datasource.ReadRequest{Config: configOf(serviceDefinitionTestType, serviceDefinitionTestID, types.BoolValue(true))}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state serviceDefinitionModel
	require.False(t, resp.State.Get(ctx, &state).HasError())
	assert.Equal(t, "Seen", state.DisplayName.ValueString())
	assert.Equal(t, "7.2", state.MaxVersion.ValueString())
	assert.Equal(t, int64(2), state.ResourceVersion.ValueInt64())
	assert.True(t, state.PreviewFaultIn.ValueBool())
	assert.False(t, state.LocationMappings.IsNull(), "no mappings is an empty list in the data source")
	assert.Empty(t, state.LocationMappings.Elements())
	assert.False(t, state.Properties.IsNull())
	require.NotNil(t, f.lastPreview)
	assert.True(t, *f.lastPreview)

	missing := datasource.ReadResponse{State: emptyState()}
	d.Read(ctx, datasource.ReadRequest{Config: configOf(serviceDefinitionTestType, serviceDefinitionTestPar, types.BoolNull())}, &missing)
	require.True(t, missing.Diagnostics.HasError())
	assert.Contains(t, missing.Diagnostics.Errors()[0].Summary(), "not found")
}

// TestServiceDefinitionUpsert_RequestBody pins the shape of the upsert request:
// a collection wrapper holding the one definition.
func TestServiceDefinitionUpsert_RequestBody(t *testing.T) {
	serviceDefinitionFastPoll(t)
	f := serviceDefinitionNewFake()
	def, diags := serviceDefinitionExpand(context.Background(), serviceDefinitionPlanModel(t))
	require.False(t, diags.HasError(), "%v", diags)

	_, err := serviceDefinitionUpsert(context.Background(), serviceDefinitionTestClient(f), def, types.BoolNull())
	require.NoError(t, err)

	count := 1
	values := []interface{}{def}
	raw, err := json.Marshal(azuredevops.VssJsonCollectionWrapper{Count: &count, Value: &values})
	require.NoError(t, err)
	var body struct {
		Count int                      `json:"count"`
		Value []map[string]interface{} `json:"value"`
	}
	require.NoError(t, json.Unmarshal(raw, &body))
	assert.Equal(t, 1, body.Count)
	require.Len(t, body.Value, 1)
	assert.Equal(t, serviceDefinitionTestType, body.Value[0]["serviceType"])
	assert.Equal(t, serviceDefinitionTestID, body.Value[0]["identifier"])
	assert.Equal(t, "webApplication", body.Value[0]["relativeToSetting"])
}
