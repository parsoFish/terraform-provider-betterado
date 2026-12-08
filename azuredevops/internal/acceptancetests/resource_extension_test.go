//go:build (all || resource_extension) && !exclude_resource_extension

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// getDirectExtensionClient builds an AggregatedClient directly from AZDO env vars.
// Used by CheckDestroy and evidence helpers because ProtoV6ProviderFactories does
// not wire the SDKv2 provider singleton's Meta, so testutils.GetProvider().Meta()
// would be nil when the test uses the mux provider factory.
func getDirectExtensionClient() (*client.AggregatedClient, error) {
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	return client.GetAzdoClient(azuredevops.NewAuthProviderPAT(pat), orgURL)
}

// captureExtensionEvidence fetches the live extension GET URL and writes forge live evidence.
// Best-effort: it never fails the test.
func captureExtensionEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		_ = tryCaptureLiveExtensionEvidence(tfNode, s) //nolint:errcheck
		return nil
	}
}

// tryCaptureLiveExtensionEvidence performs the actual evidence capture and returns
// an error on failure (caller ignores it).
func tryCaptureLiveExtensionEvidence(tfNode string, s *terraform.State) error {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return fmt.Errorf("resource %s not found in state", tfNode)
	}

	publisherID := res.Primary.Attributes["publisher_id"]
	extensionID := res.Primary.Attributes["extension_id"]

	orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
	// Extension Management GET URL per WI-2 spec.
	getURL := fmt.Sprintf(
		"https://extmgmt.dev.azure.com/%s/_apis/extensionmanagement/installedextensionsbyname/%s/%s?api-version=7.1",
		extractExtensionOrgName(orgURL),
		publisherID,
		extensionID,
	)

	clients, err := getDirectExtensionClient()
	if err != nil {
		return err
	}

	resp, err := clients.ExtensionManagementClient.GetInstalledExtensionByName(clients.Ctx, extensionmanagement.GetInstalledExtensionByNameArgs{
		PublisherName: &publisherID,
		ExtensionName: &extensionID,
	})
	if err != nil {
		return err
	}

	return testutils.CaptureLiveEvidence("acceptance-resource-extension", getURL, resp)
}

// extractExtensionOrgName returns the last path segment from an ADO org URL like
// https://dev.azure.com/myorg → "myorg".
func extractExtensionOrgName(orgURL string) string {
	parts := strings.Split(strings.TrimRight(orgURL, "/"), "/")
	if len(parts) == 0 {
		return orgURL
	}
	return parts[len(parts)-1]
}

const (
	extensionTestPublisher = "ms-securitydevops"
	extensionTestName      = "microsoft-security-devops-azdevops"
	extensionTestNode      = "betterado_extension.test"

	// A published version of the extension that is not the latest one.
	extensionTestVersionOld = "1.10.0"
)

// extensionImportStep imports the extension by publisher and name. The uninstall reason is a
// destroy-time argument the service does not return, so it is not set by an import.
func extensionImportStep() resource.TestStep {
	return resource.TestStep{
		ResourceName:            extensionTestNode,
		ImportState:             true,
		ImportStateId:           fmt.Sprintf("%s/%s", extensionTestPublisher, extensionTestName),
		ImportStateVerify:       true,
		ImportStateVerifyIgnore: []string{"uninstall_reason", "uninstall_reason_code"},
	}
}

// extensionIdempotentStep re-applies the same configuration and expects no change.
func extensionIdempotentStep(config string) resource.TestStep {
	return resource.TestStep{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false}
}

func TestAccExtension_basic(t *testing.T) {
	config := hclExtensionBasic(extensionTestPublisher, extensionTestName)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkExtensionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					checkExtensionExist(extensionTestName),
					captureExtensionEvidence(extensionTestNode),
					resource.TestCheckResourceAttr(extensionTestNode, "id", extensionTestPublisher+"/"+extensionTestName),
					resource.TestCheckResourceAttr(extensionTestNode, "extension_id", extensionTestName),
					resource.TestCheckResourceAttr(extensionTestNode, "publisher_id", extensionTestPublisher),
					resource.TestCheckResourceAttr(extensionTestNode, "disabled", "false"),
					resource.TestCheckResourceAttrSet(extensionTestNode, "publisher_name"),
					resource.TestCheckResourceAttrSet(extensionTestNode, "extension_name"),
					checkExtensionAttributesSet(extensionTestNode),
					checkExtensionMatchesService(extensionTestNode),
				),
			},
			extensionIdempotentStep(config),
			extensionImportStep(),
		},
	})
}

