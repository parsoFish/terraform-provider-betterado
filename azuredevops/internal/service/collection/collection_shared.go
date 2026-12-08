// Package collection holds the resources and data sources of the Organization
// area's Collections routes: the avatar and the property bag of the collection
// (the Azure DevOps organization itself). Nothing here renames the
// organization or transfers its owner.
package collection

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/orgcollection"
)

const (
	// collectionDefaultSettleTimeout bounds how long a write waits for the service to reflect it.
	collectionDefaultSettleTimeout = 90 * time.Second
	// collectionDefaultSettleInterval is the pause between those reads.
	collectionDefaultSettleInterval = 2 * time.Second
)

// collectionSettle configures the bounded wait after a write; the zero value
// means the defaults.
type collectionSettle struct {
	timeout  time.Duration
	interval time.Duration
}

func (s collectionSettle) withDefaults() collectionSettle {
	if s.timeout <= 0 {
		s.timeout = collectionDefaultSettleTimeout
	}
	if s.interval <= 0 {
		s.interval = collectionDefaultSettleInterval
	}
	return s
}

// collectionWaitUntil polls check until it reports done, the context ends or the
// timeout passes. what names the awaited condition in the timeout error.
func collectionWaitUntil(ctx context.Context, cfg collectionSettle, what string, check func(context.Context) (bool, error)) error {
	cfg = cfg.withDefaults()
	ctx, cancel := context.WithTimeout(ctx, cfg.timeout)
	defer cancel()
	for {
		done, err := check(ctx)
		if err != nil {
			return err
		}
		if done {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("timed out after %s waiting for %s", cfg.timeout, what)
		case <-time.After(cfg.interval):
		}
	}
}

// collectionClientFor returns the collection client for the provider's organization.
func collectionClientFor(c *client.AggregatedClient) orgcollection.Client {
	return orgcollection.NewClient(c.OrganizationURL, c.BasicAuth)
}

// collectionConfigure extracts the aggregated client from provider data. ok is
// false (with a diagnostic) when the data is of another type.
func collectionConfigure(providerData any, diags *diag.Diagnostics) (orgcollection.Client, bool) {
	if providerData == nil {
		return nil, false
	}
	agg, ok := providerData.(*client.AggregatedClient)
	if !ok {
		diags.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", providerData))
		return nil, false
	}
	return collectionClientFor(agg), true
}

// collectionReady reports whether the resource was configured, adding a diagnostic when not.
func collectionReady(c orgcollection.Client, what string, diags *diag.Diagnostics) bool {
	if c == nil {
		diags.AddError("Client not configured", what+": provider client not configured")
		return false
	}
	return true
}

// collectionOwnID resolves the id of the collection the credentials belong to.
// given is used as is when set (a configured collection_id).
func collectionOwnID(ctx context.Context, c orgcollection.Client, given string) (string, error) {
	if strings.TrimSpace(given) != "" {
		return given, nil
	}
	own, err := c.GetCollection(ctx)
	if err != nil {
		return "", fmt.Errorf("reading the organization's collection record: %w", err)
	}
	return own.ID, nil
}

// collectionImageDigest returns the hex sha256 of an image.
func collectionImageDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

var errCollectionNotOwn = errors.New("only the collection the provider's credentials belong to can be managed")
