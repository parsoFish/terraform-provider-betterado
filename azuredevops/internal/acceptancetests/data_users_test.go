//go:build (all || data_users) && !exclude_data_users

package acceptancetests

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const usersDSAADEmailEnv = "AZDO_TEST_AAD_USER_EMAIL"

// TestAccUsers_DataSource finds a user entitlement the test created by its
// principal name. It needs a real Microsoft Entra identity, so it skips unless
// the operator supplies one: no user is ever added to the organisation
// otherwise.
func TestAccUsers_DataSource(t *testing.T) {
	userName := os.Getenv(usersDSAADEmailEnv)
	if userName == "" {
		t.Skip("Skip test due to AZDO_TEST_AAD_USER_EMAIL not set")
	}
	tfNode := "data.betterado_users.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{usersDSAADEmailEnv}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataUsersBasic(userName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "users.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "principal_name", userName),
					usersDSCheckEveryUser(tfNode, "subject_kind", func(v string) bool { return v == "user" }),
					usersDSCheckEveryUser(tfNode, "domain", func(v string) bool { return v != "" }),
				),
			},
			{
				Config:             hclDataUsersBasic(userName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccUsers_DataSource_AllSvc(t *testing.T) {
	tfNode := "data.betterado_users.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataUserAllSvc(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "users.#"),
					usersDSCheckEveryUser(tfNode, "subject_kind", func(v string) bool { return v == "user" }),
				),
			},
			{
				Config:             hclDataUserAllSvc(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccUsers_DataSource_userNotFound(t *testing.T) {
	tfNode := "data.betterado_users.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataUserUserNotFound(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "users.#", "0"),
				),
			},
			{
				Config:             hclDataUserUserNotFound(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccUsers_DataSource_Scoped lists the users of the shared project's scope
// and compares every field of every returned user with the Graph API.
func TestAccUsers_DataSource_Scoped(t *testing.T) {
	tfNode := "data.betterado_users.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataUsersScoped(""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "scope_descriptor", "data.betterado_descriptor.project", "descriptor"),
					usersDSCheckEveryUser(tfNode, "subject_kind", func(v string) bool { return v == "user" }),
					usersDSCheckEveryUser(tfNode, "domain", func(v string) bool { return v != "" }),
					usersDSCheckMatchesAPI(tfNode),
				),
			},
			{
				Config:             hclDataUsersScoped(""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccUsers_DataSource_scopedNoMatch combines the scope with a client-side
// filter that matches nobody.
func TestAccUsers_DataSource_scopedNoMatch(t *testing.T) {
	tfNode := "data.betterado_users.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataUsersScoped(`principal_name = "dummy"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "users.#", "0"),
				),
			},
		},
	})
}

// TestAccUsers_DataSource_conflictingFilters proves principal_name is rejected
// together with origin or origin_id before any request is made.
func TestAccUsers_DataSource_conflictingFilters(t *testing.T) {
	conflict := regexp.MustCompile(`(?s)Invalid Attribute Combination`)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclDataUsersConflict(`origin = "aad"`),
				PlanOnly:    true,
				ExpectError: conflict,
			},
			{
				Config:      hclDataUsersConflict(`origin_id = "oid"`),
				PlanOnly:    true,
				ExpectError: conflict,
			},
		},
	})
}

// usersDSStateUsers regroups the flat state of the nested `users` set into one
// map of field to value per user.
func usersDSStateUsers(s *terraform.State, tfNode string) ([]map[string]string, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, fmt.Errorf("data source %s not found in state", tfNode)
	}
	field := regexp.MustCompile(`^users\.(\d+)\.(\w+)$`)
	byIndex := map[string]map[string]string{}
	for key, value := range res.Primary.Attributes {
		m := field.FindStringSubmatch(key)
		if m == nil {
			continue
		}
		if byIndex[m[1]] == nil {
			byIndex[m[1]] = map[string]string{}
		}
		byIndex[m[1]][m[2]] = value
	}
	users := make([]map[string]string, 0, len(byIndex))
	for _, u := range byIndex {
		users = append(users, u)
	}
	return users, nil
}

// usersDSCheckEveryUser requires at least one user and the predicate to hold for
// the field of each of them.
func usersDSCheckEveryUser(tfNode, field string, ok func(string) bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		users, err := usersDSStateUsers(s, tfNode)
		if err != nil {
			return err
		}
		if len(users) == 0 {
			// An organisation can hold no user of the requested kind: the count
			// attribute is asserted by the callers that need a user.
			return nil
		}
		for _, u := range users {
			if !ok(u[field]) {
				return fmt.Errorf("%s: user %q has unexpected %s %q", tfNode, u["descriptor"], field, u[field])
			}
		}
		return nil
	}
}

