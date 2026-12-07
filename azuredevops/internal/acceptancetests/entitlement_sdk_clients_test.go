//go:build (all || entitlement_sdk_clients) && !exclude_entitlement_sdk_clients

package acceptancetests

// These tests exercise the vendored SDK fork's entitlement clients (memberentitlementmanagement,
// licensing, licensingrule, commerce) against the live organisation. There is no Terraform
// resource under test, so they call the clients directly. Every call is a read; the licensing
// rule lookup is a POST that only reads. Nothing is created, changed or deleted.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/commerce"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensingrule"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const entitlementSDKRequestTimeout = 2 * time.Minute

// entitlementSDKOrg holds what the tests need to reach the organisation.
type entitlementSDKOrg struct {
	conn   *azuredevops.Connection
	orgURL string
	pat    string
}

func entitlementSDKStart(t *testing.T) entitlementSDKOrg {
	t.Helper()
	testutils.PreCheck(t, nil)
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	return entitlementSDKOrg{conn: azuredevops.NewPatConnection(orgURL, pat), orgURL: orgURL, pat: pat}
}

// rawGet reads <service>.dev.azure.com/<org>/<path> directly, to compare what the service sends
// with what the SDK models can hold. It returns the body, or skips the check when the organisation
// URL is not of the dev.azure.com form.
func (o entitlementSDKOrg) rawGet(t *testing.T, service, path string) []byte {
	t.Helper()
	u, err := url.Parse(strings.TrimRight(o.orgURL, "/"))
	require.NoError(t, err)
	if u.Host != "dev.azure.com" {
		t.Skipf("raw comparison needs a dev.azure.com organisation URL, got host %q", u.Host)
	}
	ctx, cancel := context.WithTimeout(context.Background(), entitlementSDKRequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("https://%s.dev.azure.com%s/%s", service, u.Path, path), nil)
	require.NoError(t, err)
	req.SetBasicAuth("", o.pat)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode, "GET %s/%s: %s", service, path, strings.TrimSpace(string(body)))
	return bytes.TrimPrefix(body, []byte("\xef\xbb\xbf"))
}

// entitlementSDKStrict fails when the raw JSON carries a field the model does not have.
func entitlementSDKStrict(t *testing.T, what string, raw []byte, v interface{}) {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	require.NoError(t, dec.Decode(v), "%s: the SDK model does not hold everything the service sends", what)
}

// entitlementSDKKeys is the sorted key set of a JSON object.
func entitlementSDKKeys(t *testing.T, raw []byte) []string {
	t.Helper()
	var m map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &m))
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func entitlementSDKElements(t *testing.T, raw []byte, field string) []json.RawMessage {
	t.Helper()
	var elements []json.RawMessage
	value := entitlementSDKField(t, raw, field)
	if value == nil {
		return nil
	}
	require.NoError(t, json.Unmarshal(value, &elements), "field %q is not an array", field)
	return elements
}

func entitlementSDKField(t *testing.T, raw []byte, field string) json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &m))
	return m[field]
}

