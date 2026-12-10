//go:build (all || resource_secure_file_permissions) && !exclude_resource_secure_file_permissions

package acceptancetests

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	sfpSecureFileAPIVersion = "7.1-preview.1"
	sfpHTTPTimeout          = time.Minute
)

// sfpRequest sends an authenticated request to the secure files route of the fixture project.
// Secure files have no Terraform resource yet, so the fixture file is uploaded and removed
// straight through the REST API by the test.
func sfpRequest(method, projectID, suffix string, query url.Values, body []byte) ([]byte, int, error) {
	org := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
	query.Set("api-version", sfpSecureFileAPIVersion)
	req, err := http.NewRequest(method, fmt.Sprintf("%s/%s/_apis/distributedtask/securefiles%s?%s", org, projectID, suffix, query.Encode()), bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.SetBasicAuth("", os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN"))
	if body != nil {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	resp, err := (&http.Client{Timeout: sfpHTTPTimeout}).Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	return out, resp.StatusCode, err
}

// sfpUploadSecureFile uploads a throwaway secure file into the fixture project and removes it
// when the test ends. It returns the project id and the file id.
func sfpUploadSecureFile(t *testing.T) (projectID, fileID string) {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("building client: %v", err)
	}
	project, err := clients.CoreClient.GetProject(context.Background(), core.GetProjectArgs{ProjectId: converter.String(SharedFixtureProjectName)})
	if err != nil || project == nil || project.Id == nil {
		t.Fatalf("reading the fixture project: %v", err)
	}
	projectID = project.Id.String()

	name := testutils.GenerateResourceName()
	out, status, err := sfpRequest(http.MethodPost, projectID, "", url.Values{"name": {name}}, []byte("secure file permissions acceptance fixture"))
	if err != nil || status != http.StatusOK {
		t.Fatalf("uploading the secure file: HTTP %d, %v", status, err)
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(out, &created); err != nil || created.ID == "" {
		t.Fatalf("uploading the secure file: no id in the response (%v)", err)
	}
	t.Cleanup(func() {
		if _, status, err := sfpRequest(http.MethodDelete, projectID, "/"+created.ID, url.Values{}, nil); err != nil || status >= 300 {
			t.Logf("removing secure file %s: status %d err %v", name, status, err)
		}
	})
	return projectID, created.ID
}

func TestAccSecureFilePermissions_basic(t *testing.T) {
	testutils.PreCheck(t, nil)
	projectID, fileID := sfpUploadSecureFile(t)
	groupName := testutils.GenerateResourceName()
	tfNode := "betterado_secure_file_permissions.test"
	var remember sfpIdentityDescriptors

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             sfpCheckDestroyed(projectID, fileID, &remember),
		Steps: []resource.TestStep{
			{
				Config: hclSecureFilePermissions(projectID, fileID, groupName, map[string]string{"View": "allow", "Use": "allow"}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "project_id", projectID),
					resource.TestCheckResourceAttr(tfNode, "secure_file_id", fileID),
					resource.TestCheckResourceAttrSet(tfNode, "principal"),
					resource.TestCheckResourceAttr(tfNode, "replace", "true"),
					resource.TestCheckResourceAttr(tfNode, "permissions.%", "2"),
					resource.TestCheckResourceAttr(tfNode, "permissions.View", "allow"),
					resource.TestCheckResourceAttr(tfNode, "permissions.Use", "allow"),
					sfpCheckLive(tfNode, projectID, fileID, map[string]string{"View": "allow", "Use": "allow"}, &remember),
				),
			},
			// Idempotency: re-planning the same configuration shows no change.
			{
				Config:             hclSecureFilePermissions(projectID, fileID, groupName, map[string]string{"View": "allow", "Use": "allow"}),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: flip one action, add another, drop none.
			{
				Config: hclSecureFilePermissions(projectID, fileID, groupName, map[string]string{"View": "allow", "Use": "deny", "Owner": "allow"}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "permissions.%", "3"),
					resource.TestCheckResourceAttr(tfNode, "permissions.Use", "deny"),
					resource.TestCheckResourceAttr(tfNode, "permissions.Owner", "allow"),
					sfpCheckLive(tfNode, projectID, fileID, map[string]string{"View": "allow", "Use": "deny", "Owner": "allow"}, &remember),
				),
			},
			// Import by <project_id>/<secure_file_id>/<principal>.
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					res, ok := s.RootModule().Resources[tfNode]
					if !ok {
						return "", fmt.Errorf("resource %s not found in state", tfNode)
					}
					return fmt.Sprintf("%s/%s/%s", projectID, fileID, res.Primary.Attributes["principal"]), nil
				},
			},
		},
	})
}

