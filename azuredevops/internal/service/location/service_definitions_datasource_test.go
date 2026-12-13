//go:build all || location

package location

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/stretchr/testify/require"
)

func serviceDefinitionsRead(t *testing.T, f *serviceDefinitionFake, cfg map[string]string) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	ds := NewServiceDefinitionsDataSource().(*ServiceDefinitionsDataSource)
	var cr datasource.ConfigureResponse
	ds.Configure(ctx, datasource.ConfigureRequest{ProviderData: serviceDefinitionAgg(f)}, &cr)
	require.False(t, cr.Diagnostics.HasError(), "%v", cr.Diagnostics)

	var sr datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &sr)
	require.False(t, sr.Diagnostics.HasError(), "%v", sr.Diagnostics)
	objType := sr.Schema.Type().TerraformType(ctx).(tftypes.Object)
	all := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		all[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range cfg {
		all[name] = tftypes.NewValue(tftypes.String, v)
	}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sr.Schema, Raw: tftypes.NewValue(objType, all)}}, resp)
	return resp
}

func serviceDefinitionsSeeded() *serviceDefinitionFake {
	f := newServiceDefinitionFake()
	mk := func(serviceType, id, name string) location.ServiceDefinition {
		identifier := uuid.MustParse(id)
		mappings := []location.LocationMapping{{AccessMappingMoniker: serviceDefinitionStr("PublicAccessMapping"), Location: serviceDefinitionStr("https://" + name + ".contoso.example/")}}
		return location.ServiceDefinition{
			ServiceType: &serviceType, Identifier: &identifier, DisplayName: &name, LocationMappings: &mappings,
			Properties: map[string]interface{}{"k": map[string]interface{}{"$type": "System.String", "$value": "v"}},
		}
	}
	f.put(mk("Widgets", "22222222-0000-0000-0000-000000000002", "second"))
	f.put(mk("Widgets", "11111111-0000-0000-0000-000000000001", "first"))
	f.put(mk("Gadgets", "33333333-0000-0000-0000-000000000003", "third"))
	return f
}

func serviceDefinitionsIDs(t *testing.T, resp *datasource.ReadResponse) []string {
	t.Helper()
	var defs []serviceDefinitionItemModel
	var list types.List
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("definitions"), &list).HasError())
	require.False(t, list.ElementsAs(context.Background(), &defs, false).HasError())
	ids := []string{}
	for _, d := range defs {
		ids = append(ids, d.ID.ValueString())
	}
	return ids
}

func TestServiceDefinitionsDataSource_ListsEverythingSorted(t *testing.T) {
	resp := serviceDefinitionsRead(t, serviceDefinitionsSeeded(), nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, []string{
		"Gadgets/33333333-0000-0000-0000-000000000003",
		"Widgets/11111111-0000-0000-0000-000000000001",
		"Widgets/22222222-0000-0000-0000-000000000002",
	}, serviceDefinitionsIDs(t, resp))
}

func TestServiceDefinitionsDataSource_NarrowsToAServiceType(t *testing.T) {
	resp := serviceDefinitionsRead(t, serviceDefinitionsSeeded(), map[string]string{"service_type": "Widgets"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, serviceDefinitionsIDs(t, resp), 2)
	var id types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	require.Equal(t, "Widgets", id.ValueString())
}

func TestServiceDefinitionsDataSource_ReadsOneDefinitionWithItsMappingsAndProperties(t *testing.T) {
	resp := serviceDefinitionsRead(t, serviceDefinitionsSeeded(), map[string]string{"service_type": "Widgets", "identifier": "11111111-0000-0000-0000-000000000001"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var list types.List
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("definitions"), &list).HasError())
	var defs []serviceDefinitionItemModel
	require.False(t, list.ElementsAs(context.Background(), &defs, false).HasError())
	require.Len(t, defs, 1)
	require.Equal(t, "first", defs[0].DisplayName.ValueString())
	require.Equal(t, "v", defs[0].Properties.Elements()["k"].(types.String).ValueString())
	require.Len(t, defs[0].LocationMappings.Elements(), 1)
}

func TestServiceDefinitionsDataSource_UnknownDefinitionIsAnError(t *testing.T) {
	resp := serviceDefinitionsRead(t, serviceDefinitionsSeeded(), map[string]string{"service_type": "Widgets", "identifier": "99999999-0000-0000-0000-000000000009"})
	require.True(t, resp.Diagnostics.HasError())
	require.Equal(t, "Service definition not found", resp.Diagnostics.Errors()[0].Summary())
}

func TestServiceDefinitionsDataSource_ServiceErrorIsReported(t *testing.T) {
	f := serviceDefinitionsSeeded()
	f.getErr = serviceDefinitionHTTPError(500)
	resp := serviceDefinitionsRead(t, f, nil)
	require.True(t, resp.Diagnostics.HasError())
}
