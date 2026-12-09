package settings

import (
	"context"
	"fmt"
	"time"

	adosettings "github.com/microsoft/azure-devops-go-api/azuredevops/v7/settings"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// The service answers a read straight after a write with the old value for a
// moment, so Create and Update poll until the read reflects what was written.
var (
	settingsEntryPollInterval = time.Second
	settingsEntryPollTimeout  = 60 * time.Second

	// settingsEntryStableReads is how many reads in a row must agree before a
	// write counts as visible: the service has answered with the new value once
	// and the old one on the next read.
	settingsEntryStableReads = 3
)

// settingsEntryAddress names one entry: the scope it lives in and its key.
type settingsEntryAddress struct {
	userScope  string
	scopeName  string
	scopeValue string
	key        string
}

func (a settingsEntryAddress) scoped() bool { return a.scopeName != "" }

// settingsEntryList lists the entries under prefix (all entries when empty). The
// service reports the keys relative to the prefix.
func settingsEntryList(ctx context.Context, c adosettings.Client, a settingsEntryAddress, prefix string) (map[string]interface{}, error) {
	var (
		entries *map[string]interface{}
		err     error
	)
	if a.scoped() {
		entries, err = c.GetEntriesForScope(ctx, adosettings.GetEntriesForScopeArgs{
			UserScope:  converter.String(a.userScope),
			ScopeName:  converter.String(a.scopeName),
			ScopeValue: converter.String(a.scopeValue),
			Key:        converter.String(prefix),
		})
	} else {
		entries, err = c.GetEntries(ctx, adosettings.GetEntriesArgs{
			UserScope: converter.String(a.userScope),
			Key:       converter.String(prefix),
		})
	}
	if err != nil {
		return nil, err
	}
	if entries == nil {
		return map[string]interface{}{}, nil
	}
	return *entries, nil
}

// settingsEntryGet reads one entry. found is false when the entry, or the
// scope it lives in, does not exist.
func settingsEntryGet(ctx context.Context, c adosettings.Client, a settingsEntryAddress) (value interface{}, found bool, err error) {
	parent, leaf := settingsEntrySplitKey(a.key)
	entries, err := settingsEntryList(ctx, c, a, parent)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	value, found = entries[leaf]
	if !found || value == nil {
		return nil, false, nil
	}
	return value, true, nil
}

// settingsEntrySet writes one entry.
func settingsEntrySet(ctx context.Context, c adosettings.Client, a settingsEntryAddress, value interface{}) error {
	entries := map[string]interface{}{a.key: value}
	if a.scoped() {
		return c.SetEntriesForScope(ctx, adosettings.SetEntriesForScopeArgs{
			Entries:    &entries,
			UserScope:  converter.String(a.userScope),
			ScopeName:  converter.String(a.scopeName),
			ScopeValue: converter.String(a.scopeValue),
		})
	}
	return c.SetEntries(ctx, adosettings.SetEntriesArgs{
		Entries:   &entries,
		UserScope: converter.String(a.userScope),
	})
}

// settingsEntryRemove removes one entry, and any entries beneath it. An entry
// that is already gone is not an error.
func settingsEntryRemove(ctx context.Context, c adosettings.Client, a settingsEntryAddress) error {
	var err error
	if a.scoped() {
		err = c.RemoveEntriesForScope(ctx, adosettings.RemoveEntriesForScopeArgs{
			UserScope:  converter.String(a.userScope),
			ScopeName:  converter.String(a.scopeName),
			ScopeValue: converter.String(a.scopeValue),
			Key:        converter.String(a.key),
		})
	} else {
		err = c.RemoveEntries(ctx, adosettings.RemoveEntriesArgs{
			UserScope: converter.String(a.userScope),
			Key:       converter.String(a.key),
		})
	}
	if err != nil && !utils.ResponseWasNotFound(err) {
		return err
	}
	return nil
}

// settingsEntryAwait polls the entry until check has accepted settingsEntryStableReads
// reads in a row, the timeout passes or ctx ends. check receives found=false for a
// missing entry.
func settingsEntryAwait(ctx context.Context, c adosettings.Client, a settingsEntryAddress, what string, check func(value interface{}, found bool) bool) error {
	err := retry.Until(ctx, retry.Options{
		What:     fmt.Sprintf("settings entry %q to %s", a.key, what),
		Timeout:  settingsEntryPollTimeout,
		Interval: settingsEntryPollInterval,
		Stable:   settingsEntryStableReads,
	}, func(ctx context.Context) (bool, error) {
		value, found, err := settingsEntryGet(ctx, c, a)
		if err != nil {
			return false, err
		}
		return check(value, found), nil
	})
	return retry.Describe(err, func(t *retry.TimeoutError) string {
		return fmt.Sprintf("settings entry %q still did not %s after %s", a.key, what, t.Timeout)
	})
}
