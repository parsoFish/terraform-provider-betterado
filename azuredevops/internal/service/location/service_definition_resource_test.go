//go:build all || location

package location

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/stretchr/testify/require"
)

// serviceDefinitionPlanModel is a plan with the configured attributes set and
// every other computed one unknown, as terraform plans a create.
func serviceDefinitionPlanModel(mappings [][2]string) serviceDefinitionModel {
	return serviceDefinitionModel{
		ID:                types.StringUnknown(),
		ServiceType:       types.StringValue("ContosoWidgets"),
		Identifier:        types.StringValue(serviceDefinitionIdentifier().String()),
		DisplayName:       types.StringValue("Contoso widgets"),
		Description:       types.StringValue("widget service"),
		RelativeToSetting: types.StringValue("fullyQualified"),
		RelativePath:      types.StringUnknown(),
		ToolID:            types.StringValue("Widgets"),
		ServiceOwner:      types.StringUnknown(),
		InheritLevel:      types.StringUnknown(),
		Status:            types.StringUnknown(),
		ParentServiceType: types.StringUnknown(),
		ParentIdentifier:  types.StringUnknown(),
		LocationMappings:  mustServiceDefinitionSet(mappings),
		Properties:        mustServiceDefinitionMap(map[string]string{"owner": "contoso"}),
		ResourceVersion:   types.Int64Unknown(),
		MinVersion:        types.StringUnknown(),
		MaxVersion:        types.StringUnknown(),
		ReleasedVersion:   types.StringUnknown(),
	}
}

func serviceDefinitionStateOf(t *testing.T, sr resource.SchemaResponse, m serviceDefinitionModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func serviceDefinitionPlanOf(t *testing.T, sr resource.SchemaResponse, m serviceDefinitionModel) tfsdk.Plan {
	t.Helper()
	pl := tfsdk.Plan{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, pl.Set(context.Background(), &m).HasError())
	return pl
}

func serviceDefinitionCreate(t *testing.T, f *serviceDefinitionFake, m serviceDefinitionModel) (*resource.CreateResponse, resource.SchemaResponse) {
	t.Helper()
	r, sr := serviceDefinitionResourceFor(t, f)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: serviceDefinitionPlanOf(t, sr, m)}, resp)
	return resp, sr
}

func serviceDefinitionStateModel(t *testing.T, st tfsdk.State) serviceDefinitionModel {
	t.Helper()
	var m serviceDefinitionModel
	require.False(t, st.Get(context.Background(), &m).HasError())
	return m
}

