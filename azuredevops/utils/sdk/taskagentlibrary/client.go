// Package taskagentlibrary holds the Library and task catalogue reads the pinned
// Azure DevOps SDK does not expose: the secure file list, the task definition
// list, the task group revision history and a variable group list that follows the
// service's continuation token.
package taskagentlibrary

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
)

const (
	secureFilesLocationID      = "adcfd8bc-b184-43ba-bd84-7c8c6a2ff421"
	taskDefinitionsLocationID  = "60aac929-f0cd-4bc8-9ce4-6b30e8f1b1bd"
	taskGroupRevisionsLocation = "100cc92a-b255-47fa-9ab3-e44a2985a3ac"
	variableGroupsLocationID   = "f5b09dd5-9d54-45a1-8b5a-1c8287d634cc"

	secureFilesAPIVersion     = "7.1-preview.1"
	taskDefinitionsAPIVersion = "7.1"
	taskGroupRevisionsAPI     = "7.1-preview.1"
	variableGroupsAPIVersion  = "7.1-preview.2"

	continuationTokenHeader     = "X-Ms-Continuationtoken"
	maxVariableGroupPages       = 1000
	variableGroupsDefaultPageSz = 100
)

// Client reads what the pinned SDK cannot.
type Client interface {
	// ListSecureFiles lists the secure files of a project. Download tickets are never requested.
	ListSecureFiles(ctx context.Context, args *ListSecureFilesArgs) (*[]taskagent.SecureFile, error)
	// ListTaskDefinitions lists the task definitions of the organisation.
	ListTaskDefinitions(ctx context.Context, args *ListTaskDefinitionsArgs) (*[]taskagent.TaskDefinition, error)
	// ListTaskGroupRevisions lists the revision history of one task group.
	ListTaskGroupRevisions(ctx context.Context, args *ListTaskGroupRevisionsArgs) (*[]taskagent.TaskGroupRevision, error)
	// ListVariableGroups lists the variable groups of a project, following the continuation token to the end.
	ListVariableGroups(ctx context.Context, args *ListVariableGroupsArgs) (*[]taskagent.VariableGroup, error)
}

// ClientImpl talks to the organisation endpoint.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient returns a Client for the connection's organisation.
func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	client := connection.GetClientByUrl(connection.BaseUrl)
	return &ClientImpl{Client: *client}
}

// ListSecureFilesArgs are the arguments of ListSecureFiles.
type ListSecureFilesArgs struct {
	// Project is the project id or name (required).
	Project *string
	// ActionFilter keeps the files the caller may manage or use (optional).
	ActionFilter *taskagent.SecureFileActionFilter
}

// ListSecureFiles implements Client.
func (client *ClientImpl) ListSecureFiles(ctx context.Context, args *ListSecureFilesArgs) (*[]taskagent.SecureFile, error) {
	if args == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	if args.Project == nil || *args.Project == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Project"}
	}
	routeValues := map[string]string{"project": *args.Project}
	queryParams := url.Values{}
	queryParams.Add("includeDownloadTickets", "false")
	if args.ActionFilter != nil {
		queryParams.Add("actionFilter", string(*args.ActionFilter))
	}
	resp, err := client.Client.Send(ctx, http.MethodGet, uuid.MustParse(secureFilesLocationID), secureFilesAPIVersion, routeValues, queryParams, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var responseValue []taskagent.SecureFile
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}

// ListTaskDefinitionsArgs are the arguments of ListTaskDefinitions.
type ListTaskDefinitionsArgs struct {
	// Visibility keeps the definitions visible in any of the given hubs, plus those that declare no
	// visibility and so show everywhere (optional).
	Visibility *[]string
	// ScopeLocal restricts the list to the definitions local to the organisation (optional).
	ScopeLocal *bool
}

