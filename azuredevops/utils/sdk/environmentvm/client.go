// Package environmentvm is a minimal client for the virtual machine routes of
// a pipeline environment, which the vendored taskagent SDK has the models for
// (VirtualMachineGroup, VirtualMachineResource, VirtualMachine) but no client
// methods:
//
//	{project}/_apis/pipelines/environments/{environmentId}/providers/virtualmachinegroups[/{resourceId}[/virtualmachines]]
//	{project}/_apis/pipelines/environments/{environmentId}/providers/virtualmachines[/{resourceId}]
//	{project}/_apis/pipelines/environments/{environmentId}/providers/virtualmachines/pool
package environmentvm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
)

const (
	groupLocationID    = "173a6347-3ddc-4637-8020-cce67d48909f"
	groupVMsLocationID = "3a3b5cf7-b7f7-4593-b9f5-58f170145e8d"
	vmLocationID       = "20cb45c7-bd6c-401e-b7e0-a634beda2683"
	poolLocationID     = "d28f3dfe-5bb8-4b06-8420-0452882a4957"
	apiVersion         = "7.1-preview.1"

	groupResource = "virtualmachinegroups"
)

// Client reads and writes the virtual machine groups and virtual machine
// resources of a pipeline environment.
type Client interface {
	// CreateVirtualMachineGroup creates an empty virtual machine group.
	CreateVirtualMachineGroup(ctx context.Context, project string, environmentID int, name string) (*taskagent.VirtualMachineGroup, error)
	// GetVirtualMachineGroup returns one group; a missing group is an error for which IsNotFound is true.
	GetVirtualMachineGroup(ctx context.Context, project string, environmentID, groupID int) (*taskagent.VirtualMachineGroup, error)
	// DeleteVirtualMachineGroup deletes a group.
	DeleteVirtualMachineGroup(ctx context.Context, project string, environmentID, groupID int) error
	// ListGroupVirtualMachines returns the machines registered in a group.
	ListGroupVirtualMachines(ctx context.Context, project string, environmentID, groupID int) ([]taskagent.VirtualMachine, error)

	// CreateVirtualMachineResource registers a virtual machine resource in the environment.
	CreateVirtualMachineResource(ctx context.Context, project string, environmentID int, machine taskagent.VirtualMachineResource) (*taskagent.VirtualMachineResource, error)
	// ListVirtualMachineResources returns the machines registered in the environment.
	ListVirtualMachineResources(ctx context.Context, project string, environmentID int) ([]taskagent.VirtualMachineResource, error)
	// GetVirtualMachineResource returns one resource, found in the environment's machine list because the
	// service answers a single-machine GET with 501 Not Implemented. A missing one is an error for which
	// IsNotFound is true.
	GetVirtualMachineResource(ctx context.Context, project string, environmentID, resourceID int) (*taskagent.VirtualMachineResource, error)
	// UpdateVirtualMachineResourceTags replaces the tags of a resource. The service refuses an update that
	// does not name the machine, its environment and its agent, so all three are sent along unchanged.
	UpdateVirtualMachineResourceTags(ctx context.Context, project string, environmentID, resourceID int, name string, tags []string, agent taskagent.TaskAgent) (*taskagent.VirtualMachineResource, error)
	// DeleteVirtualMachineResource deletes a resource.
	DeleteVirtualMachineResource(ctx context.Context, project string, environmentID, resourceID int) error
	// GetVirtualMachinePool returns the agent pool that backs the environment's virtual machines.
	GetVirtualMachinePool(ctx context.Context, project string, environmentID int) (*taskagent.TaskAgentPoolReference, error)
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient builds a Client on the connection's base URL.
func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	return &ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl)}
}

func routeValues(project string, environmentID int) map[string]string {
	return map[string]string{
		"project":       project,
		"environmentId": strconv.Itoa(environmentID),
	}
}

func validate(project string, environmentID int) error {
	if project == "" {
		return &azuredevops.ArgumentNilError{ArgumentName: "project"}
	}
	if environmentID <= 0 {
		return fmt.Errorf("environment id must be positive, got %d", environmentID)
	}
	return nil
}

func validateResource(project string, environmentID, resourceID int) error {
	if err := validate(project, environmentID); err != nil {
		return err
	}
	if resourceID <= 0 {
		return fmt.Errorf("resource id must be positive, got %d", resourceID)
	}
	return nil
}

