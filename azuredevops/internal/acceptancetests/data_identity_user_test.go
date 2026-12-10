//go:build (all || data_identity_user) && !exclude_data_identity_user

package acceptancetests

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const identityUserDSNode = "data.betterado_identity_user.test"

// identityUserDSGroupName is the built-in organisation group used as the
// membership subject; it exists in every organisation.
const identityUserDSGroupName = "Project Collection Administrators"

func identityUserDSClient(t *testing.T) *client.AggregatedClient {
	t.Helper()
	c, err := client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
	if err != nil {
		t.Fatalf("building the Azure DevOps client: %v", err)
	}
	return c
}

func identityUserDSProp(user identity.Identity, key string) string {
	props, ok := user.Properties.(map[string]interface{})
	if !ok {
		return ""
	}
	switch v := props[key].(type) {
	case string:
		return v
	case map[string]interface{}:
		if s, ok := v["$value"].(string); ok {
			return s
		}
	}
	return ""
}

// identityUserDSSubject finds, read-only, a real user in the organisation to
// look up: a non-group member of the Project Collection Administrators group
// that has a mail address and an account name. Nothing is created and no name
// is hard-coded; the test skips when there is no such user.
func identityUserDSSubject(t *testing.T) identity.Identity {
	t.Helper()
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("acceptance tests skipped unless env 'TF_ACC' set")
	}
	testutils.PreCheck(t, nil)

	clients := identityUserDSClient(t)
	search := identity.ReadIdentitiesArgs{
		SearchFilter:    identityUserDSPtrString("LocalGroupName"),
		FilterValue:     identityUserDSPtrString(identityUserDSGroupName),
		QueryMembership: identityUserDSPtrQueryMembership(identity.QueryMembershipValues.Direct),
	}
	groups, err := clients.IdentityClient.ReadIdentities(context.Background(), search)
	if err != nil {
		t.Fatalf("reading the %s group: %v", identityUserDSGroupName, err)
	}
	if groups == nil || len(*groups) == 0 || (*groups)[0].MemberIds == nil {
		t.Skip("the " + identityUserDSGroupName + " group has no members to use as a lookup subject")
	}
	ids := make([]string, 0, len(*(*groups)[0].MemberIds))
	for _, id := range *(*groups)[0].MemberIds {
		ids = append(ids, id.String())
	}
	members, err := clients.IdentityClient.ReadIdentities(context.Background(), identity.ReadIdentitiesArgs{
		IdentityIds: identityUserDSPtrString(strings.Join(ids, ",")),
	})
	if err != nil {
		t.Fatalf("reading the members of %s: %v", identityUserDSGroupName, err)
	}
	if members != nil {
		for _, m := range *members {
			if (m.IsContainer != nil && *m.IsContainer) || m.Id == nil || m.ProviderDisplayName == nil {
				continue
			}
			if identityUserDSProp(m, "Mail") != "" && identityUserDSProp(m, "Account") != "" {
				return m
			}
		}
	}
	t.Skip("no user with a mail address and an account name among the " + identityUserDSGroupName + " members")
	return identity.Identity{}
}

func identityUserDSPtrString(s string) *string { return &s }

func identityUserDSPtrQueryMembership(q identity.QueryMembership) *identity.QueryMembership {
	return &q
}