func TestServiceDefinitionResource_CreateBuildsStateFromWhatTheServiceServes(t *testing.T) {
	f := newServiceDefinitionFake()
	resp, sr := serviceDefinitionCreate(t, f, serviceDefinitionPlanModel([][2]string{{"PublicAccessMapping", "https://widgets.contoso.example/"}}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, f.patches, 1)
	require.Equal(t, "ContosoWidgets", f.patches[0]["serviceType"])
	require.Equal(t, "fullyQualified", f.patches[0]["relativeToSetting"])
	props := f.patches[0]["properties"].(map[string]interface{})["owner"].(map[string]interface{})
	require.Equal(t, "contoso", props["$value"])

	got := serviceDefinitionStateModel(t, resp.State)
	require.Equal(t, "ContosoWidgets/"+serviceDefinitionIdentifier().String(), got.ID.ValueString())
	require.Equal(t, "Contoso widgets", got.DisplayName.ValueString())
	require.False(t, got.RelativePath.IsUnknown(), "computed attributes are resolved after apply")
	require.False(t, got.LocationMappings.IsUnknown())
	require.Len(t, got.LocationMappings.Elements(), 1)
	_ = sr
}

func TestServiceDefinitionResource_CreateGeneratesAnIdentifierWhenOmitted(t *testing.T) {
	f := newServiceDefinitionFake()
	plan := serviceDefinitionPlanModel(nil)
	plan.Identifier = types.StringUnknown()
	resp, _ := serviceDefinitionCreate(t, f, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := serviceDefinitionStateModel(t, resp.State)
	require.Regexp(t, `^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`, got.Identifier.ValueString())
}

// A read right after the write can still answer with nothing or with the old
// definition: the state must come from a read that reflects the write.
func TestServiceDefinitionResource_CreateSurvivesStaleReads(t *testing.T) {
	f := newServiceDefinitionFake()
	f.staleReads = 3
	resp, _ := serviceDefinitionCreate(t, f, serviceDefinitionPlanModel([][2]string{{"PublicAccessMapping", "https://widgets.contoso.example/"}}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "Contoso widgets", serviceDefinitionStateModel(t, resp.State).DisplayName.ValueString())
}

func TestServiceDefinitionResource_CreateRefusesAnExistingDefinition(t *testing.T) {
	f := newServiceDefinitionFake()
	f.put(location.ServiceDefinition{ServiceType: serviceDefinitionStr("ContosoWidgets"), Identifier: ptrUUID(serviceDefinitionIdentifier())})
	resp, _ := serviceDefinitionCreate(t, f, serviceDefinitionPlanModel(nil))
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "already exists")
	require.Empty(t, f.patches, "an existing definition is never overwritten")
}

func TestServiceDefinitionResource_CreateReportsAWriteError(t *testing.T) {
	f := newServiceDefinitionFake()
	f.patchErr = serviceDefinitionHTTPError(403)
	resp, _ := serviceDefinitionCreate(t, f, serviceDefinitionPlanModel(nil))
	require.True(t, resp.Diagnostics.HasError())
	require.Equal(t, "Error writing service definition", resp.Diagnostics.Errors()[0].Summary())
}

func TestServiceDefinitionResource_UpdateRemovesDroppedMappings(t *testing.T) {
	f := newServiceDefinitionFake()
	created, sr := serviceDefinitionCreate(t, f, serviceDefinitionPlanModel([][2]string{
		{"PublicAccessMapping", "https://widgets.contoso.example/"},
		{"HostGuidAccessMapping", "https://host.contoso.example/"},
	}))
	require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)
	prior := serviceDefinitionStateModel(t, created.State)

	plan := prior
	plan.DisplayName = types.StringValue("Contoso widgets v2")
	plan.LocationMappings = mustServiceDefinitionSet([][2]string{{"PublicAccessMapping", "https://widgets2.contoso.example/"}})
	f.staleReads = 2

	r, _ := serviceDefinitionResourceFor(t, f)
	resp := &resource.UpdateResponse{State: created.State}
	r.Update(context.Background(), resource.UpdateRequest{Plan: serviceDefinitionPlanOf(t, sr, plan), State: created.State}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	last := f.patches[len(f.patches)-1]
	wire := last["locationMappings"].([]interface{})
	require.Len(t, wire, 2)
	removed := wire[1].(map[string]interface{})
	require.Equal(t, "HostGuidAccessMapping", removed["accessMappingMoniker"])
	require.Nil(t, removed["location"], "a removed mapping is sent with a null location")

	got := serviceDefinitionStateModel(t, resp.State)
	require.Equal(t, "Contoso widgets v2", got.DisplayName.ValueString())
	require.Len(t, got.LocationMappings.Elements(), 1)
}

func TestServiceDefinitionResource_ReadRemovesAServiceTheServiceDoesNotKnow(t *testing.T) {
	f := newServiceDefinitionFake()
	created, sr := serviceDefinitionCreate(t, f, serviceDefinitionPlanModel(nil))
	require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)
	delete(f.current, serviceDefinitionID("ContosoWidgets", serviceDefinitionIdentifier()))

	r, _ := serviceDefinitionResourceFor(t, f)
	resp := &resource.ReadResponse{State: created.State}
	r.Read(context.Background(), resource.ReadRequest{State: created.State}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.True(t, resp.State.Raw.IsNull(), "deleted outside Terraform removes the resource")
	_ = sr
}

func TestServiceDefinitionResource_ReadReturnsAnyOtherError(t *testing.T) {
	f := newServiceDefinitionFake()
	created, _ := serviceDefinitionCreate(t, f, serviceDefinitionPlanModel(nil))
	f.getErr = serviceDefinitionHTTPError(500)

	r, _ := serviceDefinitionResourceFor(t, f)
	resp := &resource.ReadResponse{State: created.State}
	r.Read(context.Background(), resource.ReadRequest{State: created.State}, resp)
	require.True(t, resp.Diagnostics.HasError())
	require.False(t, resp.State.Raw.IsNull(), "an error is not a deletion")
}

func TestServiceDefinitionResource_ReadTreatsA404AsDeleted(t *testing.T) {
	f := newServiceDefinitionFake()
	created, _ := serviceDefinitionCreate(t, f, serviceDefinitionPlanModel(nil))
	f.getErr = serviceDefinitionHTTPNotFound()

	r, _ := serviceDefinitionResourceFor(t, f)
	resp := &resource.ReadResponse{State: created.State}
	r.Read(context.Background(), resource.ReadRequest{State: created.State}, resp)
	require.False(t, resp.Diagnostics.HasError())
	require.True(t, resp.State.Raw.IsNull())
}

func TestServiceDefinitionResource_DeleteWaitsUntilTheServiceStopsServingIt(t *testing.T) {
	f := newServiceDefinitionFake()
	created, _ := serviceDefinitionCreate(t, f, serviceDefinitionPlanModel(nil))
	f.staleReads = 2

	r, _ := serviceDefinitionResourceFor(t, f)
	resp := &resource.DeleteResponse{State: created.State}
	r.Delete(context.Background(), resource.DeleteRequest{State: created.State}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, []string{"ContosoWidgets/" + serviceDefinitionIdentifier().String()}, f.deleted)
	require.Zero(t, f.staleLeft, "the delete polled until the stale reads were over")
}

func TestServiceDefinitionResource_ImportStateParsesTheID(t *testing.T) {
	f := newServiceDefinitionFake()
	r, sr := serviceDefinitionResourceFor(t, f)
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "ContosoWidgets/" + serviceDefinitionIdentifier().String()}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var typ, ident types.String
	require.False(t, resp.State.GetAttribute(context.Background(), pathRoot("service_type"), &typ).HasError())
	require.False(t, resp.State.GetAttribute(context.Background(), pathRoot("identifier"), &ident).HasError())
	require.Equal(t, "ContosoWidgets", typ.ValueString())
	require.Equal(t, serviceDefinitionIdentifier().String(), ident.ValueString())

	// A service type holds no `/` (the schema rejects one), so such an id could never match.
	for _, bad := range []string{"", "nothing", "type/", "/" + serviceDefinitionIdentifier().String(), "type/not-a-uuid", "Contoso/Widgets/" + serviceDefinitionIdentifier().String(), "Contoso Widgets/" + serviceDefinitionIdentifier().String()} {
		bad := bad
		t.Run("bad:"+bad, func(t *testing.T) {
			resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}}
			r.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, resp)
			require.True(t, resp.Diagnostics.HasError())
		})
	}
}

