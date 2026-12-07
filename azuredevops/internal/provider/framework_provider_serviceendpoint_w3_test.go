//go:build all || provider_framework

package provider_test

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// The envelope wraps every service endpoint resource and data source, so a
// config validator of the typed resource is run against a config that carries
// the envelope attributes too. A validator that decodes the config into the
// typed model must see the typed attributes only.
const serviceEndpointW3ConversionSummary = "Value Conversion Error"

func TestFrameworkProvider_ServiceEndpointResourceConfigValidatorsAcceptEnvelopeConfig(t *testing.T) {
	ctx := context.Background()
	prov := frameworkprovider.NewFrameworkProvider("test")
	withResources, ok := prov.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok)

	checked := 0
	for _, factory := range withResources.Resources(ctx) {
		r := factory()
		var meta resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		if !strings.HasPrefix(meta.TypeName, "betterado_serviceendpoint_") {
			continue
		}
		withValidators, ok := r.(resource.ResourceWithConfigValidators)
		if !ok {
			continue
		}
		var sResp resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &sResp)
		for _, v := range withValidators.ConfigValidators(ctx) {
			resp := resource.ValidateConfigResponse{}
			v.ValidateResource(ctx, resource.ValidateConfigRequest{
				Config: tfsdk.Config{Schema: sResp.Schema, Raw: serviceEndpointW3NullConfig(ctx, sResp.Schema.Type().TerraformType(ctx))},
			}, &resp)
			for _, d := range resp.Diagnostics {
				require.NotEqual(t, serviceEndpointW3ConversionSummary, d.Summary(), "%s: %s", meta.TypeName, d.Detail())
			}
			checked++
		}
	}
	require.Positive(t, checked, "no service endpoint resource with a config validator was found")
}

func TestFrameworkProvider_ServiceEndpointDataSourceConfigValidatorsAcceptEnvelopeConfig(t *testing.T) {
	ctx := context.Background()
	prov := frameworkprovider.NewFrameworkProvider("test")
	withDataSources, ok := prov.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok)

	checked := 0
	for _, factory := range withDataSources.DataSources(ctx) {
		d := factory()
		var meta datasource.MetadataResponse
		d.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		if !strings.HasPrefix(meta.TypeName, "betterado_serviceendpoint_") {
			continue
		}
		withValidators, ok := d.(datasource.DataSourceWithConfigValidators)
		if !ok {
			continue
		}
		var sResp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &sResp)
		for _, v := range withValidators.ConfigValidators(ctx) {
			resp := datasource.ValidateConfigResponse{}
			v.ValidateDataSource(ctx, datasource.ValidateConfigRequest{
				Config: tfsdk.Config{Schema: sResp.Schema, Raw: serviceEndpointW3NullConfig(ctx, sResp.Schema.Type().TerraformType(ctx))},
			}, &resp)
			for _, diag := range resp.Diagnostics {
				require.NotEqual(t, serviceEndpointW3ConversionSummary, diag.Summary(), "%s: %s", meta.TypeName, diag.Detail())
			}
			checked++
		}
	}
	require.Positive(t, checked, "no service endpoint data source with a config validator was found")
}

func serviceEndpointW3NullConfig(_ context.Context, typ tftypes.Type) tftypes.Value {
	obj := typ.(tftypes.Object)
	all := make(map[string]tftypes.Value, len(obj.AttributeTypes))
	for name, at := range obj.AttributeTypes {
		all[name] = tftypes.NewValue(at, nil)
	}
	return tftypes.NewValue(obj, all)
}
