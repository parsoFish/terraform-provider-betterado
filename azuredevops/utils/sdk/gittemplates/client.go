// Package gittemplates is a minimal client for the Git template catalogue route
// (GET {project}/_apis/git/templates), which the vendored git SDK has no method for.
package gittemplates

import (
	"context"
	"net/http"
	"net/url"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
)

const (
	locationID = "f88d498e-52c3-422a-a5f2-994f4265a25b"
	apiVersion = "7.1-preview.1"
)

// Client reads the catalogue of gitignore and readme templates.
type Client interface {
	// GetTemplates returns every template the project can use to initialise a repository.
	GetTemplates(ctx context.Context, args GetTemplatesArgs) (*[]git.GitTemplate, error)
}

// GetTemplatesArgs are the arguments of GetTemplates.
type GetTemplatesArgs struct {
	// (required) Project ID or project name.
	Project *string
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient builds a Client on the connection's base URL.
func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	return &ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl)}
}

// GetTemplates lists the template catalogue of a project.
func (c *ClientImpl) GetTemplates(ctx context.Context, args GetTemplatesArgs) (*[]git.GitTemplate, error) {
	if args.Project == nil || *args.Project == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Project"}
	}
	routeValues := map[string]string{"project": *args.Project}
	loc := uuid.MustParse(locationID)
	resp, err := c.Client.Send(ctx, http.MethodGet, loc, apiVersion, routeValues, url.Values{}, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var templates []git.GitTemplate
	err = c.Client.UnmarshalCollectionBody(resp, &templates)
	return &templates, err
}
