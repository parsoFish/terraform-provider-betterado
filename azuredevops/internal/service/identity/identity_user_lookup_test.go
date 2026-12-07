//go:build all || identity

package identity

import (
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// identityUserTestProp builds a property the way the service sends it:
// {"$type": "System.String", "$value": "<v>"}.
func identityUserTestProp(v string) map[string]interface{} {
	return map[string]interface{}{"$type": "System.String", "$value": v}
}

func identityUserTestUser(provider, custom, account, domain, mail string) identity.Identity {
	id := uuid.New()
	props := map[string]interface{}{}
	if account != "" {
		props["Account"] = identityUserTestProp(account)
	}
	if domain != "" {
		props["Domain"] = identityUserTestProp(domain)
	}
	if mail != "" {
		props["Mail"] = identityUserTestProp(mail)
	}
	u := identity.Identity{Id: &id, Properties: props}
	if provider != "" {
		u.ProviderDisplayName = converter.String(provider)
	}
	if custom != "" {
		u.CustomDisplayName = converter.String(custom)
	}
	return u
}

func TestSelectIdentityUser_NilAndNonMapPropertiesDoNotPanic(t *testing.T) {
	for _, filter := range []string{"General", "DisplayName", "MailAddress", "AccountName", "LocalGroupName"} {
		for name, props := range map[string]interface{}{
			"nil":       nil,
			"string":    "oops",
			"list":      []interface{}{"a"},
			"bad-inner": map[string]interface{}{"Mail": "plain", "Account": 7, "Domain": []string{"x"}},
		} {
			id := uuid.New()
			users := []identity.Identity{{Id: &id, ProviderDisplayName: converter.String("Zed"), Properties: props}}
			assert.NotPanics(t, func() {
				_, err := selectIdentityUser(&users, "Zed", filter)
				assert.NoError(t, err)
			}, "%s/%s", filter, name)
		}
	}
}

func TestSelectIdentityUser_GeneralRequiresAnExactMatch(t *testing.T) {
	unrelated := identityUserTestUser("Alice Other", "", "alice.other@contoso.invalid", "Windows Live ID", "alice.other@contoso.invalid")
	wanted := identityUserTestUser("Bob Smith", "", "bob@contoso.invalid", "Windows Live ID", "bob@contoso.invalid")
	users := []identity.Identity{unrelated, wanted}

	got, err := selectIdentityUser(&users, "bob@contoso.invalid", "General")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, wanted.Id, got.Id, "the first returned identity must not be accepted unverified")

	got, err = selectIdentityUser(&users, "carol", "General")
	require.NoError(t, err)
	assert.Nil(t, got, "no identity equals the name")
}

func TestSelectIdentityUser_PartialHitIsNotAnExactMatch(t *testing.T) {
	bobby := identityUserTestUser("bobby", "", "bobby@contoso.invalid", "Windows Live ID", "bobby@contoso.invalid")
	bob := identityUserTestUser("bob", "", "bob@contoso.invalid", "Windows Live ID", "bob@contoso.invalid")
	users := []identity.Identity{bobby, bob}

	for filter, name := range map[string]string{
		"DisplayName": "bob",
		"MailAddress": "bob@contoso.invalid",
		"AccountName": "bob@contoso.invalid",
	} {
		got, err := selectIdentityUser(&users, name, filter)
		require.NoError(t, err, filter)
		require.NotNil(t, got, filter)
		assert.Equal(t, bob.Id, got.Id, "%s must return the exact match listed after the partial hit", filter)
	}

	onlyPartial := []identity.Identity{bobby}
	got, err := selectIdentityUser(&onlyPartial, "bob", "DisplayName")
	require.NoError(t, err)
	assert.Nil(t, got, "bob must not match bobby")
}

func TestSelectIdentityUser_DisplayNameChecksCustomDisplayName(t *testing.T) {
	svc := identityUserTestUser("c7331e41-8ebd-4afb-a765-7929e93c660f", "Project Collection Build Service (Fabrikam)", "c7331e41-8ebd-4afb-a765-7929e93c660f", "Build", "")
	users := []identity.Identity{svc}
	got, err := selectIdentityUser(&users, "project collection build service (fabrikam)", "DisplayName")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, svc.Id, got.Id)
}