func TestServiceDefinitionProperties_UnwrapsTypedValues(t *testing.T) {
	got := serviceDefinitionProperties(map[string]interface{}{
		"plain":  "text",
		"typed":  map[string]interface{}{"$type": "System.String", "$value": "wrapped"},
		"number": map[string]interface{}{"$type": "System.Int32", "$value": float64(7)},
	})
	require.Equal(t, map[string]string{"plain": "text", "typed": "wrapped", "number": "7"}, got)
	require.Empty(t, serviceDefinitionProperties(nil))
}

func TestServiceDefinitionUUIDValidator_AcceptsOnlyCanonicalUUIDs(t *testing.T) {
	check := func(value string) bool {
		var resp validatorResponse
		serviceDefinitionUUIDValidator{}.ValidateString(context.Background(), validatorRequest(value), &resp.StringResponse)
		return !resp.Diagnostics.HasError()
	}
	require.True(t, check("11111111-2222-3333-4444-555555555555"))
	require.False(t, check("11111111222233334444555555555555"))
	require.False(t, check("{11111111-2222-3333-4444-555555555555}"))
	require.False(t, check("11111111-2222-3333-4444-55555555555G"))
	require.False(t, check("AAAAAAAA-2222-3333-4444-555555555555"), "state holds the lower-case form, so upper case would drift")
}
