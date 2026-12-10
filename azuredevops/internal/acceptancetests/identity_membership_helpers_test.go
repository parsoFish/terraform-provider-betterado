//go:build all || data_identity_group_members || data_identity_member_of || data_identity_scope_identities

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Helpers shared by the betterado_identity_group_members and
// betterado_identity_member_of acceptance tests, which carry different build
// tags. The fixture is three groups in the shared project: a container, a group
// that is a member of it, and a group that is not.

const (
	identityMembershipAccAttempts = 15
	identityMembershipAccInterval = 3 * time.Second
)

// hclIdentityMembershipFixture creates the three groups and makes `member` a
// member of `container`, through the container group's own members attribute.
func hclIdentityMembershipFixture(containerName, memberName, otherName string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

resource "betterado_group" "member" {
  scope        = data.betterado_project.project.id
  display_name = %[3]q
}

resource "betterado_group" "other" {
  scope        = data.betterado_project.project.id
  display_name = %[4]q
}

resource "betterado_group" "container" {
  scope        = data.betterado_project.project.id
  display_name = %[2]q
  members      = [betterado_group.member.descriptor]
}
`, SharedFixtureProjectName, containerName, memberName, otherName)
}

// identityAccIdentity reads an identity by id, retrying while the service
// still answers nothing for a group created moments ago.
func identityAccIdentity(identityID string) (*identity.Identity, error) {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return nil, fmt.Errorf("building the ADO client: %v", err)
	}
	var lastErr error
	for attempt := 0; attempt < identityMembershipAccAttempts; attempt++ {
		found, err := clients.IdentityClient.ReadIdentity(context.Background(), identity.ReadIdentityArgs{IdentityId: converter.String(identityID)})
		if err == nil && found != nil && found.Descriptor != nil && *found.Descriptor != "" {
			return found, nil
		}
		lastErr = err
		if err == nil {
			lastErr = fmt.Errorf("identity %s has no descriptor yet", identityID)
		}
		time.Sleep(identityMembershipAccInterval)
	}
	return nil, lastErr
}

// identityAccDescriptorOf returns the identity descriptor of the group behind a
// betterado_group node (its origin id is the identity id).
func identityAccDescriptorOf(s *terraform.State, groupNode string) (string, error) {
	res, ok := s.RootModule().Resources[groupNode]
	if !ok {
		return "", fmt.Errorf("%s not found in state", groupNode)
	}
	found, err := identityAccIdentity(res.Primary.Attributes["origin_id"])
	if err != nil {
		return "", err
	}
	return *found.Descriptor, nil
}

// identityAccSetValues returns the values of a set-of-strings attribute from
// the flat state, e.g. "members" for members.#, members.<hash>.
func identityAccSetValues(res *terraform.ResourceState, attribute string) []string {
	var values []string
	prefix := attribute + "."
	for key, value := range res.Primary.Attributes {
		if strings.HasPrefix(key, prefix) && key != attribute+".#" {
			values = append(values, value)
		}
	}
	return values
}

// identityAccCheckSetContains asserts a set-of-strings attribute of dataNode
// holds the identity descriptor of groupNode.
func identityAccCheckSetContains(dataNode, attribute, groupNode string) func(*terraform.State) error {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[dataNode]
		if !ok {
			return fmt.Errorf("%s not found in state", dataNode)
		}
		want, err := identityAccDescriptorOf(s, groupNode)
		if err != nil {
			return err
		}
		for _, got := range identityAccSetValues(res, attribute) {
			if got == want {
				return nil
			}
		}
		return fmt.Errorf("%s.%s = %v does not hold the descriptor %s of %s", dataNode, attribute, identityAccSetValues(res, attribute), want, groupNode)
	}
}

// identityAccCaptureEvidence persists the identity behind groupNode as live
// evidence of the membership routes' subject. Best effort by contract.
func identityAccCaptureEvidence(label, groupNode string) func(*terraform.State) error {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[groupNode]
		if !ok {
			return nil
		}
		id := res.Primary.Attributes["origin_id"]
		found, err := identityAccIdentity(id)
		if err != nil {
			return nil //nolint:nilerr // best-effort evidence capture: API failure never fails the test
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/identities/%s?api-version=7.1-preview.1", orgURL, id)
		_ = testutils.CaptureLiveEvidence(label, url, found)
		return nil
	}
}

// identityAccCheckMembershipVisible waits, bounded, until both membership
// routes report that the member group belongs to the container group. The
// service is eventually consistent after a membership write; a data source read
// issued straight after it can still answer the old membership.
func identityAccCheckMembershipVisible(containerNode, memberNode string) func(*terraform.State) error {
	return func(s *terraform.State) error {
		container, ok := s.RootModule().Resources[containerNode]
		if !ok {
			return fmt.Errorf("%s not found in state", containerNode)
		}
		member, ok := s.RootModule().Resources[memberNode]
		if !ok {
			return fmt.Errorf("%s not found in state", memberNode)
		}
		containerID := container.Primary.Attributes["origin_id"]
		memberID := member.Primary.Attributes["origin_id"]
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the ADO client: %v", err)
		}
		var lastErr error
		for attempt := 0; attempt < identityMembershipAccAttempts; attempt++ {
			lastErr = identityAccMembershipVisibleOnce(clients, containerID, memberID)
			if lastErr == nil {
				return nil
			}
			time.Sleep(identityMembershipAccInterval)
		}
		return fmt.Errorf("the membership of %s in %s is not visible through the Identity API: %v", memberID, containerID, lastErr)
	}
}

func identityAccMembershipVisibleOnce(clients *client.AggregatedClient, containerID, memberID string) error {
	asMember, err := clients.IdentityClient.ReadMember(context.Background(), identity.ReadMemberArgs{
		ContainerId: converter.String(containerID),
		MemberId:    converter.String(memberID),
	})
	if err != nil {
		return err
	}
	if asMember == nil || *asMember == "" {
		return fmt.Errorf("members route does not list %s in %s yet", memberID, containerID)
	}
	asContainer, err := clients.IdentityClient.ReadMemberOf(context.Background(), identity.ReadMemberOfArgs{
		MemberId:    converter.String(memberID),
		ContainerId: converter.String(containerID),
	})
	if err != nil {
		return err
	}
	if asContainer == nil || *asContainer == "" {
		return fmt.Errorf("membersOf route does not list %s in %s yet", containerID, memberID)
	}
	return nil
}