func (c *ClientImpl) send(ctx context.Context, method, location string, values map[string]string, payload interface{}, out interface{}) error {
	var body io.Reader
	contentType := ""
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("encoding request body: %w", err)
		}
		body = bytes.NewReader(raw)
		contentType = "application/json"
	}
	resp, err := c.Client.Send(ctx, method, uuid.MustParse(location), apiVersion, values, url.Values{}, body, contentType, "application/json", nil)
	if err != nil {
		return err
	}
	if out == nil {
		return resp.Body.Close()
	}
	if err := c.Client.UnmarshalBody(resp, out); err != nil {
		return fmt.Errorf("decoding response: %w", err)
	}
	return nil
}

func (c *ClientImpl) CreateVirtualMachineGroup(ctx context.Context, project string, environmentID int, name string) (*taskagent.VirtualMachineGroup, error) {
	if err := validate(project, environmentID); err != nil {
		return nil, err
	}
	if name == "" {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "name"}
	}
	values := routeValues(project, environmentID)
	values["resource"] = groupResource
	var group taskagent.VirtualMachineGroup
	if err := c.send(ctx, http.MethodPost, groupLocationID, values, taskagent.VirtualMachineGroupCreateParameters{Name: &name}, &group); err != nil {
		return nil, err
	}
	return &group, nil
}

func (c *ClientImpl) GetVirtualMachineGroup(ctx context.Context, project string, environmentID, groupID int) (*taskagent.VirtualMachineGroup, error) {
	if err := validateResource(project, environmentID, groupID); err != nil {
		return nil, err
	}
	values := routeValues(project, environmentID)
	values["resource"] = groupResource
	values["resourceId"] = strconv.Itoa(groupID)
	var group taskagent.VirtualMachineGroup
	if err := c.send(ctx, http.MethodGet, groupLocationID, values, nil, &group); err != nil {
		return nil, err
	}
	return &group, nil
}

func (c *ClientImpl) DeleteVirtualMachineGroup(ctx context.Context, project string, environmentID, groupID int) error {
	if err := validateResource(project, environmentID, groupID); err != nil {
		return err
	}
	values := routeValues(project, environmentID)
	values["resource"] = groupResource
	values["resourceId"] = strconv.Itoa(groupID)
	return c.send(ctx, http.MethodDelete, groupLocationID, values, nil, nil)
}

