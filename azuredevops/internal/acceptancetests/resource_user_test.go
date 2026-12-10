//go:build (all || resource_user) && !exclude_resource_user

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// The operator-supplied identities the user tests add to the organisation. Each
// test skips when its variable is absent: adding a user adds a real person.
const (
	userResourceTestEnv            = "AZDO_TEST_AAD_USER_EMAIL"
	userResourcePrincipalNameEnv   = "AZDO_TEST_AAD_USER_PRINCIPAL_NAME"
	userResourceOriginIDEnv        = "AZDO_TEST_AAD_USER_ORIGIN_ID"
	userResourceOriginEnv          = "AZDO_TEST_AAD_USER_ORIGIN"
	userResourceMappingOriginIDEnv = "AZDO_TEST_AAD_USER_MAPPING_ORIGIN_ID"
)

// TestAccUserResource_basic adds a user to the organisation by mail address,
// joins it to a group, moves it to another group and removes it again.
//
// It adds a real person to the organisation, so it runs only when
// AZDO_TEST_AAD_USER_EMAIL names an operator-supplied identity that is not yet
// a user of the organisation: destroying the resource removes the user, and the
// test must remove only what it created.
func TestAccUserResource_basic(t *testing.T) {
	email := os.Getenv(userResourceTestEnv)
	if email == "" {
		t.Skip("Skip test due to AZDO_TEST_AAD_USER_EMAIL not set")
	}
	tfNode := "betterado_user.test"
	groupName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			testutils.PreCheck(t, &[]string{userResourceTestEnv})
			userResourceSkipIfExists(t, email)
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             userResourceCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclUserResourceBasic(email, groupName, "first"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "mail_address", email),
					resource.TestCheckResourceAttrSet(tfNode, "descriptor"),
					resource.TestCheckResourceAttrSet(tfNode, "origin"),
					resource.TestCheckResourceAttrSet(tfNode, "origin_id"),
					resource.TestCheckResourceAttrSet(tfNode, "principal_name"),
					resource.TestCheckResourceAttrSet(tfNode, "user_id"),
					resource.TestCheckResourceAttrSet(tfNode, "subject_kind"),
					resource.TestCheckResourceAttr(tfNode, "member_of.#", "1"),
					userResourceCheckLive(tfNode, "betterado_group.first", "betterado_group.second"),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclUserResourceBasic(email, groupName, "first"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: the user moves to the other group and keeps its descriptor.
			{
				Config: hclUserResourceBasic(email, groupName, "second"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "member_of.#", "1"),
					userResourceCheckLive(tfNode, "betterado_group.second", "betterado_group.first"),
				),
			},
			{
				Config:             hclUserResourceBasic(email, groupName, "second"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"member_of"},
			},
		},
	})
}

// TestAccUserResource_userID creates a user with a caller-chosen storage key
// (user_id) and asserts the service holds the user under exactly that key.
//
// It adds a real person to the organisation, so it runs only when
// AZDO_TEST_AAD_USER_EMAIL names an operator-supplied identity that is not yet
// a user of the organisation. It is serial: it uses the same identity as the
// other tests of this file.
func TestAccUserResource_userID(t *testing.T) {
	email := os.Getenv(userResourceTestEnv)
	if email == "" {
		t.Skip("Skip test due to AZDO_TEST_AAD_USER_EMAIL not set")
	}
	tfNode := "betterado_user.test"
	storageKey := uuid.NewString()
	config := fmt.Sprintf("resource \"betterado_user\" \"test\" {\n  mail_address = %q\n  user_id      = %q\n}\n", email, storageKey)

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testutils.PreCheck(t, &[]string{userResourceTestEnv})
			userResourceSkipIfExists(t, email)
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             userResourceCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "user_id", storageKey),
					resource.TestCheckResourceAttr(tfNode, "mail_address", email),
					userResourceCheckAPI(tfNode, func(user *graph.GraphUser, apiStorageKey string) error {
						if !strings.EqualFold(apiStorageKey, storageKey) {
							return fmt.Errorf("the service holds the user under storage key %s, expected the configured %s", apiStorageKey, storageKey)
						}
						return nil
					}),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
			{ResourceName: tfNode, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"member_of"}},
		},
	})
}

