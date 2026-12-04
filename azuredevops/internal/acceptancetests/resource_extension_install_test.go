//go:build (all || resource_extension_install) && !exclude_resource_extension_install

package acceptancetests

import (
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

const (
	extensionInstallTestPublisher = "ms-securitydevops"
	extensionInstallTestExtension = "microsoft-security-devops-azdevops"
	extensionInstallTestNode      = "betterado_extension_install.test"
)

func TestAccExtensionInstall_basic(t *testing.T) {
	publisherID := extensionInstallTestPublisher
	extensionID := extensionInstallTestExtension
	tfNode := extensionInstallTestNode

	// Serial: the extension is installed at organization level, so tests of it cannot overlap.
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkExtensionInstallDestroyed,
		Steps: []resource.TestStep{
			// Step 1: apply and read-back with live evidence
			{
				Config: hclExtensionInstallBasic(publisherID, extensionID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "id", publisherID+"/"+extensionID),
					resource.TestCheckResourceAttrSet(tfNode, "publisher_id"),
					resource.TestCheckResourceAttrSet(tfNode, "extension_id"),
					resource.TestCheckResourceAttrSet(tfNode, "version"),
					resource.TestCheckResourceAttr(tfNode, "disabled", "false"),
					resource.TestCheckResourceAttrSet(tfNode, "extension_name"),
					resource.TestCheckResourceAttrSet(tfNode, "publisher_name"),
					resource.TestCheckResourceAttrSet(tfNode, "base_uri"),
					resource.TestCheckResourceAttrSet(tfNode, "fallback_base_uri"),
					resource.TestCheckResourceAttrSet(tfNode, "marketplace_base_uri"),
					resource.TestCheckResourceAttrSet(tfNode, "manifest_version"),
					resource.TestCheckResourceAttrSet(tfNode, "registration_id"),
					resource.TestCheckResourceAttrSet(tfNode, "last_published"),
					resource.TestCheckResourceAttrSet(tfNode, "install_state_last_updated"),
					resource.TestCheckResourceAttrSet(tfNode, "install_state_flags"),
					resource.TestCheckResourceAttrSet(tfNode, "scope.#"),
					resource.TestCheckResourceAttrSet(tfNode, "files.#"),
					resource.TestCheckResourceAttrSet(tfNode, "install_state_installation_issues.#"),
					checkExtensionInstallStateMatchesAPI(tfNode, publisherID, extensionID),
					captureExtensionInstallEvidence(tfNode, publisherID, extensionID),
				),
			},
			// Step 2: idempotency — re-plan must produce an empty plan
			{
				Config:             hclExtensionInstallBasic(publisherID, extensionID),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 3: import by <publisher_id>/<extension_id>
			{
				Config:            hclExtensionInstallBasic(publisherID, extensionID),
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccExtensionInstall_disableAndVersion installs a pinned version already disabled, enables it, disables it
// again through a configuration that leaves disabled unset on a later step, and imports it.
func TestAccExtensionInstall_disableAndVersion(t *testing.T) {
	publisherID := extensionInstallTestPublisher
	extensionID := extensionInstallTestExtension
	tfNode := extensionInstallTestNode

	version, err := extensionInstallLatestVersion(publisherID, extensionID)
	if err != nil {
		t.Skipf("cannot look up the latest version of %s.%s on the public Marketplace: %v", publisherID, extensionID, err)
	}
	const reason = "betterado acceptance test"
	const reasonCode = "other"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkExtensionInstallDestroyed,
		Steps: []resource.TestStep{
			// Step 1: install a pinned version that is disabled from the start (a non-default value on create)
			{
				Config: hclExtensionInstallDisabled(publisherID, extensionID, version, true, "", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "version", version),
					resource.TestCheckResourceAttr(tfNode, "disabled", "true"),
					resource.TestCheckResourceAttrWith(tfNode, "install_state_flags", func(v string) error {
						if !strings.Contains(v, "disabled") {
							return fmt.Errorf("install_state_flags %q does not contain disabled", v)
						}
						return nil
					}),
					checkExtensionInstallDisabledOnAPI(publisherID, extensionID, true),
					checkExtensionInstallStateMatchesAPI(tfNode, publisherID, extensionID),
				),
			},
			// Step 2: idempotency
			{
				Config:             hclExtensionInstallDisabled(publisherID, extensionID, version, true, "", ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 3: update — enable it again
			{
				Config: hclExtensionInstallDisabled(publisherID, extensionID, version, false, reason, reasonCode),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "disabled", "false"),
					resource.TestCheckResourceAttr(tfNode, "version", version),
					resource.TestCheckResourceAttr(tfNode, "uninstall_reason", reason),
					resource.TestCheckResourceAttr(tfNode, "uninstall_reason_code", reasonCode),
					checkExtensionInstallDisabledOnAPI(publisherID, extensionID, false),
					checkExtensionInstallStateMatchesAPI(tfNode, publisherID, extensionID),
				),
			},
			// Step 4: idempotency
			{
				Config:             hclExtensionInstallDisabled(publisherID, extensionID, version, false, reason, reasonCode),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 5: update — disable it; the destroy that ends the test then sends the uninstall reason
			{
				Config: hclExtensionInstallDisabled(publisherID, extensionID, version, true, reason, reasonCode),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "disabled", "true"),
					checkExtensionInstallDisabledOnAPI(publisherID, extensionID, true),
				),
			},
			// Step 6: import; the uninstall parameters are never read back from the service
			{
				Config:                  hclExtensionInstallDisabled(publisherID, extensionID, version, true, reason, reasonCode),
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"uninstall_reason", "uninstall_reason_code"},
			},
		},
	})
}