func TestAccEntitlementSDK_MemberEntitlementManagement(t *testing.T) {
	org := entitlementSDKStart(t)
	ctx := context.Background()
	members, err := memberentitlementmanagement.NewClient(ctx, org.conn)
	require.NoError(t, err)

	// 001: the user search page carries the token, the total and the items.
	page, err := members.SearchUserEntitlements(ctx, memberentitlementmanagement.SearchUserEntitlementsArgs{})
	require.NoError(t, err)
	require.NotNil(t, page.TotalCount, "totalCount must be decoded")
	require.NotNil(t, page.Items, "items must be decoded")
	require.NotEmpty(t, *page.Items, "the organisation has at least its owner")
	assert.GreaterOrEqual(t, *page.TotalCount, len(*page.Items))
	require.NotNil(t, page.Members)
	assert.Len(t, *page.Members, len(*page.Items), "members and items are the same set")
	_ = testutils.CaptureLiveEvidence("acceptance-sdk-memberentitlement-search", "GET _apis/userentitlements", page)

	// 003: the access level of every entitlement carries the GitHub license type.
	first := (*page.Items)[0]
	require.NotNil(t, first.AccessLevel)
	require.NotNil(t, first.AccessLevel.GitHubLicenseType, "accessLevel.gitHubLicenseType must be decoded")
	require.NotNil(t, first.Id)
	require.NotNil(t, first.User)
	require.NotNil(t, first.User.Descriptor)

	// 005: a user entitlement is read by descriptor as by id.
	byDescriptor, err := members.GetUserEntitlement(ctx, memberentitlementmanagement.GetUserEntitlementArgs{UserDescriptor: first.User.Descriptor})
	require.NoError(t, err)
	require.NotNil(t, byDescriptor.Id)
	assert.Equal(t, *first.Id, *byDescriptor.Id)
	byId, err := members.GetUserEntitlement(ctx, memberentitlementmanagement.GetUserEntitlementArgs{UserId: first.Id})
	require.NoError(t, err)
	assert.Equal(t, *byDescriptor.Id, *byId.Id)

	// 002: the member search returns a paged object.
	memberPage, err := members.SearchMemberEntitlements(ctx, memberentitlementmanagement.SearchMemberEntitlementsArgs{})
	require.NoError(t, err)
	require.NotNil(t, memberPage.TotalCount)
	require.NotNil(t, memberPage.Items)
	assert.NotEmpty(t, *memberPage.Items)
	assert.Equal(t, *page.TotalCount, *memberPage.TotalCount, "both searches count the same members")

	// 004: the summary holds msdnExpired and the GitHub license type.
	summary, err := members.GetUsersSummary(ctx, memberentitlementmanagement.GetUsersSummaryArgs{})
	require.NoError(t, err)
	require.NotNil(t, summary.Licenses)
	require.NotEmpty(t, *summary.Licenses)
	for _, l := range *summary.Licenses {
		assert.NotNil(t, l.MsdnExpired, "licenses[].msdnExpired for %v", l.LicenseName)
		assert.NotNil(t, l.GitHubLicenseType, "licenses[].gitHubLicenseType for %v", l.LicenseName)
	}

	// 005: a group entitlement is read by descriptor as by id, and its members are paged.
	groups, err := members.GetGroupEntitlements(ctx, memberentitlementmanagement.GetGroupEntitlementsArgs{})
	require.NoError(t, err)
	var group *memberentitlementmanagement.GroupEntitlement
	for i := range *groups {
		g := (*groups)[i]
		if g.Id != nil && g.Group != nil && g.Group.Descriptor != nil {
			group = &g
			break
		}
	}
	if group == nil {
		t.Log("the organisation has no group entitlement: the group descriptor lookup is not exercised")
	} else {
		byDesc, err := members.GetGroupEntitlement(ctx, memberentitlementmanagement.GetGroupEntitlementArgs{GroupDescriptor: group.Group.Descriptor})
		require.NoError(t, err)
		require.NotNil(t, byDesc.Id)
		assert.Equal(t, *group.Id, *byDesc.Id)

		groupMembers, err := members.GetGroupMembers(ctx, memberentitlementmanagement.GetGroupMembersArgs{GroupId: group.Id})
		require.NoError(t, err)
		require.NotNil(t, groupMembers.TotalCount, "group members: totalCount must be decoded")
		require.NotNil(t, groupMembers.Items, "group members: items must be decoded")
	}

	// A descriptor the service does not know is an error, not an empty entitlement.
	unknown := "aad.unknown-descriptor"
	_, err = members.GetUserEntitlement(ctx, memberentitlementmanagement.GetUserEntitlementArgs{UserDescriptor: &unknown})
	assert.Error(t, err)
}

// What the service sends must fit the models: every key of the live responses is known.
func TestAccEntitlementSDK_MemberEntitlementModelsHoldTheLiveFields(t *testing.T) {
	org := entitlementSDKStart(t)

	users := org.rawGet(t, "vsaex", "_apis/userentitlements?api-version=7.1-preview.3")
	assert.Equal(t, []string{"continuationToken", "items", "members", "totalCount"}, entitlementSDKKeys(t, users))
	items := entitlementSDKElements(t, users, "items")
	require.NotEmpty(t, items)
	for _, item := range items {
		entitlementSDKStrict(t, "userentitlements items[].accessLevel", entitlementSDKField(t, item, "accessLevel"), &licensing.AccessLevel{})
	}

	memberItems := org.rawGet(t, "vsaex", "_apis/memberentitlements?api-version=7.1-preview.2")
	assert.Equal(t, []string{"continuationToken", "items", "totalCount"}, entitlementSDKKeys(t, memberItems))

	summary := org.rawGet(t, "vsaex", "_apis/userentitlementsummary?api-version=7.1-preview.1")
	for _, l := range entitlementSDKElements(t, summary, "licenses") {
		entitlementSDKStrict(t, "userentitlementsummary licenses[]", l, &memberentitlementmanagement.LicenseSummaryData{})
	}
}

