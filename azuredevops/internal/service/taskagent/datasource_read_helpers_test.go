//go:build all || resource_agent || data_agent || data_agent_packages || data_agent_pool || agent_queue || deployment_group || data_deployment_groups || data_deployment_targets || data_agents || data_elastic_pools || data_elastic_nodes || data_environments || data_hub_license || data_resource_usage

package taskagent

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

// dataSourceRead runs Read on a data source that already holds its client. The
// configuration is cfg (a model struct, computed attributes left null) and the
// state starts as a null object, as the framework hands it to Read.
func dataSourceRead(t *testing.T, ds datasource.DataSource, cfg any) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	schemaResp := datasource.SchemaResponse{}
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	require.False(t, schemaResp.Schema.ValidateImplementation(ctx).HasError())

	nullObject := tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)
	st := tfsdk.State{Schema: schemaResp.Schema, Raw: nullObject}
	require.False(t, st.Set(ctx, cfg).HasError())
	config := tfsdk.Config{Schema: schemaResp.Schema, Raw: st.Raw}

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: nullObject}}
	ds.Read(ctx, datasource.ReadRequest{Config: config}, resp)
	return resp
}

// dataSourceReadModel is dataSourceRead plus decoding of the state a
// successful Read produced into a model of the same type as the configuration.
func dataSourceReadModel[M any](t *testing.T, ds datasource.DataSource, cfg M) (*datasource.ReadResponse, M) {
	t.Helper()
	resp := dataSourceRead(t, ds, &cfg)
	var got M
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}
