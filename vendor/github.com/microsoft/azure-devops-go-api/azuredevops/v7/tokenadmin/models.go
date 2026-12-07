// --------------------------------------------------------------------------------------------
// Copyright (c) Microsoft Corporation. All rights reserved.
// Licensed under the MIT License.
// --------------------------------------------------------------------------------------------
// Generated file, DO NOT EDIT
// Changes may cause incorrect behavior and will be lost if the code is regenerated.
// --------------------------------------------------------------------------------------------

package tokenadmin

import (
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/delegatedauthorization"
	"strings"
)

// A paginated list of session tokens. Session tokens correspond to OAuth credentials such as personal access tokens (PATs) and other OAuth authorizations.
type TokenAdminPagedSessionTokens struct {
	// The continuation token that can be used to retrieve the next page of session tokens, or <code>null</code> if there is no next page.
	ContinuationToken *uuid.UUID `json:"continuationToken,omitempty"`
	// The list of all session tokens in the current page.
	Value *[]delegatedauthorization.SessionToken `json:"value,omitempty"`
}

// A request to revoke a particular delegated authorization.
type TokenAdminRevocation struct {
	// The authorization ID of the OAuth authorization to revoke.
	AuthorizationId *uuid.UUID `json:"authorizationId,omitempty"`
}

// A rule which is applied to disable any incoming delegated authorization which matches the given properties.
type TokenAdminRevocationRule struct {
	// A datetime cutoff. Tokens created before this time will be rejected. This is an optional parameter. If omitted, defaults to the time at which the rule was created.
	CreatedBefore *azuredevops.Time `json:"createdBefore,omitempty"`
	// A string containing a space-delimited list of OAuth scopes. A token matching any one of the scopes will be rejected. For a list of all OAuth scopes supported by Azure DevOps, see: https://docs.microsoft.com/en-us/azure/devops/integrate/get-started/authentication/oauth?view=azure-devops#scopes This is a mandatory parameter.
	Scopes *string `json:"scopes,omitempty"`
}

// The answer of the single-token lookup: the session token, or the reason there is none (a key that matches no
// token is a 200 with HasError set and SessionTokenError "authorizationNotFound").
type TokenAdminSessionTokenResult struct {
	HasError                 *bool                                `json:"hasError,omitempty"`
	SessionToken             *delegatedauthorization.SessionToken `json:"sessionToken,omitempty"`
	SessionTokenError        *string                              `json:"sessionTokenError,omitempty"`
	SessionTokenErrorMessage *string                              `json:"sessionTokenErrorMessage,omitempty"`
}

// The id of a revocation rule. The service has never been seen to send one (the list of the test organisation is
// empty), so it is accepted as a string or a number and kept as text.
type TokenRevocationRuleId string

func (id *TokenRevocationRuleId) UnmarshalJSON(data []byte) error {
	text := strings.TrimSpace(string(data))
	if text == "null" {
		*id = ""
		return nil
	}
	var asString string
	if err := json.Unmarshal(data, &asString); err == nil {
		*id = TokenRevocationRuleId(asString)
		return nil
	}
	var asNumber json.Number
	if err := json.Unmarshal(data, &asNumber); err == nil {
		*id = TokenRevocationRuleId(asNumber.String())
		return nil
	}
	return fmt.Errorf("a revocation rule id is a string or a number, got %s", text)
}

// A revocation rule as the list answers it: the rule that was created, with the id the service gave it
// (read from ruleId, or id when the service sends that name).
type TokenRevocationRule struct {
	RuleId        *TokenRevocationRuleId `json:"ruleId,omitempty"`
	Id            *TokenRevocationRuleId `json:"id,omitempty"`
	CreatedBefore *azuredevops.Time      `json:"createdBefore,omitempty"`
	Scopes        *string                `json:"scopes,omitempty"`
}
