//go:build all || entitlementclients

package entitlementclients

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensingrule"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var entitlementClientsLicensingRuleLocations = []entitlementClientsLocation{
	{"6282b958-792b-4f26-b5c8-6d035e02289f", "LicensingRule", "GroupLicensingRulesLookup", "_apis/{area}/{resource}/", "7.2", 1},
	{"1dae9af4-c85d-411b-b0c1-a46afaea1986", "LicensingRule", "GroupLicensingRules", "_apis/{area}/{resource}/{subjectDescriptor}", "7.2", 1},
}

func newEntitlementClientsLicensingRuleClient(t *testing.T, status int, reply string) (licensingrule.Client, *entitlementClientsRecorded) {
	t.Helper()
	srv, last := newEntitlementClientsServer(t, entitlementClientsLicensingRuleLocations, status, reply)
	conn := azuredevops.NewAnonymousConnection(srv.URL)
	return &licensingrule.ClientImpl{Client: *conn.GetClientByUrl(srv.URL)}, last
}

// What GET LicensingRule/GroupLicensingRules/{descriptor} returns: the license is a string.
const entitlementClientsGroupLicensingRule = `{
 "subjectDescriptor":"vssgp.abc",
 "licenseRule":{"license":"Account-Express","status":"applied","lastExecuted":"2025-01-02T03:04:05Z","lastUpdated":"2025-01-01T00:00:00Z"},
 "extensionRules":[{"extensionId":"ms.feed","status":"applied"}]
}`

func TestLicensingRuleClient_GetGroupLicensingRuleDecodesTheStringLicense(t *testing.T) {
	c, last := newEntitlementClientsLicensingRuleClient(t, http.StatusOK, entitlementClientsGroupLicensingRule)
	desc := "vssgp.abc"

	rule, err := c.GetGroupLicensingRule(context.Background(), licensingrule.GetGroupLicensingRuleArgs{SubjectDescriptor: &desc})
	require.NoError(t, err)
	assert.Equal(t, "vssgp.abc", *rule.SubjectDescriptor)
	assert.Equal(t, "Account-Express", *rule.LicenseRule.License)
	assert.Equal(t, licensingrule.GroupLicensingRuleStatusValues.Applied, *rule.LicenseRule.Status)
	require.NotNil(t, rule.LicenseRule.LastExecuted)
	require.NotNil(t, rule.LicenseRule.LastUpdated)
	require.Len(t, *rule.ExtensionRules, 1)
	assert.Equal(t, "ms.feed", *(*rule.ExtensionRules)[0].ExtensionId)
	assert.Equal(t, http.MethodGet, last.method)
	assert.Equal(t, "/_apis/licensingrule/grouplicensingrules/vssgp.abc", strings.ToLower(last.path))
	assert.Contains(t, last.accept, "api-version=7.1-preview.1")

	var strict licensingrule.GroupLicensingRule
	entitlementClientsDecodeStrict(t, entitlementClientsGroupLicensingRule, &strict)
}

func TestLicensingRuleClient_GetGroupLicensingRuleNeedsADescriptor(t *testing.T) {
	c, last := newEntitlementClientsLicensingRuleClient(t, http.StatusOK, `{}`)
	_, err := c.GetGroupLicensingRule(context.Background(), licensingrule.GetGroupLicensingRuleArgs{})
	assert.Error(t, err)
	empty := ""
	_, err = c.GetGroupLicensingRule(context.Background(), licensingrule.GetGroupLicensingRuleArgs{SubjectDescriptor: &empty})
	assert.Error(t, err)
	assert.Empty(t, last.method)
}

func TestLicensingRuleClient_LookupPostsTheDescriptorsAndDecodesTheRules(t *testing.T) {
	c, last := newEntitlementClientsLicensingRuleClient(t, http.StatusOK, `{"count":1,"value":[`+entitlementClientsGroupLicensingRule+`]}`)
	a, b := "vssgp.abc", "vssgp.def"

	rules, err := c.LookupGroupLicensingRules(context.Background(), licensingrule.LookupGroupLicensingRulesArgs{
		Lookup: &licensingrule.GraphSubjectLookup{LookupKeys: &[]licensingrule.GraphSubjectLookupKey{{Descriptor: &a}, {Descriptor: &b}}},
	})
	require.NoError(t, err)
	require.Len(t, *rules, 1)
	assert.Equal(t, "Account-Express", *(*rules)[0].LicenseRule.License)
	assert.Equal(t, http.MethodPost, last.method)
	assert.JSONEq(t, `{"lookupKeys":[{"descriptor":"vssgp.abc"},{"descriptor":"vssgp.def"}]}`, last.body)
	assert.Equal(t, "/_apis/licensingrule/grouplicensingruleslookup/", strings.ToLower(last.path))

	_, err = c.LookupGroupLicensingRules(context.Background(), licensingrule.LookupGroupLicensingRulesArgs{})
	assert.Error(t, err)
}

func TestLicensingRuleClient_RuleUpdateSerialisesTheLicenseAsAString(t *testing.T) {
	lic := "Account-Stakeholder"
	desc := "vssgp.abc"
	body, err := jsonMarshalEntitlementClients(licensingrule.GroupLicensingRuleUpdate{SubjectDescriptor: &desc, License: &lic})
	require.NoError(t, err)
	assert.JSONEq(t, `{"subjectDescriptor":"vssgp.abc","license":"Account-Stakeholder"}`, body)
}
