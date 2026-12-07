// Additions to the vendored fork: calls the upstream pipelines client does not have.

package pipelines

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

// pipelinesLocationID is the resource location of the pipelines collection and item routes.
const pipelinesLocationID = "28e1305e-2afe-47bf-abaf-cbb0e6a91988"

// continuationTokenHeader carries the token of the next page of a list response.
const continuationTokenHeader = "X-Ms-Continuationtoken"

// [Preview API] Get one page of pipelines together with its continuation token.
func (client *ClientImpl) ListPipelinesPage(ctx context.Context, args ListPipelinesArgs) (*PipelinePage, error) {
	routeValues := make(map[string]string)
	if args.Project == nil || *args.Project == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Project"}
	}
	routeValues["project"] = *args.Project

	queryParams := url.Values{}
	if args.OrderBy != nil {
		queryParams.Add("orderBy", *args.OrderBy)
	}
	if args.Top != nil {
		queryParams.Add("$top", strconv.Itoa(*args.Top))
	}
	if args.ContinuationToken != nil {
		queryParams.Add("continuationToken", *args.ContinuationToken)
	}
	locationId, _ := uuid.Parse(pipelinesLocationID)
	resp, err := client.Client.Send(ctx, http.MethodGet, locationId, "7.1-preview.1", routeValues, queryParams, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	page := PipelinePage{ContinuationToken: resp.Header.Get(continuationTokenHeader)}
	err = client.Client.UnmarshalCollectionBody(resp, &page.Value)
	return &page, err
}
