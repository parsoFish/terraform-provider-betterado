// Package testplanrecyclebin is a small client for the test plan recycle bin route
// ({project}/_apis/testplan/recycleBin/TestPlan), served from api-version 7.2-preview.
// The vendored SDK is 7.1 and has no method for it.
package testplanrecyclebin

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
)

const (
	// testPlanRecycleBinLocationID is the resource location of the route.
	testPlanRecycleBinLocationID = "04c64b80-239e-426c-b79d-b1ca8951ce26"
	// testPlanRecycleBinAPIVersion is the version the route is served at.
	testPlanRecycleBinAPIVersion = "7.2-preview.1"
)

// Page is one batch of deleted test plans.
type Page struct {
	Plans             []testplan.TestPlan
	ContinuationToken string
}

type Client interface {
	// ListDeletedTestPlans returns one batch of the project's deleted test plans; pass the
	// previous batch's ContinuationToken (empty for the first batch).
	ListDeletedTestPlans(ctx context.Context, project, continuationToken string) (*Page, error)
}

type ClientImpl struct {
	Client azuredevops.Client
}

func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	client := connection.GetClientByUrl(connection.BaseUrl)
	return &ClientImpl{Client: *client}
}

func (client *ClientImpl) ListDeletedTestPlans(ctx context.Context, project, continuationToken string) (*Page, error) {
	if project == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "project"}
	}
	locationID, err := uuid.Parse(testPlanRecycleBinLocationID)
	if err != nil {
		return nil, fmt.Errorf("parsing the test plan recycle bin location id: %w", err)
	}
	query := url.Values{}
	if continuationToken != "" {
		query.Add("continuationToken", continuationToken)
	}
	route := map[string]string{"project": project}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, testPlanRecycleBinAPIVersion, route, query, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	page := &Page{ContinuationToken: resp.Header.Get(azuredevops.HeaderKeyContinuationToken)}
	if err := client.Client.UnmarshalCollectionBody(resp, &page.Plans); err != nil {
		return nil, err
	}
	return page, nil
}