func TestAccExtension_complete(t *testing.T) {
	config := hclExtensionComplete(extensionTestPublisher, extensionTestName)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkExtensionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					checkExtensionExist(extensionTestName),
					captureExtensionEvidence(extensionTestNode),
					resource.TestCheckResourceAttr(extensionTestNode, "disabled", "false"),
					resource.TestCheckResourceAttrSet(extensionTestNode, "publisher_name"),
					resource.TestCheckResourceAttrSet(extensionTestNode, "extension_name"),
					checkExtensionAttributesSet(extensionTestNode),
					checkExtensionMatchesService(extensionTestNode),
				),
			},
			extensionIdempotentStep(config),
			extensionImportStep(),
		},
	})
}

func TestAccExtension_update(t *testing.T) {
	disabled := hclExtensionUpdate(extensionTestPublisher, extensionTestName, true)
	enabled := hclExtensionUpdate(extensionTestPublisher, extensionTestName, false)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkExtensionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclExtensionBasic(extensionTestPublisher, extensionTestName),
				Check: resource.ComposeTestCheckFunc(
					checkExtensionExist(extensionTestName),
					captureExtensionEvidence(extensionTestNode),
					resource.TestCheckResourceAttr(extensionTestNode, "disabled", "false"),
					checkExtensionAttributesSet(extensionTestNode),
				),
			},
			extensionImportStep(),
			{
				Config: disabled,
				Check: resource.ComposeTestCheckFunc(
					checkExtensionExist(extensionTestName),
					resource.TestCheckResourceAttr(extensionTestNode, "disabled", "true"),
					resource.TestCheckResourceAttrWith(extensionTestNode, "install_state_flags", func(value string) error {
						if !strings.Contains(value, "disabled") {
							return fmt.Errorf("install_state_flags is %q, expected it to hold the disabled flag", value)
						}
						return nil
					}),
					checkExtensionMatchesService(extensionTestNode),
				),
			},
			extensionIdempotentStep(disabled),
			extensionImportStep(),
			{
				Config: enabled,
				Check: resource.ComposeTestCheckFunc(
					checkExtensionExist(extensionTestName),
					resource.TestCheckResourceAttr(extensionTestNode, "disabled", "false"),
					resource.TestCheckResourceAttrSet(extensionTestNode, "scope.#"),
					checkExtensionMatchesService(extensionTestNode),
				),
			},
			extensionIdempotentStep(enabled),
			extensionImportStep(),
		},
	})
}

// TestAccExtension_createDisabled installs the extension already disabled (a non-default value on
// create, which needs a second call after the install), then enables it again. The scenario came
// from the acceptance test of betterado_extension_install, removed in 3.0.0.
func TestAccExtension_createDisabled(t *testing.T) {
	disabled := hclExtensionUpdate(extensionTestPublisher, extensionTestName, true)
	enabled := hclExtensionUpdate(extensionTestPublisher, extensionTestName, false)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkExtensionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: disabled,
				Check: resource.ComposeTestCheckFunc(
					checkExtensionExist(extensionTestName),
					resource.TestCheckResourceAttr(extensionTestNode, "disabled", "true"),
					resource.TestCheckResourceAttrWith(extensionTestNode, "install_state_flags", func(value string) error {
						if !strings.Contains(value, "disabled") {
							return fmt.Errorf("install_state_flags is %q, expected it to hold the disabled flag", value)
						}
						return nil
					}),
					checkExtensionMatchesService(extensionTestNode),
				),
			},
			extensionIdempotentStep(disabled),
			{
				Config: enabled,
				Check: resource.ComposeTestCheckFunc(
					checkExtensionExist(extensionTestName),
					resource.TestCheckResourceAttr(extensionTestNode, "disabled", "false"),
					checkExtensionMatchesService(extensionTestNode),
				),
			},
			extensionIdempotentStep(enabled),
			extensionImportStep(),
		},
	})
}

