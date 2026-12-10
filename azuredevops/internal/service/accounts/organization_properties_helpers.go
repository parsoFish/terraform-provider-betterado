package accounts

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/orgurl"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organization"
)

const (
	organizationPropertiesOpAdd    = "add"
	organizationPropertiesOpRemove = "remove"
)

// organizationPropertiesName returns the organization name of an organization URL
// in either form (https://dev.azure.com/<name> or https://<name>.visualstudio.com).
func organizationPropertiesName(organizationURL string) (string, error) {
	org, err := orgurl.Parse(organizationURL)
	if err != nil {
		return "", err
	}
	return org.Name, nil
}

// organizationPropertiesPointer is the JSON Pointer (RFC 6901) of a property name.
func organizationPropertiesPointer(key string) string {
	return "/" + strings.NewReplacer("~", "~0", "/", "~1").Replace(key)
}

// organizationPropertiesPatch is the JSON Patch that takes the property bag from
// prior to planned: an "add" (an upsert on a property bag) for every new or
// changed key, a "remove" for every key that is no longer planned. Operations are
// ordered by key so the request is deterministic.
func organizationPropertiesPatch(prior, planned map[string]string) []organization.PropertyPatchOperation {
	ops := make([]organization.PropertyPatchOperation, 0, len(planned)+len(prior))
	for _, key := range organizationPropertiesSortedKeys(planned) {
		if old, ok := prior[key]; ok && old == planned[key] {
			continue
		}
		ops = append(ops, organization.PropertyPatchOperation{
			Op:    organizationPropertiesOpAdd,
			Path:  organizationPropertiesPointer(key),
			Value: planned[key],
		})
	}
	for _, key := range organizationPropertiesSortedKeys(prior) {
		if _, ok := planned[key]; ok {
			continue
		}
		ops = append(ops, organization.PropertyPatchOperation{
			Op:   organizationPropertiesOpRemove,
			Path: organizationPropertiesPointer(key),
		})
	}
	return ops
}

func organizationPropertiesSortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// organizationPropertiesValue renders a value of the property bag as a string. The
// service wraps each value as {"$type": ..., "$value": ...}: a string value stays
// as it is, any other value is its JSON encoding.
func organizationPropertiesValue(v interface{}) (string, error) {
	if wrapped, ok := v.(map[string]interface{}); ok {
		if inner, has := wrapped["$value"]; has {
			v = inner
		}
	}
	if s, ok := v.(string); ok {
		return s, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("encoding property value: %w", err)
	}
	return string(b), nil
}

// organizationPropertiesLookup finds a property of the record by name. The
// service upper-cases the first letter of a name it stores, so the name that was
// written and the name the record lists can differ in case.
func organizationPropertiesLookup(rec *organization.Record, name string) (interface{}, bool) {
	if rec == nil {
		return nil, false
	}
	if v, ok := rec.Properties[name]; ok {
		return v, true
	}
	keys := make([]string, 0, len(rec.Properties))
	for k := range rec.Properties {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if strings.EqualFold(k, name) {
			return rec.Properties[k], true
		}
	}
	return nil, false
}

// organizationPropertiesSelect returns the named properties that are on the
// record, as strings, under the names asked for.
func organizationPropertiesSelect(rec *organization.Record, names []string) (map[string]string, error) {
	out := map[string]string{}
	for _, k := range names {
		v, ok := organizationPropertiesLookup(rec, k)
		if !ok {
			continue
		}
		s, err := organizationPropertiesValue(v)
		if err != nil {
			return nil, fmt.Errorf("property %q: %w", k, err)
		}
		out[k] = s
	}
	return out, nil
}

// organizationPropertiesImportID splits an import id "<record id>/<name>[,<name>...]".
func organizationPropertiesImportID(id string) (string, []string, error) {
	recordID, list, ok := strings.Cut(id, "/")
	if !ok || strings.TrimSpace(recordID) == "" || strings.TrimSpace(list) == "" {
		return "", nil, fmt.Errorf("unexpected import id %q: want <record id>/<name>[,<name>...]", id)
	}
	var names []string
	for _, n := range strings.Split(list, ",") {
		if n == "" {
			return "", nil, fmt.Errorf("unexpected import id %q: empty property name", id)
		}
		names = append(names, n)
	}
	return recordID, names, nil
}

// organizationPropertiesWaiter reads the organization record until reads agree, within a
// bound.
type organizationPropertiesWaiter struct {
	timeout  time.Duration
	interval time.Duration
}

// until reads the organization record until two reads in a row agree and the second shows what
// reached asks for (nil asks for nothing), and returns that record. The service answers reads
// from replicas that catch up one at a time, so one read that shows a write proves nothing: the
// next may come from a replica that has not seen it. It returns a clear error when the timeout
// passes or the context ends first.
func (w organizationPropertiesWaiter) until(
	ctx context.Context,
	read func(context.Context) (*organization.Record, error),
	reached func(*organization.Record) bool,
	what string,
) (*organization.Record, error) {
	return retry.UntilAgree(ctx, retry.Options{
		What:     fmt.Sprintf("the organization record to show %s on two reads in a row", what),
		Timeout:  retry.Or(w.timeout, organizationPropertiesWaitTimeout),
		Interval: w.interval,
	}, read, func(a, b *organization.Record) bool {
		return organizationPropertiesSameRecord(a, b) && (reached == nil || reached(b))
	})
}

// organizationPropertiesSameRecord reports whether two reads of the record show the same id and
// the same properties.
func organizationPropertiesSameRecord(a, b *organization.Record) bool {
	if a == nil || b == nil {
		return a == b
	}
	sameID := a.Id == b.Id || (a.Id != nil && b.Id != nil && *a.Id == *b.Id)
	return sameID && reflect.DeepEqual(a.Properties, b.Properties)
}

// organizationPropertiesWaitTimeout bounds how long a write waits for the organization
// record to show it: the service is eventually consistent.
const organizationPropertiesWaitTimeout = 90 * time.Second