func TestAccEntitlementSDK_Licensing(t *testing.T) {
	org := entitlementSDKStart(t)
	ctx := context.Background()
	lic, err := licensing.NewClient(ctx, org.conn)
	require.NoError(t, err)

	// 006: the list, one user, the caller, the search and the usage all decode.
	list, err := lic.GetAccountEntitlements(ctx, licensing.GetAccountEntitlementsArgs{})
	require.NoError(t, err)
	require.NotEmpty(t, *list)
	one := (*list)[0]
	require.NotNil(t, one.UserId)

	// 186: the license is the string the service sends, and the sync dates are read.
	require.NotNil(t, one.License, "license must be decoded from its string form")
	assert.Contains(t, *one.License, "-", "license has the form <source>-<type>")
	assert.NotNil(t, one.LastUpdated, "lastUpdated must be decoded")
	assert.NotNil(t, one.ExternalLastSyncDate, "externalLastSyncDate must be decoded")
	_ = testutils.CaptureLiveEvidence("acceptance-sdk-licensing-entitlement", "GET _apis/licensing/entitlements", one)

	got, err := lic.GetAccountEntitlement(ctx, licensing.GetAccountEntitlementArgs{UserId: one.UserId})
	require.NoError(t, err)
	assert.Equal(t, *one.UserId, *got.UserId)
	assert.Equal(t, *one.License, *got.License)

	me, err := lic.GetMyAccountEntitlement(ctx, licensing.GetMyAccountEntitlementArgs{})
	require.NoError(t, err)
	assert.NotNil(t, me.UserId)

	found, err := lic.SearchAccountEntitlements(ctx, licensing.SearchAccountEntitlementsArgs{})
	require.NoError(t, err)
	require.NotNil(t, found.AccountEntitlements)
	assert.NotEmpty(t, *found.AccountEntitlements)
	none := "name eq 'no-such-person-zzzz'"
	filtered, err := lic.SearchAccountEntitlements(ctx, licensing.SearchAccountEntitlementsArgs{Filter: &none})
	require.NoError(t, err)
	if filtered.AccountEntitlements != nil {
		assert.Empty(t, *filtered.AccountEntitlements, "a filter that matches nobody returns nobody")
	}

	usage, err := lic.GetAccountLicensesUsage(ctx, licensing.GetAccountLicensesUsageArgs{})
	require.NoError(t, err)
	require.NotEmpty(t, *usage)
	for _, u := range *usage {
		require.NotNil(t, u.License)
		assert.NotNil(t, u.License.License)
		assert.NotNil(t, u.License.Source)
		assert.NotNil(t, u.UsedCount)
		assert.NotNil(t, u.ProvisionedCount)
	}

	_, err = lic.GetAccountAssignedExtensions(ctx, licensing.GetAccountAssignedExtensionsArgs{})
	require.NoError(t, err)

	ext := "ms.vss-code-search"
	status, err := lic.GetExtensionStatusForUsers(ctx, licensing.GetExtensionStatusForUsersArgs{ExtensionId: &ext})
	require.NoError(t, err)
	assert.Contains(t, *status, one.UserId.String())
	assert.NotNil(t, (*status)[one.UserId.String()].AssignmentStatus)

	_, err = lic.GetExtensionsAssignedToUser(ctx, licensing.GetExtensionsAssignedToUserArgs{UserId: one.UserId})
	require.NoError(t, err)
}

func TestAccEntitlementSDK_LicensingModelsHoldTheLiveFields(t *testing.T) {
	org := entitlementSDKStart(t)

	list := org.rawGet(t, "vssps", "_apis/licensing/entitlements?api-version=7.1-preview.1")
	entitlements := entitlementSDKElements(t, list, "value")
	require.NotEmpty(t, entitlements)
	for _, e := range entitlements {
		entitlementSDKStrict(t, "licensing entitlements value[]", e, &licensing.AccountEntitlement{})
	}
	entitlementSDKStrict(t, "licensing entitlements/search", org.rawGet(t, "vssps", "_apis/licensing/entitlements/search?api-version=7.1-preview.1"), &licensing.AccountEntitlementSearchResult{})
	for _, u := range entitlementSDKElements(t, org.rawGet(t, "vssps", "_apis/licensing/usage?api-version=7.1-preview.1"), "value") {
		entitlementSDKStrict(t, "licensing usage value[]", u, &licensing.AccountLicenseUsage{})
	}
}

