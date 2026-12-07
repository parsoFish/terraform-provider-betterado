// Package releaseinstancereads holds the read-only release routes the vendored
// azure-devops-go-api release package has models for but no client method: the
// agent artifact definitions of a release and the history of an approval step.
// It lives outside "internal" because azdosdkmocks depends on it.
package releaseinstancereads

import (
	"context"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
)

const (
	agentArtifactsLocationID  = "f2571c27-bf50-4938-b396-32d109ddef26"
	approvalHistoryLocationID = "250c7158-852e-4130-a00f-a0cce9b72d05"

	agentArtifactsAPIVersion  = "7.1-preview.1"
	approvalHistoryAPIVersion = "7.1-preview.3"
)

// Client is the set of read-only release routes served by this package.
type Client interface {
	// GetAgentArtifactDefinitions returns the agent artifact definitions of a release.
	GetAgentArtifactDefinitions(context.Context, GetAgentArtifactDefinitionsArgs) (*[]release.AgentArtifactDefinition, error)
	// GetApprovalHistory returns the approval record of an approval step with its history.
	GetApprovalHistory(context.Context, GetApprovalHistoryArgs) (*release.ReleaseApproval, error)
}

// ClientImpl talks to the release (vsrm) host.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient resolves the release host and returns a Client.
func NewClient(ctx context.Context, connection *azuredevops.Connection) (Client, error) {
	client, err := connection.GetClientByResourceAreaId(ctx, release.ResourceAreaId)
	if err != nil {
		return nil, err
	}
	return &ClientImpl{Client: *client}, nil
}

// GetAgentArtifactDefinitionsArgs are the arguments of GetAgentArtifactDefinitions.
type GetAgentArtifactDefinitionsArgs struct {
	// (required) Project ID or project name
	Project *string
	// (required) Id of the release.
	ReleaseId *int
}

// GetApprovalHistoryArgs are the arguments of GetApprovalHistory.
type GetApprovalHistoryArgs struct {
	// (required) Project ID or project name
	Project *string
	// (required) Id of the approval step.
	ApprovalStepId *int
}

func (client *ClientImpl) GetAgentArtifactDefinitions(ctx context.Context, args GetAgentArtifactDefinitionsArgs) (*[]release.AgentArtifactDefinition, error) {
	routeValues := make(map[string]string)
	if args.Project == nil || *args.Project == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Project"}
	}
	routeValues["project"] = *args.Project
	if args.ReleaseId == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.ReleaseId"}
	}
	routeValues["releaseId"] = strconv.Itoa(*args.ReleaseId)

	locationID, err := uuid.Parse(agentArtifactsLocationID)
	if err != nil {
		return nil, err
	}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, agentArtifactsAPIVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var out []release.AgentArtifactDefinition
	err = client.Client.UnmarshalCollectionBody(resp, &out)
	return &out, err
}

func (client *ClientImpl) GetApprovalHistory(ctx context.Context, args GetApprovalHistoryArgs) (*release.ReleaseApproval, error) {
	routeValues := make(map[string]string)
	if args.Project == nil || *args.Project == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Project"}
	}
	routeValues["project"] = *args.Project
	if args.ApprovalStepId == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.ApprovalStepId"}
	}
	routeValues["approvalStepId"] = strconv.Itoa(*args.ApprovalStepId)

	locationID, err := uuid.Parse(approvalHistoryLocationID)
	if err != nil {
		return nil, err
	}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, approvalHistoryAPIVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var out release.ReleaseApproval
	err = client.Client.UnmarshalBody(resp, &out)
	return &out, err
}
