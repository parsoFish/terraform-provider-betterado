//go:build all || provider_framework

package provider_test

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// envelopeAttributes are the attributes every service endpoint resource and data source carries.
var envelopeAttributes = []string{
	"is_ready", "is_shared", "is_outdated", "is_disabled", "owner", "service_management_reference",
	"created_by", "modified_by", "readers_group", "operation_status", "creation_date", "modification_date",
	"service_endpoint_project_references", "data",
}

// notEndpoints are service endpoint types that are not one service endpoint.
var notEndpoints = map[string]bool{
	"betterado_serviceendpoints": true, "betterado_serviceendpoint_types": true, "betterado_serviceendpoint_share": true,
	"betterado_serviceendpoint_permissions":          true,
	"betterado_serviceendpoint_oauth_configuration":  true,
	"betterado_serviceendpoint_oauth_configurations": true,
}

func TestFrameworkProvider_ServiceEndpointResourcesCarryTheEnvelope(t *testing.T) {
	ctx := context.Background()
	p := frameworkprovider.NewFrameworkProvider("test")
	factories := p.(interface {
		Resources(context.Context) []func() resource.Resource
	}).Resources(ctx)

	seen := 0
	for _, factory := range factories {
		r := factory()
		var meta resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		if !strings.HasPrefix(meta.TypeName, "betterado_serviceendpoint_") || notEndpoints[meta.TypeName] {
			continue
		}
		seen++
		var sch resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &sch)
		require.False(t, sch.Diagnostics.HasError(), meta.TypeName)
		for _, name := range envelopeAttributes {
			assert.Contains(t, sch.Schema.Attributes, name, "%s carries %s", meta.TypeName, name)
		}
		_, hasDeleteSP := sch.Schema.Attributes["delete_service_principal"]
		wantDeleteSP := meta.TypeName == "betterado_serviceendpoint_azurerm" || meta.TypeName == "betterado_serviceendpoint_azurecr"
		assert.Equal(t, wantDeleteSP, hasDeleteSP, "%s delete_service_principal", meta.TypeName)

		// The envelope hands the resource only what it knows. A resource that
		// needs a framework hook the envelope does not forward fails here.
		if wrapped, ok := r.(interface{ Unwrap() resource.Resource }); ok {
			inner := wrapped.Unwrap()
			_, upgrades := inner.(resource.ResourceWithUpgradeState)
			assert.False(t, upgrades, "%s: the envelope does not forward UpgradeState", meta.TypeName)
			_, moves := inner.(resource.ResourceWithMoveState)
			assert.False(t, moves, "%s: the envelope does not forward MoveState", meta.TypeName)
		} else {
			t.Errorf("%s is not wrapped by the envelope", meta.TypeName)
		}
	}
	assert.GreaterOrEqual(t, seen, 40, "every typed service endpoint resource is checked")
}

func TestFrameworkProvider_ServiceEndpointDataSourcesCarryTheEnvelope(t *testing.T) {
	ctx := context.Background()
	p := frameworkprovider.NewFrameworkProvider("test")
	factories := p.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	}).DataSources(ctx)

	seen := 0
	for _, factory := range factories {
		d := factory()
		var meta datasource.MetadataResponse
		d.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		if !strings.HasPrefix(meta.TypeName, "betterado_serviceendpoint_") || notEndpoints[meta.TypeName] {
			continue
		}
		seen++
		var sch datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &sch)
		require.False(t, sch.Diagnostics.HasError(), meta.TypeName)
		for _, name := range envelopeAttributes {
			a, ok := sch.Schema.Attributes[name]
			require.True(t, ok, "%s carries %s", meta.TypeName, name)
			assert.True(t, a.IsComputed(), "%s %s", meta.TypeName, name)
		}
	}
	assert.GreaterOrEqual(t, seen, 10, "every typed service endpoint data source is checked")
}
