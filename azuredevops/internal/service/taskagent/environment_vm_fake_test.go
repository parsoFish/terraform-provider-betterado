//go:build all || taskagent_environment_vm

package taskagent

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
)

// environmentVMFake is a hand-written environmentvm.Client: each method calls
// the function field when set and otherwise reports the call as unexpected.
type environmentVMFake struct {
	createGroup func(project string, environmentID int, name string) (*taskagent.VirtualMachineGroup, error)
	getGroup    func(project string, environmentID, groupID int) (*taskagent.VirtualMachineGroup, error)
	deleteGroup func(project string, environmentID, groupID int) error
	groupVMs    func(project string, environmentID, groupID int) ([]taskagent.VirtualMachine, error)

	createMachine func(project string, environmentID int, machine taskagent.VirtualMachineResource) (*taskagent.VirtualMachineResource, error)
	listMachines  func(project string, environmentID int) ([]taskagent.VirtualMachineResource, error)
	updateTags    func(project string, environmentID, resourceID int, name string, tags []string, agent taskagent.TaskAgent) (*taskagent.VirtualMachineResource, error)
	deleteMachine func(project string, environmentID, resourceID int) error
	pool          func(project string, environmentID int) (*taskagent.TaskAgentPoolReference, error)
}

var errEnvironmentVMUnexpected = errors.New("unexpected call to the environment VM client")

func (f *environmentVMFake) CreateVirtualMachineGroup(_ context.Context, project string, environmentID int, name string) (*taskagent.VirtualMachineGroup, error) {
	if f.createGroup == nil {
		return nil, errEnvironmentVMUnexpected
	}
	return f.createGroup(project, environmentID, name)
}

func (f *environmentVMFake) GetVirtualMachineGroup(_ context.Context, project string, environmentID, groupID int) (*taskagent.VirtualMachineGroup, error) {
	if f.getGroup == nil {
		return nil, errEnvironmentVMUnexpected
	}
	return f.getGroup(project, environmentID, groupID)
}

func (f *environmentVMFake) DeleteVirtualMachineGroup(_ context.Context, project string, environmentID, groupID int) error {
	if f.deleteGroup == nil {
		return errEnvironmentVMUnexpected
	}
	return f.deleteGroup(project, environmentID, groupID)
}

func (f *environmentVMFake) ListGroupVirtualMachines(_ context.Context, project string, environmentID, groupID int) ([]taskagent.VirtualMachine, error) {
	if f.groupVMs == nil {
		return nil, nil
	}
	return f.groupVMs(project, environmentID, groupID)
}

func (f *environmentVMFake) CreateVirtualMachineResource(_ context.Context, project string, environmentID int, machine taskagent.VirtualMachineResource) (*taskagent.VirtualMachineResource, error) {
	if f.createMachine == nil {
		return nil, errEnvironmentVMUnexpected
	}
	return f.createMachine(project, environmentID, machine)
}

func (f *environmentVMFake) ListVirtualMachineResources(_ context.Context, project string, environmentID int) ([]taskagent.VirtualMachineResource, error) {
	if f.listMachines == nil {
		return nil, errEnvironmentVMUnexpected
	}
	return f.listMachines(project, environmentID)
}

func (f *environmentVMFake) GetVirtualMachineResource(ctx context.Context, project string, environmentID, resourceID int) (*taskagent.VirtualMachineResource, error) {
	machines, err := f.ListVirtualMachineResources(ctx, project, environmentID)
	if err != nil {
		return nil, err
	}
	for i := range machines {
		if machines[i].Id != nil && *machines[i].Id == resourceID {
			return &machines[i], nil
		}
	}
	return nil, environmentVMNotFoundError()
}

func (f *environmentVMFake) UpdateVirtualMachineResourceTags(_ context.Context, project string, environmentID, resourceID int, name string, tags []string, agent taskagent.TaskAgent) (*taskagent.VirtualMachineResource, error) {
	if f.updateTags == nil {
		return nil, errEnvironmentVMUnexpected
	}
	return f.updateTags(project, environmentID, resourceID, name, tags, agent)
}

func (f *environmentVMFake) DeleteVirtualMachineResource(_ context.Context, project string, environmentID, resourceID int) error {
	if f.deleteMachine == nil {
		return errEnvironmentVMUnexpected
	}
	return f.deleteMachine(project, environmentID, resourceID)
}

func (f *environmentVMFake) GetVirtualMachinePool(_ context.Context, project string, environmentID int) (*taskagent.TaskAgentPoolReference, error) {
	if f.pool == nil {
		return nil, environmentVMPoolMissingError()
	}
	return f.pool(project, environmentID)
}

// environmentVMNotFoundError is what the service answers for a missing group.
func environmentVMNotFoundError() error {
	status, key := http.StatusInternalServerError, "EnvironmentResourceNotFoundException"
	return azuredevops.WrappedError{StatusCode: &status, TypeKey: &key}
}

// environmentVMPoolMissingError is what the service answers while an environment has no pool.
func environmentVMPoolMissingError() error {
	status, key := http.StatusInternalServerError, "EnvironmentPoolNotFoundException"
	return azuredevops.WrappedError{StatusCode: &status, TypeKey: &key}
}

func environmentVMAggregated(fake *environmentVMFake) *client.AggregatedClient {
	return &client.AggregatedClient{EnvironmentVMClient: fake, Ctx: context.Background()}
}

// environmentVMResourcePlan builds a tfsdk.Plan (or State) of the schema holding model.
func environmentVMResourceSchema(t *testing.T, r resource.Resource) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func environmentVMSchemaState(t *testing.T, r resource.Resource, model any) tfsdk.State {
	t.Helper()
	state := tfsdk.State{Schema: environmentVMResourceSchema(t, r).Schema}
	require.False(t, state.Set(context.Background(), model).HasError())
	return state
}

func environmentVMDataConfig(t *testing.T, d datasource.DataSource, model any) (tfsdk.Config, datasource.SchemaResponse) {
	t.Helper()
	var schemaResp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	state := tfsdk.State{Schema: schemaResp.Schema}
	require.False(t, state.Set(context.Background(), model).HasError())
	return tfsdk.Config{Schema: schemaResp.Schema, Raw: state.Raw}, schemaResp
}

var environmentVMFastSettle = struct{ interval, timeout time.Duration }{time.Millisecond, 2 * time.Second}

// azuredevopsEnvironmentGone is what the service answers for a deleted environment.
func azuredevopsEnvironmentGone() error {
	status, key := http.StatusInternalServerError, "EnvironmentNotFoundException"
	return azuredevops.WrappedError{StatusCode: &status, TypeKey: &key}
}
