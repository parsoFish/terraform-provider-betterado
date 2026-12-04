//go:build all || taskagent_org_extras

package taskagent

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentorgextras"
	"github.com/stretchr/testify/require"
)

// orgExtrasFake is a function-field fake of taskagentorgextras.Client: a test
// sets only the methods it expects to be called; any other call fails the test.
type orgExtrasFake struct {
	t *testing.T

	resourceLimits  func(ctx context.Context) ([]taskagentorgextras.ResourceLimit, error)
	getHubLicense   func(ctx context.Context, hub string) (*taskagent.TaskHubLicenseDetails, error)
	putHubLicense   func(ctx context.Context, hub string, d taskagent.TaskHubLicenseDetails) (*taskagent.TaskHubLicenseDetails, error)
	listTasks       func(ctx context.Context, id uuid.UUID) ([]taskagent.TaskDefinition, error)
	getTask         func(ctx context.Context, id uuid.UUID, version string) (*taskagent.TaskDefinition, error)
	uploadTask      func(ctx context.Context, id uuid.UUID, pkg []byte, overwrite bool) (*taskagent.TaskDefinition, error)
	deleteTask      func(ctx context.Context, id uuid.UUID, version string) error
	queryTaskGroups func(ctx context.Context, project string, q taskagentorgextras.TaskGroupQuery) ([]taskagent.TaskGroup, error)
	maintenanceDefs func(ctx context.Context, poolID int) ([]taskagent.TaskAgentPoolMaintenanceDefinition, error)
}

var _ taskagentorgextras.Client = (*orgExtrasFake)(nil)

func (f *orgExtrasFake) unexpected(name string) {
	f.t.Helper()
	f.t.Fatalf("unexpected call to %s", name)
}

func (f *orgExtrasFake) GetResourceLimits(ctx context.Context) ([]taskagentorgextras.ResourceLimit, error) {
	if f.resourceLimits == nil {
		f.unexpected("GetResourceLimits")
	}
	return f.resourceLimits(ctx)
}

func (f *orgExtrasFake) GetHubLicense(ctx context.Context, hub string) (*taskagent.TaskHubLicenseDetails, error) {
	if f.getHubLicense == nil {
		f.unexpected("GetHubLicense")
	}
	return f.getHubLicense(ctx, hub)
}

func (f *orgExtrasFake) UpdateHubLicense(ctx context.Context, hub string, d taskagent.TaskHubLicenseDetails) (*taskagent.TaskHubLicenseDetails, error) {
	if f.putHubLicense == nil {
		f.unexpected("UpdateHubLicense")
	}
	return f.putHubLicense(ctx, hub, d)
}

func (f *orgExtrasFake) ListTaskDefinitions(ctx context.Context, id uuid.UUID) ([]taskagent.TaskDefinition, error) {
	if f.listTasks == nil {
		f.unexpected("ListTaskDefinitions")
	}
	return f.listTasks(ctx, id)
}

func (f *orgExtrasFake) GetTaskDefinition(ctx context.Context, id uuid.UUID, version string) (*taskagent.TaskDefinition, error) {
	if f.getTask == nil {
		f.unexpected("GetTaskDefinition")
	}
	return f.getTask(ctx, id, version)
}

func (f *orgExtrasFake) UploadTaskDefinition(ctx context.Context, id uuid.UUID, pkg []byte, overwrite bool) (*taskagent.TaskDefinition, error) {
	if f.uploadTask == nil {
		f.unexpected("UploadTaskDefinition")
	}
	return f.uploadTask(ctx, id, pkg, overwrite)
}

func (f *orgExtrasFake) DeleteTaskDefinition(ctx context.Context, id uuid.UUID, version string) error {
	if f.deleteTask == nil {
		f.unexpected("DeleteTaskDefinition")
	}
	return f.deleteTask(ctx, id, version)
}

func (f *orgExtrasFake) QueryTaskGroups(ctx context.Context, project string, q taskagentorgextras.TaskGroupQuery) ([]taskagent.TaskGroup, error) {
	if f.queryTaskGroups == nil {
		f.unexpected("QueryTaskGroups")
	}
	return f.queryTaskGroups(ctx, project, q)
}