func (c *ClientImpl) ListGroupVirtualMachines(ctx context.Context, project string, environmentID, groupID int) ([]taskagent.VirtualMachine, error) {
	if err := validateResource(project, environmentID, groupID); err != nil {
		return nil, err
	}
	values := routeValues(project, environmentID)
	values["resource"] = "virtualmachines"
	values["resourceId"] = strconv.Itoa(groupID)
	resp, err := c.Client.Send(ctx, http.MethodGet, uuid.MustParse(groupVMsLocationID), apiVersion, values, url.Values{}, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var machines []taskagent.VirtualMachine
	if err := c.Client.UnmarshalCollectionBody(resp, &machines); err != nil {
		return nil, fmt.Errorf("decoding virtual machines: %w", err)
	}
	return machines, nil
}

func (c *ClientImpl) CreateVirtualMachineResource(ctx context.Context, project string, environmentID int, machine taskagent.VirtualMachineResource) (*taskagent.VirtualMachineResource, error) {
	if err := validate(project, environmentID); err != nil {
		return nil, err
	}
	var created taskagent.VirtualMachineResource
	params := taskagent.VirtualMachineResourceCreateParameters{VirtualMachineResource: &machine}
	if err := c.send(ctx, http.MethodPost, vmLocationID, routeValues(project, environmentID), params, &created); err != nil {
		return nil, err
	}
	return &created, nil
}

func (c *ClientImpl) ListVirtualMachineResources(ctx context.Context, project string, environmentID int) ([]taskagent.VirtualMachineResource, error) {
	if err := validate(project, environmentID); err != nil {
		return nil, err
	}
	resp, err := c.Client.Send(ctx, http.MethodGet, uuid.MustParse(vmLocationID), apiVersion, routeValues(project, environmentID), url.Values{}, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var machines []taskagent.VirtualMachineResource
	if err := c.Client.UnmarshalCollectionBody(resp, &machines); err != nil {
		return nil, fmt.Errorf("decoding virtual machine resources: %w", err)
	}
	return machines, nil
}

func (c *ClientImpl) GetVirtualMachineResource(ctx context.Context, project string, environmentID, resourceID int) (*taskagent.VirtualMachineResource, error) {
	if err := validateResource(project, environmentID, resourceID); err != nil {
		return nil, err
	}
	machines, err := c.ListVirtualMachineResources(ctx, project, environmentID)
	if err != nil {
		return nil, err
	}
	for i := range machines {
		if machines[i].Id != nil && *machines[i].Id == resourceID {
			return &machines[i], nil
		}
	}
	return nil, fmt.Errorf("virtual machine resource %d in environment %d: %w", resourceID, environmentID, ErrResourceNotFound)
}

func (c *ClientImpl) UpdateVirtualMachineResourceTags(ctx context.Context, project string, environmentID, resourceID int, name string, tags []string, agent taskagent.TaskAgent) (*taskagent.VirtualMachineResource, error) {
	if err := validateResource(project, environmentID, resourceID); err != nil {
		return nil, err
	}
	if tags == nil {
		tags = []string{}
	}
	values := routeValues(project, environmentID)
	values["resourceId"] = strconv.Itoa(resourceID)
	id := resourceID
	var updated taskagent.VirtualMachineResource
	if err := c.send(ctx, http.MethodPatch, vmLocationID, values, taskagent.VirtualMachineResource{
		Id: &id, Name: &name, Tags: &tags, Agent: &agent,
		EnvironmentReference: &taskagent.EnvironmentReference{Id: &environmentID},
	}, &updated); err != nil {
		return nil, err
	}
	return &updated, nil
}

func (c *ClientImpl) DeleteVirtualMachineResource(ctx context.Context, project string, environmentID, resourceID int) error {
	if err := validateResource(project, environmentID, resourceID); err != nil {
		return err
	}
	values := routeValues(project, environmentID)
	values["resourceId"] = strconv.Itoa(resourceID)
	return c.send(ctx, http.MethodDelete, vmLocationID, values, nil, nil)
}

func (c *ClientImpl) GetVirtualMachinePool(ctx context.Context, project string, environmentID int) (*taskagent.TaskAgentPoolReference, error) {
	if err := validate(project, environmentID); err != nil {
		return nil, err
	}
	var pool taskagent.TaskAgentPoolReference
	if err := c.send(ctx, http.MethodGet, poolLocationID, routeValues(project, environmentID), nil, &pool); err != nil {
		return nil, err
	}
	return &pool, nil
}

// ErrResourceNotFound is wrapped by the error of a machine that is not in the environment's list.
var ErrResourceNotFound = errors.New("not found")

// The service answers a missing environment, group or machine with HTTP 500
// and one of these type keys rather than 404.
const (
	typeKeyEnvironmentNotFound         = "EnvironmentNotFoundException"
	typeKeyEnvironmentResourceNotFound = "EnvironmentResourceNotFoundException"
	typeKeyEnvironmentPoolNotFound     = "EnvironmentPoolNotFoundException"
)

// wrapped returns the SDK's wrapped service error, which it returns by value
// or by pointer depending on whether the body was empty.
func wrapped(err error) *azuredevops.WrappedError {
	var byPointer *azuredevops.WrappedError
	if errors.As(err, &byPointer) && byPointer != nil {
		return byPointer
	}
	var byValue azuredevops.WrappedError
	if errors.As(err, &byValue) {
		return &byValue
	}
	return nil
}

func hasTypeKey(err error, keys ...string) bool {
	w := wrapped(err)
	if w == nil || w.TypeKey == nil {
		return false
	}
	for _, key := range keys {
		if *w.TypeKey == key {
			return true
		}
	}
	return false
}

// IsNotFound reports whether err says the environment, group or machine does
// not exist: a 404, or the service's 500 with a not-found type key.
func IsNotFound(err error) bool {
	if errors.Is(err, ErrResourceNotFound) {
		return true
	}
	if w := wrapped(err); w != nil && w.StatusCode != nil && *w.StatusCode == http.StatusNotFound {
		return true
	}
	return hasTypeKey(err, typeKeyEnvironmentNotFound, typeKeyEnvironmentResourceNotFound)
}

// IsPoolNotConfigured reports whether err says the environment has no virtual
// machine pool yet, which the service creates with the first machine.
func IsPoolNotConfigured(err error) bool {
	return hasTypeKey(err, typeKeyEnvironmentPoolNotFound)
}