// hclExtensionInstallBasic returns the HCL fixture for TestAccExtensionInstall_basic.
func hclExtensionInstallBasic(publisherID, extensionID string) string {
	return fmt.Sprintf(`
resource "betterado_extension_install" "test" {
  publisher_id = %q
  extension_id = %q
}
`, publisherID, extensionID)
}

// hclExtensionInstallDisabled returns the HCL fixture with a pinned version, an explicit disabled flag and
// optional uninstall parameters.
func hclExtensionInstallDisabled(publisherID, extensionID, version string, disabled bool, reason, reasonCode string) string {
	extra := ""
	if reason != "" {
		extra += fmt.Sprintf("uninstall_reason      = %q\n", reason)
	}
	if reasonCode != "" {
		extra += fmt.Sprintf("uninstall_reason_code = %q\n", reasonCode)
	}
	return fmt.Sprintf(`
resource "betterado_extension_install" "test" {
  publisher_id = %q
  extension_id = %q
  version      = %q
  disabled     = %t
  %s
}
`, publisherID, extensionID, version, disabled, extra)
}

// extensionInstallLatestVersion reads the latest published version from the public Marketplace asset host.
func extensionInstallLatestVersion(publisherID, extensionID string) (string, error) {
	url := fmt.Sprintf(
		"https://%s.gallery.vsassets.io/_apis/public/gallery/publisher/%s/extension/%s/latest/assetbyname/Microsoft.VisualStudio.Services.VsixManifest",
		publisherID, publisherID, extensionID,
	)
	httpClient := &http.Client{Timeout: 30 * time.Second}
	resp, err := httpClient.Get(url) //nolint:noctx // test helper, bounded by the client timeout
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GET %s answered %d", url, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	var manifest struct {
		Identity struct {
			Version string `xml:"Version,attr"`
		} `xml:"Metadata>Identity"`
	}
	if err := xml.Unmarshal(body, &manifest); err != nil {
		return "", err
	}
	if manifest.Identity.Version == "" {
		return "", fmt.Errorf("no version in the manifest of %s.%s", publisherID, extensionID)
	}
	return manifest.Identity.Version, nil
}

// checkExtensionInstallDestroyed verifies that the extension was uninstalled after destroy. The service can still
// return an uninstalled extension for a few seconds, so the lookup is retried.
func checkExtensionInstallDestroyed(s *terraform.State) error {
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_extension_install" {
			continue
		}

		parts := strings.SplitN(res.Primary.ID, "/", 2)
		if len(parts) != 2 {
			return fmt.Errorf("checkExtensionInstallDestroyed: unexpected resource ID format %q", res.Primary.ID)
		}
		pubID, extID := parts[0], parts[1]

		directClient, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("checkExtensionInstallDestroyed: failed to build ADO client: %v", err)
		}

		if err := testutils.EventuallyGone(func() error {
			ext, err := directClient.ExtensionManagementClient.GetInstalledExtensionByName(directClient.Ctx,
				extensionmanagement.GetInstalledExtensionByNameArgs{
					PublisherName: &pubID,
					ExtensionName: &extID,
				})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return fmt.Errorf("looking up extension %s/%s: %v", pubID, extID, err)
			}
			if ext != nil {
				return fmt.Errorf("extension %s/%s still exists after destroy", pubID, extID)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// extensionInstallLive reads the installed extension straight from the API.
func extensionInstallLive(publisherID, extensionID string) (*extensionmanagement.InstalledExtension, error) {
	directClient, err := testutils.GetDirectClient()
	if err != nil {
		return nil, err
	}
	return directClient.ExtensionManagementClient.GetInstalledExtensionByName(directClient.Ctx,
		extensionmanagement.GetInstalledExtensionByNameArgs{
			PublisherName: &publisherID,
			ExtensionName: &extensionID,
			AssetTypes:    &[]string{"*"},
		})
}

// checkExtensionInstallDisabledOnAPI asserts the disabled flag the service reports.
func checkExtensionInstallDisabledOnAPI(publisherID, extensionID string, want bool) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			ext, err := extensionInstallLive(publisherID, extensionID)
			if err != nil {
				return err
			}
			got := ext.InstallState != nil && ext.InstallState.Flags != nil &&
				strings.Contains(string(*ext.InstallState.Flags), string(extensionmanagement.ExtensionStateFlagsValues.Disabled))
			if got != want {
				return fmt.Errorf("the service reports disabled=%t, want %t", got, want)
			}
			return nil
		})
	}
}

