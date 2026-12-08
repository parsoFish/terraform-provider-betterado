// Package tokenrevocationrules is a minimal read-only client for the token
// revocation rules of an organisation on the vssps host: listing them
// (_apis/TokenRevocation/Rules), which the vendored tokenadmin SDK has no
// method for. Nothing here writes: a rule can revoke the provider's own token.
package tokenrevocationrules

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

const (
	// locationID is the TokenRevocation/Rules route.
	locationID = "03923358-d412-40ba-a63f-36a1836c7706"
	apiVersion = "7.1-preview.1"
)

// Rule is one revocation rule. Tokens created before CreatedBefore that carry
// any of the scopes are rejected. The live list of the test organisation is
// empty, so the identifier is read from either of the names the service family
// uses (ruleId, id) and is empty when the service sends neither.
type Rule struct {
	ID            string
	Scopes        string
	CreatedBefore string
}

// Client lists the revocation rules of the organisation.
type Client interface {
	ListRevocationRules(ctx context.Context) ([]Rule, error)
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient builds a Client on a connection bound to the vssps host of the organisation.
func NewClient(connection *azuredevops.Connection) Client {
	return &ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl)}
}

// UnavailableClient answers every call with Err. It stands in where the
// organisation has no vssps host (Azure DevOps Server).
type UnavailableClient struct{ Err error }

// ListRevocationRules implements Client.
func (u UnavailableClient) ListRevocationRules(context.Context) ([]Rule, error) {
	if u.Err != nil {
		return nil, u.Err
	}
	return nil, errors.New("token revocation rules are not available")
}

// scalar is a JSON string or number kept as its text; null and absent are "".
type scalar string

func (s *scalar) UnmarshalJSON(data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		*s = ""
		return nil
	}
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		*s = scalar(text)
		return nil
	}
	var number json.Number
	if err := json.Unmarshal(data, &number); err != nil {
		return fmt.Errorf("expected a string or a number, got %s", string(data))
	}
	*s = scalar(number.String())
	return nil
}

type wireRule struct {
	RuleID        scalar `json:"ruleId"`
	ID            scalar `json:"id"`
	Scopes        scalar `json:"scopes"`
	CreatedBefore scalar `json:"createdBefore"`
}

// ListRevocationRules implements Client.
func (c *ClientImpl) ListRevocationRules(ctx context.Context) ([]Rule, error) {
	loc, err := uuid.Parse(locationID)
	if err != nil {
		return nil, err
	}
	resp, err := c.Client.Send(ctx, http.MethodGet, loc, apiVersion, nil, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var wire []wireRule
	if err := c.Client.UnmarshalCollectionBody(resp, &wire); err != nil {
		return nil, fmt.Errorf("decoding the revocation rules: %w", err)
	}
	rules := make([]Rule, 0, len(wire))
	for _, w := range wire {
		id := string(w.RuleID)
		if id == "" {
			id = string(w.ID)
		}
		rules = append(rules, Rule{ID: id, Scopes: string(w.Scopes), CreatedBefore: string(w.CreatedBefore)})
	}
	return rules, nil
}
