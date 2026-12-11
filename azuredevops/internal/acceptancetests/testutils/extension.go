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

// EnsureExtensionInstalled installs the given extension in the Azure DevOps organisation
// if it is not already installed, and returns once its contributions can be used. It is
// idempotent. Intended for use in acceptance-test PreCheck functions so that tests that
// need a specific extension pre-installed do not need to manage the extension as a
// Terraform resource (which causes flakiness when a previous run left the extension
// installed and the Terraform resource create fails with TF1590010).
//
// The extension is organisation-wide and several tests run at the same time, so no test
// uninstalls an extension this helper installed: an uninstall by one test would remove it
// from under another.
func EnsureExtensionInstalled(t *testing.T, publisherId, extensionId string) {
	t.Helper()
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	clients, err := client.GetAzdoClient(checkContext(), azuredevops.NewAuthProviderPAT(pat), orgURL)
	if err != nil {
		t.Fatalf("EnsureExtensionInstalled: build client: %v", err)
	}

	ctx := checkContext()
	_, err = clients.ExtensionManagementClient.GetInstalledExtensionByName(ctx, extensionmanagement.GetInstalledExtensionByNameArgs{
		PublisherName: &publisherId,
		ExtensionName: &extensionId,
	})
	if err == nil {
		// Already installed; its contributions may still be registering.
		waitForExtensionContributions(t, clients, publisherId, extensionId)
		return
	}
	if !strings.Contains(err.Error(), "ExtensionDoesNotExist") && !strings.Contains(err.Error(), "404") && !strings.Contains(err.Error(), "TF1590003") {
		// Unexpected error checking installation status.
		t.Logf("EnsureExtensionInstalled: unexpected error checking extension %s.%s: %v (will attempt install)", publisherId, extensionId, err)
	}

	// Not installed — install it now.
	_, installErr := clients.ExtensionManagementClient.InstallExtensionByName(ctx, extensionmanagement.InstallExtensionByNameArgs{
		PublisherName: &publisherId,
		ExtensionName: &extensionId,
	})
	if installErr != nil {
		// If it's "already installed" someone beat us to it — that's fine.
		if strings.Contains(installErr.Error(), "TF1590010") || strings.Contains(installErr.Error(), "already installed") {
		} else {
			t.Fatalf("EnsureExtensionInstalled: install extension %s.%s: %v", publisherId, extensionId, installErr)
		}
	}
	waitForExtensionContributions(t, clients, publisherId, extensionId)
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
		t.Fatalf("EnsureExtensionInstalled: %v", err)
	}
}