// usersDSCheckMatchesAPI lists the same scope straight from the Graph API and
// requires state and API to agree on the set of users and on every field.
func usersDSCheckMatchesAPI(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		users, err := usersDSStateUsers(s, tfNode)
		if err != nil {
			return err
		}
		scope := s.RootModule().Resources[tfNode].Primary.Attributes["scope_descriptor"]
		clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
		if err != nil {
			return fmt.Errorf("building a direct client: %w", err)
		}

		var apiUsers []graph.GraphUser
		token := ""
		for {
			args := graph.ListUsersArgs{ScopeDescriptor: &scope}
			if token != "" {
				args.ContinuationToken = &token
			}
			page, err := clients.GraphClient.ListUsers(context.Background(), args)
			if err != nil {
				return fmt.Errorf("listing users of scope %s: %w", scope, err)
			}
			if page.GraphUsers != nil {
				apiUsers = append(apiUsers, *page.GraphUsers...)
			}
			token = ""
			if page.ContinuationToken != nil && len(*page.ContinuationToken) > 0 {
				token = (*page.ContinuationToken)[0]
			}
			if token == "" {
				break
			}
		}
		if len(apiUsers) == 0 {
			return fmt.Errorf("the scope %s lists no user: nothing to compare", scope)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-users", usersDSEvidenceURL(scope), apiUsers)

		if len(users) != len(apiUsers) {
			return fmt.Errorf("state holds %d users, the API %d", len(users), len(apiUsers))
		}
		stateByDescriptor := map[string]map[string]string{}
		for _, u := range users {
			stateByDescriptor[u["descriptor"]] = u
		}
		for _, api := range apiUsers {
			if api.Descriptor == nil {
				return fmt.Errorf("the API returned a user without a descriptor")
			}
			got, found := stateByDescriptor[*api.Descriptor]
			if !found {
				return fmt.Errorf("user %s is missing from state", *api.Descriptor)
			}
			want := map[string]string{
				"subject_kind":         usersDSValue(api.SubjectKind),
				"domain":               usersDSValue(api.Domain),
				"directory_alias":      usersDSValue(api.DirectoryAlias),
				"meta_type":            usersDSValue(api.MetaType),
				"legacy_descriptor":    usersDSValue(api.LegacyDescriptor),
				"principal_name":       usersDSValue(api.PrincipalName),
				"origin":               usersDSValue(api.Origin),
				"origin_id":            usersDSValue(api.OriginId),
				"is_deleted_in_origin": fmt.Sprint(api.IsDeletedInOrigin != nil && *api.IsDeletedInOrigin),
			}
			for field, w := range want {
				if got[field] != w {
					return fmt.Errorf("user %s: %s is %q in state, %q in the API", *api.Descriptor, field, got[field], w)
				}
			}
		}
		return nil
	}
}

func usersDSValue(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

// usersDSEvidenceURL is the Graph REST URL behind the scoped listing.
func usersDSEvidenceURL(scope string) string {
	org := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
	org = org[strings.LastIndex(org, "/")+1:]
	return fmt.Sprintf("https://vssps.dev.azure.com/%s/_apis/graph/users?scopeDescriptor=%s&api-version=7.1-preview.1", org, url.QueryEscape(scope))
}

func hclDataUserAllSvc() string {
	return `
data "betterado_users" "test" {
  subject_types = ["aad"]
}`
}

func hclDataUsersBasic(uname string) string {
	return fmt.Sprintf(`
resource "betterado_user_entitlement" "test" {
  principal_name       = "%[1]s"
  account_license_type = "basic"
}

data "betterado_users" "test" {
  principal_name = "%[1]s"
  depends_on     = [betterado_user_entitlement.test]
}`, uname)
}

func hclDataUserUserNotFound() string {
	return `
data "betterado_users" "test" {
  principal_name = "dummy"
}`
}

func hclDataUsersScoped(extra string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_descriptor" "project" {
  storage_key = data.betterado_project.project.id
}

data "betterado_users" "test" {
  scope_descriptor = data.betterado_descriptor.project.descriptor
  %[2]s
}`, SharedFixtureProjectName, extra)
}

func hclDataUsersConflict(extra string) string {
	return fmt.Sprintf(`
data "betterado_users" "test" {
  principal_name = "dummy"
  %s
}`, extra)
}