// identityUserDSCheckReadBack re-reads the identity named by the data source's
// id from the service and asserts every attribute the data source exposes.
func identityUserDSCheckReadBack(t *testing.T, searchFilter, name string, queryMembership *identity.QueryMembership) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[identityUserDSNode]
		if !ok {
			return fmt.Errorf("%s not found in state", identityUserDSNode)
		}
		attrs := res.Primary.Attributes

		clients := identityUserDSClient(t)
		found, err := clients.IdentityClient.ReadIdentities(context.Background(), identity.ReadIdentitiesArgs{
			SearchFilter:    &searchFilter,
			FilterValue:     &name,
			QueryMembership: queryMembership,
		})
		if err != nil {
			return fmt.Errorf("reading the identity back: %w", err)
		}
		var api *identity.Identity
		if found != nil {
			for i := range *found {
				if (*found)[i].Id != nil && (*found)[i].Id.String() == attrs["id"] {
					api = &(*found)[i]
				}
			}
		}
		if api == nil {
			return fmt.Errorf("identity %s not returned by the service for %s %q", attrs["id"], searchFilter, name)
		}

		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		_ = testutils.CaptureLiveEvidence("acceptance-data-identity-user",
			fmt.Sprintf("%s/_apis/identities?searchFilter=%s&filterValue=%s&api-version=7.1-preview.1", orgURL, searchFilter, url.QueryEscape(name)), api)

		var checks []resource.TestCheckFunc
		str := func(attr string, v *string) {
			if v != nil {
				checks = append(checks, resource.TestCheckResourceAttr(identityUserDSNode, attr, *v))
			} else {
				checks = append(checks, resource.TestCheckNoResourceAttr(identityUserDSNode, attr))
			}
		}
		num := func(attr string, v *int) {
			if v != nil {
				checks = append(checks, resource.TestCheckResourceAttr(identityUserDSNode, attr, strconv.Itoa(*v)))
			} else {
				checks = append(checks, resource.TestCheckNoResourceAttr(identityUserDSNode, attr))
			}
		}
		// The service omits a flag that is false; the data source reports it as false.
		flag := func(attr string, v *bool) {
			checks = append(checks, resource.TestCheckResourceAttr(identityUserDSNode, attr, strconv.FormatBool(v != nil && *v)))
		}
		list := func(attr string, values *[]string) {
			if values == nil {
				checks = append(checks, resource.TestCheckNoResourceAttr(identityUserDSNode, attr+".#"))
				return
			}
			checks = append(checks, resource.TestCheckResourceAttr(identityUserDSNode, attr+".#", strconv.Itoa(len(*values))))
			for i, v := range *values {
				checks = append(checks, resource.TestCheckResourceAttr(identityUserDSNode, fmt.Sprintf("%s.%d", attr, i), v))
			}
		}

		str("descriptor", api.Descriptor)
		str("subject_descriptor", api.SubjectDescriptor)
		str("provider_display_name", api.ProviderDisplayName)
		str("custom_display_name", api.CustomDisplayName)
		str("social_descriptor", api.SocialDescriptor)
		flag("is_active", api.IsActive)
		flag("is_container", api.IsContainer)
		num("meta_type_id", api.MetaTypeId)
		num("resource_version", api.ResourceVersion)
		num("unique_user_id", api.UniqueUserId)
		if api.MasterId != nil {
			checks = append(checks, resource.TestCheckResourceAttr(identityUserDSNode, "master_id", api.MasterId.String()))
		} else {
			checks = append(checks, resource.TestCheckNoResourceAttr(identityUserDSNode, "master_id"))
		}
		list("member_of", api.MemberOf)
		list("members", api.Members)
		if api.MemberIds != nil {
			ids := make([]string, 0, len(*api.MemberIds))
			for _, id := range *api.MemberIds {
				ids = append(ids, id.String())
			}
			list("member_ids", &ids)
		} else {
			list("member_ids", nil)
		}

		props := map[string]string{}
		if bag, ok := api.Properties.(map[string]interface{}); ok {
			for key, entry := range bag {
				if wrapped, ok := entry.(map[string]interface{}); ok && wrapped["$value"] != nil {
					props[key] = identityUserDSProp(*api, key)
				}
			}
		}
		checks = append(checks, resource.TestCheckResourceAttr(identityUserDSNode, "properties.%", strconv.Itoa(len(props))))
		for key, v := range props {
			checks = append(checks, resource.TestCheckResourceAttr(identityUserDSNode, "properties."+key, v))
		}
		return resource.ComposeTestCheckFunc(checks...)(s)
	}
}

