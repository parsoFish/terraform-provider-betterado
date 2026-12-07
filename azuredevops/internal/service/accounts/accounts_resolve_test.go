//go:build (all || data_accounts) && !exclude_data_accounts

package accounts

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/accounts"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/profile"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organization"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	accountsTestMe    = uuid.MustParse("11111111-1111-4111-8111-111111111111")
	accountsTestOther = uuid.MustParse("22222222-2222-4222-8222-222222222222")
	accountsTestOrgID = uuid.MustParse("33333333-3333-4333-8333-333333333333")
)

const accountsTestOrgURL = "https://dev.azure.com/Fabrikam"

type accountsFakeAccounts struct {
	listed  *[]accounts.Account
	err     error
	calls   int
	gotArgs accounts.GetAccountsArgs
}

func (f *accountsFakeAccounts) GetAccounts(_ context.Context, args accounts.GetAccountsArgs) (*[]accounts.Account, error) {
	f.calls++
	f.gotArgs = args
	return f.listed, f.err
}

type accountsFakeProfile struct {
	id    *uuid.UUID
	err   error
	calls int
}

func (f *accountsFakeProfile) GetProfile(_ context.Context, args profile.GetProfileArgs) (*profile.Profile, error) {
	f.calls++
	if args.Id == nil || *args.Id != "me" {
		return nil, errors.New("the fake serves only me")
	}
	if f.err != nil {
		return nil, f.err
	}
	return &profile.Profile{Id: f.id}, nil
}

type accountsFakeOrganization struct {
	organization.Client
	org     *organization.Organization
	err     error
	gotName string
}

func (f *accountsFakeOrganization) GetOrganization(_ context.Context, name string) (*organization.Organization, error) {
	f.gotName = name
	return f.org, f.err
}

type accountsFakeLocation struct {
	location.Client
	data *location.ConnectionData
	err  error
}

func (f *accountsFakeLocation) GetConnectionData(_ context.Context, _ location.GetConnectionDataArgs) (*location.ConnectionData, error) {
	return f.data, f.err
}

func accountsStr(s string) *string { return &s }

// accountsFixture is every source failing, so a test enables the ones it needs.
type accountsFixture struct {
	global        *accountsFakeAccounts
	globalProfile *accountsFakeProfile
	orgAccounts   *accountsFakeAccounts
	orgProfile    *accountsFakeProfile
	organization  *accountsFakeOrganization
	location      *accountsFakeLocation
	hostURLs      []string
}

func newAccountsFixture() *accountsFixture {
	return &accountsFixture{
		global:        &accountsFakeAccounts{err: errors.New("HTTP 401 on the global host")},
		globalProfile: &accountsFakeProfile{err: errors.New("HTTP 401 on the global host")},
		orgAccounts:   &accountsFakeAccounts{err: errors.New("HTTP 404 on the organization host")},
		orgProfile:    &accountsFakeProfile{id: &accountsTestMe},
		organization:  &accountsFakeOrganization{err: errors.New("collections/me refused")},
		location:      &accountsFakeLocation{err: errors.New("connection data refused")},
	}
}

func (f *accountsFixture) sources(orgURL string) accountsSources {
	return accountsSources{
		organizationURL: orgURL,
		global:          f.global,
		globalProfile:   f.globalProfile,
		hosts: func(baseURL string) client.VSSPSHostClients {
			f.hostURLs = append(f.hostURLs, baseURL)
			return client.VSSPSHostClients{Accounts: f.orgAccounts, Profile: f.orgProfile}
		},
		organization: f.organization,
		location:     f.location,
	}
}

func accountsListed(id uuid.UUID, name, uri, typ, org string) *[]accounts.Account {
	t := accounts.AccountType(typ)
	return &[]accounts.Account{{AccountId: &id, AccountName: &name, AccountUri: &uri, AccountType: &t, OrganizationName: &org}}
}

func TestAccountsResolve_GlobalListWins(t *testing.T) {
	f := newAccountsFixture()
	f.globalProfile.err, f.globalProfile.id = nil, &accountsTestMe
	f.global.err, f.global.listed = nil, accountsListed(accountsTestOrgID, "fabrikam", "https://dev.azure.com/fabrikam/", "organization", "fabrikam")

	out, err := f.sources(accountsTestOrgURL).resolve(context.Background(), nil)
	require.NoError(t, err)
	require.Len(t, out.accounts, 1)
	assert.Equal(t, accountsTestOrgID.String(), out.accounts[0].AccountID.ValueString())
	assert.Equal(t, "fabrikam", out.accounts[0].AccountName.ValueString())
	assert.Equal(t, "https://dev.azure.com/fabrikam/", out.accounts[0].AccountURI.ValueString())
	assert.Equal(t, "organization", out.accounts[0].AccountType.ValueString())
	assert.Equal(t, "fabrikam", out.accounts[0].OrganizationName.ValueString())
	assert.Empty(t, out.fallback)
	assert.Empty(t, out.attempts)
	require.NotNil(t, f.global.gotArgs.MemberId)
	assert.Equal(t, accountsTestMe, *f.global.gotArgs.MemberId, "the signed-in member is the default filter")
	assert.Equal(t, 0, f.orgAccounts.calls, "the organization host is not asked once the global list answered")
}