// TestAccUserResource_principalName creates a user by principal name (UPN) and
// asserts the service reports that principal name.
//
// It adds a real person to the organisation, so it runs only when
// AZDO_TEST_AAD_USER_PRINCIPAL_NAME names an operator-supplied identity that is
// not yet a user of the organisation.
func TestAccUserResource_principalName(t *testing.T) {
	upn := os.Getenv(userResourcePrincipalNameEnv)
	if upn == "" {
		t.Skip("Skip test due to AZDO_TEST_AAD_USER_PRINCIPAL_NAME not set")
	}
	tfNode := "betterado_user.test"
	config := fmt.Sprintf("resource \"betterado_user\" \"test\" {\n  principal_name = %q\n}\n", upn)

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testutils.PreCheck(t, &[]string{userResourcePrincipalNameEnv})
			userResourceSkipIfExists(t, upn)
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             userResourceCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "principal_name", upn),
					resource.TestCheckResourceAttrSet(tfNode, "descriptor"),
					resource.TestCheckResourceAttrSet(tfNode, "origin_id"),
					resource.TestCheckResourceAttrSet(tfNode, "user_id"),
					userResourceCheckAPI(tfNode, func(user *graph.GraphUser, _ string) error {
						if !strings.EqualFold(converter.ToString(user.PrincipalName, ""), upn) {
							return fmt.Errorf("the service reports principal name %v, expected %s", user.PrincipalName, upn)
						}
						return nil
					}),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
			{ResourceName: tfNode, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"member_of"}},
		},
	})
}

// TestAccUserResource_originID creates a user by origin_id and origin and
// asserts the service reports both.
//
// It adds a real person to the organisation, so it runs only when
// AZDO_TEST_AAD_USER_ORIGIN_ID and AZDO_TEST_AAD_USER_ORIGIN name an
// operator-supplied identity that is not yet a user of the organisation.
func TestAccUserResource_originID(t *testing.T) {
	originID, origin := os.Getenv(userResourceOriginIDEnv), os.Getenv(userResourceOriginEnv)
	if originID == "" || origin == "" {
		t.Skip("Skip test due to AZDO_TEST_AAD_USER_ORIGIN_ID or AZDO_TEST_AAD_USER_ORIGIN not set")
	}
	tfNode := "betterado_user.test"
	config := fmt.Sprintf("resource \"betterado_user\" \"test\" {\n  origin_id = %q\n  origin    = %q\n}\n", originID, origin)

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testutils.PreCheck(t, &[]string{userResourceOriginIDEnv, userResourceOriginEnv})
			userResourceSkipIfExists(t, originID)
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             userResourceCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "origin_id", originID),
					resource.TestCheckResourceAttr(tfNode, "origin", origin),
					resource.TestCheckResourceAttrSet(tfNode, "descriptor"),
					resource.TestCheckResourceAttrSet(tfNode, "user_id"),
					userResourceCheckAPI(tfNode, func(user *graph.GraphUser, _ string) error {
						if !strings.EqualFold(converter.ToString(user.OriginId, ""), originID) || !strings.EqualFold(converter.ToString(user.Origin, ""), origin) {
							return fmt.Errorf("the service reports origin %v and origin id %v, expected %s and %s", user.Origin, user.OriginId, origin, originID)
						}
						return nil
					}),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
			{ResourceName: tfNode, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"member_of"}},
		},
	})
}

