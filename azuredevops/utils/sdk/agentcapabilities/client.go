// Package agentcapabilities is a minimal client for the agent user capabilities
// route (PUT _apis/distributedtask/pools/{poolId}/agents/{agentId}/usercapabilities),
// which the vendored taskagent SDK has no method for. The PUT replaces the
// whole map of user-defined capabilities of the agent.
package agentcapabilities

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
)

const (
	locationID = "30ba3ada-fedf-4da8-bbb5-dacf2f82e176"
	apiVersion = "7.1-preview.1"
)

// Client replaces the user-defined capabilities of an agent.
type Client interface {
	// UpdateUserCapabilities overwrites the user capabilities of the agent with
	// the given map (an empty map clears them) and returns the updated agent.
	UpdateUserCapabilities(ctx context.Context, poolID, agentID int, capabilities map[string]string) (*taskagent.TaskAgent, error)
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient builds a Client on the connection's base URL.
func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	return &ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl)}
}

// UpdateUserCapabilities implements Client.
func (c *ClientImpl) UpdateUserCapabilities(ctx context.Context, poolID, agentID int, capabilities map[string]string) (*taskagent.TaskAgent, error) {
	if capabilities == nil {
		capabilities = map[string]string{}
	}
	body, err := json.Marshal(capabilities)
	if err != nil {
		return nil, fmt.Errorf("encoding user capabilities: %w", err)
	}
	route := map[string]string{"poolId": strconv.Itoa(poolID), "agentId": strconv.Itoa(agentID)}
	resp, err := c.Client.Send(ctx, http.MethodPut, uuid.MustParse(locationID), apiVersion, route, url.Values{}, bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var agent taskagent.TaskAgent
	if err := c.Client.UnmarshalBody(resp, &agent); err != nil {
		return nil, err
	}
	return &agent, nil
}
