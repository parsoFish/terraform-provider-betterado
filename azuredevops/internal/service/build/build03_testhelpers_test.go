//go:build all || build

package build

import (
	"context"
	"net/http"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// build03Env is a mocked build client wired into an aggregated client.
type build03Env struct {
	mock   *azdosdkmocks.MockBuildClient
	client *client.AggregatedClient
}

func build03NewEnv(t *testing.T) build03Env {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockBuildClient(ctrl)
	return build03Env{mock: mock, client: &client.AggregatedClient{BuildClient: mock, Ctx: context.Background()}}
}

// build03Err builds the error the SDK returns for a failed call.
func build03Err(status int, typeKey, message string) error {
	return azuredevops.WrappedError{StatusCode: &status, TypeKey: &typeKey, Message: &message}
}

func build03NotFound() error { return build03Err(http.StatusNotFound, "NotFound", "not found") }

// build03ResourceSchema returns the schema of a resource.
func build03ResourceSchema(t *testing.T, r resource.Resource) rschema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

// build03DataSourceSchema returns the schema of a data source.
func build03DataSourceSchema(t *testing.T, d datasource.DataSource) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

// build03State builds a state holding model.
func build03State(t *testing.T, s rschema.Schema, model any) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), model).HasError())
	return st
}

// build03EmptyState is a state with no resource in it.
func build03EmptyState(s rschema.Schema) tfsdk.State {
	return tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
}

// build03Plan builds a plan holding model.
func build03Plan(t *testing.T, s rschema.Schema, model any) tfsdk.Plan {
	t.Helper()
	return tfsdk.Plan{Schema: s, Raw: build03State(t, s, model).Raw}
}

// build03DataSourceConfig builds a data source config holding model.
func build03DataSourceConfig(t *testing.T, s dsschema.Schema, model any) tfsdk.Config {
	t.Helper()
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), model).HasError())
	return tfsdk.Config{Schema: s, Raw: st.Raw}
}

// build03InitPrivate gives a response the private state the framework would hand a resource.
// The type is internal to the framework, so it is built by reflection.
func build03InitPrivate(response any) {
	field := reflect.ValueOf(response).Elem().FieldByName("Private")
	field.Set(reflect.New(field.Type().Elem()))
}