// TestAccExtension_version installs the extension, then pins the version the service installed.
// The service installs and keeps the latest published version, so pinning that version is the one
// pin that holds: it changes nothing, and it survives an import.
func TestAccExtension_version(t *testing.T) {
	installedVersion := ""
	steps := []resource.TestStep{
		{
			Config: hclExtensionBasic(extensionTestPublisher, extensionTestName),
			Check: resource.ComposeTestCheckFunc(
				checkExtensionExist(extensionTestName),
				captureExtensionEvidence(extensionTestNode),
				checkExtensionAttributesSet(extensionTestNode),
				func(s *terraform.State) error {
					installedVersion = s.RootModule().Resources[extensionTestNode].Primary.Attributes["version"]
					if installedVersion == "" {
						return fmt.Errorf("the installed version is not in state")
					}
					return nil
				},
			),
		},
		// Placeholders for the pinned configuration, replaced once the installed version is known.
		extensionIdempotentStep(hclExtensionBasic(extensionTestPublisher, extensionTestName)),
		{Config: hclExtensionBasic(extensionTestPublisher, extensionTestName)},
		extensionImportStep(),
	}
	// A check runs before the next step is read, so the pinned configuration can name the version.
	steps[0].Check = resource.ComposeTestCheckFunc(steps[0].Check, func(*terraform.State) error {
		pinned := hclExtensionVersion(extensionTestPublisher, extensionTestName, installedVersion)
		steps[1] = extensionIdempotentStep(pinned)
		steps[2] = resource.TestStep{
			Config: pinned,
			Check: resource.ComposeTestCheckFunc(
				checkExtensionVersion(extensionTestNode, installedVersion),
				checkExtensionMatchesService(extensionTestNode),
			),
		}
		return nil
	})
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkExtensionDestroyed,
		Steps:                    steps,
	})
}

// TestAccExtension_versionNotLatestIsRejected asks for a published version that is not the latest.
// The service installs the latest version whatever is asked for, so the apply fails after it
// has installed the extension. The identity is kept in state, so the test's destroy uninstalls it.
func TestAccExtension_versionNotLatestIsRejected(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkExtensionDestroyed,
		Steps: []resource.TestStep{
			{
				Config:      hclExtensionVersion(extensionTestPublisher, extensionTestName, extensionTestVersionOld),
				ExpectError: extensionWrappedRegexp("the service installs the latest published version of an extension"),
			},
		},
	})
}

// TestAccExtension_uninstallReason sets the reason and reason code sent when the extension is
// uninstalled, changes them in place, then replaces the extension, which uninstalls it with the reason
// in state: the service must accept the reason and the reason code. The service does not return
// them anywhere (neither the installed extension nor its audit log carries them), so what the
// service did with them cannot be read back.
func TestAccExtension_uninstallReason(t *testing.T) {
	const (
		firstReason  = "betterado acceptance test"
		secondReason = "betterado acceptance test cleanup"
	)
	first := hclExtensionUninstallReason(extensionTestPublisher, extensionTestName, "one", firstReason, "other")
	second := hclExtensionUninstallReason(extensionTestPublisher, extensionTestName, "one", secondReason, "cleanup")
	replaced := hclExtensionUninstallReason(extensionTestPublisher, extensionTestName, "two", secondReason, "cleanup")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkExtensionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					checkExtensionExist(extensionTestName),
					captureExtensionEvidence(extensionTestNode),
					resource.TestCheckResourceAttr(extensionTestNode, "uninstall_reason", firstReason),
					resource.TestCheckResourceAttr(extensionTestNode, "uninstall_reason_code", "other"),
				),
			},
			extensionIdempotentStep(first),
			extensionImportStep(),
			{
				Config: second,
				Check: resource.ComposeTestCheckFunc(
					checkExtensionExist(extensionTestName),
					resource.TestCheckResourceAttr(extensionTestNode, "uninstall_reason", secondReason),
					resource.TestCheckResourceAttr(extensionTestNode, "uninstall_reason_code", "cleanup"),
					checkExtensionMatchesService(extensionTestNode),
				),
			},
			extensionIdempotentStep(second),
			{
				// The trigger replaces the extension: it is uninstalled with the reason in state, then installed again.
				Config: replaced,
				Check: resource.ComposeTestCheckFunc(
					checkExtensionExist(extensionTestName),
					resource.TestCheckResourceAttr(extensionTestNode, "uninstall_reason", secondReason),
					checkExtensionMatchesService(extensionTestNode),
				),
			},
			extensionIdempotentStep(replaced),
		},
	})
}

// TestAccExtension_blankIdentifiers asserts a blank publisher or extension id is refused at plan time.
func TestAccExtension_blankIdentifiers(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclExtensionBasic(" ", extensionTestName),
				PlanOnly:    true,
				ExpectError: extensionWrappedRegexp("publisher_id must not be empty or consist only of whitespace"),
			},
			{
				Config:      hclExtensionBasic(extensionTestPublisher, ""),
				PlanOnly:    true,
				ExpectError: extensionWrappedRegexp("extension_id must not be empty or consist only of whitespace"),
			},
		},
	})
}

func TestAccExtension_requireImportError(t *testing.T) {
	config := hclExtensionBasic(extensionTestPublisher, extensionTestName)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkExtensionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					checkExtensionExist(extensionTestName),
					captureExtensionEvidence(extensionTestNode),
					checkExtensionAttributesSet(extensionTestNode),
				),
			},
			extensionIdempotentStep(config),
			extensionImportStep(),
			{
				Config:      hclExtensionImportError(extensionTestPublisher, extensionTestName),
				ExpectError: requiresExtensionImportError(extensionTestPublisher, extensionTestName),
			},
		},
	})
}

