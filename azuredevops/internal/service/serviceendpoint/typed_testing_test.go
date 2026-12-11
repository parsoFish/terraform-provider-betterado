//go:build all || serviceendpoint || serviceendpoint_typed || serviceendpoint_envelope || serviceendpoint_generic_v2 || serviceendpoint_github || resource_serviceendpoint_jfrog_artifactory_v2 || resource_serviceendpoint_jfrog_distribution_v2 || resource_serviceendpoint_jfrog_platform_v2 || resource_serviceendpoint_jfrog_xray_v2

package serviceendpoint

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
)

// endpointResourceWithClient is the resource of a kind, already configured with a client.
func endpointResourceWithClient(spec endpointSpec, c *client.AggregatedClient) *endpointResource {
	r := newEndpointResource(spec)
	r.client = c
	return r
}

// endpointDataSourceWithClient is the data source of a kind, already configured with a client.
func endpointDataSourceWithClient(spec endpointSpec, c *client.AggregatedClient) *endpointDataSource {
	d := newEndpointDataSource(spec)
	d.client = c
	return d
}

// buildEndpointForTest expands a plan through the kind's specification and builds the request the way
// Create does; it returns the request, the authorization scheme it sends, and the expansion's error.
func buildEndpointForTest(spec endpointSpec, plan endpointValues) (*serviceendpoint.ServiceEndpoint, string, error) {
	wire, diags := spec.expand(context.Background(), plan, nil)
	if diags.HasError() {
		return nil, "", errors.New(diags.Errors()[0].Detail())
	}
	return spec.build(plan, wire, uuid.New(), nil), wire.Scheme, nil
}

// endpointBlockForTest is the value of the list attribute or block name of a kind holding the given elements.
func endpointBlockForTest(spec endpointSpec, name string, elements ...map[string]attr.Value) types.List {
	elemType := spec.resourceAttrTypes()[name].(types.ListType).ElemType
	values := make([]attr.Value, 0, len(elements))
	for _, e := range elements {
		values = append(values, types.ObjectValueMust(elemType.(types.ObjectType).AttrTypes, e))
	}
	return types.ListValueMust(elemType, values)
}

// valuesOfModel returns the attribute values a typed test model holds, as the base reads them from a plan. A
// field the model leaves zero is null; a slice of structs is a list of objects.
func valuesOfModel(t *testing.T, spec endpointSpec, model any) endpointValues {
	t.Helper()
	attrTypes := spec.resourceAttrTypes()
	out := make(endpointValues, len(attrTypes))
	v := reflect.ValueOf(model)
	for i := 0; i < v.NumField(); i++ {
		name := v.Type().Field(i).Tag.Get("tfsdk")
		out[name] = attrValueOf(t, attrTypes[name], v.Field(i))
	}
	for name, typ := range attrTypes {
		if _, ok := out[name]; !ok {
			out[name] = nullOf(typ)
		}
	}
	return out
}

// nullOf is the null value of a type.
func nullOf(typ attr.Type) attr.Value {
	v, err := typ.ValueFromTerraform(context.Background(), tftypes.NewValue(typ.TerraformType(context.Background()), nil))
	if err != nil {
		panic(err)
	}
	return v
}

func attrValueOf(t *testing.T, typ attr.Type, field reflect.Value) attr.Value {
	t.Helper()
	if v, ok := field.Interface().(attr.Value); ok {
		if v.IsNull() {
			return nullOf(typ)
		}
		return v
	}
	list, ok := typ.(types.ListType)
	require.True(t, ok, "field of type %s is neither a value nor a list", field.Type())
	elem := list.ElemType.(types.ObjectType)
	if field.IsNil() {
		return types.ListNull(elem)
	}
	elems := make([]attr.Value, 0, field.Len())
	for i := 0; i < field.Len(); i++ {
		item := field.Index(i)
		attrs := make(map[string]attr.Value, item.NumField())
		for j := 0; j < item.NumField(); j++ {
			attrs[item.Type().Field(j).Tag.Get("tfsdk")] = attrValueOf(t, elem.AttrTypes[item.Type().Field(j).Tag.Get("tfsdk")], item.Field(j))
		}
		elems = append(elems, types.ObjectValueMust(elem.AttrTypes, attrs))
	}
	return types.ListValueMust(elem, elems)
}

func dataSourceSchemaAndType(t *testing.T, ds datasource.DataSource) (datasource.SchemaResponse, tftypes.Type) {
	t.Helper()
	ctx := context.Background()
	sResp := datasource.SchemaResponse{}
	ds.Schema(ctx, datasource.SchemaRequest{}, &sResp)
	require.False(t, sResp.Diagnostics.HasError(), "schema: %v", sResp.Diagnostics)
	return sResp, sResp.Schema.Type().TerraformType(ctx)
}

// dataSourceConfig builds a config with the given string values and every other attribute null.
func dataSourceConfig(t *testing.T, ds datasource.DataSource, values map[string]string) tfsdk.Config {
	t.Helper()
	sResp, typ := dataSourceSchemaAndType(t, ds)
	obj, ok := typ.(tftypes.Object)
	require.True(t, ok)
	vals := make(map[string]tftypes.Value, len(obj.AttributeTypes))
	for name, at := range obj.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	for k, v := range values {
		vals[k] = tftypes.NewValue(tftypes.String, v)
	}
	return tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)}
}

func readDS(t *testing.T, ds datasource.DataSource, cfg map[string]string) *datasource.ReadResponse {
	t.Helper()
	sResp, typ := dataSourceSchemaAndType(t, ds)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: dataSourceConfig(t, ds, cfg)}, resp)
	return resp
}
