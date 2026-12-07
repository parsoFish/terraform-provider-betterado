// Package testrecyclebin is a minimal client for the Test Plans recycle bin
// (GET {project}/_apis/testplan/recycleBin/TestSuite and
// GET {project}/_apis/testplan/recycleBin/TestPlan/{planId}/TestSuite[/{suiteId}]),
// served at api-version 7.2-preview. The vendored testplan SDK is 7.1 and has no
// method for these routes.
package testrecyclebin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
)

const (
	apiVersion = "7.2-preview.1"
	// maxPages bounds the continuation-token loop so a service that keeps
	// returning a token cannot make a data source read run forever.
	maxPages = 200
)

// ListArgs selects which deleted test suites to list.
type ListArgs struct {
	// Project is the project id or name (required).
	Project string
	// PlanID, when set, lists the deleted suites of that (deleted) test plan.
	PlanID *int
	// SuiteID, when set (PlanID must be set too), narrows the plan-scoped route to one suite.
	SuiteID *int
}

// Client lists the deleted test suites held in the Test Plans recycle bin.
type Client interface {
	// ListDeletedTestSuites returns every deleted suite the route reports, following continuation tokens.
	ListDeletedTestSuites(ctx context.Context, args ListArgs) ([]testplan.TestSuite, error)
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client  *azuredevops.Client
	BaseURL string
}

// NewClient builds a Client on the connection's base URL (the testplan area is served from there).
func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	return &ClientImpl{
		Client:  connection.GetClientByUrl(connection.BaseUrl),
		BaseURL: strings.TrimRight(connection.BaseUrl, "/"),
	}
}

// listPath builds the route path (without host) for the given arguments.
func listPath(args ListArgs) (string, error) {
	if args.Project == "" {
		return "", fmt.Errorf("project is required")
	}
	if args.SuiteID != nil && args.PlanID == nil {
		return "", fmt.Errorf("a suite id needs the plan id of the deleted plan it belonged to")
	}
	path := url.PathEscape(args.Project) + "/_apis/testplan/recycleBin"
	if args.PlanID == nil {
		return path + "/TestSuite", nil
	}
	path += "/TestPlan/" + strconv.Itoa(*args.PlanID) + "/TestSuite"
	if args.SuiteID != nil {
		path += "/" + strconv.Itoa(*args.SuiteID)
	}
	return path, nil
}

func (c *ClientImpl) ListDeletedTestSuites(ctx context.Context, args ListArgs) ([]testplan.TestSuite, error) {
	path, err := listPath(args)
	if err != nil {
		return nil, err
	}

	var suites []testplan.TestSuite
	token := ""
	for page := 0; page < maxPages; page++ {
		fullURL := c.BaseURL + "/" + path
		if token != "" {
			fullURL += "?" + url.Values{"continuationToken": []string{token}}.Encode()
		}
		req, err := c.Client.CreateRequestMessage(ctx, http.MethodGet, fullURL, apiVersion, nil, "", "application/json", nil)
		if err != nil {
			return nil, err
		}
		resp, err := c.Client.SendRequest(req)
		if err != nil {
			return nil, err
		}
		batch, decodeErr := decodeSuites(resp)
		if decodeErr != nil {
			return nil, decodeErr
		}
		suites = append(suites, batch...)

		token = resp.Header.Get(azuredevops.HeaderKeyContinuationToken)
		if token == "" {
			return suites, nil
		}
	}
	return nil, fmt.Errorf("the test plan recycle bin kept returning continuation tokens after %d pages", maxPages)
}

// decodeSuites reads a collection envelope ({"count":n,"value":[...]}); a body that is a
// single suite object (no "value") is returned as a one-element list.
func decodeSuites(resp *http.Response) ([]testplan.TestSuite, error) {
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading deleted test suites: %w", err)
	}
	return parseSuites(body)
}

func parseSuites(body []byte) ([]testplan.TestSuite, error) {
	var envelope map[string]json.RawMessage
	trimmed := strings.TrimPrefix(string(body), "\xef\xbb\xbf")
	if err := json.Unmarshal([]byte(trimmed), &envelope); err != nil {
		return nil, fmt.Errorf("decoding deleted test suites: %w", err)
	}
	if raw, ok := envelope["value"]; ok {
		var suites []testplan.TestSuite
		if err := json.Unmarshal(raw, &suites); err != nil {
			return nil, fmt.Errorf("decoding deleted test suites: %w", err)
		}
		return suites, nil
	}
	var single testplan.TestSuite
	if err := json.Unmarshal([]byte(trimmed), &single); err != nil {
		return nil, fmt.Errorf("decoding deleted test suite: %w", err)
	}
	if single.Id == nil {
		return nil, nil
	}
	return []testplan.TestSuite{single}, nil
}
