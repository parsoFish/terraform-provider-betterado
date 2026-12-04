// Package pipelinestemplates reads the recommended pipeline templates of a repository
// (GET {project}/_apis/pipelines/Templates/recommendedtemplates). The Azure DevOps Go SDK has no
// method for this route, and the service publishes no response model for it, so each template is
// kept as the raw JSON object the service returned together with the few fields every template
// is expected to carry.
package pipelinestemplates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

// recommendedTemplatesLocationID is the resource location of Templates/recommendedtemplates.
var recommendedTemplatesLocationID = uuid.MustParse("63ea8f13-b563-4be7-bc31-3a96eda27220")

// recommendedTemplatesAPIVersion is the API version the route is released at.
const recommendedTemplatesAPIVersion = "7.1-preview.1"

// ErrNotServed is wrapped by the error GetRecommendedTemplates returns when the service answers with a
// page that is not JSON (an HTML "404 - Page not found" is what some organisations answer for this
// route although the resource-location document lists it), so a caller can tell "this organisation does
// not serve the route" from a failed request.
var ErrNotServed = errors.New("the service answered with a page that is not JSON; the route is probably not served for this organisation")

// Client reads the recommended templates of a repository.
type Client interface {
	GetRecommendedTemplates(ctx context.Context, args GetRecommendedTemplatesArgs) (*[]RecommendedTemplate, error)
}

// ClientImpl is the Client that talks to the organisation.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient returns a Client for the organisation of the connection.
func NewClient(connection *azuredevops.Connection) Client {
	return &ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl)}
}

// GetRecommendedTemplatesArgs are the parameters of GetRecommendedTemplates.
type GetRecommendedTemplatesArgs struct {
	// (required) Project ID or project name
	Project *string
	// (optional) The type of the repository such as GitHub, TfsGit (Azure Repos), Bitbucket.
	RepositoryType *string
	// (optional) The vendor-specific identifier or the name of the repository.
	RepositoryID *string
	// (optional) The repository branch.
	Branch *string
	// (optional) The service connection to query; omitted for providers that need none (TfsGit).
	ServiceConnectionID *uuid.UUID
}

// RecommendedTemplate is one recommended template. ID, Name and Description are read from the
// object when it carries them as strings; JSON is the complete object as the service sent it.
type RecommendedTemplate struct {
	ID          *string
	Name        *string
	Description *string
	JSON        string
}

// GetRecommendedTemplates returns the templates the service recommends for the repository.
func (c *ClientImpl) GetRecommendedTemplates(ctx context.Context, args GetRecommendedTemplatesArgs) (*[]RecommendedTemplate, error) {
	if args.Project == nil || *args.Project == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Project"}
	}
	routeValues := map[string]string{"project": *args.Project}

	queryParams := url.Values{}
	if args.RepositoryType != nil {
		queryParams.Add("repositoryType", *args.RepositoryType)
	}
	if args.RepositoryID != nil {
		queryParams.Add("repositoryId", *args.RepositoryID)
	}
	if args.Branch != nil {
		queryParams.Add("branch", *args.Branch)
	}
	if args.ServiceConnectionID != nil {
		queryParams.Add("serviceConnectionId", args.ServiceConnectionID.String())
	}

	resp, err := c.Client.Send(ctx, http.MethodGet, recommendedTemplatesLocationID, recommendedTemplatesAPIVersion, routeValues, queryParams, nil, "", "application/json", nil)
	if err != nil {
		// The SDK reads an HTML error page as JSON, which fails with a syntax error.
		var syntaxErr *json.SyntaxError
		if errors.As(err, &syntaxErr) {
			return nil, fmt.Errorf("%w: %v", ErrNotServed, err)
		}
		return nil, err
	}

	var raw []json.RawMessage
	if err := c.Client.UnmarshalCollectionBody(resp, &raw); err != nil {
		return nil, err
	}
	templates := make([]RecommendedTemplate, 0, len(raw))
	for i, element := range raw {
		template, err := parseRecommendedTemplate(element)
		if err != nil {
			return nil, fmt.Errorf("recommended template %d: %w", i, err)
		}
		templates = append(templates, template)
	}
	return &templates, nil
}

// parseRecommendedTemplate reads the well-known string fields of one element and keeps the element whole.
func parseRecommendedTemplate(element json.RawMessage) (RecommendedTemplate, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(element, &fields); err != nil {
		return RecommendedTemplate{}, fmt.Errorf("not a JSON object: %w", err)
	}
	return RecommendedTemplate{
		ID:          recommendedTemplateString(fields, "id"),
		Name:        recommendedTemplateString(fields, "name"),
		Description: recommendedTemplateString(fields, "description"),
		JSON:        string(element),
	}, nil
}

// recommendedTemplateString returns the field when it is present as a JSON string, otherwise nil.
func recommendedTemplateString(fields map[string]json.RawMessage, key string) *string {
	value, ok := fields[key]
	if !ok {
		return nil
	}
	var s *string // a JSON null decodes to nil
	if err := json.Unmarshal(value, &s); err != nil {
		return nil
	}
	return s
}