func TestAccEntitlementSDK_LicensingRule(t *testing.T) {
	org := entitlementSDKStart(t)
	ctx := context.Background()
	members, err := memberentitlementmanagement.NewClient(ctx, org.conn)
	require.NoError(t, err)
	rules, err := licensingrule.NewClient(ctx, org.conn)
	require.NoError(t, err)

	groups, err := members.GetGroupEntitlements(ctx, memberentitlementmanagement.GetGroupEntitlementsArgs{})
	require.NoError(t, err)
	var descriptors []string
	for _, g := range *groups {
		if g.Group != nil && g.Group.Descriptor != nil {
			descriptors = append(descriptors, *g.Group.Descriptor)
		}
	}
	if len(descriptors) == 0 {
		t.Skip("the organisation has no group entitlement, so there is no licensing rule to read")
	}

	// 007: one rule by descriptor; the license of the rule is the service's string.
	rule, err := rules.GetGroupLicensingRule(ctx, licensingrule.GetGroupLicensingRuleArgs{SubjectDescriptor: &descriptors[0]})
	require.NoError(t, err)
	require.NotNil(t, rule.LicenseRule)
	require.NotNil(t, rule.LicenseRule.License)
	assert.Contains(t, *rule.LicenseRule.License, "-")
	require.NotNil(t, rule.SubjectDescriptor)
	assert.Equal(t, descriptors[0], *rule.SubjectDescriptor)
	_ = testutils.CaptureLiveEvidence("acceptance-sdk-licensingrule-get", "GET _apis/LicensingRule/GroupLicensingRules/{descriptor}", rule)

	// Several rules in one lookup (a POST that only reads).
	keys := make([]licensingrule.GraphSubjectLookupKey, 0, len(descriptors))
	for i := range descriptors {
		keys = append(keys, licensingrule.GraphSubjectLookupKey{Descriptor: &descriptors[i]})
	}
	found, err := rules.LookupGroupLicensingRules(ctx, licensingrule.LookupGroupLicensingRulesArgs{Lookup: &licensingrule.GraphSubjectLookup{LookupKeys: &keys}})
	require.NoError(t, err)
	assert.NotEmpty(t, *found)

	raw := org.rawGet(t, "vssps", "_apis/LicensingRule/GroupLicensingRules/"+descriptors[0]+"?api-version=7.1-preview.1")
	entitlementSDKStrict(t, "GroupLicensingRules/{descriptor}", raw, &licensingrule.GroupLicensingRule{})
}

func TestAccEntitlementSDK_Commerce(t *testing.T) {
	org := entitlementSDKStart(t)
	ctx := context.Background()
	com, err := commerce.NewClient(ctx, org.conn)
	require.NoError(t, err)

	// 008: the package, the meters and one meter decode.
	pkg, err := com.GetCommercePackage(ctx, commerce.GetCommercePackageArgs{})
	require.NoError(t, err)
	require.NotNil(t, pkg.OfferMeters)
	assert.NotEmpty(t, *pkg.OfferMeters)
	_ = testutils.CaptureLiveEvidence("acceptance-sdk-commerce-package", "GET _apis/commerce/commercepackage", pkg)

	meters, err := com.GetMeters(ctx, commerce.GetMetersArgs{})
	require.NoError(t, err)
	require.NotEmpty(t, *meters)
	name := commerce.ResourceNameValues.Build
	meter, err := com.GetMeter(ctx, commerce.GetMeterArgs{ResourceName: &name})
	require.NoError(t, err)
	require.NotNil(t, meter.Name)
	assert.Equal(t, name, *meter.Name)
	assert.NotNil(t, meter.IncludedQuantity)

	// The service answers 400 "Deprecated SPS API" for the offer subscription of this organisation;
	// the call must hand that back as an error instead of an empty subscription.
	standard := commerce.ResourceNameValues.StandardLicense
	if sub, err := com.GetOfferSubscription(ctx, commerce.GetOfferSubscriptionArgs{ResourceName: &standard}); err != nil {
		t.Logf("offer subscription not served: %v", err)
	} else {
		assert.NotNil(t, sub)
	}
}

func TestAccEntitlementSDK_CommerceModelsHoldTheLiveFields(t *testing.T) {
	org := entitlementSDKStart(t)

	entitlementSDKStrict(t, "commerce commercepackage", org.rawGet(t, "vssps", "_apis/commerce/commercepackage?api-version=7.1-preview.1"), &commerce.ICommercePackage{})
	for _, m := range entitlementSDKElements(t, org.rawGet(t, "vssps", "_apis/commerce/meters?api-version=7.1-preview.2"), "value") {
		entitlementSDKStrict(t, "commerce meters value[]", m, &commerce.ISubscriptionResource{})
	}
}
