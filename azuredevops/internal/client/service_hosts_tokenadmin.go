package client

import (
	"context"
	"errors"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tokenadmin"
)

// newTokenAdminClient binds the token administration client to the vssps host
// of the organisation. The SDK constructor resolves the host through the
// location service; this binds it directly, with the same fallback as
// newTokenRevocationRulesClient: an organisation that has no vssps host gets a
// client that fails with the reason when it is used.
func newTokenAdminClient(authProvider azuredevops.AuthProvider, organizationURL string) tokenadmin.Client {
	connection, err := newOrganizationServiceHostConnection(authProvider, organizationURL, vsspsHost)
	if err != nil {
		return tokenAdminUnavailableClient{err: err}
	}
	return &tokenadmin.ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl)}
}

// tokenAdminUnavailableClient answers every call with err. It stands in where
// the organisation has no vssps host (Azure DevOps Server).
type tokenAdminUnavailableClient struct{ err error }

func (u tokenAdminUnavailableClient) fail() error {
	if u.err != nil {
		return u.err
	}
	return errors.New("token administration is not available")
}

func (u tokenAdminUnavailableClient) CreateRevocationRule(context.Context, tokenadmin.CreateRevocationRuleArgs) error {
	return u.fail()
}

func (u tokenAdminUnavailableClient) ListPersonalAccessTokens(context.Context, tokenadmin.ListPersonalAccessTokensArgs) (*tokenadmin.TokenAdminPagedSessionTokens, error) {
	return nil, u.fail()
}

func (u tokenAdminUnavailableClient) RevokeAuthorizations(context.Context, tokenadmin.RevokeAuthorizationsArgs) error {
	return u.fail()
}

func (u tokenAdminUnavailableClient) GetPersonalAccessToken(context.Context, tokenadmin.GetPersonalAccessTokenArgs) (*tokenadmin.TokenAdminSessionTokenResult, error) {
	return nil, u.fail()
}

func (u tokenAdminUnavailableClient) ListRevocationRules(context.Context) (*[]tokenadmin.TokenRevocationRule, error) {
	return nil, u.fail()
}

func (u tokenAdminUnavailableClient) DeleteRevocationRule(context.Context, tokenadmin.DeleteRevocationRuleArgs) error {
	return u.fail()
}

func (u tokenAdminUnavailableClient) RevokePersonalAccessToken(context.Context, tokenadmin.RevokePersonalAccessTokenArgs) error {
	return u.fail()
}
