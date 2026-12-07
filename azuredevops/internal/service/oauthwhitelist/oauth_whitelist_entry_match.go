// Package oauthwhitelist holds the resource of the organisation's OAuth
// whitelist: the OAuth applications allowed to reach an organisation that has
// turned third-party OAuth access off.
//
// No whitelist entry has ever been seen live (the list is empty), so the
// resource does not guess the entry's field names: the entry is a JSON object
// the practitioner writes, sent to the service as is and recognised in the list
// by the fields the practitioner gave.
package oauthwhitelist

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/oauthwhitelist"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const (
	// oauthWhitelistDefaultSettleTimeout bounds how long a write waits for the service to reflect it.
	oauthWhitelistDefaultSettleTimeout = 90 * time.Second
	// oauthWhitelistDefaultSettleInterval is the pause between those reads.
	oauthWhitelistDefaultSettleInterval = 2 * time.Second
)

// oauthWhitelistSettle configures the bounded wait after a write; the zero
// value means the defaults.
type oauthWhitelistSettle struct {
	timeout  time.Duration
	interval time.Duration
}

func (s oauthWhitelistSettle) withDefaults() oauthWhitelistSettle {
	if s.timeout <= 0 {
		s.timeout = oauthWhitelistDefaultSettleTimeout
	}
	if s.interval <= 0 {
		s.interval = oauthWhitelistDefaultSettleInterval
	}
	return s
}

// oauthWhitelistWaitUntil polls check until it reports done, the context ends or
// the timeout passes. what names the awaited condition in the timeout error.
func oauthWhitelistWaitUntil(ctx context.Context, cfg oauthWhitelistSettle, what string, check func(context.Context) (bool, error)) error {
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

// oauthWhitelistConfigure extracts the whitelist client from provider data. ok
// is false (with a diagnostic) when the data is of another type.
func oauthWhitelistConfigure(providerData any, diags *diag.Diagnostics) (oauthwhitelist.Client, bool) {
	if providerData == nil {
		return nil, false
	}
	agg, ok := providerData.(*client.AggregatedClient)
	if !ok {
		diags.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", providerData))
		return nil, false
	}
	return agg.OAuthWhitelistClient, agg.OAuthWhitelistClient != nil
}

// oauthWhitelistParseEntry decodes a configured entry: a non-empty JSON object.
func oauthWhitelistParseEntry(raw string) (oauthwhitelist.Entry, error) {
	var entry oauthwhitelist.Entry
	if err := json.Unmarshal([]byte(raw), &entry); err != nil {
		return nil, fmt.Errorf("the entry must be a JSON object: %w", err)
	}
	if len(entry) == 0 {
		return nil, errors.New("the entry must be a JSON object with at least one field")
	}
	return entry, nil
}

// oauthWhitelistCanonical renders an entry as compact JSON with sorted keys,
// the form terraform's jsonencode produces.
func oauthWhitelistCanonical(entry oauthwhitelist.Entry) (string, error) {
	out, err := json.Marshal(map[string]interface{}(entry))
	if err != nil {
		return "", fmt.Errorf("encoding the entry: %w", err)
	}
	return string(out), nil
}

// oauthWhitelistEntryID derives the resource id from the canonical entry: the
// service gives an entry no identifier of its own that is known.
func oauthWhitelistEntryID(canonical string) string {
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])
}

// oauthWhitelistMatches reports whether a listed entry carries every field of
// want. The service may add fields of its own; keys and text compare without
// regard to case, because the service answers in camel case and lower-cased ids.
func oauthWhitelistMatches(want, listed oauthwhitelist.Entry) bool {
	return oauthWhitelistSubset(map[string]interface{}(want), map[string]interface{}(listed))
}

func oauthWhitelistSubset(want, got map[string]interface{}) bool {
	for key, wantValue := range want {
		found := false
		for gotKey, gotValue := range got {
			if strings.EqualFold(key, gotKey) {
				if !oauthWhitelistValueEqual(wantValue, gotValue) {
					return false
				}
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func oauthWhitelistValueEqual(want, got interface{}) bool {
	switch w := want.(type) {
	case string:
		g, ok := got.(string)
		return ok && strings.EqualFold(w, g)
	case map[string]interface{}:
		g, ok := got.(map[string]interface{})
		return ok && oauthWhitelistSubset(w, g)
	case []interface{}:
		g, ok := got.([]interface{})
		if !ok || len(w) != len(g) {
			return false
		}
		for i := range w {
			if !oauthWhitelistValueEqual(w[i], g[i]) {
				return false
			}
		}
		return true
	default:
		return reflect.DeepEqual(want, got)
	}
}

// oauthWhitelistFind returns the first listed entry that matches want.
func oauthWhitelistFind(listed []oauthwhitelist.Entry, want oauthwhitelist.Entry) (oauthwhitelist.Entry, bool) {
	for _, e := range listed {
		if oauthWhitelistMatches(want, e) {
			return e, true
		}
	}
	return nil, false
}

// oauthWhitelistList reads the whitelist; a nil answer is an empty list.
func oauthWhitelistList(ctx context.Context, c oauthwhitelist.Client) ([]oauthwhitelist.Entry, error) {
	listed, err := c.ListEntries(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the OAuth whitelist: %w", err)
	}
	if listed == nil {
		return nil, nil
	}
	return *listed, nil
}