func TestSelectIdentityUser_AccountNameAcceptsDomainQualifiedForm(t *testing.T) {
	svc := identityUserTestUser("guid", "Build Service", "alias", "Build", "")
	users := []identity.Identity{svc}
	for _, name := range []string{"alias", `Build\alias`, `build\ALIAS`} {
		got, err := selectIdentityUser(&users, name, "AccountName")
		require.NoError(t, err, name)
		require.NotNil(t, got, name)
	}
}

func TestSelectIdentityUser_LocalGroupNameMatchesGroupAccountOrDisplayName(t *testing.T) {
	grp := identityUserTestUser(`[Fabrikam]\Project Collection Administrators`, "", "Project Collection Administrators", "vstfs:///Framework/IdentityDomain/x", "")
	users := []identity.Identity{grp}
	for _, name := range []string{"Project Collection Administrators", `[Fabrikam]\Project Collection Administrators`} {
		got, err := selectIdentityUser(&users, name, "LocalGroupName")
		require.NoError(t, err, name)
		require.NotNil(t, got, name)
	}
}

func TestSelectIdentityUser_MoreThanOneExactMatchIsAnError(t *testing.T) {
	a := identityUserTestUser("Sam Jones", "", "sam.a@contoso.invalid", "x", "sam.a@contoso.invalid")
	b := identityUserTestUser("Sam Jones", "", "sam.b@contoso.invalid", "x", "sam.b@contoso.invalid")
	users := []identity.Identity{a, b}
	got, err := selectIdentityUser(&users, "Sam Jones", "DisplayName")
	assert.Nil(t, got)
	require.Error(t, err)
	assert.Contains(t, err.Error(), a.Id.String())
	assert.Contains(t, err.Error(), b.Id.String())
}

func TestSelectIdentityUser_SameIdentityTwiceIsNotAmbiguous(t *testing.T) {
	a := identityUserTestUser("Sam Jones", "Sam Jones", "sam@contoso.invalid", "x", "sam@contoso.invalid")
	users := []identity.Identity{a, a}
	got, err := selectIdentityUser(&users, "Sam Jones", "DisplayName")
	require.NoError(t, err)
	require.NotNil(t, got)
}

func TestSelectIdentityUser_UnknownFilterIsAnError(t *testing.T) {
	users := []identity.Identity{identityUserTestUser("x", "", "", "", "")}
	_, err := selectIdentityUser(&users, "x", "Bogus")
	require.Error(t, err)
}

func TestSelectIdentityUser_NilList(t *testing.T) {
	got, err := selectIdentityUser(nil, "x", "General")
	require.NoError(t, err)
	assert.Nil(t, got)
}

func TestIdentityUserPropertyStrings_FlattensValueWrappersAndPlainValues(t *testing.T) {
	got := identityUserPropertyStrings(map[string]interface{}{
		"Account": identityUserTestProp("alias"),
		"Plain":   "value",
		"Number":  7,
		"Null":    nil,
	})
	assert.Equal(t, map[string]string{"Account": "alias", "Plain": "value", "Number": "7"}, got)

	assert.Empty(t, identityUserPropertyStrings(nil))
	assert.Empty(t, identityUserPropertyStrings("not a map"))
}

func TestIdentityUserReadArgs_SendsEveryOption(t *testing.T) {
	membership := identity.QueryMembershipValues.Direct
	opts := identityUserLookupOptions{
		QueryMembership:             &membership,
		Properties:                  converter.String("Mail,Account"),
		IncludeRestrictedVisibility: converter.Bool(true),
		Options:                     identityUserTestOptionsPtr(identity.ReadIdentitiesOptionsValues.FilterIllegalMemberships),
	}
	args := identityUserReadArgs("LocalGroupName", "Team", opts)
	assert.Equal(t, "LocalGroupName", *args.SearchFilter)
	assert.Equal(t, "Team", *args.FilterValue)
	assert.Equal(t, identity.QueryMembershipValues.Direct, *args.QueryMembership)
	assert.Equal(t, "Mail,Account", *args.Properties)
	assert.True(t, *args.IncludeRestrictedVisibility)
	assert.Equal(t, identity.ReadIdentitiesOptionsValues.FilterIllegalMemberships, *args.Options)

	bare := identityUserReadArgs("General", "x", identityUserLookupOptions{})
	assert.Nil(t, bare.QueryMembership)
	assert.Nil(t, bare.Properties)
	assert.Nil(t, bare.IncludeRestrictedVisibility)
	assert.Nil(t, bare.Options)
}

func identityUserTestOptionsPtr(o identity.ReadIdentitiesOptions) *identity.ReadIdentitiesOptions {
	return &o
}
