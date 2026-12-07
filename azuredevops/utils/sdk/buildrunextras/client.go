// Package buildrunextras is a minimal client for two read routes of the build area that the
// vendored build SDK has no method for: the information nodes of a build
// (GET {project}/_apis/build/Builds/{buildId}/Details) and the pipeline failure analysis of a
// build (GET {project}/_apis/build/pipelineAnalyzer/{buildId} and
// {project}/_apis/build/pipelineAnalyzer/analysisresult/{buildId}, served at API version 7.2-preview
// only).
package buildrunextras

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
)

const (
	// informationNodesLocationID is the Details route (resource "Details" of the build area).
	informationNodesLocationID = "9f094d42-b41c-4920-95aa-597581a79821"
	informationNodesAPIVersion = "7.1"
	// pipelineAnalyzerLocationID is the failure analysis of one build.
	pipelineAnalyzerLocationID = "dd8b4d2a-9097-4aea-8ed7-9cc8246e6fbc"
	// pipelineAnalysisResultLocationID is the stored analysis result of one build.
	pipelineAnalysisResultLocationID = "f9d48c63-a193-4595-9b17-e4158558b2e4"
	pipelineAnalysisAPIVersion       = "7.2-preview.1"
)

// GetInformationNodesArgs are the arguments of GetInformationNodes.
type GetInformationNodesArgs struct {
	// (required) Project ID or project name.
	Project *string
	// (required) The ID of the build.
	BuildID *int
}

// GetPipelineAnalysisArgs are the arguments of GetPipelineAnalysis and GetPipelineAnalysisResult.
type GetPipelineAnalysisArgs struct {
	// (required) Project ID or project name.
	Project *string
	// (required) The ID of the build.
	BuildID *int
}

// Client reads the information nodes and the failure analysis of one build.
type Client interface {
	GetInformationNodes(ctx context.Context, args GetInformationNodesArgs) (*[]build.InformationNode, error)
	// GetPipelineAnalysis returns the body of the pipeline analyzer route as the service sent it.
	GetPipelineAnalysis(ctx context.Context, args GetPipelineAnalysisArgs) (string, error)
	// GetPipelineAnalysisResult returns the body of the analysis result route as the service sent it.
	GetPipelineAnalysisResult(ctx context.Context, args GetPipelineAnalysisArgs) (string, error)
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient builds a Client on the connection's base URL.
func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	return &ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl)}
}

func routeValues(project *string, buildID *int) (map[string]string, error) {
	if project == nil || *project == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Project"}
	}
	if buildID == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.BuildID"}
	}
	return map[string]string{"project": *project, "buildId": strconv.Itoa(*buildID)}, nil
}

// GetInformationNodes returns the information nodes of a build.
func (c *ClientImpl) GetInformationNodes(ctx context.Context, args GetInformationNodesArgs) (*[]build.InformationNode, error) {
	values, err := routeValues(args.Project, args.BuildID)
	if err != nil {
		return nil, err
	}
	resp, err := c.Client.Send(ctx, http.MethodGet, uuid.MustParse(informationNodesLocationID), informationNodesAPIVersion, values, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var nodes []build.InformationNode
	if err := c.Client.UnmarshalCollectionBody(resp, &nodes); err != nil {
		return nil, fmt.Errorf("decoding the build information nodes: %w", err)
	}
	return &nodes, nil
}

// GetPipelineAnalysis returns the pipeline analyzer body of a build.
func (c *ClientImpl) GetPipelineAnalysis(ctx context.Context, args GetPipelineAnalysisArgs) (string, error) {
	return c.getRaw(ctx, pipelineAnalyzerLocationID, args)
}

// GetPipelineAnalysisResult returns the stored analysis result body of a build.
func (c *ClientImpl) GetPipelineAnalysisResult(ctx context.Context, args GetPipelineAnalysisArgs) (string, error) {
	return c.getRaw(ctx, pipelineAnalysisResultLocationID, args)
}

func (c *ClientImpl) getRaw(ctx context.Context, location string, args GetPipelineAnalysisArgs) (string, error) {
	values, err := routeValues(args.Project, args.BuildID)
	if err != nil {
		return "", err
	}
	resp, err := c.Client.Send(ctx, http.MethodGet, uuid.MustParse(location), pipelineAnalysisAPIVersion, values, nil, nil, "", "application/json", nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("reading the pipeline analysis: %w", err)
	}
	return string(body), nil
}
