//go:build (all || resource_extension) && !exclude_resource_extension

package acceptancetests

import (
	"context"
	"encoding/json"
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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmanagementextras"
)

// extensionAcceptanceAttributes are the attributes read from the service that every installed
// extension has a value for; the others (callbacks, demands, licensing) depend on the manifest.
var extensionAcceptanceAttributes = []string{
	"base_uri", "fallback_base_uri", "marketplace_base_uri", "last_published", "registration_id",
	"manifest_version", "install_state_flags", "install_state_last_updated", "version", "extension_name",
	"publisher_name", "files.#", "demands.#", "restricted_to.#", "scope.#", "install_state_installation_issues.#",
}

// checkExtensionAttributesSet asserts every always-present read attribute is in state.
func checkExtensionAttributesSet(tfNode string) resource.TestCheckFunc {
	checks := make([]resource.TestCheckFunc, 0, len(extensionAcceptanceAttributes))
	for _, attribute := range extensionAcceptanceAttributes {
		checks = append(checks, resource.TestCheckResourceAttrSet(tfNode, attribute))
	}
	return resource.ComposeTestCheckFunc(checks...)
}

// extensionExpectAttribute compares one state attribute with what the service returned: an
// attribute the service does not return is absent from state.
func extensionExpectAttribute(attributes map[string]string, key string, want *string) error {
	got, present := attributes[key]
	switch {
	case want == nil && present && got != "":
		return fmt.Errorf("%s is %q in state, but the service returns none", key, got)
	case want != nil && got != *want:
		return fmt.Errorf("%s is %q in state, the service returns %q", key, got, *want)
	}
	return nil
}

func extensionExpectCount(attributes map[string]string, key string, want int) error {
	got, err := strconv.Atoi(attributes[key])
	if err != nil || got != want {
		return fmt.Errorf("%s is %q in state, the service returns %d", key, attributes[key], want)
	}
	return nil
}

func extensionExpectTime(attributes map[string]string, key string, want time.Time) error {
	got, err := time.Parse(time.RFC3339Nano, attributes[key])
	if err != nil {
		return fmt.Errorf("%s is %q in state, not a time: %v", key, attributes[key], err)
	}
	if !got.Equal(want.UTC()) {
		return fmt.Errorf("%s is %s in state, the service returns %s", key, got, want.UTC())
	}
	return nil
}

// checkExtensionMatchesService reads the installed extension from the service, with its assets,
// and compares every attribute read from the service with the state.
func checkExtensionMatchesService(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		clients, err := getDirectExtensionClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		publisherID, extensionID := res.Primary.Attributes["publisher_id"], res.Primary.Attributes["extension_id"]
		assets := []string{"*"}
		ext, err := clients.ExtensionManagementExtras.GetInstalledExtensionByName(clients.Ctx, extensionmanagementextras.GetInstalledExtensionByNameArgs{
			PublisherName: &publisherID, ExtensionName: &extensionID, AssetTypes: &assets,
		})
		if err != nil {
			return fmt.Errorf("reading %s/%s: %w", publisherID, extensionID, err)
		}

		attributes := res.Primary.Attributes
		var flags, stateFlags, serviceInstance, registration *string
		if ext.Flags != nil {
			value := string(*ext.Flags)
			flags = &value
		}
		if ext.InstallState != nil && ext.InstallState.Flags != nil {
			value := string(*ext.InstallState.Flags)
			stateFlags = &value
		}
		if ext.ServiceInstanceType != nil {
			value := ext.ServiceInstanceType.String()
			serviceInstance = &value
		}
		if ext.RegistrationId != nil {
			value := ext.RegistrationId.String()
			registration = &value
		}
		failures := []error{
			extensionExpectAttribute(attributes, "base_uri", ext.BaseUri),
			extensionExpectAttribute(attributes, "fallback_base_uri", ext.FallbackBaseUri),
			extensionExpectAttribute(attributes, "marketplace_base_uri", ext.MarketplaceBaseUri),
			extensionExpectAttribute(attributes, "language", ext.Language),
			extensionExpectAttribute(attributes, "version", ext.Version),
			extensionExpectAttribute(attributes, "flags", flags),
			extensionExpectAttribute(attributes, "install_state_flags", stateFlags),
			extensionExpectAttribute(attributes, "service_instance_type", serviceInstance),
			extensionExpectAttribute(attributes, "registration_id", registration),
			extensionExpectCount(attributes, "files.#", sliceLen(ext.Files)),
			extensionExpectCount(attributes, "demands.#", sliceLen(ext.Demands)),
			extensionExpectCount(attributes, "restricted_to.#", sliceLen(ext.RestrictedTo)),
			extensionExpectCount(attributes, "scope.#", sliceLen(ext.Scopes)),
		}
		if ext.LastPublished != nil {
			failures = append(failures, extensionExpectTime(attributes, "last_published", ext.LastPublished.Time))
		}
		if ext.InstallState != nil && ext.InstallState.LastUpdated != nil {
			failures = append(failures, extensionExpectTime(attributes, "install_state_last_updated", ext.InstallState.LastUpdated.Time))
		}
		if ext.ManifestVersion != nil {
			failures = append(failures, extensionExpectAttribute(attributes, "manifest_version", stringPointer(strconv.FormatFloat(*ext.ManifestVersion, 'g', -1, 64))))
		}
		if ext.EventCallbacks != nil {
			failures = append(
				failures,
				extensionExpectAttribute(attributes, "event_callbacks.pre_install", callbackURI(ext.EventCallbacks.PreInstall)),
				extensionExpectAttribute(attributes, "event_callbacks.post_install", callbackURI(ext.EventCallbacks.PostInstall)),
				extensionExpectAttribute(attributes, "event_callbacks.version_check", callbackURI(ext.EventCallbacks.VersionCheck)),
			)
		}
		for _, failure := range failures {
			if failure != nil {
				return failure
			}
		}
		return nil
	}
}

