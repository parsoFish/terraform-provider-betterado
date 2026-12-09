package extension

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmanagementextras"
)

var (
	// extensionReadTimeout bounds how long a write waits for the service to show its result.
	extensionReadTimeout time.Duration // zero: the retry package's default
	// extensionPollInterval is the pause between two reads while waiting for a write to show.
	extensionPollInterval time.Duration // zero: the retry package's default
	// extensionAssetTypes asks the by-name read for every file of the installed version.
	extensionAssetTypes = []string{"*"}
	// errExtensionNotFound reports that the extension is not installed in the organization.
	errExtensionNotFound = errors.New("extension is not installed")
)

// extensionSnapshot is one consistent read of an installed extension.
type extensionSnapshot struct {
	extension        *extensionmanagementextras.InstalledExtension
	lastVersionCheck *time.Time
}

// loadExtensionSnapshot reads the installed extension and its extension state. A 404 on the
// extension is errExtensionNotFound; every other failure is returned as it is.
func loadExtensionSnapshot(ctx context.Context, c *client.AggregatedClient, publisherID, extensionID string) (*extensionSnapshot, error) {
	includeIssues := true
	ext, err := c.ExtensionManagementExtras.GetInstalledExtensionByName(ctx, extensionmanagementextras.GetInstalledExtensionByNameArgs{
		PublisherName:             &publisherID,
		ExtensionName:             &extensionID,
		AssetTypes:                &extensionAssetTypes,
		IncludeInstallationIssues: &includeIssues,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil, fmt.Errorf("%s/%s: %w", publisherID, extensionID, errExtensionNotFound)
		}
		return nil, fmt.Errorf("reading extension %s/%s: %w", publisherID, extensionID, err)
	}
	if ext == nil {
		return nil, fmt.Errorf("%s/%s: %w", publisherID, extensionID, errExtensionNotFound)
	}

	states, err := c.ExtensionManagementExtras.GetExtensionStates(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the extension states for %s/%s: %w", publisherID, extensionID, err)
	}
	return &extensionSnapshot{extension: ext, lastVersionCheck: extensionLastVersionCheck(states, publisherID, extensionID)}, nil
}

// extensionLastVersionCheck finds the last version check of one extension in the list of states.
func extensionLastVersionCheck(states *[]extensionmanagement.ExtensionState, publisherID, extensionID string) *time.Time {
	if states == nil {
		return nil
	}
	for _, state := range *states {
		if state.PublisherName == nil || state.ExtensionName == nil || state.LastVersionCheck == nil {
			continue
		}
		if strings.EqualFold(*state.PublisherName, publisherID) && strings.EqualFold(*state.ExtensionName, extensionID) {
			checked := state.LastVersionCheck.Time
			return &checked
		}
	}
	return nil
}

// awaitExtensionSnapshot polls until the extension is readable and ready accepts what was read.
// The service is eventually consistent after a write, so a read straight after an install or an
// update can show the old state, or none. It stops with a clear error when the timeout passes or
// the context ends; a read failure other than "not installed" ends it at once. ready says whether
// the read shows the write and, when it does not, what it shows instead.
func awaitExtensionSnapshot(ctx context.Context, c *client.AggregatedClient, publisherID, extensionID, waitingFor string, ready func(*extensionSnapshot) (bool, string)) (*extensionSnapshot, error) {
	var lastSeen string
	snapshot, err := retry.UntilValue(ctx, retry.Options{
		What:      fmt.Sprintf("extension %s/%s to show %s", publisherID, extensionID, waitingFor),
		Timeout:   extensionReadTimeout,
		Interval:  extensionPollInterval,
		Retryable: func(err error) bool { return errors.Is(err, errExtensionNotFound) },
	}, func(ctx context.Context) (*extensionSnapshot, bool, error) {
		snapshot, err := loadExtensionSnapshot(ctx, c, publisherID, extensionID)
		if err != nil {
			lastSeen = err.Error()
			return nil, false, err
		}
		ok, seen := ready(snapshot)
		lastSeen = seen
		return snapshot, ok, nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
			return fmt.Sprintf("extension %s/%s did not show %s within %s: %s", publisherID, extensionID, waitingFor, t.Timeout, lastSeen)
		})
	}
	return snapshot, nil
}
