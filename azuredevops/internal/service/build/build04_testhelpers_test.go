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
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/buildstagetimeline"
)

// build04Env is a mocked build client wired into an aggregated client.
type build04Env struct {
	mock   *azdosdkmocks.MockBuildClient
	client *client.AggregatedClient
}

func build04NewEnv(t *testing.T) build04Env {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockBuildClient(ctrl)
	return build04Env{mock: mock, client: &client.AggregatedClient{BuildClient: mock, Ctx: context.Background()}}
}

// build04Err builds the error the SDK returns for a failed call.
func build04Err(status int, typeKey, message string) error {
	return azuredevops.WrappedError{StatusCode: &status, TypeKey: &typeKey, Message: &message}
}

func build04NotFound() error { return build04Err(http.StatusNotFound, "NotFound", "not found") }

// build04ResourceSchema returns the schema of a resource.
func build04ResourceSchema(t *testing.T, r resource.Resource) rschema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

// build04DataSourceSchema returns the schema of a data source.
func build04DataSourceSchema(t *testing.T, d datasource.DataSource) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

// build04State builds a state holding model.
func build04State(t *testing.T, s rschema.Schema, model any) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), model).HasError())
	return st
}

// build04EmptyState is a state with no resource in it.
func build04EmptyState(s rschema.Schema) tfsdk.State {
	return tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
}

// build04Plan builds a plan holding model.
func build04Plan(t *testing.T, s rschema.Schema, model any) tfsdk.Plan {
	t.Helper()
	return tfsdk.Plan{Schema: s, Raw: build04State(t, s, model).Raw}
}

// build04DataSourceConfig builds a data source config holding model.
func build04DataSourceConfig(t *testing.T, s dsschema.Schema, model any) tfsdk.Config {
	t.Helper()
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), model).HasError())
	return tfsdk.Config{Schema: s, Raw: st.Raw}
}

// build04InitPrivate gives a response the private state the framework would hand a resource.
// The type is internal to the framework, so it is built by reflection.
func build04InitPrivate(response any) {
	field := reflect.ValueOf(response).Elem().FieldByName("Private")
	field.Set(reflect.New(field.Type().Elem()))
}

// build04DataSourceRead runs a data source's Read against cfg and returns the response.
func build04DataSourceRead(t *testing.T, d datasource.DataSource, cfg any) *datasource.ReadResponse {
	t.Helper()
	s := build04DataSourceSchema(t, d)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: build04DataSourceConfig(t, s, cfg)}, resp)
	return resp
}

// build04ObjectOptions lets an object with unknown or null parts be read into a model.
var build04ObjectOptions = basetypes.ObjectAsOptions{UnhandledNullAsEmpty: true, UnhandledUnknownAsEmpty: true}

// build04StageTimelineFake is a stage timeline client that records its arguments.
type build04StageTimelineFake struct {
	got      buildstagetimeline.GetStageTimelineArgs
	calls    int
	timeline *build.Timeline
	err      error
}

func (f *build04StageTimelineFake) GetStageTimeline(_ context.Context, args buildstagetimeline.GetStageTimelineArgs) (*build.Timeline, error) {
	f.calls++
	f.got = args
	return f.timeline, f.err
}