func TestAccountsResolve_ExplicitMemberIsTheFilter(t *testing.T) {
	f := newAccountsFixture()
	f.global.err, f.global.listed = nil, accountsListed(accountsTestOrgID, "fabrikam", "u", "organization", "fabrikam")

	_, err := f.sources(accountsTestOrgURL).resolve(context.Background(), &accountsTestOther)
	require.NoError(t, err)
	require.NotNil(t, f.global.gotArgs.MemberId)
	assert.Equal(t, accountsTestOther, *f.global.gotArgs.MemberId)
	assert.Equal(t, 0, f.globalProfile.calls+f.orgProfile.calls, "a named member needs no profile lookup")
}

func TestAccountsResolve_OrganizationHostListAnswers(t *testing.T) {
	f := newAccountsFixture()
	f.orgAccounts.err, f.orgAccounts.listed = nil, accountsListed(accountsTestOrgID, "fabrikam", "u", "organization", "fabrikam")

	out, err := f.sources(accountsTestOrgURL).resolve(context.Background(), nil)
	require.NoError(t, err)
	require.Len(t, out.accounts, 1)
	assert.Empty(t, out.fallback, "a list read from the organization host is not a fallback")
	assert.Equal(t, []string{"https://vssps.dev.azure.com/fabrikam"}, f.hostURLs, "the host is derived from the connection")
}

func TestAccountsResolve_EmptyListIsAnAnswer(t *testing.T) {
	f := newAccountsFixture()
	f.global.err, f.global.listed = nil, &[]accounts.Account{}

	out, err := f.sources(accountsTestOrgURL).resolve(context.Background(), nil)
	require.NoError(t, err)
	assert.NotNil(t, out.accounts)
	assert.Empty(t, out.accounts)
	assert.Empty(t, out.fallback)
}

func TestAccountsResolve_NullsWhatTheServiceOmits(t *testing.T) {
	f := newAccountsFixture()
	f.global.err, f.global.listed = nil, &[]accounts.Account{{AccountName: accountsStr("fabrikam")}}

	out, err := f.sources(accountsTestOrgURL).resolve(context.Background(), nil)
	require.NoError(t, err)
	require.Len(t, out.accounts, 1)
	assert.True(t, out.accounts[0].AccountID.IsNull())
	assert.True(t, out.accounts[0].AccountType.IsNull())
	assert.True(t, out.accounts[0].AccountURI.IsNull())
	assert.Equal(t, "fabrikam", out.accounts[0].AccountName.ValueString())
}

func TestAccountsResolve_FallsBackToTheOrganizationRecordAndSaysWhy(t *testing.T) {
	f := newAccountsFixture()
	f.organization.err, f.organization.org = nil, &organization.Organization{Id: accountsStr(accountsTestOrgID.String()), Name: accountsStr("Fabrikam")}

	out, err := f.sources(accountsTestOrgURL).resolve(context.Background(), nil)
	require.NoError(t, err)
	require.Len(t, out.accounts, 1)
	assert.Equal(t, accountsSourceCollection, out.fallback)
	assert.Equal(t, "fabrikam", f.organization.gotName)
	assert.Equal(t, accountsTestOrgID.String(), out.accounts[0].AccountID.ValueString())
	assert.Equal(t, "Fabrikam", out.accounts[0].AccountName.ValueString())
	assert.Equal(t, "https://dev.azure.com/Fabrikam/", out.accounts[0].AccountURI.ValueString(), "the URI is the connection's organization URL")
	assert.Equal(t, "organization", out.accounts[0].AccountType.ValueString())

	joined := ""
	for _, a := range out.attempts {
		joined += a + "\n"
	}
	assert.Contains(t, joined, "HTTP 401 on the global host", "the primary failure is kept, not discarded")
	assert.Contains(t, joined, "HTTP 404 on the organization host", "the first fallback failure is kept, not discarded")
	assert.Contains(t, joined, "accounts list (global VSSPS host)")
	assert.Contains(t, joined, "accounts list (organization VSSPS host)")
}

func TestAccountsResolve_FallsBackToConnectionData(t *testing.T) {
	f := newAccountsFixture()
	f.location.err, f.location.data = nil, &location.ConnectionData{InstanceId: &accountsTestOrgID}

	out, err := f.sources(accountsTestOrgURL).resolve(context.Background(), nil)
	require.NoError(t, err)
	require.Len(t, out.accounts, 1)
	assert.Equal(t, accountsSourceConnectionData, out.fallback)
	assert.Equal(t, accountsTestOrgID.String(), out.accounts[0].AccountID.ValueString())
	assert.Equal(t, "fabrikam", out.accounts[0].AccountName.ValueString())
	assert.Contains(t, out.attempts[len(out.attempts)-1], "collections/me refused")
}

