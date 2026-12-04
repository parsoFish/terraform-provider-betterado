//go:build all || identity

package identity

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
)

const (
	identity09ContainerID = "5d6e7f80-9102-4a3b-8c4d-5e6f70819203"
	identity09MemberID    = "7b1c2d3e-4f50-4a61-8b72-0c9d8e7f6a51"
)

func identity09Client(mock *azdosdkmocks.MockIdentityClient) *client.AggregatedClient {
	return &client.AggregatedClient{IdentityClient: mock, Ctx: context.Background()}
}

func identity09DataSourceSchema(t *testing.T, ds datasource.DataSource) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

// identity09ReadDataSource runs Read of ds against a config built from model
// and returns the response and the resulting state.
func identity09ReadDataSource(t *testing.T, ds datasource.DataSource, model any) (*datasource.ReadResponse, tfsdk.State) {
	t.Helper()
	s := identity09DataSourceSchema(t, ds)
	empty := tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
	cfgState := tfsdk.State{Schema: s, Raw: empty}
	require.False(t, cfgState.Set(context.Background(), model).HasError())
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: empty}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: cfgState.Raw}}, resp)
	return resp, resp.State
}

// identity09WrappedError builds an SDK error carrying an HTTP status.
func identity09WrappedError(status int, message string) error {
	return azuredevops.WrappedError{StatusCode: &status, Message: &message}
}

// identity09Validate runs the validators of a string attribute on value.
func identity09Validate(t *testing.T, validators []validator.String, value string) bool {
	t.Helper()
	for _, v := range validators {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
		if resp.Diagnostics.HasError() {
			return false
		}
	}
	return true
}

func identity09TypeName(t *testing.T, ds datasource.DataSource) string {
	t.Helper()
	var resp datasource.MetadataResponse
	ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	return resp.TypeName
}
