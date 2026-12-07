//go:build all || build

package build

import (
	"context"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/buildrunextras"
)

// build05Env is a mocked build client wired into an aggregated client.
type build05Env struct {
	mock   *azdosdkmocks.MockBuildClient
	client *client.AggregatedClient
}

func build05NewEnv(t *testing.T) build05Env {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockBuildClient(ctrl)
	return build05Env{mock: mock, client: &client.AggregatedClient{BuildClient: mock, Ctx: context.Background()}}
}

// build05Err builds the error the SDK returns for a failed call.
func build05Err(status int, typeKey, message string) error {
	return azuredevops.WrappedError{StatusCode: &status, TypeKey: &typeKey, Message: &message}
}

func build05NotFound() error { return build05Err(http.StatusNotFound, "NotFound", "not found") }

// build05DataSourceRead runs a data source's Read against cfg and returns the response.
func build05DataSourceRead(t *testing.T, d datasource.DataSource, cfg any) *datasource.ReadResponse {
	t.Helper()
	var schemaResp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	s := schemaResp.Schema
	empty := tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
	st := tfsdk.State{Schema: s, Raw: empty}
	require.False(t, st.Set(context.Background(), cfg).HasError())
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: empty}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: st.Raw}}, resp)
	return resp
}

// build05Schema returns the schema of a data source.
func build05Schema(t *testing.T, d datasource.DataSource) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return resp.Schema
}

func build05Str(s string) *string { return &s }

func build05Int(i int) *int { return &i }

// build05ExtrasFake is a build-run-extras client that records its arguments.
type build05ExtrasFake struct {
	nodes        *[]build.InformationNode
	gotNodesArgs buildrunextras.GetInformationNodesArgs
	nodesErr     error
	analysis     string
	analysisErr  error
	result       string
	resultErr    error
	gotAnalysis  buildrunextras.GetPipelineAnalysisArgs
}

func (f *build05ExtrasFake) GetInformationNodes(_ context.Context, args buildrunextras.GetInformationNodesArgs) (*[]build.InformationNode, error) {
	f.gotNodesArgs = args
	return f.nodes, f.nodesErr
}

func (f *build05ExtrasFake) GetPipelineAnalysis(_ context.Context, args buildrunextras.GetPipelineAnalysisArgs) (string, error) {
	f.gotAnalysis = args
	return f.analysis, f.analysisErr
}

func (f *build05ExtrasFake) GetPipelineAnalysisResult(_ context.Context, _ buildrunextras.GetPipelineAnalysisArgs) (string, error) {
	return f.result, f.resultErr
}
