//go:build all || location

package location

// Tests of what betterado_location_service_definition took over from the
// betterado_service_definition resource it replaced (status and inherit_level
// the service never echoes, preview_fault_in, the service type check) and of the
// betterado_location_service_definition data source.

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/stretchr/testify/require"
)

// The service accepts status and inheritLevel on a write and never serves them
// back (no definition of the organisation carries either), so a configured value
// is held from the plan and from the prior state. Without that the apply would
// end with a null where the plan said "active".
func TestServiceDefinitionResource_HoldsStatusAndInheritLevelTheServiceNeverEchoes(t *testing.T) {
	f := newServiceDefinitionFake()
	plan := serviceDefinitionPlanModel(nil)
	plan.Status = types.StringValue("active")
	plan.InheritLevel = types.StringValue("account")
	created, sr := serviceDefinitionCreate(t, f, plan)
	require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)

	require.Equal(t, "active", f.patches[0]["status"], "the value is written")
	require.Equal(t, "account", f.patches[0]["inheritLevel"])
	got := serviceDefinitionStateModel(t, created.State)
	require.Equal(t, "active", got.Status.ValueString())
	require.Equal(t, "account", got.InheritLevel.ValueString())

	// A refresh keeps them: the service still does not serve them.
	r, _ := serviceDefinitionResourceFor(t, f)
	read := &resource.ReadResponse{State: created.State}
	r.Read(context.Background(), resource.ReadRequest{State: created.State}, read)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	after := serviceDefinitionStateModel(t, read.State)
	require.Equal(t, "active", after.Status.ValueString())
	require.Equal(t, "account", after.InheritLevel.ValueString())

	// An update keeps what is planned.
	next := got
	next.DisplayName = types.StringValue("Contoso widgets v2")
	next.Status = types.StringValue("moving")
	upd := &resource.UpdateResponse{State: created.State}
	r.Update(context.Background(), resource.UpdateRequest{Plan: serviceDefinitionPlanOf(t, sr, next), State: created.State}, upd)
	require.False(t, upd.Diagnostics.HasError(), "%v", upd.Diagnostics)
	updated := serviceDefinitionStateModel(t, upd.State)
	require.Equal(t, "moving", updated.Status.ValueString())
	require.Equal(t, "account", updated.InheritLevel.ValueString())
}

// Not configured, the two are null after apply (the plan marks them unknown).
func TestServiceDefinitionResource_StatusAndInheritLevelAreNullWhenNotConfigured(t *testing.T) {
	f := newServiceDefinitionFake()
	created, _ := serviceDefinitionCreate(t, f, serviceDefinitionPlanModel(nil))
	require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)
	got := serviceDefinitionStateModel(t, created.State)
	require.True(t, got.Status.IsNull())
	require.True(t, got.InheritLevel.IsNull())
	require.True(t, got.PreviewFaultIn.IsNull())
}

func TestServiceDefinitionResource_PreviewFaultInIsSentOnReads(t *testing.T) {
	f := newServiceDefinitionFake()
	plan := serviceDefinitionPlanModel(nil)
	plan.PreviewFaultIn = types.BoolValue(true)
	created, _ := serviceDefinitionCreate(t, f, plan)
	require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)
	require.NotEmpty(t, f.previews)
	for _, p := range f.previews {
		require.NotNil(t, p, "every read of a resource that sets it carries previewFaultIn")
		require.True(t, *p)
	}
	require.True(t, serviceDefinitionStateModel(t, created.State).PreviewFaultIn.ValueBool(), "it is configuration: state holds it")

	f.previews = nil
	r, _ := serviceDefinitionResourceFor(t, f)
	read := &resource.ReadResponse{State: created.State}
	r.Read(context.Background(), resource.ReadRequest{State: created.State}, read)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	require.Len(t, f.previews, 1)
	require.True(t, *f.previews[0])
	require.True(t, serviceDefinitionStateModel(t, read.State).PreviewFaultIn.ValueBool())
}

func TestServiceDefinitionResource_PreviewFaultInIsOmittedWhenNotSet(t *testing.T) {
	f := newServiceDefinitionFake()
	created, _ := serviceDefinitionCreate(t, f, serviceDefinitionPlanModel(nil))
	require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)
	for _, p := range f.previews {
		require.Nil(t, p)
	}
}

// A service type is a path segment of the route and the first half of the id.
func TestServiceDefinitionResource_ServiceTypeRejectsSlashAndWhiteSpace(t *testing.T) {
	_, sr := serviceDefinitionResourceFor(t, newServiceDefinitionFake())
	attribute, ok := sr.Schema.Attributes["service_type"]
	require.True(t, ok)
	validators := attribute.(interface{ StringValidators() []validator.String }).StringValidators()
	accepts := func(value string) bool {
		resp := &validator.StringResponse{}
		for _, v := range validators {
			v.ValidateString(context.Background(), validatorServiceTypeRequest(value), resp)
		}
		return !resp.Diagnostics.HasError()
	}
	require.True(t, accepts("ContosoWidgets"))
	require.True(t, accepts("Contoso-Widgets_2"))
	require.False(t, accepts(""))
	require.False(t, accepts("Contoso/Widgets"))
	require.False(t, accepts("Contoso Widgets"))
	require.False(t, accepts("Contoso\tWidgets"))
}