// TestAccSecureFilePermissions_replace proves what replace does: with replace = false a permission the
// configuration stops naming is kept, with replace = true it is cleared from the principal's entry. The
// replace = true step is written in mixed case, which must not show a change on the next plan.
func TestAccSecureFilePermissions_replace(t *testing.T) {
	testutils.PreCheck(t, nil)
	projectID, fileID := sfpUploadSecureFile(t)
	groupName := testutils.GenerateResourceName()
	tfNode := "betterado_secure_file_permissions.test"
	var remember sfpIdentityDescriptors
	replaced := hclSecureFilePermissionsExtra(projectID, fileID, groupName, "replace = true", map[string]string{"View": "Allow"})

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             sfpCheckDestroyed(projectID, fileID, &remember),
		Steps: []resource.TestStep{
			{
				Config: hclSecureFilePermissionsExtra(projectID, fileID, groupName, "replace = false", map[string]string{"View": "allow", "Use": "deny"}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "replace", "false"),
					sfpCheckLive(tfNode, projectID, fileID, map[string]string{"View": "allow", "Use": "deny"}, &remember),
				),
			},
			{
				// Merge: Use is no longer named and is left as it is.
				Config: hclSecureFilePermissionsExtra(projectID, fileID, groupName, "replace = false", map[string]string{"View": "allow"}),
				Check:  sfpCheckLive(tfNode, projectID, fileID, map[string]string{"View": "allow", "Use": "deny"}, &remember),
			},
			{
				// Replace: whatever the configuration does not name is cleared from the entry.
				Config: replaced,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "replace", "true"),
					resource.TestCheckResourceAttr(tfNode, "permissions.View", "Allow"),
					sfpCheckLive(tfNode, projectID, fileID, map[string]string{"View": "allow", "Use": "notset"}, &remember),
				),
			},
			{
				Config:             replaced,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclSecureFilePermissions(projectID, fileID, groupName string, permissions map[string]string) string {
	return hclSecureFilePermissionsExtra(projectID, fileID, groupName, "", permissions)
}

// hclSecureFilePermissionsExtra is hclSecureFilePermissions with more arguments of the resource, such as replace.
func hclSecureFilePermissionsExtra(projectID, fileID, groupName, extra string, permissions map[string]string) string {
	var lines []string
	for action, value := range permissions {
		lines = append(lines, fmt.Sprintf("    %s = %q", action, value))
	}
	return fmt.Sprintf(`
resource "betterado_group" "test" {
  scope        = %[1]q
  display_name = %[3]q
}

resource "betterado_secure_file_permissions" "test" {
  project_id     = %[1]q
  secure_file_id = %[2]q
  principal      = betterado_group.test.descriptor
  %[5]s

  permissions = {
%[4]s
  }
}
`, projectID, fileID, groupName, strings.Join(lines, "\n"), extra)
}

// sfpACE is the allow and deny bits of one identity on the secure file, read straight from the API.
type sfpACE struct {
	allow, deny int
	found       bool
}

// sfpReadACE reads the ACE of an identity descriptor on the secure file with the SDK clients
// alone, so the check does not depend on the code of the resource under test.
func sfpReadACE(clients *client.AggregatedClient, projectID, fileID, identityDescriptor string) (sfpACE, error) {
	namespaceID := uuid.UUID(securityhelper.SecurityNamespaceIDValues.Library)
	token := fmt.Sprintf("Library/%s/SecureFile/%s", projectID, fileID)
	acls, err := clients.SecurityClient.QueryAccessControlLists(context.Background(), security.QueryAccessControlListsArgs{
		SecurityNamespaceId: &namespaceID,
		Token:               &token,
		Descriptors:         &identityDescriptor,
	})
	if err != nil {
		return sfpACE{}, err
	}
	if acls == nil || len(*acls) == 0 || (*acls)[0].AcesDictionary == nil {
		return sfpACE{}, nil
	}
	ace, ok := (*(*acls)[0].AcesDictionary)[identityDescriptor]
	if !ok {
		return sfpACE{}, nil
	}
	return sfpACE{allow: converter.ToInt(ace.Allow, 0), deny: converter.ToInt(ace.Deny, 0), found: true}, nil
}

// sfpActionBits maps the action names of the Library namespace to their bits.
func sfpActionBits(clients *client.AggregatedClient) (map[string]int, error) {
	namespaceID := uuid.UUID(securityhelper.SecurityNamespaceIDValues.Library)
	namespaces, err := clients.SecurityClient.QuerySecurityNamespaces(context.Background(), security.QuerySecurityNamespacesArgs{SecurityNamespaceId: &namespaceID})
	if err != nil {
		return nil, err
	}
	if namespaces == nil || len(*namespaces) == 0 || (*namespaces)[0].Actions == nil {
		return nil, fmt.Errorf("the Library security namespace reports no actions")
	}
	bits := map[string]int{}
	for _, action := range *(*namespaces)[0].Actions {
		if action.Name != nil && action.Bit != nil {
			bits[*action.Name] = *action.Bit
		}
	}
	return bits, nil
}

// sfpIdentityDescriptors remembers the identity descriptor of the group the test granted, so the
// destroy check can look for its ACE after the group itself is gone.
type sfpIdentityDescriptors struct{ descriptor string }

const (
	sfpLiveTimeout  = 90 * time.Second
	sfpLiveInterval = 3 * time.Second
)

// sfpCompare compares the allow and deny bits of an ACE with the expected action values.
func sfpCompare(ace sfpACE, bits map[string]int, want map[string]string) error {
	for action, value := range want {
		bit, ok := bits[action]
		if !ok {
			return fmt.Errorf("the Library namespace has no action %q", action)
		}
		got := "notset"
		switch {
		case ace.allow&bit != 0:
			got = "allow"
		case ace.deny&bit != 0:
			got = "deny"
		}
		if got != value {
			return fmt.Errorf("action %s reads %s on the live ACL, want %s", action, got, value)
		}
	}
	return nil
}

// sfpCheckLive compares the ACE of the group on the secure file with the expected actions.
func sfpCheckLive(tfNode, projectID, fileID string, want map[string]string, remember *sfpIdentityDescriptors) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %v", err)
		}
		subject := res.Primary.Attributes["principal"]
		identities, err := clients.IdentityClient.ReadIdentities(context.Background(), identity.ReadIdentitiesArgs{SubjectDescriptors: &subject})
		if err != nil || identities == nil || len(*identities) != 1 || (*identities)[0].Descriptor == nil {
			return fmt.Errorf("resolving the identity of %s: %v", subject, err)
		}
		descriptor := *(*identities)[0].Descriptor
		remember.descriptor = descriptor

		bits, err := sfpActionBits(clients)
		if err != nil {
			return err
		}
		// The ACL read lags a write by a few seconds: compare until it matches or the wait runs out.
		var ace sfpACE
		deadline := time.Now().Add(sfpLiveTimeout)
		for {
			ace, err = sfpReadACE(clients, projectID, fileID, descriptor)
			switch {
			case err != nil:
				err = fmt.Errorf("reading the ACL of the secure file: %v", err)
			case !ace.found:
				err = fmt.Errorf("the secure file has no ACE for %s", descriptor)
			default:
				err = sfpCompare(ace, bits, want)
			}
			if err == nil || !time.Now().Before(deadline) {
				break
			}
			time.Sleep(sfpLiveInterval)
		}
		if err != nil {
			return err
		}
		url := fmt.Sprintf("%s/_apis/accesscontrollists/%s?token=Library/%s/SecureFile/%s&api-version=7.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), securityhelper.SecurityNamespaceIDValues.Library, projectID, fileID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-secure-file-permissions", url, ace)
		return nil
	}
}

// sfpCheckDestroyed checks that the group no longer has any bit set on the secure file.
func sfpCheckDestroyed(projectID, fileID string, remember *sfpIdentityDescriptors) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		if remember.descriptor == "" {
			return fmt.Errorf("the test never resolved the identity of the group")
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %v", err)
		}
		return testutils.EventuallyGone(func() error {
			ace, err := sfpReadACE(clients, projectID, fileID, remember.descriptor)
			if err != nil {
				return fmt.Errorf("reading the ACL of the secure file: %v", err)
			}
			if ace.allow != 0 || ace.deny != 0 {
				return fmt.Errorf("the secure file still has permissions for %s: allow %d deny %d", remember.descriptor, ace.allow, ace.deny)
			}
			return nil
		})
	}
}