func checkExtensionDestroyed(s *terraform.State) error {
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_extension" {
			continue
		}
		ids := strings.Split(res.Primary.ID, "/")
		if len(ids) != 2 {
			return fmt.Errorf("unexpected extension resource ID format: %s", res.Primary.ID)
		}
		if err := checkExtensionUninstalled(ids[0], ids[1]); err != nil {
			return err
		}
	}
	return nil
}

func checkExtensionExist(expectedExtensionId string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[extensionTestNode]
		if !ok {
			return fmt.Errorf("Did not find `betterado_extension` in the TF state")
		}

		clients, err := getDirectExtensionClient()
		if err != nil {
			return fmt.Errorf("checkExtensionExist: failed to build client: %v", err)
		}
		ids := strings.Split(res.Primary.ID, "/")
		if len(ids) != 2 {
			return fmt.Errorf("unexpected extension resource ID format: %s", res.Primary.ID)
		}

		extension, err := clients.ExtensionManagementClient.GetInstalledExtensionByName(clients.Ctx, extensionmanagement.GetInstalledExtensionByNameArgs{
			PublisherName: &ids[0],
			ExtensionName: &ids[1],
		})
		if err != nil {
			return fmt.Errorf("Extension with Publisher ID=%s , Extension ID: %s cannot be found!. Error=%v", ids[0], ids[1], err)
		}

		if *extension.ExtensionId != expectedExtensionId {
			return fmt.Errorf("Extension with Publisher ID=%s has Extension ID=%s, but expected Extension ID=%s", *extension.PublisherId, *extension.ExtensionId, expectedExtensionId)
		}
		return nil
	}
}

// extensionWrappedRegexp matches a diagnostic text that terraform wraps at the terminal width:
// any run of whitespace stands for a space.
func extensionWrappedRegexp(text string) *regexp.Regexp {
	return regexp.MustCompile(strings.ReplaceAll(regexp.QuoteMeta(text), " ", `\s+`))
}

// requiresExtensionImportError matches the install error of an extension that is already installed.
func requiresExtensionImportError(publisherId, extensionId string) *regexp.Regexp {
	message := fmt.Sprintf("Installing extension for Publisher: %s, Name: %s. Error: TF1590010: Extension %s.%s is already installed in this organization",
		publisherId, extensionId, publisherId, extensionId)
	return extensionWrappedRegexp(message)
}

func hclExtensionBasic(publisherId, extensionId string) string {
	return fmt.Sprintf(`
resource "betterado_extension" "test" {
  publisher_id = "%s"
  extension_id = "%s"
}`, publisherId, extensionId)
}

func hclExtensionComplete(publisherId, extensionId string) string {
	return fmt.Sprintf(`
resource "betterado_extension" "test" {
  publisher_id = "%s"
  extension_id = "%s"
  disabled     = false
}`, publisherId, extensionId)
}

func hclExtensionUpdate(publisherId, extensionId string, disabled bool) string {
	return fmt.Sprintf(`
resource "betterado_extension" "test" {
  publisher_id = "%s"
  extension_id = "%s"
  disabled     = %t
}`, publisherId, extensionId, disabled)
}

func hclExtensionVersion(publisherId, extensionId, version string) string {
	return fmt.Sprintf(`
resource "betterado_extension" "test" {
  publisher_id = "%s"
  extension_id = "%s"
  version      = "%s"
}`, publisherId, extensionId, version)
}

// hclExtensionUninstallReason sets the uninstall reason; a new trigger value replaces the extension.
func hclExtensionUninstallReason(publisherId, extensionId, trigger, reason, reasonCode string) string {
	return fmt.Sprintf(`
resource "terraform_data" "trigger" {
  input = "%s"
}

resource "betterado_extension" "test" {
  publisher_id          = "%s"
  extension_id          = "%s"
  uninstall_reason      = "%s"
  uninstall_reason_code = "%s"

  lifecycle {
    replace_triggered_by = [terraform_data.trigger]
  }
}`, trigger, publisherId, extensionId, reason, reasonCode)
}

func hclExtensionImportError(publisherId, extensionId string) string {
	return fmt.Sprintf(`
%s

resource "betterado_extension" "import" {
  publisher_id = betterado_extension.test.publisher_id
  extension_id = betterado_extension.test.extension_id
}`, hclExtensionBasic(publisherId, extensionId))
}
