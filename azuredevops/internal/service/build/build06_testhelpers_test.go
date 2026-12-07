//go:build all || build

package build

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// build06Env is a mocked build client wired into an aggregated client.
type build06Env struct {
	mock   *azdosdkmocks.MockBuildClient
	client *client.AggregatedClient
}

func build06NewEnv(t *testing.T) build06Env {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockBuildClient(ctrl)
	return build06Env{mock: mock, client: &client.AggregatedClient{BuildClient: mock, Ctx: context.Background()}}
}

func build06StringPtr(s string) *string { return &s }

// build06Read runs a data source's Read against the config model cfg. It returns the response and
// leaves reading the state into a model to the caller.
func build06Read(t *testing.T, d datasource.DataSource, cfg any) (*datasource.ReadResponse, dsschema.Schema) {
	t.Helper()
	var schemaResp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	s := schemaResp.Schema

	raw := tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
	cfgState := tfsdk.State{Schema: s, Raw: raw}
	require.False(t, cfgState.Set(context.Background(), cfg).HasError())

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: cfgState.Raw}}, resp)
	return resp, s
}
