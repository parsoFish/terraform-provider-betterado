package accounts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organization"
)

const (
	// organizationPropertiesWaitTimeout bounds how long a write waits for the
	// organization record to show it: the service is eventually consistent.
	organizationPropertiesWaitTimeout = 90 * time.Second
	// organizationPropertiesWaitInterval is the pause between those reads.
	organizationPropertiesWaitInterval = 3 * time.Second

	organizationPropertiesOpAdd    = "add"
	organizationPropertiesOpRemove = "remove"
)

// organizationPropertiesNotFound reports whether err, however wrapped, is the
// service answering 404.
func organizationPropertiesNotFound(err error) bool {
	var byValue azuredevops.WrappedError
	if errors.As(err, &byValue) && byValue.StatusCode != nil {
		return *byValue.StatusCode == http.StatusNotFound
	}
	var byPointer *azuredevops.WrappedError
	if errors.As(err, &byPointer) && byPointer != nil && byPointer.StatusCode != nil {
		return *byPointer.StatusCode == http.StatusNotFound
	}
	return false
}

// organizationPropertiesName returns the organization name of an organization URL
// such as https://dev.azure.com/<name>.
func organizationPropertiesName(organizationURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(organizationURL))
	if err != nil {
		return "", fmt.Errorf("parsing organization URL: %w", err)
	}
	segments := strings.Split(strings.Trim(u.Path, "/"), "/")
	if u.Host == "" || len(segments) == 0 || segments[0] == "" {
		return "", fmt.Errorf("unexpected organization URL format %q: want https://dev.azure.com/<organization>", organizationURL)
	}
	return segments[0], nil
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

// organizationPropertiesWaiter reads the organization record until a condition
// holds, within a bound.
type organizationPropertiesWaiter struct {
	timeout  time.Duration
	interval time.Duration
}

// until reads the organization record until reached reports true for it, and
// returns that record. It returns a clear error when the timeout passes or the
// context ends first.
func (w organizationPropertiesWaiter) until(
	ctx context.Context,
	read func(context.Context) (*organization.Record, error),
	reached func(*organization.Record) bool,
	what string,
) (*organization.Record, error) {
	deadline := time.Now().Add(w.timeout)
	for {
		org, err := read(ctx)
		if err != nil {
			return nil, err
		}
		if reached(org) {
			return org, nil
		}
		if !time.Now().Before(deadline) {
			return nil, fmt.Errorf("timed out after %s waiting for the organization record to show %s", w.timeout, what)
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("waiting for the organization record to show %s: %w", what, ctx.Err())
		case <-time.After(w.interval):
		}
	}
}