// TestAccUserResource_updateMapping creates a user by mail address, then maps it
// in place to a second identity with update_mapping and asserts the user keeps
// its descriptor while the service reports the new origin id.
//
// The service is not known to accept this PATCH for every tenant; the test is
// the way to find out. It adds a real person to the organisation, so it runs
// only when AZDO_TEST_AAD_USER_EMAIL and AZDO_TEST_AAD_USER_MAPPING_ORIGIN_ID
// name two operator-supplied identities that are not yet users of the
// organisation.
func TestAccUserResource_updateMapping(t *testing.T) {
	email, mappedOriginID := os.Getenv(userResourceTestEnv), os.Getenv(userResourceMappingOriginIDEnv)
	if email == "" || mappedOriginID == "" {
		t.Skip("Skip test due to AZDO_TEST_AAD_USER_EMAIL or AZDO_TEST_AAD_USER_MAPPING_ORIGIN_ID not set")
	}
	tfNode := "betterado_user.test"
	created := fmt.Sprintf("resource \"betterado_user\" \"test\" {\n  mail_address = %q\n}\n", email)
	mapped := fmt.Sprintf("resource \"betterado_user\" \"test\" {\n  update_mapping = {\n    origin_id = %q\n  }\n}\n", mappedOriginID)
	var descriptor string

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testutils.PreCheck(t, &[]string{userResourceTestEnv, userResourceMappingOriginIDEnv})
			userResourceSkipIfExists(t, email, mappedOriginID)
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             userResourceCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: created,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "mail_address", email),
					func(s *terraform.State) error {
						descriptor = s.RootModule().Resources[tfNode].Primary.Attributes["descriptor"]
						return nil
					},
					userResourceCheckAPI(tfNode, func(user *graph.GraphUser, _ string) error {
						if strings.EqualFold(converter.ToString(user.OriginId, ""), mappedOriginID) {
							return fmt.Errorf("the user already has the origin id %s it is to be mapped to", mappedOriginID)
						}
						return nil
					}),
				),
			},
			{
				Config: mapped,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "update_mapping.origin_id", mappedOriginID),
					resource.TestCheckResourceAttr(tfNode, "origin_id", mappedOriginID),
					func(s *terraform.State) error {
						if got := s.RootModule().Resources[tfNode].Primary.Attributes["descriptor"]; got != descriptor {
							return fmt.Errorf("mapping replaced the user: descriptor %s, expected %s", got, descriptor)
						}
						return nil
					},
					userResourceCheckAPI(tfNode, func(user *graph.GraphUser, _ string) error {
						if !strings.EqualFold(converter.ToString(user.OriginId, ""), mappedOriginID) {
							return fmt.Errorf("the service reports origin id %v, expected the mapped %s", user.OriginId, mappedOriginID)
						}
						return nil
					}),
				),
			},
			{Config: mapped, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccUserResource_invalidConfig checks at plan time that the provider
// rejects a configuration the API cannot act on. A plan calls no user API, so
// nobody is added to the organisation.
func TestAccUserResource_invalidConfig(t *testing.T) {
	const identities = "jane@example.invalid"
	invalid := func(body string, expected string) resource.TestStep {
		return resource.TestStep{
			Config:             fmt.Sprintf("resource \"betterado_user\" \"test\" {\n%s\n}\n", body),
			PlanOnly:           true,
			ExpectNonEmptyPlan: false,
			ExpectError:        regexp.MustCompile(expected),
		}
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			invalid(fmt.Sprintf("  mail_address   = %q\n  principal_name = %q", identities, identities), "(?s)Invalid Attribute Combination"),
			invalid(fmt.Sprintf("  mail_address = %q\n  origin       = \"aad\"", identities), "(?s)Invalid Attribute Combination"),
			invalid(fmt.Sprintf("  mail_address   = %q\n  update_mapping = { origin_id = \"x\" }", identities), "(?s)Invalid Attribute Combination"),
			invalid("  update_mapping = { origin_id = \"x\", principal_name = \"y@example.invalid\" }", "(?s)Invalid Attribute Combination"),
			invalid("  update_mapping = {}", "(?s)Invalid Attribute Combination"),
			invalid(fmt.Sprintf("  mail_address = %q\n  user_id      = \"not-a-uuid\"", identities), `"not-a-uuid"\s+given\s+for\s+"user_id"\s+is\s+not\s+a\s+UUID`),
		},
	})
}

