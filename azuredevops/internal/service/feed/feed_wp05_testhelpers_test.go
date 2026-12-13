//go:build all || feed

package feed

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/require"
)

// feedWP05Schema returns the schema of a resource and its terraform type.
func feedWP05Schema(t *testing.T, r resource.Resource) (resource.SchemaResponse, tftypes.Type) {
	t.Helper()
	ctx := context.Background()
	resp := resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "schema: %v", resp.Diagnostics)
	return resp, resp.Schema.Type().TerraformType(ctx)
}

// feedWP05Raw encodes a model as the raw terraform value of the resource schema.
func feedWP05Raw(t *testing.T, r resource.Resource, model any) tftypes.Value {
	t.Helper()
	s, typ := feedWP05Schema(t, r)
	st := tfsdk.State{Schema: s.Schema, Raw: tftypes.NewValue(typ, nil)}
	require.False(t, st.Set(context.Background(), model).HasError())
	return st.Raw
}

// feedWP05NullState is an empty state of the resource schema, as Create receives.
func feedWP05NullState(t *testing.T, r resource.Resource) tfsdk.State {
	t.Helper()
	s, typ := feedWP05Schema(t, r)
	return tfsdk.State{Schema: s.Schema, Raw: tftypes.NewValue(typ, nil)}
}

// feedWP05State wraps a model as a state.
func feedWP05State(t *testing.T, r resource.Resource, model any) tfsdk.State {
	t.Helper()
	s, _ := feedWP05Schema(t, r)
	return tfsdk.State{Schema: s.Schema, Raw: feedWP05Raw(t, r, model)}
}

// feedWP05Plan wraps a model as a plan.
func feedWP05Plan(t *testing.T, r resource.Resource, model any) tfsdk.Plan {
	t.Helper()
	s, _ := feedWP05Schema(t, r)
	return tfsdk.Plan{Schema: s.Schema, Raw: feedWP05Raw(t, r, model)}
}

// feedWP05Create runs Create for a planned model and returns the response.
func feedWP05Create(t *testing.T, r resource.Resource, plan any) *resource.CreateResponse {
	t.Helper()
	resp := &resource.CreateResponse{State: feedWP05NullState(t, r)}
	feedAdoptionInitPrivate(t, resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: feedWP05Plan(t, r, plan)}, resp)
	return resp
}

// feedWP05Update runs Update for a planned model on a prior state.
func feedWP05Update(t *testing.T, r resource.Resource, plan, state any) *resource.UpdateResponse {
	t.Helper()
	resp := &resource.UpdateResponse{State: feedWP05State(t, r, state)}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  feedWP05Plan(t, r, plan),
		State: feedWP05State(t, r, state),
	}, resp)
	return resp
}

// feedWP05Read runs Read for a state.
func feedWP05Read(t *testing.T, r resource.Resource, state any) *resource.ReadResponse {
	t.Helper()
	resp := &resource.ReadResponse{State: feedWP05State(t, r, state)}
	r.Read(context.Background(), resource.ReadRequest{State: feedWP05State(t, r, state)}, resp)
	return resp
}

// feedWP05Delete runs Delete for a state.
func feedWP05Delete(t *testing.T, r resource.Resource, state any) *resource.DeleteResponse {
	t.Helper()
	resp := &resource.DeleteResponse{State: feedWP05State(t, r, state)}
	r.Delete(context.Background(), resource.DeleteRequest{State: feedWP05State(t, r, state)}, resp)
	return resp
}

// feedWP05Import runs ImportState for an id and returns the response.
func feedWP05Import(t *testing.T, r resource.ResourceWithImportState, id string) *resource.ImportStateResponse {
	t.Helper()
	resp := &resource.ImportStateResponse{State: feedWP05NullState(t, r)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
	return resp
}

// feedWP05ReadDataSource runs Read of a data source whose config holds the given model.
func feedWP05ReadDataSource(t *testing.T, ds datasource.DataSource, cfg any) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	sResp := &datasource.SchemaResponse{}
	ds.Schema(ctx, datasource.SchemaRequest{}, sResp)
	require.False(t, sResp.Diagnostics.HasError(), "schema: %v", sResp.Diagnostics)
	typ := sResp.Schema.Type().TerraformType(ctx)
	cfgState := tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}
	require.False(t, cfgState.Set(ctx, cfg).HasError())
	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: cfgState.Raw}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	ds.Read(ctx, req, resp)
	return resp
}

// feedWP05NotFound is the error the SDK returns for a 404.
func feedWP05NotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("not found")}
}
