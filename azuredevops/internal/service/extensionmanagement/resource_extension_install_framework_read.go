package extensionmanagement

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// The service is eventually consistent after a write: a read issued straight after an install or an update can
// still show the previous state or not find the extension at all. The package variables are the bounds of the
// poll that waits for a read to reflect what was written; tests shorten them.
var (
	extensionInstallPollTimeout  = 2 * time.Minute
	extensionInstallPollInterval = 2 * time.Second
)

// extensionInstallAssetTypes asks the by-name read for every asset file, so the files attribute is populated.
var extensionInstallAssetTypes = []string{"*"}

// extensionInstallObservation is what one read of an installed extension returns: the extension itself and, when
// the extension-states route lists it, its state.
type extensionInstallObservation struct {
	extension *extensionmanagement.InstalledExtension
	state     *extensionmanagement.ExtensionState
}

// extensionInstallExpectation is the part of the configuration a read must show before it is trusted after a write.
type extensionInstallExpectation struct {
	// disabled is the disabled flag that was written, nil when the write did not set it.
	disabled *bool
	// version is the version that was written, empty when the latest was requested.
	version string
}

func (e extensionInstallExpectation) reflectedBy(ext *extensionmanagement.InstalledExtension) bool {
	if e.disabled != nil {
		var flags *extensionmanagement.ExtensionStateFlags
		if ext.InstallState != nil {
			flags = ext.InstallState.Flags
		}
		if extensionInstallIsDisabled(flags) != *e.disabled {
			return false
		}
	}
	if e.version != "" && (ext.Version == nil || *ext.Version != e.version) {
		return false
	}
	return true
}

// getInstalledExtension reads the installed extension by name, with its asset files. The error is returned
// unchanged so the caller can tell a 404 (uninstalled outside Terraform) from every other failure.
func (r *ExtensionInstallResource) getInstalledExtension(ctx context.Context, publisherID, extensionID string) (*extensionmanagement.InstalledExtension, error) {
	return r.client.ExtensionManagementClient.GetInstalledExtensionByName(ctx,
		extensionmanagement.GetInstalledExtensionByNameArgs{
			PublisherName: &publisherID,
			ExtensionName: &extensionID,
			AssetTypes:    &extensionInstallAssetTypes,
		})
}

// observeInstalledExtension adds the extension-states entry of an installed extension that was already read.
func (r *ExtensionInstallResource) observeInstalledExtension(ctx context.Context, publisherID, extensionID string, ext *extensionmanagement.InstalledExtension) (*extensionInstallObservation, error) {
	states, err := r.client.ExtensionManagementClient.GetExtensionStates(ctx,
		extensionmanagement.GetExtensionStatesArgs{
			IncludeDisabled:           converter.Bool(true),
			IncludeErrors:             converter.Bool(true),
			IncludeInstallationIssues: converter.Bool(true),
		})
	if err != nil {
		return nil, fmt.Errorf("reading the extension states: %w", err)
	}

	observation := &extensionInstallObservation{extension: ext}
	if states != nil {
		for i := range *states {
			candidate := (*states)[i]
			if candidate.PublisherName != nil && candidate.ExtensionName != nil &&
				strings.EqualFold(*candidate.PublisherName, publisherID) &&
				strings.EqualFold(*candidate.ExtensionName, extensionID) {
				observation.state = &candidate
				break
			}
		}
	}
	return observation, nil
}

// readInstalledExtension reads the installed extension and its state. A nil observation with a nil error means the
// service answered without an extension.
func (r *ExtensionInstallResource) readInstalledExtension(ctx context.Context, publisherID, extensionID string) (*extensionInstallObservation, error) {
	ext, err := r.getInstalledExtension(ctx, publisherID, extensionID)
	if err != nil {
		return nil, err
	}
	if ext == nil {
		return nil, nil
	}
	return r.observeInstalledExtension(ctx, publisherID, extensionID, ext)
}

// waitForInstalledExtension polls the read until it reflects the expectation, the poll times out or the context
// ends. A 404 during the poll is the service not having caught up yet, not a deletion.
func (r *ExtensionInstallResource) waitForInstalledExtension(ctx context.Context, publisherID, extensionID string, expect extensionInstallExpectation) (*extensionInstallObservation, error) {
	deadline := time.Now().Add(extensionInstallPollTimeout)
	lastSeen := "the extension was not found"
	for {
		ext, err := r.getInstalledExtension(ctx, publisherID, extensionID)
		switch {
		case err != nil && !utils.ResponseWasNotFound(err):
			return nil, err
		case err == nil && ext != nil:
			if expect.reflectedBy(ext) {
				return r.observeInstalledExtension(ctx, publisherID, extensionID, ext)
			}
			lastSeen = "the extension was read back without the written state"
		}

		if !time.Now().Before(deadline) {
			return nil, fmt.Errorf("timed out after %s waiting for %s/%s to show the written state: %s",
				extensionInstallPollTimeout, publisherID, extensionID, lastSeen)
		}
		timer := time.NewTimer(extensionInstallPollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}