func TestAccountsResolve_EveryStepFailingIsAnErrorWithEveryCause(t *testing.T) {
	f := newAccountsFixture()
	_, err := f.sources(accountsTestOrgURL).resolve(context.Background(), nil)
	require.Error(t, err)
	for _, want := range []string{"HTTP 401 on the global host", "HTTP 404 on the organization host", "collections/me refused", "connection data refused"} {
		assert.Contains(t, err.Error(), want)
	}
}

func TestAccountsResolve_IncompleteOrganizationRecordsAreRefused(t *testing.T) {
	cases := map[string]*organization.Organization{
		"nil record": nil,
		"no id":      {Name: accountsStr("x")},
		"empty id":   {Id: accountsStr("")},
	}
	for name, rec := range cases {
		t.Run(name, func(t *testing.T) {
			f := newAccountsFixture()
			f.organization.err, f.organization.org = nil, rec
			_, err := f.sources(accountsTestOrgURL).resolve(context.Background(), nil)
			require.Error(t, err, "no account is invented from an incomplete record")
			assert.Contains(t, err.Error(), "organization record")
		})
	}

	f := newAccountsFixture()
	f.location.err, f.location.data = nil, &location.ConnectionData{}
	_, err := f.sources(accountsTestOrgURL).resolve(context.Background(), nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no instance id")
}

func TestAccountsResolve_LegacyOrganizationURL(t *testing.T) {
	f := newAccountsFixture()
	f.organization.err, f.organization.org = nil, &organization.Organization{Id: accountsStr(accountsTestOrgID.String())}

	out, err := f.sources("https://Fabrikam.visualstudio.com/").resolve(context.Background(), nil)
	require.NoError(t, err, "a legacy URL must not skip every fallback")
	require.Len(t, out.accounts, 1)
	assert.Equal(t, []string{"https://fabrikam.vssps.visualstudio.com"}, f.hostURLs)
	assert.Equal(t, "fabrikam", f.organization.gotName)
	assert.Equal(t, "fabrikam", out.accounts[0].AccountName.ValueString(), "the name falls back to the organization of the URL")
	assert.Equal(t, "https://Fabrikam.visualstudio.com/", out.accounts[0].AccountURI.ValueString())
}

func TestAccountsResolve_OnPremisesURLHasNoFallback(t *testing.T) {
	f := newAccountsFixture()
	f.organization.err, f.organization.org = nil, &organization.Organization{Id: accountsStr(accountsTestOrgID.String())}

	_, err := f.sources("https://tfs.contoso.example/tfs").resolve(context.Background(), nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not an Azure DevOps Services URL")
	assert.Empty(t, f.hostURLs)
	assert.Equal(t, "", f.organization.gotName, "no organization record is invented for a URL that names none")
}

func TestAccountsResolve_MemberOtherThanSignedInGetsNoFallback(t *testing.T) {
	f := newAccountsFixture()
	f.organization.err, f.organization.org = nil, &organization.Organization{Id: accountsStr(accountsTestOrgID.String())}

	_, err := f.sources(accountsTestOrgURL).resolve(context.Background(), &accountsTestOther)
	require.Error(t, err, "the organization record must not stand in for another member's accounts")
	assert.Contains(t, err.Error(), "not the signed-in member")
}

func TestAccountsResolve_SignedInMemberNamedExplicitlyGetsTheFallback(t *testing.T) {
	f := newAccountsFixture()
	f.organization.err, f.organization.org = nil, &organization.Organization{Id: accountsStr(accountsTestOrgID.String())}

	out, err := f.sources(accountsTestOrgURL).resolve(context.Background(), &accountsTestMe)
	require.NoError(t, err)
	assert.Equal(t, accountsSourceCollection, out.fallback)
}

func TestAccountsResolve_NamedMemberUnconfirmableGetsNoFallback(t *testing.T) {
	f := newAccountsFixture()
	f.orgProfile.err = errors.New("profile refused")
	f.organization.err, f.organization.org = nil, &organization.Organization{Id: accountsStr(accountsTestOrgID.String())}

	_, err := f.sources(accountsTestOrgURL).resolve(context.Background(), &accountsTestMe)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "profile refused")
}

func TestAccountsResolve_UnresolvableSignedInMemberIsReportedNotSwallowed(t *testing.T) {
	f := newAccountsFixture()
	f.orgProfile.err = errors.New("profile refused")
	f.organization.err, f.organization.org = nil, &organization.Organization{Id: accountsStr(accountsTestOrgID.String())}

	out, err := f.sources(accountsTestOrgURL).resolve(context.Background(), nil)
	require.NoError(t, err)
	joined := ""
	for _, a := range out.attempts {
		joined += a + "\n"
	}
	assert.Contains(t, joined, "profile refused")
	assert.Nil(t, f.global.gotArgs.MemberId, "the list is asked without a member rather than with a wrong one")
}