func sliceLen[T any](values *[]T) int {
	if values == nil {
		return 0
	}
	return len(*values)
}

func stringPointer(value string) *string { return &value }

func callbackURI(callback *extensionmanagement.ExtensionEventCallback) *string {
	if callback == nil {
		return nil
	}
	return callback.Uri
}

// checkExtensionVersion asserts the version in state and the version the service shows.
func checkExtensionVersion(tfNode, version string) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttr(tfNode, "version", version),
		func(s *terraform.State) error {
			res := s.RootModule().Resources[tfNode]
			clients, err := getDirectExtensionClient()
			if err != nil {
				return err
			}
			publisherID, extensionID := res.Primary.Attributes["publisher_id"], res.Primary.Attributes["extension_id"]
			ext, err := clients.ExtensionManagementClient.GetInstalledExtensionByName(clients.Ctx, extensionmanagement.GetInstalledExtensionByNameArgs{
				PublisherName: &publisherID, ExtensionName: &extensionID,
			})
			if err != nil {
				return err
			}
			if ext.Version == nil || *ext.Version != version {
				return fmt.Errorf("the service shows version %v, expected %s", ext.Version, version)
			}
			return nil
		},
	)
}

// checkExtensionUninstalled waits until the service no longer has the extension. Only a 404 counts
// as gone: any other error fails the check rather than passing it.
func checkExtensionUninstalled(publisherID, extensionID string) error {
	clients, err := getDirectExtensionClient()
	if err != nil {
		return fmt.Errorf("building the client: %w", err)
	}
	return testutils.EventuallyGone(func() error {
		_, err := clients.ExtensionManagementClient.GetInstalledExtensionByName(clients.Ctx, extensionmanagement.GetInstalledExtensionByNameArgs{
			PublisherName: &publisherID,
			ExtensionName: &extensionID,
		})
		switch {
		case err == nil:
			return fmt.Errorf("extension %s/%s should not exist", publisherID, extensionID)
		case utils.ResponseWasNotFound(err):
			return nil
		default:
			return fmt.Errorf("checking that extension %s/%s is gone: %w", publisherID, extensionID, err)
		}
	})
}

// extensionAuditEntry is one entry of the audit log of an extension.
type extensionAuditEntry struct {
	AuditAction string  `json:"auditAction"`
	Comment     *string `json:"comment"`
}

// readExtensionAuditLog reads the audit log of the extension: the uninstall reason is recorded as the
// comment of an entry. It is a GET, with the credentials of the test environment.
func readExtensionAuditLog(t *testing.T, publisherID, extensionID string) ([]extensionAuditEntry, error) {
	t.Helper()
	orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
	url := fmt.Sprintf("https://extmgmt.dev.azure.com/%s/_apis/extensionmanagement/auditlog/%s/%s?api-version=7.1-preview.1",
		extractExtensionOrgName(orgURL), publisherID, extensionID)
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	request.SetBasicAuth("", os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN"))
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("audit log of %s/%s: HTTP %d", publisherID, extensionID, response.StatusCode)
	}
	var log struct {
		Entries []extensionAuditEntry `json:"entries"`
	}
	if err := json.Unmarshal(body, &log); err != nil {
		return nil, err
	}
	return log.Entries, nil
}
