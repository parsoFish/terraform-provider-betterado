//go:build (all || resource_identity) && !exclude_resource_identity

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	identityResourceNode = "betterado_identity.test"
	// identityResourceOptInEnv names an identity the operator allows the settings tests to
	// change: the service serves a custom display name and properties on users and service
	// identities only, never on project groups, and those belong to the organisation.
	identityResourceOptInEnv = "AZDO_TEST_IDENTITY_ID"
	identityResourceTestProp = "betterado_acc_test"
)

// identityResourceLive reads the identity the resource manages straight from the API.
func identityResourceLive(s *terraform.State) (*identity.Identity, error) {
	res, ok := s.RootModule().Resources[identityResourceNode]
	if !ok {
		return nil, fmt.Errorf("%s not found in state", identityResourceNode)
	}
	clients, err := identityResourceDirectClient()
	if err != nil {
		return nil, err
	}
	rec, err := clients.IdentityClient.ReadIdentity(context.Background(), identity.ReadIdentityArgs{
		IdentityId: converter.String(res.Primary.ID),
		Properties: converter.String("*"),
	})
	if err != nil {
		return nil, err
	}
	if rec == nil || rec.Id == nil {
		return nil, fmt.Errorf("identity %s not found", res.Primary.ID)
	}
	return rec, nil
}

func identityResourceLiveProperty(rec *identity.Identity, name string) string {
	if bag, ok := rec.Properties.(map[string]interface{}); ok {
		if entry, ok := bag[name].(map[string]interface{}); ok {
			v, _ := entry["$value"].(string)
			return v
		}
	}
	return ""
}

// checkIdentityResourceLive reads the identity back from the API and checks its custom
// display name and the value of the test property ("" for one that must be absent).
func checkIdentityResourceLive(wantName, wantProp string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rec, err := identityResourceLive(s)
		if err != nil {
			return err
		}
		gotName := ""
		if rec.CustomDisplayName != nil {
			gotName = *rec.CustomDisplayName
		}
		if gotName != wantName {
			return fmt.Errorf("custom display name is %q, expected %q", gotName, wantName)
		}
		if got := identityResourceLiveProperty(rec, identityResourceTestProp); got != wantProp {
			return fmt.Errorf("property %s is %q, expected %q", identityResourceTestProp, got, wantProp)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-identity",
			fmt.Sprintf("%s/_apis/identities/%s?api-version=7.1", os.Getenv("AZDO_ORG_SERVICE_URL"), rec.Id), rec)
		return nil
	}
}

// identityResourceOptIn returns the identity the operator named for the settings tests, or
// skips. It records the identity's custom display name and restores it when the test ends,
// whatever the outcome; the property the tests use is removed by destroying the resource.
func identityResourceOptIn(t *testing.T) string {
	t.Helper()
	id := os.Getenv(identityResourceOptInEnv)
	if id == "" {
		t.Skipf("%s not set: the settings tests change a user or service identity of the organisation", identityResourceOptInEnv)
	}
	identityID, err := uuid.Parse(id)
	if err != nil {
		t.Fatalf("%s is not a UUID: %v", identityResourceOptInEnv, err)
	}
	clients, err := identityResourceDirectClient()
	if err != nil {
		t.Fatalf("client: %v", err)
	}
	before, err := clients.IdentityClient.ReadIdentity(context.Background(), identity.ReadIdentityArgs{IdentityId: &id, Properties: converter.String("*")})
	if err != nil || before == nil || before.Id == nil {
		t.Fatalf("reading the identity named by %s: %v", identityResourceOptInEnv, err)
	}
	priorName := ""
	if before.CustomDisplayName != nil {
		priorName = *before.CustomDisplayName
	}
	t.Cleanup(func() {
		current, err := clients.IdentityClient.ReadIdentity(context.Background(), identity.ReadIdentityArgs{IdentityId: &id, Properties: converter.String("*")})
		if err != nil || current == nil || current.Id == nil {
			t.Errorf("restoring the custom display name of %s: reading the identity: %v", id, err)
			return
		}
		if current.CustomDisplayName != nil && *current.CustomDisplayName == priorName {
			return
		}
		current.CustomDisplayName = &priorName
		current.MemberIds, current.MemberOf, current.Members = nil, nil, nil
		if err := clients.IdentityClient.UpdateIdentity(context.Background(), identity.UpdateIdentityArgs{IdentityId: &identityID, Identity: current}); err != nil {
			t.Errorf("restoring the custom display name of %s to %q: %v", id, priorName, err)
		}
	})
	return id
}

// TestAccIdentityResource_basic manages the identity of a project group the test creates,
// without settings: the resource finds the identity, reports what it carries, imports by
// id and leaves it alone on destroy.
func TestAccIdentityResource_basic(t *testing.T) {
	groupName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkIdentityResourceDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclIdentityResource(groupName, "", "", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(identityResourceNode, "id", "data.betterado_identity.group", "id"),
					resource.TestCheckResourceAttrPair(identityResourceNode, "identity_id", "data.betterado_identity.group", "id"),
					resource.TestCheckResourceAttrPair(identityResourceNode, "descriptor", "data.betterado_identity.group", "descriptor"),
					resource.TestCheckResourceAttrPair(identityResourceNode, "subject_descriptor", identityGroupNode, "descriptor"),
					resource.TestCheckResourceAttr(identityResourceNode, "provider_display_name", fmt.Sprintf("[%s]\\%s", SharedFixtureProjectName, groupName)),
					resource.TestCheckResourceAttr(identityResourceNode, "custom_display_name", ""),
					resource.TestCheckNoResourceAttr(identityResourceNode, "properties.%"),
					checkIdentityResourceLive("", ""),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclIdentityResource(groupName, "", "", ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      identityResourceNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Removing the resource leaves the group and its identity in place.
			{
				Config: hclIdentityGroupOnly(groupName),
				Check:  resource.TestCheckResourceAttrSet("data.betterado_identity.group", "id"),
			},
		},
	})
}