// TestAccUserResource_importExisting imports a user that already belongs to the
// organisation (a Microsoft account, so no Entra tenant is needed) and checks
// what Read puts in state. The import is not persisted, so nothing is applied
// and the user is never destroyed.
func TestAccUserResource_importExisting(t *testing.T) {
	var descriptor string
	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			testutils.PreCheck(t, nil)
			descriptor = userResourceExistingDescriptor(t)
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				// The configuration is not applied by an import; it only has to be valid.
				Config:            "resource \"betterado_user\" \"test\" {\n  mail_address = \"imported@example.invalid\"\n}\n",
				ResourceName:      "betterado_user.test",
				ImportState:       true,
				ImportStateIdFunc: func(*terraform.State) (string, error) { return descriptor, nil },
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 {
						return fmt.Errorf("expected one imported state, got %d", len(states))
					}
					attrs := states[0].Attributes
					for _, name := range []string{"id", "descriptor", "user_id", "origin", "principal_name", "mail_address", "subject_kind"} {
						if attrs[name] == "" {
							return fmt.Errorf("%s is not set after import: %v", name, attrs)
						}
					}
					if attrs["descriptor"] != descriptor || attrs["id"] != descriptor {
						return fmt.Errorf("id and descriptor are %q and %q, expected %q", attrs["id"], attrs["descriptor"], descriptor)
					}
					if attrs["origin"] != "msa" {
						return fmt.Errorf("origin is %q, expected msa", attrs["origin"])
					}
					if _, set := attrs["member_of.#"]; set {
						return fmt.Errorf("a user is not imported with a member_of: %v", attrs)
					}
					return nil
				},
			},
		},
	})
}

// userResourceExistingDescriptor returns the descriptor of a Microsoft-account
// user of the organisation, or fails the test.
func userResourceExistingDescriptor(t *testing.T) string {
	t.Helper()
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("building the client: %v", err)
	}
	token := ""
	for {
		args := graph.ListUsersArgs{}
		if token != "" {
			args.ContinuationToken = &token
		}
		page, err := clients.GraphClient.ListUsers(context.Background(), args)
		if err != nil {
			t.Fatalf("listing users: %v", err)
		}
		if page.GraphUsers != nil {
			for _, u := range *page.GraphUsers {
				if u.Descriptor != nil && strings.EqualFold(converter.ToString(u.Origin, ""), "msa") {
					return *u.Descriptor
				}
			}
		}
		if page.ContinuationToken == nil || len(*page.ContinuationToken) == 0 || (*page.ContinuationToken)[0] == "" {
			t.Skip("Skip test: the organisation has no Microsoft-account user to import")
		}
		token = (*page.ContinuationToken)[0]
	}
}

// userResourceSkipIfExists skips the test when one of the identities (a mail
// address, a principal name or an origin id) is already a user of the
// organisation: the test would adopt it and destroy it.
func userResourceSkipIfExists(t *testing.T, identities ...string) {
	t.Helper()
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("building the client: %v", err)
	}
	token := ""
	for {
		args := graph.ListUsersArgs{}
		if token != "" {
			args.ContinuationToken = &token
		}
		page, err := clients.GraphClient.ListUsers(context.Background(), args)
		if err != nil {
			t.Fatalf("listing users: %v", err)
		}
		if page.GraphUsers != nil {
			for _, u := range *page.GraphUsers {
				for _, identity := range identities {
					if strings.EqualFold(converter.ToString(u.MailAddress, ""), identity) ||
						strings.EqualFold(converter.ToString(u.PrincipalName, ""), identity) ||
						strings.EqualFold(converter.ToString(u.OriginId, ""), identity) {
						t.Skipf("Skip test: %s is already a user of the organisation, and the test would delete it", identity)
					}
				}
			}
		}
		if page.ContinuationToken == nil || len(*page.ContinuationToken) == 0 || (*page.ContinuationToken)[0] == "" {
			return
		}
		token = (*page.ContinuationToken)[0]
	}
}