func validatorServiceTypeRequest(value string) validator.StringRequest {
	req := validatorRequest(value)
	req.ConfigValue = types.StringValue(value)
	return req
}

// ---- data source ----

func serviceDefinitionSingleRead(t *testing.T, f *serviceDefinitionFake, cfg map[string]tftypes.Value) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	ds := NewServiceDefinitionDataSource().(*ServiceDefinitionDataSource)
	var cr datasource.ConfigureResponse
	ds.Configure(ctx, datasource.ConfigureRequest{ProviderData: serviceDefinitionAgg(f)}, &cr)
	require.False(t, cr.Diagnostics.HasError(), "%v", cr.Diagnostics)

	var meta datasource.MetadataResponse
	ds.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	require.Equal(t, "betterado_location_service_definition", meta.TypeName)

	var sr datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &sr)
	require.False(t, sr.Diagnostics.HasError(), "%v", sr.Diagnostics)
	objType := sr.Schema.Type().TerraformType(ctx).(tftypes.Object)
	all := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		all[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range cfg {
		all[name] = v
	}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sr.Schema, Raw: tftypes.NewValue(objType, all)}}, resp)
	return resp
}

func serviceDefinitionSingleConfig(serviceType, identifier string) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"service_type": tftypes.NewValue(tftypes.String, serviceType),
		"identifier":   tftypes.NewValue(tftypes.String, identifier),
	}
}

func TestServiceDefinitionDataSource_ReadsOneDefinition(t *testing.T) {
	f := serviceDefinitionsSeeded()
	identifier := "11111111-0000-0000-0000-000000000001"
	resp := serviceDefinitionSingleRead(t, f, serviceDefinitionSingleConfig("Widgets", identifier))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got serviceDefinitionModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	require.Equal(t, "Widgets/"+identifier, got.ID.ValueString())
	require.Equal(t, "first", got.DisplayName.ValueString())
	require.Len(t, got.LocationMappings.Elements(), 1)
	require.Equal(t, "v", got.Properties.Elements()["k"].(types.String).ValueString())
	require.True(t, got.Status.IsNull(), "the service does not serve status")
	require.True(t, got.InheritLevel.IsNull(), "the service does not serve inherit_level")
	require.True(t, got.PreviewFaultIn.IsNull())
	require.Equal(t, []*bool{nil}, f.previews)
}

func TestServiceDefinitionDataSource_PreviewFaultInReachesTheService(t *testing.T) {
	f := serviceDefinitionsSeeded()
	cfg := serviceDefinitionSingleConfig("Widgets", "11111111-0000-0000-0000-000000000001")
	cfg["preview_fault_in"] = tftypes.NewValue(tftypes.Bool, true)
	resp := serviceDefinitionSingleRead(t, f, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, f.previews, 1)
	require.NotNil(t, f.previews[0])
	require.True(t, *f.previews[0])
}

func TestServiceDefinitionDataSource_NoMappingsOrPropertiesAreEmptyNotNull(t *testing.T) {
	f := newServiceDefinitionFake()
	f.put(location.ServiceDefinition{ServiceType: serviceDefinitionStr("Bare"), Identifier: ptrUUID(serviceDefinitionIdentifier())})
	resp := serviceDefinitionSingleRead(t, f, serviceDefinitionSingleConfig("Bare", serviceDefinitionIdentifier().String()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got serviceDefinitionModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	require.False(t, got.LocationMappings.IsNull())
	require.Empty(t, got.LocationMappings.Elements())
	require.False(t, got.Properties.IsNull())
	require.Empty(t, got.Properties.Elements())
}

// The service answers 200 with a null body for a definition it does not hold.
func TestServiceDefinitionDataSource_UnknownDefinitionIsAnError(t *testing.T) {
	resp := serviceDefinitionSingleRead(t, newServiceDefinitionFake(), serviceDefinitionSingleConfig("Widgets", "99999999-0000-0000-0000-000000000009"))
	require.True(t, resp.Diagnostics.HasError())
	require.Equal(t, "Service definition not found", resp.Diagnostics.Errors()[0].Summary())
}

func TestServiceDefinitionDataSource_ServiceErrorIsReported(t *testing.T) {
	f := serviceDefinitionsSeeded()
	f.getErr = serviceDefinitionHTTPError(500)
	resp := serviceDefinitionSingleRead(t, f, serviceDefinitionSingleConfig("Widgets", "11111111-0000-0000-0000-000000000001"))
	require.True(t, resp.Diagnostics.HasError())
	require.Equal(t, "Error reading service definition", resp.Diagnostics.Errors()[0].Summary())
}

func TestServiceDefinitionDataSource_AServiceNotFound404IsNotFound(t *testing.T) {
	f := serviceDefinitionsSeeded()
	f.getErr = serviceDefinitionHTTPNotFound()
	resp := serviceDefinitionSingleRead(t, f, serviceDefinitionSingleConfig("Widgets", "11111111-0000-0000-0000-000000000001"))
	require.True(t, resp.Diagnostics.HasError())
	require.Equal(t, "Service definition not found", resp.Diagnostics.Errors()[0].Summary())
}
