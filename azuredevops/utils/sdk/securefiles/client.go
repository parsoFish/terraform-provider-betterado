// Package securefiles is a small client for the secure files route
// ({project}/_apis/distributedtask/securefiles). The vendored taskagent client
// carries the SecureFile model but none of the upload, update or delete calls.
package securefiles

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
)

const (
	apiVersion           = "7.1-preview.1"
	octetStreamMediaType = "application/octet-stream"
	jsonMediaType        = "application/json"
)

// locationID is the resource location of the securefiles route.
var locationID = uuid.MustParse("adcfd8bc-b184-43ba-bd84-7c8c6a2ff421")

// Client is the secure files API.
type Client interface {
	UploadSecureFile(ctx context.Context, args *UploadSecureFileArgs) (*taskagent.SecureFile, error)
	GetSecureFile(ctx context.Context, args *GetSecureFileArgs) (*taskagent.SecureFile, error)
	GetSecureFilesByName(ctx context.Context, args *GetSecureFilesByNameArgs) (*[]taskagent.SecureFile, error)
	UpdateSecureFile(ctx context.Context, args *UpdateSecureFileArgs) (*taskagent.SecureFile, error)
	DeleteSecureFile(ctx context.Context, args *DeleteSecureFileArgs) error
}

// ClientImpl talks to the service.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient returns a Client for the connection's organisation.
func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	client := connection.GetClientByUrl(connection.BaseUrl)
	return &ClientImpl{Client: *client}
}

// UploadSecureFileArgs are the arguments of UploadSecureFile.
type UploadSecureFileArgs struct {
	Project            *string
	Name               *string
	Content            []byte
	AuthorizePipelines *bool
}

// UploadSecureFile stores the content as a new secure file and returns it.
func (client *ClientImpl) UploadSecureFile(ctx context.Context, args *UploadSecureFileArgs) (*taskagent.SecureFile, error) {
	if args == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	if args.Project == nil || *args.Project == "" {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Project"}
	}
	if args.Name == nil || *args.Name == "" {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Name"}
	}
	routeValues := map[string]string{"project": *args.Project}
	queryParams := url.Values{"name": {*args.Name}}
	if args.AuthorizePipelines != nil {
		queryParams.Set("authorizePipelines", strconv.FormatBool(*args.AuthorizePipelines))
	}
	resp, err := client.Client.Send(ctx, http.MethodPost, locationID, apiVersion, routeValues, queryParams,
		bytes.NewReader(args.Content), octetStreamMediaType, jsonMediaType, nil)
	if err != nil {
		return nil, err
	}
	var out taskagent.SecureFile
	if err := client.Client.UnmarshalBody(resp, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetSecureFileArgs are the arguments of GetSecureFile.
type GetSecureFileArgs struct {
	Project      *string
	SecureFileID *uuid.UUID
}

// GetSecureFile returns one secure file by id. A missing file is a 404 error.
func (client *ClientImpl) GetSecureFile(ctx context.Context, args *GetSecureFileArgs) (*taskagent.SecureFile, error) {
	if args == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	if args.Project == nil || *args.Project == "" {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Project"}
	}
	if args.SecureFileID == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.SecureFileID"}
	}
	routeValues := map[string]string{"project": *args.Project, "secureFileId": args.SecureFileID.String()}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, apiVersion, routeValues, url.Values{}, nil, "", jsonMediaType, nil)
	if err != nil {
		return nil, err
	}
	var out taskagent.SecureFile
	if err := client.Client.UnmarshalBody(resp, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetSecureFilesByNameArgs are the arguments of GetSecureFilesByName.
type GetSecureFilesByNameArgs struct {
	Project *string
	Name    *string
}

// GetSecureFilesByName returns the secure files whose name is exactly Name
// (the service treats the name as a pattern, so the result is filtered).
func (client *ClientImpl) GetSecureFilesByName(ctx context.Context, args *GetSecureFilesByNameArgs) (*[]taskagent.SecureFile, error) {
	if args == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	if args.Project == nil || *args.Project == "" {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Project"}
	}
	if args.Name == nil || *args.Name == "" {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Name"}
	}
	routeValues := map[string]string{"project": *args.Project}
	queryParams := url.Values{"name": {*args.Name}}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, apiVersion, routeValues, queryParams, nil, "", jsonMediaType, nil)
	if err != nil {
		return nil, err
	}
	var all []taskagent.SecureFile
	if err := client.Client.UnmarshalCollectionBody(resp, &all); err != nil {
		return nil, err
	}
	exact := make([]taskagent.SecureFile, 0, len(all))
	for _, f := range all {
		if f.Name != nil && strings.EqualFold(*f.Name, *args.Name) {
			exact = append(exact, f)
		}
	}
	return &exact, nil
}

// UpdateSecureFileArgs are the arguments of UpdateSecureFile.
type UpdateSecureFileArgs struct {
	Project      *string
	SecureFileID *uuid.UUID
	SecureFile   *taskagent.SecureFile
}

// UpdateSecureFile changes the name and properties of a secure file.
func (client *ClientImpl) UpdateSecureFile(ctx context.Context, args *UpdateSecureFileArgs) (*taskagent.SecureFile, error) {
	if args == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	if args.Project == nil || *args.Project == "" {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Project"}
	}
	if args.SecureFileID == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.SecureFileID"}
	}
	if args.SecureFile == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.SecureFile"}
	}
	body, err := json.Marshal(args.SecureFile)
	if err != nil {
		return nil, fmt.Errorf("encoding secure file: %w", err)
	}
	routeValues := map[string]string{"project": *args.Project, "secureFileId": args.SecureFileID.String()}
	resp, err := client.Client.Send(ctx, http.MethodPatch, locationID, apiVersion, routeValues, url.Values{},
		bytes.NewReader(body), jsonMediaType, jsonMediaType, nil)
	if err != nil {
		return nil, err
	}
	var out taskagent.SecureFile
	if err := client.Client.UnmarshalBody(resp, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteSecureFileArgs are the arguments of DeleteSecureFile.
type DeleteSecureFileArgs struct {
	Project      *string
	SecureFileID *uuid.UUID
}

// DeleteSecureFile removes a secure file.
func (client *ClientImpl) DeleteSecureFile(ctx context.Context, args *DeleteSecureFileArgs) error {
	if args == nil {
		return &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	if args.Project == nil || *args.Project == "" {
		return &azuredevops.ArgumentNilError{ArgumentName: "args.Project"}
	}
	if args.SecureFileID == nil {
		return &azuredevops.ArgumentNilError{ArgumentName: "args.SecureFileID"}
	}
	routeValues := map[string]string{"project": *args.Project, "secureFileId": args.SecureFileID.String()}
	resp, err := client.Client.Send(ctx, http.MethodDelete, locationID, apiVersion, routeValues, url.Values{}, nil, "", jsonMediaType, nil)
	if err != nil {
		return err
	}
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	return nil
}