// checkExtensionInstallStateMatchesAPI compares the computed attributes in state with a fresh read of the API.
func checkExtensionInstallStateMatchesAPI(tfNode, publisherID, extensionID string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		attrs := res.Primary.Attributes
		ext, err := extensionInstallLive(publisherID, extensionID)
		if err != nil {
			return err
		}

		str := func(key string, want *string) error {
			got, present := attrs[key]
			if want == nil {
				if present {
					return fmt.Errorf("%s = %q in state, the service reports none", key, got)
				}
				return nil
			}
			if got != *want {
				return fmt.Errorf("%s = %q in state, the service reports %q", key, got, *want)
			}
			return nil
		}
		count := func(key string, n int) error {
			if got := attrs[key+".#"]; got != strconv.Itoa(n) {
				return fmt.Errorf("%s.# = %q in state, the service reports %d", key, got, n)
			}
			return nil
		}
		length := func(v *[]string) int {
			if v == nil {
				return 0
			}
			return len(*v)
		}

		var flags, lang, regID, instance, published *string
		if ext.Flags != nil {
			flags = ptrOfExtensionInstall(string(*ext.Flags))
		}
		lang = ext.Language
		if ext.RegistrationId != nil {
			regID = ptrOfExtensionInstall(ext.RegistrationId.String())
		}
		if ext.ServiceInstanceType != nil {
			instance = ptrOfExtensionInstall(ext.ServiceInstanceType.String())
		}
		if ext.LastPublished != nil {
			published = ptrOfExtensionInstall(ext.LastPublished.Time.UTC().Format(time.RFC3339Nano))
		}
		filesLen := 0
		if ext.Files != nil {
			filesLen = len(*ext.Files)
		}
		licensingLen := 0
		if ext.Licensing != nil && ext.Licensing.Overrides != nil {
			licensingLen = len(*ext.Licensing.Overrides)
		}

		checks := []error{
			str("extension_name", ext.ExtensionName),
			str("publisher_name", ext.PublisherName),
			str("base_uri", ext.BaseUri),
			str("fallback_base_uri", ext.FallbackBaseUri),
			str("marketplace_base_uri", ext.MarketplaceBaseUri),
			str("flags", flags),
			str("language", lang),
			str("registration_id", regID),
			str("service_instance_type", instance),
			str("last_published", published),
			count("scope", length(ext.Scopes)),
			count("demands", length(ext.Demands)),
			count("restricted_to", length(ext.RestrictedTo)),
			count("files", filesLen),
			count("licensing", licensingLen),
		}
		if ext.ManifestVersion != nil {
			want := strconv.FormatFloat(*ext.ManifestVersion, 'f', -1, 64)
			if got := attrs["manifest_version"]; got != want {
				checks = append(checks, fmt.Errorf("manifest_version = %q in state, the service reports %q", got, want))
			}
		}
		if ext.EventCallbacks != nil && ext.EventCallbacks.PreInstall != nil {
			checks = append(checks, str("event_callbacks.pre_install", ext.EventCallbacks.PreInstall.Uri))
		}
		if ext.InstallState != nil && ext.InstallState.Flags != nil {
			checks = append(checks, str("install_state_flags", ptrOfExtensionInstall(string(*ext.InstallState.Flags))))
		}
		for _, e := range checks {
			if e != nil {
				return e
			}
		}
		return nil
	}
}

func ptrOfExtensionInstall(v string) *string { return &v }

// captureExtensionInstallEvidence performs a real live API GET of the installed
// extension and persists the response as forge demo live-evidence via
// testutils.CaptureLiveEvidence. Best-effort: a capture failure never fails the test.
func captureExtensionInstallEvidence(tfNode, publisherID, extensionID string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		if _, ok := s.RootModule().Resources[tfNode]; !ok {
			return nil
		}

		ext, err := extensionInstallLive(publisherID, extensionID)
		if err != nil || ext == nil {
			return nil // best-effort
		}

		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf(
			"%s/_apis/extensionmanagement/installedextensionsbyname/%s/%s?api-version=7.1",
			orgURL, publisherID, extensionID,
		)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-extension-install", url, ext)
		return nil
	}
}
