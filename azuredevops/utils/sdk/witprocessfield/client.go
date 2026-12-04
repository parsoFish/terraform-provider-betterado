// Package witprocessfield is a small client for the process-level field
// catalogue (GET _apis/work/processes/{processId}/fields). The vendored
// workitemtrackingprocess SDK has a FieldModel type but no method for the
// route.
package witprocessfield

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
)

// processFieldsLocationID is the resource location of the process field
// catalogue (area "processes", resource "fields"). The route is preview-only:
// api-version 7.1 and 7.0 answer 404.
const processFieldsLocationID = "7a0e7a1a-0b34-4ae0-9744-0aaffb7d0ed1"

const processFieldsAPIVersion = "7.1-preview.1"

// ErrFieldNotFound is wrapped by GetProcessField when the process has no field
// with the requested reference name.
var ErrFieldNotFound = errors.New("process field not found")

type Client interface {
	// ListProcessFields returns every field of a process (system and custom).
	ListProcessFields(ctx context.Context, args *ListProcessFieldsArgs) (*[]workitemtrackingprocess.FieldModel, error)
	// GetProcessField returns one field of a process by reference name. The
	// service has no per-field route (the {field} segment is ignored and the
	// whole catalogue comes back), so the catalogue is listed and matched on
	// the reference name, case-insensitively.
	GetProcessField(ctx context.Context, args *GetProcessFieldArgs) (*workitemtrackingprocess.FieldModel, error)
}

type ClientImpl struct {
	Client azuredevops.Client
}

func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	client := connection.GetClientByUrl(connection.BaseUrl)
	return &ClientImpl{Client: *client}
}

// Arguments for the ListProcessFields function.
type ListProcessFieldsArgs struct {
	// (required) The ID of the process.
	ProcessId *uuid.UUID
}

// Arguments for the GetProcessField function.
type GetProcessFieldArgs struct {
	// (required) The ID of the process.
	ProcessId *uuid.UUID
	// (required) The reference name of the field, e.g. System.Title.
	FieldRefName *string
}

func (client *ClientImpl) ListProcessFields(ctx context.Context, args *ListProcessFieldsArgs) (*[]workitemtrackingprocess.FieldModel, error) {
	if args == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	if args.ProcessId == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.ProcessId"}
	}
	routeValues := map[string]string{"processId": args.ProcessId.String()}

	locationID, err := uuid.Parse(processFieldsLocationID)
	if err != nil {
		return nil, fmt.Errorf("parsing process fields location id: %w", err)
	}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, processFieldsAPIVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue []workitemtrackingprocess.FieldModel
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}

func (client *ClientImpl) GetProcessField(ctx context.Context, args *GetProcessFieldArgs) (*workitemtrackingprocess.FieldModel, error) {
	if args == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	if args.ProcessId == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.ProcessId"}
	}
	if args.FieldRefName == nil || *args.FieldRefName == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.FieldRefName"}
	}

	fields, err := client.ListProcessFields(ctx, &ListProcessFieldsArgs{ProcessId: args.ProcessId})
	if err != nil {
		return nil, err
	}
	if fields != nil {
		for i := range *fields {
			field := (*fields)[i]
			if field.Id != nil && strings.EqualFold(*field.Id, *args.FieldRefName) {
				return &field, nil
			}
		}
	}
	return nil, fmt.Errorf("%w: process_id=%s reference_name=%s", ErrFieldNotFound, args.ProcessId, *args.FieldRefName)
}
