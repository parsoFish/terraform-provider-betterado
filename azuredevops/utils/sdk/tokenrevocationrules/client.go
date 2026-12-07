// Package tokenrevocationrules is a minimal client for the token revocation
// rules of an organisation on the vssps host: listing them and deleting one
// (_apis/TokenRevocation/Rules), which the vendored tokenadmin SDK has no method
// for, and creating one (_apis/TokenAdmin/RevocationRules), which the SDK
// method does but without the body shape this client sends.
package tokenrevocationrules

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

const (
	// locationID is the TokenRevocation/Rules route: list and delete.
	locationID = "03923358-d412-40ba-a63f-36a1836c7706"
	// createLocationID is the TokenAdmin/RevocationRules route: create.
	createLocationID = "ee4afb16-e7ab-4ed8-9d4b-4ef3e78f97e4"
	apiVersion       = "7.1-preview.1"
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

// NewRule is a revocation rule to create. Scopes is the space-delimited list of
// OAuth scopes (mandatory). CreatedBefore is the optional cutoff: the service
// uses the time of the call when it is nil.
type NewRule struct {
	Scopes        string
	CreatedBefore *time.Time
}

// Client lists, creates and deletes the revocation rules of the organisation.
// Creating a rule answers no body the client relies on: a caller finds the new
// rule by listing.
type Client interface {
	ListRevocationRules(ctx context.Context) ([]Rule, error)
	CreateRevocationRule(ctx context.Context, rule NewRule) error
	DeleteRevocationRule(ctx context.Context, ruleID string) error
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

// CreateRevocationRule implements Client.
func (u UnavailableClient) CreateRevocationRule(context.Context, NewRule) error {
	if u.Err != nil {
		return u.Err
	}
	return errors.New("token revocation rules are not available")
}

// DeleteRevocationRule implements Client.
func (u UnavailableClient) DeleteRevocationRule(context.Context, string) error {
	if u.Err != nil {
		return u.Err
	}
	return errors.New("token revocation rules are not available")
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

type wireNewRule struct {
	Scopes        string `json:"scopes"`
	CreatedBefore string `json:"createdBefore,omitempty"`
}

// CreateRevocationRule implements Client. The rule takes effect at once:
// tokens that carry one of its scopes and were created before its cutoff stop
// working.
func (c *ClientImpl) CreateRevocationRule(ctx context.Context, rule NewRule) error {
	if strings.TrimSpace(rule.Scopes) == "" {
		return &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "rule.Scopes"}
	}
	loc, err := uuid.Parse(createLocationID)
	if err != nil {
		return err
	}
	wire := wireNewRule{Scopes: rule.Scopes}
	if rule.CreatedBefore != nil {
		wire.CreatedBefore = rule.CreatedBefore.UTC().Format(time.RFC3339Nano)
	}
	body, err := json.Marshal(wire)
	if err != nil {
		return err
	}
	resp, err := c.Client.Send(ctx, http.MethodPost, loc, apiVersion, nil, nil, bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// DeleteRevocationRule implements Client.
func (c *ClientImpl) DeleteRevocationRule(ctx context.Context, ruleID string) error {
	if strings.TrimSpace(ruleID) == "" {
		return &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "ruleID"}
	}
	loc, err := uuid.Parse(locationID)
	if err != nil {
		return err
	}
	resp, err := c.Client.Send(ctx, http.MethodDelete, loc, apiVersion, map[string]string{"ruleId": ruleID}, nil, nil, "", "application/json", nil)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}
