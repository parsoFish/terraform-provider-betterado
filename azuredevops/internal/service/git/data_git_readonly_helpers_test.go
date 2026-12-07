//go:build all || git

package git

import (
	"context"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	gitReadOnlyTestProject = "11111111-1111-1111-1111-111111111111"
	gitReadOnlyTestRepo    = "22222222-2222-2222-2222-222222222222"
)

// gitReadOnlyTestStatus is the error the SDK returns for an HTTP status.
func gitReadOnlyTestStatus(code int) error {
	return azuredevops.WrappedError{StatusCode: &code}
}

var gitReadOnlyTestServerError = gitReadOnlyTestStatus(http.StatusInternalServerError)

// gitReadOnlyTestMock is a git client mock for a test.
func gitReadOnlyTestMock(t *testing.T) *azdosdkmocks.MockGitClient {
	t.Helper()
	return azdosdkmocks.NewMockGitClient(gomock.NewController(t))
}

// gitReadOnlyTestRead runs the Read of a data source against the mock with the given configuration model
// and returns the response and the state model it set.
func gitReadOnlyTestRead[M any](t *testing.T, ds datasource.DataSource, gitMock *azdosdkmocks.MockGitClient, cfg M) (*datasource.ReadResponse, M) {
	t.Helper()
	ctx := context.Background()

	var cfgResp datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(ctx, datasource.ConfigureRequest{
		ProviderData: &client.AggregatedClient{GitReposClient: gitMock, Ctx: ctx},
	}, &cfgResp)
	require.False(t, cfgResp.Diagnostics.HasError(), "%v", cfgResp.Diagnostics)

	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	require.False(t, schemaResp.Schema.ValidateImplementation(ctx).HasError())
	s := schemaResp.Schema

	empty := tftypes.NewValue(s.Type().TerraformType(ctx), nil)
	cfgState := tfsdk.State{Schema: s, Raw: empty}
	require.False(t, cfgState.Set(ctx, &cfg).HasError())

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: empty}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: cfgState.Raw}}, resp)

	var got M
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(ctx, &got).HasError())
	}
	return resp, got
}

// gitReadOnlyTestValidate runs the config validators of a data source over a configuration model.
func gitReadOnlyTestValidate[M any](t *testing.T, ds datasource.DataSourceWithConfigValidators, cfg M) bool {
	t.Helper()
	ctx := context.Background()
	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	s := schemaResp.Schema
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	require.False(t, st.Set(ctx, &cfg).HasError())

	failed := false
	for _, v := range ds.ConfigValidators(ctx) {
		resp := &datasource.ValidateConfigResponse{}
		v.ValidateDataSource(ctx, datasource.ValidateConfigRequest{Config: tfsdk.Config{Schema: s, Raw: st.Raw}}, resp)
		failed = failed || resp.Diagnostics.HasError()
	}
	return failed
}
