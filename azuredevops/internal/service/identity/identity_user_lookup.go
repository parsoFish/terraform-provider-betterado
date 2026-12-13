package identity

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Search filters the IMS identities endpoint accepts.
const (
	identityUserFilterGeneral        = "General"
	identityUserFilterAccountName    = "AccountName"
	identityUserFilterDisplayName    = "DisplayName"
	identityUserFilterMailAddress    = "MailAddress"
	identityUserFilterLocalGroupName = "LocalGroupName"
)

// identityUserSearchFilters lists every searchFilter value, in documentation order.
var identityUserSearchFilters = []string{
	identityUserFilterGeneral,
	identityUserFilterAccountName,
	identityUserFilterDisplayName,
	identityUserFilterMailAddress,
	identityUserFilterLocalGroupName,
}

// identityUserLookupOptions carries the optional ReadIdentities arguments
// beyond the search filter and value.
type identityUserLookupOptions struct {
	QueryMembership             *identity.QueryMembership
	Properties                  *string
	IncludeRestrictedVisibility *bool
	Options                     *identity.ReadIdentitiesOptions
}

// identityUserReadArgs builds the ReadIdentities arguments for a search.
func identityUserReadArgs(searchFilter, filterValue string, opts identityUserLookupOptions) identity.ReadIdentitiesArgs {
	return identity.ReadIdentitiesArgs{
		SearchFilter:                &searchFilter,
		FilterValue:                 &filterValue,
		QueryMembership:             opts.QueryMembership,
		Properties:                  opts.Properties,
		IncludeRestrictedVisibility: opts.IncludeRestrictedVisibility,
		Options:                     opts.Options,
	}
}

// getIdentityUsersWithFilterValue fetches the identities matching the search
// filter and filter value.
func getIdentityUsersWithFilterValue(ctx context.Context, clients *client.AggregatedClient, searchFilter, filterValue string, opts identityUserLookupOptions) (*[]identity.Identity, error) {
	return clients.IdentityClient.ReadIdentities(ctx, identityUserReadArgs(searchFilter, filterValue, opts))
}

// identityUserPropertyString reads one entry of the identity property bag. The
// service sends each entry as {"$type": "...", "$value": "..."}; a bare scalar
// is accepted too. A missing key, a nil or non-map bag and any other shape give
// "", false rather than a panic.
func identityUserPropertyString(props interface{}, key string) (string, bool) {
	bag, ok := props.(map[string]interface{})
	if !ok {
		return "", false
	}
	return identityUserPropertyValue(bag[key])
}

func identityUserPropertyValue(entry interface{}) (string, bool) {
	switch v := entry.(type) {
	case nil:
		return "", false
	case string:
		return v, true
	case map[string]interface{}:
		inner, present := v["$value"]
		if !present || inner == nil {
			return "", false
		}
		return fmt.Sprint(inner), true
	default:
		return fmt.Sprint(v), true
	}
}

// identityUserPropertyStrings flattens the identity property bag to
// name -> value. Entries without a value are left out.
func identityUserPropertyStrings(props interface{}) map[string]string {
	out := map[string]string{}
	bag, ok := props.(map[string]interface{})
	if !ok {
		return out
	}
	for key, entry := range bag {
		if value, present := identityUserPropertyValue(entry); present {
			out[key] = value
		}
	}
	return out
}

// identityUserCandidateNames returns the names under which an identity can be
// found by searchFilter.
func identityUserCandidateNames(user identity.Identity, searchFilter string) []string {
	var names []string
	add := func(value *string) {
		if value != nil && *value != "" {
			names = append(names, *value)
		}
	}
	addProp := func(key string) string {
		value, _ := identityUserPropertyString(user.Properties, key)
		if value != "" {
			names = append(names, value)
		}
		return value
	}
	addQualifiedAccount := func() {
		account, _ := identityUserPropertyString(user.Properties, "Account")
		domain, _ := identityUserPropertyString(user.Properties, "Domain")
		if account != "" && domain != "" {
			names = append(names, domain+`\`+account)
		}
	}

	general := searchFilter == identityUserFilterGeneral
	if general || searchFilter == identityUserFilterDisplayName || searchFilter == identityUserFilterLocalGroupName {
		// ProviderDisplayName holds the source-IdP display name. For built-in
		// service accounts it is a GUID and the readable name sits in
		// CustomDisplayName, so both are candidates.
		add(user.ProviderDisplayName)
	}
	if general || searchFilter == identityUserFilterDisplayName {
		add(user.CustomDisplayName)
	}
	if general || searchFilter == identityUserFilterMailAddress {
		addProp("Mail")
	}
	if general || searchFilter == identityUserFilterAccountName || searchFilter == identityUserFilterLocalGroupName {
		addProp("Account")
	}
	if general || searchFilter == identityUserFilterAccountName {
		addQualifiedAccount()
	}
	return names
}

// selectIdentityUser picks the identity whose name equals userName
// (case-insensitively) under searchFilter. It returns nil when none does, and
// an error when more than one distinct identity does: the lookup is by exact
// name and must not guess.
func selectIdentityUser(users *[]identity.Identity, userName, searchFilter string) (*identity.Identity, error) {
	known := false
	for _, f := range identityUserSearchFilters {
		known = known || f == searchFilter
	}
	if !known {
		return nil, fmt.Errorf("unknown search filter %q, expected one of %s", searchFilter, strings.Join(identityUserSearchFilters, ", "))
	}
	if users == nil {
		return nil, nil
	}

	wanted := strings.TrimSpace(userName)
	var matches []identity.Identity
	seen := map[string]bool{}
	for _, user := range *users {
		for _, candidate := range identityUserCandidateNames(user, searchFilter) {
			if !strings.EqualFold(strings.TrimSpace(candidate), wanted) {
				continue
			}
			key := identityUserKey(user)
			if key == "" || !seen[key] {
				seen[key] = true
				matches = append(matches, user)
			}
			break
		}
	}

	switch len(matches) {
	case 0:
		return nil, nil
	case 1:
		return &matches[0], nil
	}
	ids := make([]string, 0, len(matches))
	for _, m := range matches {
		ids = append(ids, identityUserKey(m))
	}
	sort.Strings(ids)
	return nil, fmt.Errorf("%d identities are named %q under filter %s (ids: %s); use a more specific name or search_filter",
		len(matches), userName, searchFilter, strings.Join(ids, ", "))
}

func identityUserKey(user identity.Identity) string {
	if user.Id != nil {
		return user.Id.String()
	}
	if user.Descriptor != nil {
		return *user.Descriptor
	}
	return ""
}
