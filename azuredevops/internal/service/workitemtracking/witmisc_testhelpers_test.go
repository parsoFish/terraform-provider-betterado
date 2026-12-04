//go:build all || workitemtracking

package workitemtracking

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	witMiscTestProjectID = "22222222-2222-2222-2222-222222222222"
	witMiscTestTeamID    = "33333333-3333-3333-3333-333333333333"
	witMiscTestObjectID  = "11111111-1111-1111-1111-111111111111"
)

// witMiscTestClient builds an aggregated client around a work item tracking mock.
func witMiscTestClient(t *testing.T) (*client.AggregatedClient, *azdosdkmocks.MockWorkitemtrackingClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockWorkitemtrackingClient(gomock.NewController(t))
	return &client.AggregatedClient{WorkItemTrackingClient: mock, Ctx: context.Background()}, mock
}

// witMiscTestShortPoll makes the wait for the service finish quickly and restores it.
func witMiscTestShortPoll(t *testing.T) {
	t.Helper()
	oldTimeout, oldInterval := witMiscPollTimeout, witMiscPollInterval
	witMiscPollTimeout, witMiscPollInterval = 60*time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() { witMiscPollTimeout, witMiscPollInterval = oldTimeout, oldInterval })
}

func witMiscTestNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("not found")}
}

func witMiscTestServerError() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("server error")}
}

// witMiscTestResourceSchema returns the schema of a resource.
func witMiscTestResourceSchema(t *testing.T, r resource.Resource) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "Schema() diagnostics: %v", resp.Diagnostics)
	return resp.Schema
}

// witMiscTestRaw encodes a model as the raw value of a state or plan of the schema.
func witMiscTestRaw(t *testing.T, sch resource.SchemaResponse, model any) tftypes.Value {
	t.Helper()
	state := tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), model).HasError())
	return state.Raw
}

// witMiscTestSchemaResponse wraps the schema of a resource for witMiscTestRaw.
func witMiscTestSchemaResponse(t *testing.T, r resource.Resource) resource.SchemaResponse {
	t.Helper()
	return resource.SchemaResponse{Schema: witMiscTestResourceSchema(t, r)}
}

// witMiscTestResourceCreate runs Create with the plan and returns the response.
func witMiscTestResourceCreate(t *testing.T, r resource.Resource, plan any) resource.CreateResponse {
	t.Helper()
	sch := witMiscTestSchemaResponse(t, r)
	resp := resource.CreateResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: sch.Schema, Raw: witMiscTestRaw(t, sch, plan)}}, &resp)
	return resp
}

// witMiscTestResourceUpdate runs Update from the state to the plan.
func witMiscTestResourceUpdate(t *testing.T, r resource.Resource, state, plan any) resource.UpdateResponse {
	t.Helper()
	sch := witMiscTestSchemaResponse(t, r)
	resp := resource.UpdateResponse{State: tfsdk.State{Schema: sch.Schema, Raw: witMiscTestRaw(t, sch, state)}}
	r.Update(context.Background(), resource.UpdateRequest{
		State: tfsdk.State{Schema: sch.Schema, Raw: witMiscTestRaw(t, sch, state)},
		Plan:  tfsdk.Plan{Schema: sch.Schema, Raw: witMiscTestRaw(t, sch, plan)},
	}, &resp)
	return resp
}

// witMiscTestResourceRead runs Read on the state.
func witMiscTestResourceRead(t *testing.T, r resource.Resource, state any) resource.ReadResponse {
	t.Helper()
	sch := witMiscTestSchemaResponse(t, r)
	resp := resource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: witMiscTestRaw(t, sch, state)}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: sch.Schema, Raw: witMiscTestRaw(t, sch, state)}}, &resp)
	return resp
}

// witMiscTestResourceDelete runs Delete on the state.
func witMiscTestResourceDelete(t *testing.T, r resource.Resource, state any) resource.DeleteResponse {
	t.Helper()
	sch := witMiscTestSchemaResponse(t, r)
	resp := resource.DeleteResponse{State: tfsdk.State{Schema: sch.Schema, Raw: witMiscTestRaw(t, sch, state)}}
	r.Delete(context.Background(), resource.DeleteRequest{State: tfsdk.State{Schema: sch.Schema, Raw: witMiscTestRaw(t, sch, state)}}, &resp)
	return resp
}

// witMiscTestDataSourceRead runs a data source Read for the config model and
// fills out with the resulting state.
func witMiscTestDataSourceRead(t *testing.T, d datasource.DataSource, config any, out any) datasource.ReadResponse {
	t.Helper()
	var schResp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schResp)
	require.False(t, schResp.Diagnostics.HasError(), "Schema() diagnostics: %v", schResp.Diagnostics)
	raw := tftypes.NewValue(schResp.Schema.Type().TerraformType(context.Background()), nil)
	cfgState := tfsdk.State{Schema: schResp.Schema, Raw: raw}
	require.False(t, cfgState.Set(context.Background(), config).HasError())

	resp := datasource.ReadResponse{State: tfsdk.State{Schema: schResp.Schema, Raw: raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: schResp.Schema, Raw: cfgState.Raw}}, &resp)
	if !resp.Diagnostics.HasError() && out != nil {
		require.False(t, resp.State.Get(context.Background(), out).HasError())
	}
	return resp
}