// userResourceCheckAPI reads the user and its storage key back from the Graph
// API and hands them to expect.
func userResourceCheckAPI(tfNode string, expect func(user *graph.GraphUser, storageKey string) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		descriptor := res.Primary.Attributes["descriptor"]
		user, err := clients.GraphClient.GetUser(context.Background(), graph.GetUserArgs{UserDescriptor: &descriptor})
		if err != nil {
			return fmt.Errorf("reading user %s: %w", descriptor, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-user", "GET https://vssps.dev.azure.com/{organization}/_apis/graph/users/{userDescriptor}?api-version=7.1-preview.1", user)
		key, err := clients.GraphClient.GetStorageKey(context.Background(), graph.GetStorageKeyArgs{SubjectDescriptor: &descriptor})
		if err != nil {
			return fmt.Errorf("reading the storage key of %s: %w", descriptor, err)
		}
		if key == nil || key.Value == nil {
			return fmt.Errorf("the service reports no storage key for %s", descriptor)
		}
		return expect(user, key.Value.String())
	}
}

// userResourceCheckLive reads the user back from the Graph API and asserts that
// it is a direct member of the group in present and of none in absent.
func userResourceCheckLive(tfNode, present, absent string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		descriptor := res.Primary.Attributes["descriptor"]
		user, err := clients.GraphClient.GetUser(context.Background(), graph.GetUserArgs{UserDescriptor: &descriptor})
		if err != nil {
			return fmt.Errorf("reading user %s: %w", descriptor, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-user", "GET https://vssps.dev.azure.com/{organization}/_apis/graph/users/{userDescriptor}?api-version=7.1-preview.1", user)
		if want := res.Primary.Attributes["mail_address"]; !strings.EqualFold(converter.ToString(user.MailAddress, ""), want) {
			return fmt.Errorf("the service reports mail address %v, expected %s", user.MailAddress, want)
		}
		key, err := clients.GraphClient.GetStorageKey(context.Background(), graph.GetStorageKeyArgs{SubjectDescriptor: &descriptor})
		if err != nil {
			return fmt.Errorf("reading the storage key of %s: %w", descriptor, err)
		}
		if key == nil || key.Value == nil || !strings.EqualFold(key.Value.String(), res.Primary.Attributes["user_id"]) {
			return fmt.Errorf("the service reports storage key %v, state holds %s", key, res.Primary.Attributes["user_id"])
		}

		memberships, err := clients.GraphClient.ListMemberships(context.Background(), graph.ListMembershipsArgs{
			SubjectDescriptor: &descriptor,
			Direction:         &graph.GraphTraversalDirectionValues.Up,
			Depth:             converter.Int(1),
		})
		if err != nil {
			return fmt.Errorf("listing the groups of %s: %w", descriptor, err)
		}
		parents := map[string]bool{}
		if memberships != nil {
			for _, m := range *memberships {
				if m.ContainerDescriptor != nil {
					parents[*m.ContainerDescriptor] = true
				}
			}
		}
		for node, want := range map[string]bool{present: true, absent: false} {
			group, ok := s.RootModule().Resources[node]
			if !ok {
				return fmt.Errorf("resource %s not found in state", node)
			}
			if parents[group.Primary.Attributes["descriptor"]] != want {
				return fmt.Errorf("the API reports %s as a parent of %s: %t, expected %t", node, tfNode, !want, want)
			}
		}
		return nil
	}
}

// userResourceCheckDestroyed verifies every betterado_user in the state is gone.
func userResourceCheckDestroyed(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return fmt.Errorf("building the client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_user" {
			continue
		}
		if err := userResourceGone(clients, res.Primary.ID); err != nil {
			return err
		}
	}
	return nil
}

func userResourceGone(clients *client.AggregatedClient, descriptor string) error {
	return testutils.EventuallyGone(func() error {
		_, err := clients.GraphClient.GetUser(context.Background(), graph.GetUserArgs{UserDescriptor: &descriptor})
		if err == nil {
			return fmt.Errorf("user %s is still served after destroy", descriptor)
		}
		if utils.ResponseWasNotFound(err) {
			return nil
		}
		return fmt.Errorf("looking up user %s: %w", descriptor, err)
	})
}

func hclUserResourceBasic(email, groupName, memberOf string) string {
	return fmt.Sprintf(`
data "betterado_project" "shared" {
  name = %[3]q
}

resource "betterado_group" "first" {
  scope        = data.betterado_project.shared.id
  display_name = "%[2]s-first"
}

resource "betterado_group" "second" {
  scope        = data.betterado_project.shared.id
  display_name = "%[2]s-second"
}

resource "betterado_user" "test" {
  mail_address = %[1]q
  member_of    = [betterado_group.%[4]s.descriptor]
}
`, email, groupName, SharedFixtureProjectName, memberOf)
}
