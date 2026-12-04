//go:build (all || data_accounts) && !exclude_data_accounts

package accounts

import (
	"context"
	"errors"
	"testing"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organization"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type accountsFakeOrganizationClient struct {
	org     *organization.Organization
	err     error
	gotName string
}

func (f *accountsFakeOrganizationClient) GetOrganization(_ context.Context, name string) (*organization.Organization, error) {
	f.gotName = name
	return f.org, f.err
}

func accountsStrPtr(s string) *string { return &s }

func TestFetchCollectionAsAccount_UsesTheSharedOrganizationClient(t *testing.T) {
	fake := &accountsFakeOrganizationClient{org: &organization.Organization{
		Id: accountsStrPtr("0b8c7d5e-0000-4000-8000-000000000001"), Name: accountsStrPtr("Fabrikam"),
	}}
	accts, err := fetchCollectionAsAccount(context.Background(), fake, "fabrikam")
	require.NoError(t, err)
	assert.Equal(t, "fabrikam", fake.gotName)
	require.Len(t, accts, 1)
	assert.Equal(t, "0b8c7d5e-0000-4000-8000-000000000001", accts[0].AccountID)
	assert.Equal(t, "Fabrikam", accts[0].AccountName)
	assert.Equal(t, "https://dev.azure.com/Fabrikam/", accts[0].AccountURI)
	assert.Equal(t, "organization", accts[0].AccountType)
}

func TestFetchCollectionAsAccount_Failures(t *testing.T) {
	ctx := context.Background()
	_, err := fetchCollectionAsAccount(ctx, nil, "fabrikam")
	assert.Error(t, err)

	_, err = fetchCollectionAsAccount(ctx, &accountsFakeOrganizationClient{err: errors.New("boom")}, "fabrikam")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "boom")

	_, err = fetchCollectionAsAccount(ctx, &accountsFakeOrganizationClient{org: &organization.Organization{Name: accountsStrPtr("x")}}, "fabrikam")
	assert.Error(t, err)

	_, err = fetchCollectionAsAccount(ctx, &accountsFakeOrganizationClient{}, "fabrikam")
	assert.Error(t, err)
}
