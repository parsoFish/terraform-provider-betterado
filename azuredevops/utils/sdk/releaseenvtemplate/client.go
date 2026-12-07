// Package releaseenvtemplate is a small client for the release definition
// environment (stage) template routes of the release service. The vendored
// release SDK carries the ReleaseDefinitionEnvironmentTemplate model but none of
// its five operations.
package releaseenvtemplate

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
)

// locationID is the "environmenttemplates" route of the Release area:
// {project}/_apis/release/definitions/environmenttemplates.
var locationID = uuid.MustParse("6b03b696-824e-4479-8eb2-6644a51aba89")

// apiVersion is the released version of the route (7.1, resource version 4).
const apiVersion = "7.1-preview.4"

// Client reads and writes release definition environment templates.
type Client interface {
	// CreateTemplate creates a template (POST). The service has no operation that
	// changes one: a body that carries an existing id still creates a new template
	// with a new id, and a PUT is refused.
	CreateTemplate(ctx context.Context, args CreateTemplateArgs) (*release.ReleaseDefinitionEnvironmentTemplate, error)
	// GetTemplate returns one template, with its environment.
	GetTemplate(ctx context.Context, args GetTemplateArgs) (*release.ReleaseDefinitionEnvironmentTemplate, error)
	// ListTemplates returns every template of the project (built-in ones too).
	// The list does not carry each template's environment.
	ListTemplates(ctx context.Context, args ListTemplatesArgs) (*[]release.ReleaseDefinitionEnvironmentTemplate, error)
	// DeleteTemplate deletes a template.
	DeleteTemplate(ctx context.Context, args DeleteTemplateArgs) error
	// UndeleteTemplate restores a deleted template.
	UndeleteTemplate(ctx context.Context, args UndeleteTemplateArgs) (*release.ReleaseDefinitionEnvironmentTemplate, error)
}

// CreateTemplateArgs are the arguments of CreateTemplate.
type CreateTemplateArgs struct {
	// (required) Project ID or project name.
	Project *string
	// (required) The template to write.
	Template *release.ReleaseDefinitionEnvironmentTemplate
}

// GetTemplateArgs are the arguments of GetTemplate.
type GetTemplateArgs struct {
	// (required) Project ID or project name.
	Project *string
	// (required) Id of the template.
	TemplateID *uuid.UUID
}

// ListTemplatesArgs are the arguments of ListTemplates.
type ListTemplatesArgs struct {
	// (required) Project ID or project name.
	Project *string
	// (optional) Whether to list deleted templates.
	IsDeleted *bool
}

// DeleteTemplateArgs are the arguments of DeleteTemplate.
type DeleteTemplateArgs struct {
	// (required) Project ID or project name.
	Project *string
	// (required) Id of the template.
	TemplateID *uuid.UUID
}

// UndeleteTemplateArgs are the arguments of UndeleteTemplate.
type UndeleteTemplateArgs struct {
	// (required) Project ID or project name.
	Project *string
	// (required) Id of the template.
	TemplateID *uuid.UUID
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient binds a client to the host that serves the release resource area
// (vsrm.dev.azure.com on Azure DevOps Services).
func NewClient(ctx context.Context, connection *azuredevops.Connection) (Client, error) {
	releaseHost, err := connection.GetClientByResourceAreaId(ctx, release.ResourceAreaId)
	if err != nil {
		return nil, err
	}
	return &ClientImpl{Client: *releaseHost}, nil
}

func projectRoute(project *string) (map[string]string, error) {
	if project == nil || *project == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Project"}
	}
	return map[string]string{"project": *project}, nil
}

func templateIDQuery(id *uuid.UUID) (url.Values, error) {
	if id == nil || *id == uuid.Nil {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.TemplateID"}
	}
	return url.Values{"templateId": {id.String()}}, nil
}

// CreateTemplate implements Client.
func (c *ClientImpl) CreateTemplate(ctx context.Context, args CreateTemplateArgs) (*release.ReleaseDefinitionEnvironmentTemplate, error) {
	if args.Template == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Template"}
	}
	routeValues, err := projectRoute(args.Project)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(args.Template)
	if err != nil {
		return nil, err
	}
	resp, err := c.Client.Send(ctx, http.MethodPost, locationID, apiVersion, routeValues, nil, bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var out release.ReleaseDefinitionEnvironmentTemplate
	err = c.Client.UnmarshalBody(resp, &out)
	return &out, err
}

// GetTemplate implements Client.
func (c *ClientImpl) GetTemplate(ctx context.Context, args GetTemplateArgs) (*release.ReleaseDefinitionEnvironmentTemplate, error) {
	routeValues, err := projectRoute(args.Project)
	if err != nil {
		return nil, err
	}
	query, err := templateIDQuery(args.TemplateID)
	if err != nil {
		return nil, err
	}
	resp, err := c.Client.Send(ctx, http.MethodGet, locationID, apiVersion, routeValues, query, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var out release.ReleaseDefinitionEnvironmentTemplate
	err = c.Client.UnmarshalBody(resp, &out)
	return &out, err
}

// ListTemplates implements Client.
func (c *ClientImpl) ListTemplates(ctx context.Context, args ListTemplatesArgs) (*[]release.ReleaseDefinitionEnvironmentTemplate, error) {
	routeValues, err := projectRoute(args.Project)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	if args.IsDeleted != nil {
		query.Add("isDeleted", strconv.FormatBool(*args.IsDeleted))
	}
	resp, err := c.Client.Send(ctx, http.MethodGet, locationID, apiVersion, routeValues, query, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var out []release.ReleaseDefinitionEnvironmentTemplate
	err = c.Client.UnmarshalCollectionBody(resp, &out)
	return &out, err
}

// DeleteTemplate implements Client.
func (c *ClientImpl) DeleteTemplate(ctx context.Context, args DeleteTemplateArgs) error {
	routeValues, err := projectRoute(args.Project)
	if err != nil {
		return err
	}
	query, err := templateIDQuery(args.TemplateID)
	if err != nil {
		return err
	}
	_, err = c.Client.Send(ctx, http.MethodDelete, locationID, apiVersion, routeValues, query, nil, "", "application/json", nil)
	return err
}

// UndeleteTemplate implements Client.
func (c *ClientImpl) UndeleteTemplate(ctx context.Context, args UndeleteTemplateArgs) (*release.ReleaseDefinitionEnvironmentTemplate, error) {
	routeValues, err := projectRoute(args.Project)
	if err != nil {
		return nil, err
	}
	query, err := templateIDQuery(args.TemplateID)
	if err != nil {
		return nil, err
	}
	resp, err := c.Client.Send(ctx, http.MethodPatch, locationID, apiVersion, routeValues, query, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var out release.ReleaseDefinitionEnvironmentTemplate
	err = c.Client.UnmarshalBody(resp, &out)
	return &out, err
}
