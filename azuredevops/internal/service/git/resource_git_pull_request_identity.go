package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/httptimeout"
)

const gitPullRequestIdentityTimeout = 30 * time.Second

// gitPullRequestCurrentIdentityID returns the ID of the identity the provider authenticates as, which
// is the identity auto-complete is set by.
func gitPullRequestCurrentIdentityID(ctx context.Context, clients *client.AggregatedClient) (string, error) {
	if clients == nil || clients.OrganizationURL == "" || clients.BasicAuth == "" {
		return "", errors.New("the provider has no organization URL or credentials to look up the authenticated identity")
	}
	ctx, cancel := context.WithTimeout(ctx, gitPullRequestIdentityTimeout)
	defer cancel()

	url := strings.TrimRight(clients.OrganizationURL, "/") + "/_apis/connectionData"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", fmt.Errorf("building the authenticated identity request: %w", err)
	}
	req.Header.Set("Authorization", clients.BasicAuth)
	req.Header.Set("Accept", "application/json")

	resp, err := httptimeout.NewHTTPClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("reading the authenticated identity: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("reading the authenticated identity response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("reading the authenticated identity: %s", resp.Status)
	}

	var data struct {
		AuthenticatedUser struct {
			ID string `json:"id"`
		} `json:"authenticatedUser"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return "", fmt.Errorf("decoding the authenticated identity: %w", err)
	}
	if data.AuthenticatedUser.ID == "" {
		return "", errors.New("the service returned no authenticated identity")
	}
	return data.AuthenticatedUser.ID, nil
}