// identityUserDSLookupTest looks a user up by one search filter, reads it back
// from the service and re-plans to prove the data source is idempotent.
func identityUserDSLookupTest(t *testing.T, searchFilter string, nameOf func(identity.Identity) string) {
	subject := identityUserDSSubject(t)
	name := nameOf(subject)
	config := hclIdentityUserDSLookup(name, searchFilter)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(identityUserDSNode, "name", name),
					resource.TestCheckResourceAttr(identityUserDSNode, "search_filter", effectiveIdentityUserDSFilter(searchFilter)),
					resource.TestCheckResourceAttr(identityUserDSNode, "id", subject.Id.String()),
					resource.TestCheckResourceAttr(identityUserDSNode, "is_container", "false"),
					resource.TestCheckResourceAttrSet(identityUserDSNode, "descriptor"),
					resource.TestCheckResourceAttrSet(identityUserDSNode, "subject_descriptor"),
					resource.TestCheckResourceAttrSet(identityUserDSNode, "provider_display_name"),
					resource.TestCheckResourceAttrSet(identityUserDSNode, "is_active"),
					resource.TestCheckResourceAttrSet(identityUserDSNode, "meta_type_id"),
					resource.TestCheckResourceAttrSet(identityUserDSNode, "resource_version"),
					resource.TestCheckResourceAttrSet(identityUserDSNode, "properties.Account"),
					resource.TestCheckResourceAttrSet(identityUserDSNode, "properties.Mail"),
					identityUserDSCheckReadBack(t, effectiveIdentityUserDSFilter(searchFilter), name, nil),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func effectiveIdentityUserDSFilter(searchFilter string) string {
	if searchFilter == "" {
		return "General"
	}
	return searchFilter
}

func TestAccIdentityUsersDataSource_general(t *testing.T) {
	identityUserDSLookupTest(t, "", func(u identity.Identity) string { return *u.ProviderDisplayName })
}

func TestAccIdentityUsersDataSource_mailAddress(t *testing.T) {
	identityUserDSLookupTest(t, "MailAddress", func(u identity.Identity) string { return identityUserDSProp(u, "Mail") })
}

func TestAccIdentityUsersDataSource_displayName(t *testing.T) {
	identityUserDSLookupTest(t, "DisplayName", func(u identity.Identity) string {
		if u.CustomDisplayName != nil && *u.CustomDisplayName != "" {
			return *u.CustomDisplayName
		}
		return *u.ProviderDisplayName
	})
}

func TestAccIdentityUsersDataSource_accountName(t *testing.T) {
	identityUserDSLookupTest(t, "AccountName", func(u identity.Identity) string { return identityUserDSProp(u, "Account") })
}

// TestAccIdentityUsersDataSource_groupMembership looks the built-in Project
// Collection Administrators group up with LocalGroupName and asks for its
// direct membership, exercising query_membership, properties_filter,
// include_restricted_visibility and options.
func TestAccIdentityUsersDataSource_groupMembership(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("acceptance tests skipped unless env 'TF_ACC' set")
	}
	direct := identity.QueryMembershipValues.Direct

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclIdentityUserDSGroupMembership("direct"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(identityUserDSNode, "search_filter", "LocalGroupName"),
					resource.TestCheckResourceAttr(identityUserDSNode, "is_container", "true"),
					resource.TestMatchResourceAttr(identityUserDSNode, "provider_display_name", regexp.MustCompile(`\\`+identityUserDSGroupName+`$`)),
					resource.TestMatchResourceAttr(identityUserDSNode, "member_ids.#", regexp.MustCompile(`^[1-9][0-9]*$`)),
					resource.TestMatchResourceAttr(identityUserDSNode, "members.#", regexp.MustCompile(`^[1-9][0-9]*$`)),
					resource.TestMatchResourceAttr(identityUserDSNode, "member_of.#", regexp.MustCompile(`^[1-9][0-9]*$`)),
					resource.TestCheckResourceAttr(identityUserDSNode, "properties.Account", identityUserDSGroupName),
					identityUserDSCheckReadBack(t, "LocalGroupName", identityUserDSGroupName, &direct),
				),
			},
			{
				Config:             hclIdentityUserDSGroupMembership("direct"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Without query_membership the service returns no membership.
			{
				Config: hclIdentityUserDSGroupMembership(""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr(identityUserDSNode, "member_ids.#"),
					resource.TestCheckNoResourceAttr(identityUserDSNode, "members.#"),
					resource.TestCheckNoResourceAttr(identityUserDSNode, "member_of.#"),
					resource.TestCheckResourceAttr(identityUserDSNode, "is_container", "true"),
				),
			},
		},
	})
}

func TestAccIdentityUsersDataSource_notFound(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclIdentityUserDSLookup(testutils.GenerateResourceName(), "DisplayName"),
				ExpectError: regexp.MustCompile(`Could not find user`),
			},
		},
	})
}

func TestAccIdentityUsersDataSource_invalidInput(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclIdentityUserDSLookup("someone", "Email"),
				ExpectError: regexp.MustCompile(`search_filter`),
			},
			{
				Config:      hclIdentityUserDSLookup("", "General"),
				ExpectError: regexp.MustCompile(`must not be empty or blank`),
			},
		},
	})
}

func hclIdentityUserDSLookup(name, searchFilter string) string {
	if searchFilter == "" {
		return fmt.Sprintf(`
data "betterado_identity_user" "test" {
  name = %[1]q
}
`, name)
	}
	return fmt.Sprintf(`
data "betterado_identity_user" "test" {
  name          = %[1]q
  search_filter = %[2]q
}
`, name, searchFilter)
}

func hclIdentityUserDSGroupMembership(queryMembership string) string {
	if queryMembership == "" {
		return fmt.Sprintf(`
data "betterado_identity_user" "test" {
  name          = %q
  search_filter = "LocalGroupName"
}
`, identityUserDSGroupName)
	}
	return fmt.Sprintf(`
data "betterado_identity_user" "test" {
  name                          = %q
  search_filter                 = "LocalGroupName"
  query_membership              = %q
  properties_filter             = "*"
  include_restricted_visibility = true
  options                       = "filterIllegalMemberships"
}
`, identityUserDSGroupName, queryMembership)
}
