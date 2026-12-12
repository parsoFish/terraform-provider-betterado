package testutils

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// UseExtension makes an extension available to the calling test and restores the
// organisation afterwards. The extension is organisation-wide and tests in different
// processes need it at the same time, so the helper takes a cross-process lock that is held
// until the test's cleanups have run. Under it the helper records whether the extension was
// installed already, installs it only if it was not, and waits for its contributions. In
// the test's cleanup it uninstalls the extension only if this call installed it, and reads
// back that it is gone, before the lock is released. An extension that was installed
// before stays; one the tests installed is removed, whichever test runs first or last.
//
// Intended for use in acceptance-test PreCheck functions, instead of managing the extension
// as a Terraform resource (which fails with TF1590010 when a previous run left it installed).
func UseExtension(t *testing.T, publisherId, extensionId string) {
	t.Helper()
	LockExtension(t, publisherId, extensionId)

	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	clients, err := client.GetAzdoClient(checkContext(), azuredevops.NewAuthProviderPAT(pat), orgURL)
	if err != nil {
		t.Fatalf("UseExtension: build client: %v", err)
	}

	installed, err := extensionInstalled(checkContext(), clients, publisherId, extensionId)
	if err != nil {
		t.Fatalf("UseExtension: checking extension %s.%s: %v", publisherId, extensionId, err)
	}
	if installed {
		t.Logf("UseExtension: %s.%s was already installed; leaving it installed", publisherId, extensionId)
		waitForExtensionContributions(t, clients, publisherId, extensionId)
		return
	}

	// Registered before the install: an install whose answer is lost, or a wait that fails,
	// must not leave the extension behind. Uninstalling one that is absent is not an error.
	t.Cleanup(func() { uninstallExtension(t, clients, publisherId, extensionId) })
	_, installErr := clients.ExtensionManagementClient.InstallExtensionByName(checkContext(), extensionmanagement.InstallExtensionByNameArgs{
		PublisherName: &publisherId,
		ExtensionName: &extensionId,
	})
	if installErr != nil {
		t.Fatalf("UseExtension: install extension %s.%s: %v", publisherId, extensionId, installErr)
	}
	waitForExtensionContributions(t, clients, publisherId, extensionId)
}

// LockExtension takes the cross-process lock of one extension and holds it until the test's
// cleanups have run. A test that installs the extension itself, as a Terraform resource,
// calls it in PreCheck so that no test in another process installs or removes the same
// extension meanwhile.
func LockExtension(t *testing.T, publisherId, extensionId string) {
	t.Helper()
	LockOrgResource(t, extensionLockKey(publisherId, extensionId))
}

// extensionLockKey is the lock key shared by every test that uses the extension.
func extensionLockKey(publisherId, extensionId string) string {
	return "extension-" + strings.ToLower(strings.NewReplacer(".", "-").Replace(publisherId+"-"+extensionId))
}

// extensionNotFound reports whether err says the extension is not installed.
func extensionNotFound(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "ExtensionDoesNotExist") || strings.Contains(msg, "404") || strings.Contains(msg, "TF1590003")
}

// extensionInstalled reads whether the extension is installed; any error other than "not
// installed" is returned.
func extensionInstalled(ctx context.Context, clients *client.AggregatedClient, publisherId, extensionId string) (bool, error) {
	_, err := clients.ExtensionManagementClient.GetInstalledExtensionByName(ctx, extensionmanagement.GetInstalledExtensionByNameArgs{
		PublisherName: &publisherId,
		ExtensionName: &extensionId,
	})
	switch {
	case err == nil:
		return true, nil
	case extensionNotFound(err):
		return false, nil
	default:
		return false, err
	}
}

// uninstallExtension removes an extension this test installed and waits until reads show it
// gone, so the next holder of the lock finds the organisation as it was.
func uninstallExtension(t *testing.T, clients *client.AggregatedClient, publisherId, extensionId string) {
	t.Helper()
	err := clients.ExtensionManagementClient.UninstallExtensionByName(checkContext(), extensionmanagement.UninstallExtensionByNameArgs{
		PublisherName: &publisherId,
		ExtensionName: &extensionId,
	})
	if err != nil && !extensionNotFound(err) {
		t.Errorf("UseExtension: uninstall extension %s.%s: %v", publisherId, extensionId, err)
		return
	}
	err = retry.Until(checkContext(), retry.Options{
		What:      fmt.Sprintf("extension %s.%s to be gone", publisherId, extensionId),
		Timeout:   3 * time.Minute,
		Interval:  3 * time.Second,
		Stable:    3,
		Retryable: func(error) bool { return true },
	}, func(ctx context.Context) (bool, error) {
		installed, err := extensionInstalled(ctx, clients, publisherId, extensionId)
		return !installed, err
	})
	if err != nil {
		t.Errorf("UseExtension: %v", err)
	}
}

// waitForExtensionContributions waits until the service reports the installed extension with
// its contributions on several reads in a row. The install call returns before the
// contributions are registered on every replica, and a work item control that names one is
// refused with VS403120 until then.
func waitForExtensionContributions(t *testing.T, clients *client.AggregatedClient, publisherId, extensionId string) {
	t.Helper()
	err := retry.Until(checkContext(), retry.Options{
		What:      fmt.Sprintf("the contributions of extension %s.%s", publisherId, extensionId),
		Timeout:   3 * time.Minute,
		Interval:  3 * time.Second,
		Stable:    4,
		Retryable: func(error) bool { return true },
	}, func(ctx context.Context) (bool, error) {
		installed, err := clients.ExtensionManagementClient.GetInstalledExtensionByName(ctx, extensionmanagement.GetInstalledExtensionByNameArgs{
			PublisherName: &publisherId,
			ExtensionName: &extensionId,
		})
		if err != nil {
			return false, err
		}
		return installed != nil && installed.Contributions != nil && len(*installed.Contributions) > 0, nil
	})
	if err != nil {
		t.Fatalf("UseExtension: %v", err)
	}
}