// ListTaskDefinitions implements Client.
func (client *ClientImpl) ListTaskDefinitions(ctx context.Context, args *ListTaskDefinitionsArgs) (*[]taskagent.TaskDefinition, error) {
	if args == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	queryParams := url.Values{}
	if args.Visibility != nil {
		// One parameter per hub: the service reads a comma-joined value as a single hub name that
		// matches nothing but the tasks without a visibility.
		for _, hub := range *args.Visibility {
			queryParams.Add("visibility", hub)
		}
	}
	if args.ScopeLocal != nil {
		queryParams.Add("scopeLocal", strconv.FormatBool(*args.ScopeLocal))
	}
	resp, err := client.Client.Send(ctx, http.MethodGet, uuid.MustParse(taskDefinitionsLocationID), taskDefinitionsAPIVersion, nil, queryParams, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var responseValue []taskagent.TaskDefinition
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}

// ListTaskGroupRevisionsArgs are the arguments of ListTaskGroupRevisions.
type ListTaskGroupRevisionsArgs struct {
	// Project is the project id or name (required).
	Project *string
	// TaskGroupID is the task group (required).
	TaskGroupID *uuid.UUID
}

// ListTaskGroupRevisions implements Client.
func (client *ClientImpl) ListTaskGroupRevisions(ctx context.Context, args *ListTaskGroupRevisionsArgs) (*[]taskagent.TaskGroupRevision, error) {
	if args == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	if args.Project == nil || *args.Project == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Project"}
	}
	if args.TaskGroupID == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.TaskGroupID"}
	}
	routeValues := map[string]string{
		"project":     *args.Project,
		"taskGroupId": args.TaskGroupID.String(),
	}
	resp, err := client.Client.Send(ctx, http.MethodGet, uuid.MustParse(taskGroupRevisionsLocation), taskGroupRevisionsAPI, routeValues, url.Values{}, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var responseValue []taskagent.TaskGroupRevision
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}

// ListVariableGroupsArgs are the arguments of ListVariableGroups.
type ListVariableGroupsArgs struct {
	// Project is the project id or name (required).
	Project *string
	// GroupName filters on the group name; the service accepts a trailing or leading wildcard (optional).
	GroupName *string
	// ActionFilter keeps the groups the caller may manage or use (optional).
	ActionFilter *taskagent.VariableGroupActionFilter
	// QueryOrder is the sort order of the service; it defaults to id descending (optional).
	QueryOrder *taskagent.VariableGroupQueryOrder
	// PageSize is the number of groups asked for per request (optional, default 100).
	PageSize *int
}

// ListVariableGroups implements Client. The SDK method drops the continuation token the service
// returns in a response header, so a project with more groups than one page would be cut short.
func (client *ClientImpl) ListVariableGroups(ctx context.Context, args *ListVariableGroupsArgs) (*[]taskagent.VariableGroup, error) {
	if args == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	if args.Project == nil || *args.Project == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Project"}
	}
	pageSize := variableGroupsDefaultPageSz
	if args.PageSize != nil && *args.PageSize > 0 {
		pageSize = *args.PageSize
	}
	routeValues := map[string]string{"project": *args.Project}

	all := []taskagent.VariableGroup{}
	seen := map[int]bool{}
	token := ""
	for page := 0; page < maxVariableGroupPages; page++ {
		queryParams := url.Values{}
		queryParams.Add("$top", strconv.Itoa(pageSize))
		if args.GroupName != nil && *args.GroupName != "" {
			queryParams.Add("groupName", *args.GroupName)
		}
		if args.ActionFilter != nil {
			queryParams.Add("actionFilter", string(*args.ActionFilter))
		}
		if args.QueryOrder != nil {
			queryParams.Add("queryOrder", string(*args.QueryOrder))
		}
		if token != "" {
			queryParams.Add("continuationToken", token)
		}
		resp, err := client.Client.Send(ctx, http.MethodGet, uuid.MustParse(variableGroupsLocationID), variableGroupsAPIVersion, routeValues, queryParams, nil, "", "application/json", nil)
		if err != nil {
			return nil, err
		}
		next := resp.Header.Get(continuationTokenHeader)
		var batch []taskagent.VariableGroup
		if err := client.Client.UnmarshalCollectionBody(resp, &batch); err != nil {
			return nil, err
		}
		added := 0
		for _, group := range batch {
			if group.Id == nil || seen[*group.Id] {
				continue
			}
			seen[*group.Id] = true
			all = append(all, group)
			added++
		}
		// An empty token ends the listing; so does a page that adds nothing new, which would
		// otherwise loop on a service that repeats its last page.
		if next == "" || next == token || added == 0 {
			return &all, nil
		}
		token = next
	}
	return nil, fmt.Errorf("the variable groups of project %s span more than %d pages", *args.Project, maxVariableGroupPages)
}
