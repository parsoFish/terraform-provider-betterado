// Package gitextras holds the Git REST routes the vendored Azure DevOps SDK has no client method for.
package gitextras

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

const (
	// limitedRefCriteriaAPIVersion is the only version the route is served at.
	limitedRefCriteriaAPIVersion = "7.2-preview.1"
	// limitedRefCriteriaLocationID is the resource location of
	// {project}/_apis/git/repositories/{repositoryId}/limitedRefCriteria.
	limitedRefCriteriaLocationID = "f1d5d07a-6b89-4384-bef6-446461e31a39"
)

// Client is the Git client for routes without an SDK method.
type Client interface {
	// GetLimitedRefCriteria returns the ref visibility settings of a repository.
	GetLimitedRefCriteria(ctx context.Context, args GetLimitedRefCriteriaArgs) (*LimitedRefCriteria, error)
	// SetLimitedRefCriteria replaces the ref visibility settings of a repository and returns what the service stored.
	SetLimitedRefCriteria(ctx context.Context, args SetLimitedRefCriteriaArgs) (*LimitedRefCriteria, error)
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient returns a Client talking to the organisation the connection points at.
func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	client := connection.GetClientByUrl(connection.BaseUrl)
	return &ClientImpl{Client: *client}
}

// GetLimitedRefCriteriaArgs are the arguments of GetLimitedRefCriteria.
type GetLimitedRefCriteriaArgs struct {
	// Project is optional: the repository id alone addresses the repository.
	Project      *string
	RepositoryID *string
}

// SetLimitedRefCriteriaArgs are the arguments of SetLimitedRefCriteria.
type SetLimitedRefCriteriaArgs struct {
	Project      *string
	RepositoryID *string
	Criteria     *LimitedRefCriteria
}

func limitedRefCriteriaRoute(project, repositoryID *string) (map[string]string, error) {
	if repositoryID == nil || *repositoryID == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.RepositoryID"}
	}
	routeValues := map[string]string{"repositoryId": *repositoryID}
	if project != nil && *project != "" {
		routeValues["project"] = *project
	}
	return routeValues, nil
}

// GetLimitedRefCriteria implements Client.
func (c *ClientImpl) GetLimitedRefCriteria(ctx context.Context, args GetLimitedRefCriteriaArgs) (*LimitedRefCriteria, error) {
	routeValues, err := limitedRefCriteriaRoute(args.Project, args.RepositoryID)
	if err != nil {
		return nil, err
	}
	locationID := uuid.MustParse(limitedRefCriteriaLocationID)
	resp, err := c.Client.Send(ctx, http.MethodGet, locationID, limitedRefCriteriaAPIVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var out LimitedRefCriteria
	if err := c.Client.UnmarshalBody(resp, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetLimitedRefCriteria implements Client. The route takes PUT; the service sorts both lists, appends a
// trailing slash to every namespace and rejects a duplicated exact match.
func (c *ClientImpl) SetLimitedRefCriteria(ctx context.Context, args SetLimitedRefCriteriaArgs) (*LimitedRefCriteria, error) {
	if args.Criteria == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Criteria"}
	}
	routeValues, err := limitedRefCriteriaRoute(args.Project, args.RepositoryID)
	if err != nil {
		return nil, err
	}
	// The service answers a body with a missing list as "no entries"; send both lists explicitly.
	body := LimitedRefCriteria{
		RefExactMatches: nonNilStrings(args.Criteria.RefExactMatches),
		RefNamespaces:   nonNilStrings(args.Criteria.RefNamespaces),
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	locationID := uuid.MustParse(limitedRefCriteriaLocationID)
	resp, err := c.Client.Send(ctx, http.MethodPut, locationID, limitedRefCriteriaAPIVersion, routeValues, nil, bytes.NewReader(payload), "application/json", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var out LimitedRefCriteria
	if err := c.Client.UnmarshalBody(resp, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}