// TestAccIdentityResource_settings sets a custom display name and a property on the
// identity named by AZDO_TEST_IDENTITY_ID, updates both, imports the resource and removes
// it to see the settings cleared. Skipped unless the operator names an identity.
func TestAccIdentityResource_settings(t *testing.T) {
	identityID := identityResourceOptIn(t)
	name1 := testutils.GenerateResourceName()
	name2 := testutils.GenerateResourceName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclIdentityResourceFor(identityID, name1, `"blue"`, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(identityResourceNode, "id", identityID),
					resource.TestCheckResourceAttr(identityResourceNode, "custom_display_name", name1),
					resource.TestCheckResourceAttr(identityResourceNode, "properties.%", "1"),
					resource.TestCheckResourceAttr(identityResourceNode, "properties."+identityResourceTestProp, "blue"),
					resource.TestCheckResourceAttrSet(identityResourceNode, "descriptor"),
					resource.TestCheckResourceAttrSet(identityResourceNode, "subject_descriptor"),
					resource.TestCheckResourceAttrSet(identityResourceNode, "provider_display_name"),
					checkIdentityResourceLive(name1, "blue"),
				),
			},
			{
				Config:             hclIdentityResourceFor(identityID, name1, `"blue"`, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclIdentityResourceFor(identityID, name2, `"red"`, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(identityResourceNode, "custom_display_name", name2),
					resource.TestCheckResourceAttr(identityResourceNode, "properties."+identityResourceTestProp, "red"),
					checkIdentityResourceLive(name2, "red"),
				),
			},
			{
				ResourceName:            identityResourceNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"properties"},
			},
		},
		CheckDestroy: func(s *terraform.State) error {
			return testutils.EventuallyGone(func() error {
				clients, err := identityResourceDirectClient()
				if err != nil {
					return err
				}
				rec, err := clients.IdentityClient.ReadIdentity(context.Background(), identity.ReadIdentityArgs{IdentityId: &identityID, Properties: converter.String("*")})
				if err != nil {
					return err
				}
				if rec == nil || rec.Id == nil {
					return fmt.Errorf("identity %s not found", identityID)
				}
				if got := identityResourceLiveProperty(rec, identityResourceTestProp); got != "" {
					return fmt.Errorf("property %s is still %q", identityResourceTestProp, got)
				}
				if rec.CustomDisplayName != nil && (*rec.CustomDisplayName == name1 || *rec.CustomDisplayName == name2) {
					return fmt.Errorf("custom display name is still %q", *rec.CustomDisplayName)
				}
				return nil
			})
		},
	})
}

// TestAccIdentityResource_allowMetadataUpdate drives the same settings through the batch
// identity update. Skipped unless the operator names an identity.
func TestAccIdentityResource_allowMetadataUpdate(t *testing.T) {
	identityID := identityResourceOptIn(t)
	name1 := testutils.GenerateResourceName()
	name2 := testutils.GenerateResourceName()
	batch := "allow_metadata_update = true"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclIdentityResourceFor(identityID, name1, "", batch),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(identityResourceNode, "allow_metadata_update", "true"),
					resource.TestCheckResourceAttr(identityResourceNode, "custom_display_name", name1),
					checkIdentityResourceLive(name1, ""),
				),
			},
			{
				Config:             hclIdentityResourceFor(identityID, name1, "", batch),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclIdentityResourceFor(identityID, name2, "", batch),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(identityResourceNode, "custom_display_name", name2),
					checkIdentityResourceLive(name2, ""),
				),
			},
			{
				ResourceName:            identityResourceNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"allow_metadata_update"},
			},
		},
	})
}

// hclIdentityResource manages the settings of the identity of the group hclIdentityGroupOnly
// creates. Each of displayName, propValue (the test property's value, as an HCL literal) and
// extra (a further attribute line) is left out when empty.
func hclIdentityResource(groupName, displayName, propValue, extra string) string {
	return hclIdentityGroupOnly(groupName) + hclIdentityResourceBlock("${data.betterado_identity.group.id}", displayName, propValue, extra)
}

// hclIdentityResourceFor manages the settings of the identity with the given id.
func hclIdentityResourceFor(identityID, displayName, propValue, extra string) string {
	return hclIdentityResourceBlock(identityID, displayName, propValue, extra)
}

// hclIdentityResourceBlock is assembled line by line: the attributes present vary.
func hclIdentityResourceBlock(identityID, displayName, propValue, extra string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n%s %q %q {\n", "resource", "betterado_identity", "test")
	fmt.Fprintf(&b, "  identity_id = %q\n", identityID)
	if displayName != "" {
		fmt.Fprintf(&b, "  custom_display_name = %q\n", displayName)
	}
	if propValue != "" {
		fmt.Fprintf(&b, "  properties = {\n    %s = %s\n  }\n", identityResourceTestProp, propValue)
	}
	if extra != "" {
		fmt.Fprintf(&b, "  %s\n", extra)
	}
	b.WriteString("}\n")
	return b.String()
}
