// Package witcoloricon is a small client for the three read-only bulk lookups
// of work item type colours, icons and state colours of a project. The
// vendored workitemtracking SDK has the models (WorkItemTypeColorAndIcon,
// WorkItemTypeColor, ProjectWorkItemStateColors) but no method for the routes.
//
// The routes answer HTTP 405 to GET: the lookup is a POST whose body is a JSON
// array of project names. The response is a collection of {key, value} pairs,
// one per requested project, except the state colours, which come as one
// ProjectWorkItemStateColors per project.
package witcoloricon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
)

// The routes are preview-only (released version 0.0).
const colorAPIVersion = "7.1-preview.1"

const (
	// area "wit", resource "workItemTypeColorAndIcon": _apis/wit/workItemTypeColorAndIcon
	colorAndIconLocationID = "f0f8dc62-3975-48ce-8051-f636b68b52e3"
	// area "wit", resource "workitemTypeColor": _apis/work/workitemTypeColor
	typeColorLocationID = "958fde80-115e-43fb-bd65-749c48057faf"
	// area "wit", resource "workitemStateColor": _apis/work/workitemStateColor
	stateColorLocationID = "0b83df8a-3496-4ddb-ba44-63634f4cda61"
)

// ErrProjectNotInResponse is wrapped when the service answers without an entry
// for the requested project.
var ErrProjectNotInResponse = errors.New("the service returned nothing for the project")

type Client interface {
	// GetWorkItemTypeColorAndIcons returns the colour and icon of every work item type of a project.
	GetWorkItemTypeColorAndIcons(ctx context.Context, args *ProjectArgs) (*[]workitemtracking.WorkItemTypeColorAndIcon, error)
	// GetWorkItemTypeColors returns the primary and secondary colour of every work item type of a project.
	GetWorkItemTypeColors(ctx context.Context, args *ProjectArgs) (*[]workitemtracking.WorkItemTypeColor, error)
	// GetWorkItemStateColors returns the state colours of every work item type of a project.
	GetWorkItemStateColors(ctx context.Context, args *ProjectArgs) (*workitemtracking.ProjectWorkItemStateColors, error)
}

type ClientImpl struct {
	Client azuredevops.Client
}

func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	client := connection.GetClientByUrl(connection.BaseUrl)
	return &ClientImpl{Client: *client}
}

// ProjectArgs names the project to look up.
type ProjectArgs struct {
	// (required) The project name. The routes do not accept a project ID.
	ProjectName *string
}

// keyedValues is the {key, value} pair the service uses for a dictionary.
type keyedValues[T any] struct {
	Key   string `json:"key"`
	Value []T    `json:"value"`
}

func (args *ProjectArgs) validate() error {
	if args == nil {
		return &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	if args.ProjectName == nil || strings.TrimSpace(*args.ProjectName) == "" {
		return &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.ProjectName"}
	}
	return nil
}

// post sends the project name list to a lookup route and unmarshals the
// collection answer into out.
func (client *ClientImpl) post(ctx context.Context, location, projectName string, out interface{}) error {
	locationID, err := uuid.Parse(location)
	if err != nil {
		return fmt.Errorf("parsing location id %q: %w", location, err)
	}
	body, err := json.Marshal([]string{projectName})
	if err != nil {
		return fmt.Errorf("encoding the project name list: %w", err)
	}
	resp, err := client.Client.Send(ctx, http.MethodPost, locationID, colorAPIVersion, nil, nil, bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		return err
	}
	return client.Client.UnmarshalCollectionBody(resp, out)
}

// pick returns the values of the entry whose key is the project name,
// ignoring case.
func pick[T any](entries []keyedValues[T], projectName string) (*[]T, error) {
	for _, entry := range entries {
		if strings.EqualFold(entry.Key, projectName) {
			values := entry.Value
			if values == nil {
				values = []T{}
			}
			return &values, nil
		}
	}
	return nil, fmt.Errorf("%w: project %q", ErrProjectNotInResponse, projectName)
}

func (client *ClientImpl) GetWorkItemTypeColorAndIcons(ctx context.Context, args *ProjectArgs) (*[]workitemtracking.WorkItemTypeColorAndIcon, error) {
	if err := args.validate(); err != nil {
		return nil, err
	}
	var entries []keyedValues[workitemtracking.WorkItemTypeColorAndIcon]
	if err := client.post(ctx, colorAndIconLocationID, *args.ProjectName, &entries); err != nil {
		return nil, err
	}
	return pick(entries, *args.ProjectName)
}

func (client *ClientImpl) GetWorkItemTypeColors(ctx context.Context, args *ProjectArgs) (*[]workitemtracking.WorkItemTypeColor, error) {
	if err := args.validate(); err != nil {
		return nil, err
	}
	var entries []keyedValues[workitemtracking.WorkItemTypeColor]
	if err := client.post(ctx, typeColorLocationID, *args.ProjectName, &entries); err != nil {
		return nil, err
	}
	return pick(entries, *args.ProjectName)
}

func (client *ClientImpl) GetWorkItemStateColors(ctx context.Context, args *ProjectArgs) (*workitemtracking.ProjectWorkItemStateColors, error) {
	if err := args.validate(); err != nil {
		return nil, err
	}
	var entries []workitemtracking.ProjectWorkItemStateColors
	if err := client.post(ctx, stateColorLocationID, *args.ProjectName, &entries); err != nil {
		return nil, err
	}
	for i := range entries {
		if entries[i].ProjectName != nil && strings.EqualFold(*entries[i].ProjectName, *args.ProjectName) {
			return &entries[i], nil
		}
	}
	return nil, fmt.Errorf("%w: project %q", ErrProjectNotInResponse, *args.ProjectName)
}