func (f *orgExtrasFake) GetMaintenanceDefinitions(ctx context.Context, poolID int) ([]taskagent.TaskAgentPoolMaintenanceDefinition, error) {
	if f.maintenanceDefs == nil {
		f.unexpected("GetMaintenanceDefinitions")
	}
	return f.maintenanceDefs(ctx, poolID)
}

// orgExtrasAggregated wraps the fake in the aggregated client the services take.
func orgExtrasAggregated(f *orgExtrasFake) *client.AggregatedClient {
	return &client.AggregatedClient{TaskAgentOrgExtrasClient: f, Ctx: context.Background()}
}

// orgExtrasReadDataSource runs a data source's Read for the given config model
// and decodes the resulting state into a new model of the same type.
func orgExtrasReadDataSource[M any](t *testing.T, ds datasource.DataSource, cfg M) (*datasource.ReadResponse, M) {
	t.Helper()
	ctx := context.Background()
	schemaResp := datasource.SchemaResponse{}
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)

	st := tfsdk.State{Schema: schemaResp.Schema}
	require.False(t, st.Set(ctx, cfg).HasError())
	config := tfsdk.Config{Schema: schemaResp.Schema, Raw: st.Raw}

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	ds.Read(ctx, datasource.ReadRequest{Config: config}, resp)
	var got M
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(ctx, &got).HasError())
	}
	return resp, got
}

// orgExtrasResourceSchema returns the schema of a resource.
func orgExtrasResourceSchema(t *testing.T, r resource.Resource) rschema.Schema {
	t.Helper()
	resp := resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

// orgExtrasRawOf encodes a model as the raw value of the resource's schema.
func orgExtrasRawOf[M any](t *testing.T, s rschema.Schema, model M) tftypes.Value {
	t.Helper()
	st := tfsdk.State{Schema: s}
	require.False(t, st.Set(context.Background(), model).HasError())
	return st.Raw
}

// orgExtrasCreate runs Create with the plan and decodes the resulting state.
func orgExtrasCreate[M any](t *testing.T, r resource.Resource, plan M) (*resource.CreateResponse, M) {
	t.Helper()
	ctx := context.Background()
	s := orgExtrasResourceSchema(t, r)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: orgExtrasRawOf(t, s, plan)}}, resp)
	var got M
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(ctx, &got).HasError())
	}
	return resp, got
}

// orgExtrasUpdate runs Update with the plan over the prior state.
func orgExtrasUpdate[M any](t *testing.T, r resource.Resource, prior, plan M) (*resource.UpdateResponse, M) {
	t.Helper()
	ctx := context.Background()
	s := orgExtrasResourceSchema(t, r)
	priorRaw := orgExtrasRawOf(t, s, prior)
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: priorRaw}}
	r.Update(ctx, resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: orgExtrasRawOf(t, s, plan)},
		State: tfsdk.State{Schema: s, Raw: priorRaw},
	}, resp)
	var got M
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(ctx, &got).HasError())
	}
	return resp, got
}

// orgExtrasRead runs Read over the prior state; removed reports that the
// resource was dropped from the state.
func orgExtrasRead[M any](t *testing.T, r resource.Resource, prior M) (resp *resource.ReadResponse, got M, removed bool) {
	t.Helper()
	ctx := context.Background()
	s := orgExtrasResourceSchema(t, r)
	priorRaw := orgExtrasRawOf(t, s, prior)
	resp = &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: priorRaw}}
	r.Read(ctx, resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: priorRaw}}, resp)
	if resp.Diagnostics.HasError() {
		return resp, got, false
	}
	if resp.State.Raw.IsNull() {
		return resp, got, true
	}
	require.False(t, resp.State.Get(ctx, &got).HasError())
	return resp, got, false
}

// orgExtrasDelete runs Delete over the prior state.
func orgExtrasDelete[M any](t *testing.T, r resource.Resource, prior M) *resource.DeleteResponse {
	t.Helper()
	ctx := context.Background()
	s := orgExtrasResourceSchema(t, r)
	resp := &resource.DeleteResponse{State: tfsdk.State{Schema: s, Raw: orgExtrasRawOf(t, s, prior)}}
	r.Delete(ctx, resource.DeleteRequest{State: tfsdk.State{Schema: s, Raw: orgExtrasRawOf(t, s, prior)}}, resp)
	return resp
}
