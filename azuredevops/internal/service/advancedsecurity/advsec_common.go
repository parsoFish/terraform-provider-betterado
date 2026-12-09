// Package advancedsecurity holds the Advanced Security enablement resources and
// data sources: the organisation, project and repository scopes.
package advancedsecurity

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/advancedsecurity"
)

// advsecRepositoryEntry is the enablement of one repository as listed by the
// organisation and project data sources and resources.
type advsecRepositoryEntry struct {
	ProjectID                          types.String `tfsdk:"project_id"`
	RepositoryID                       types.String `tfsdk:"repository_id"`
	IsBundledSKU                       types.Bool   `tfsdk:"is_bundled_sku"`
	SecretProtectionEnabled            types.Bool   `tfsdk:"secret_protection_enabled"`
	SecretProtectionLastChangedDate    types.String `tfsdk:"secret_protection_last_changed_date"`
	SecretProtectionChangedBy          types.String `tfsdk:"secret_protection_changed_by"`
	CodeSecurityEnabled                types.Bool   `tfsdk:"code_security_enabled"`
	CodeSecurityLastChangedDate        types.String `tfsdk:"code_security_last_changed_date"`
	CodeSecurityChangedBy              types.String `tfsdk:"code_security_changed_by"`
	DependabotEnabled                  types.Bool   `tfsdk:"dependabot_enabled"`
	DependencyScanningInjectionEnabled types.Bool   `tfsdk:"dependency_scanning_injection_enabled"`
	CodeQLEnabled                      types.Bool   `tfsdk:"codeql_enabled"`
	AutofixEnabled                     types.Bool   `tfsdk:"autofix_enabled"`
	MalwareAlertsEnabled               types.Bool   `tfsdk:"malware_alerts_enabled"`
}

// advsecRepositoryEntryFromAPI converts one repository's enablement.
func advsecRepositoryEntryFromAPI(r advancedsecurity.RepoEnablement) advsecRepositoryEntry {
	entry := advsecRepositoryEntry{
		ProjectID:    advsecString(r.ProjectID),
		RepositoryID: advsecString(r.RepositoryID),
		IsBundledSKU: advsecBool(r.IsBundledSKU),

		SecretProtectionEnabled:         types.BoolNull(),
		SecretProtectionLastChangedDate: types.StringNull(),
		SecretProtectionChangedBy:       types.StringNull(),

		CodeSecurityEnabled:                types.BoolNull(),
		CodeSecurityLastChangedDate:        types.StringNull(),
		CodeSecurityChangedBy:              types.StringNull(),
		DependabotEnabled:                  types.BoolNull(),
		DependencyScanningInjectionEnabled: types.BoolNull(),
		CodeQLEnabled:                      types.BoolNull(),
		AutofixEnabled:                     types.BoolNull(),
		MalwareAlertsEnabled:               types.BoolNull(),
	}
	if s := r.SecretProtectionFeatures; s != nil {
		entry.SecretProtectionEnabled = advsecBool(s.SecretProtectionEnabled)
		entry.SecretProtectionLastChangedDate = advsecString(s.SecretProtectionEnablementLastChangedDate)
		entry.SecretProtectionChangedBy = advsecString(s.SecretProtectionChangedBy)
	}
	if c := r.CodeSecurityFeatures; c != nil {
		entry.CodeSecurityEnabled = advsecBool(c.CodeSecurityEnabled)
		entry.CodeSecurityLastChangedDate = advsecString(c.CodeSecurityEnablementLastChangedDate)
		entry.CodeSecurityChangedBy = advsecString(c.CodeSecurityChangedBy)
		entry.DependabotEnabled = advsecBool(c.DependabotEnabled)
		entry.DependencyScanningInjectionEnabled = advsecBool(c.DependencyScanningInjectionEnabled)
		entry.CodeQLEnabled = advsecBool(c.CodeQLEnabled)
		entry.AutofixEnabled = advsecBool(c.AutofixEnabled)
		entry.MalwareAlertsEnabled = advsecBool(c.MalwareAlertsEnabled)
	}
	return entry
}

// advsecRepositoryObjectType is the type of one element of a repositories list.
var advsecRepositoryObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"project_id":                            types.StringType,
	"repository_id":                         types.StringType,
	"is_bundled_sku":                        types.BoolType,
	"secret_protection_enabled":             types.BoolType,
	"secret_protection_last_changed_date":   types.StringType,
	"secret_protection_changed_by":          types.StringType,
	"code_security_enabled":                 types.BoolType,
	"code_security_last_changed_date":       types.StringType,
	"code_security_changed_by":              types.StringType,
	"dependabot_enabled":                    types.BoolType,
	"dependency_scanning_injection_enabled": types.BoolType,
	"codeql_enabled":                        types.BoolType,
	"autofix_enabled":                       types.BoolType,
	"malware_alerts_enabled":                types.BoolType,
}}

// advsecRepositoriesList converts the repositories of a scope to the list the
// organisation and project models hold. The list is a types.List, not a slice,
// because the plan holds it as unknown until the apply has read it.
func advsecRepositoriesList(list *[]advancedsecurity.RepoEnablement) (types.List, error) {
	value, diags := types.ListValueFrom(context.Background(), advsecRepositoryObjectType, advsecRepositoryEntries(list))
	if diags.HasError() {
		return types.ListNull(advsecRepositoryObjectType), fmt.Errorf("converting the repositories to state: %v", diags.Errors())
	}
	return value, nil
}

// advsecRepositoryEntries converts the repositories of a scope, ordered by
// project and repository ID so the result is stable between reads.
func advsecRepositoryEntries(list *[]advancedsecurity.RepoEnablement) []advsecRepositoryEntry {
	entries := []advsecRepositoryEntry{}
	if list != nil {
		for _, r := range *list {
			entries = append(entries, advsecRepositoryEntryFromAPI(r))
		}
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].ProjectID.ValueString() != entries[j].ProjectID.ValueString() {
			return entries[i].ProjectID.ValueString() < entries[j].ProjectID.ValueString()
		}
		return entries[i].RepositoryID.ValueString() < entries[j].RepositoryID.ValueString()
	})
	return entries
}

// advsecOnCreate is the on-create defaults of a scope as state.
type advsecOnCreate struct {
	SecretProtection types.Bool
	CodeSecurity     types.Bool
}

func advsecOnCreateFromAPI(s *advancedsecurity.EnablementOnCreateSettings) advsecOnCreate {
	out := advsecOnCreate{SecretProtection: types.BoolNull(), CodeSecurity: types.BoolNull()}
	if s != nil {
		out.SecretProtection = advsecBool(s.EnableSecretProtectionOnCreate)
		out.CodeSecurity = advsecBool(s.EnableCodeSecurityOnCreate)
	}
	return out
}

// advsecOnCreateUpdate builds the on-create settings to write: only the
// values that are set (known and not null) are sent. It returns nil when there
// is nothing to write.
func advsecOnCreateUpdate(secretProtection, codeSecurity types.Bool) *advancedsecurity.EnablementOnCreateSettings {
	settings := advancedsecurity.EnablementOnCreateSettings{
		EnableSecretProtectionOnCreate: advsecBoolPointer(secretProtection),
		EnableCodeSecurityOnCreate:     advsecBoolPointer(codeSecurity),
	}
	if settings.EnableSecretProtectionOnCreate == nil && settings.EnableCodeSecurityOnCreate == nil {
		return nil
	}
	return &settings
}

// advsecOnCreateDifference names what the read still shows differently from
// the values written, or "" when it matches.
func advsecOnCreateDifference(want *advancedsecurity.EnablementOnCreateSettings, got *advancedsecurity.EnablementOnCreateSettings) string {
	if want == nil {
		return ""
	}
	var differences []string
	check := func(name string, w, g *bool) {
		if w != nil && (g == nil || *g != *w) {
			differences = append(differences, fmt.Sprintf("%s is %s, want %t", name, advsecBoolText(g), *w))
		}
	}
	var gotSecret, gotCode *bool
	if got != nil {
		gotSecret, gotCode = got.EnableSecretProtectionOnCreate, got.EnableCodeSecurityOnCreate
	}
	check("enableSecretProtectionOnCreate", want.EnableSecretProtectionOnCreate, gotSecret)
	check("enableCodeSecurityOnCreate", want.EnableCodeSecurityOnCreate, gotCode)
	return strings.Join(differences, "; ")
}

func advsecBoolText(b *bool) string {
	if b == nil {
		return "unset"
	}
	return fmt.Sprintf("%t", *b)
}

func advsecString(v *string) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

func advsecBool(v *bool) types.Bool {
	if v == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*v)
}

// advsecBoolPointer is the value to send for a plan value: nil (left out of the
// request) when the value is unknown or null.
func advsecBoolPointer(v types.Bool) *bool {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	b := v.ValueBool()
	return &b
}

// Settling a write: the service answers reads from replicas that can lag a
// write by a few seconds.
var (
	advsecSettleTimeout  time.Duration // zero: the retry package's default
	advsecSettleInterval time.Duration // zero: the retry package's default
)

// advsecStableReads is how many reads in a row must show the write.
const advsecStableReads = 2

// advsecSettleAfterWrite calls check until advsecStableReads calls in a row
// report that the read shows the write. check returns what is still different
// (empty when the read matches) or an error, which ends the wait. It fails when
// the service has not shown the write within advsecSettleTimeout, naming the
// last difference, or when ctx ends first.
func advsecSettleAfterWrite(ctx context.Context, what string, check func(ctx context.Context) (string, error)) error {
	err := retry.UntilDiff(ctx, retry.Options{
		What:     what + " to show the write",
		Timeout:  advsecSettleTimeout,
		Interval: advsecSettleInterval,
		Stable:   advsecStableReads,
	}, func(ctx context.Context) (string, error) {
		difference, err := check(ctx)
		if err != nil {
			return "", fmt.Errorf("reading %s after the write: %w", what, err)
		}
		return difference, nil
	})
	return retry.Describe(err, func(t *retry.TimeoutError) string {
		difference := t.LastState
		if difference == "" {
			difference = "reads kept flipping between the old and the new value"
		}
		return fmt.Sprintf("%s did not show the write within %s: %s", what, t.Timeout, difference)
	})
}

// advsecClient returns the Advanced Security client of the provider data, or
// nil when the provider is not configured.
func advsecClient(c *client.AggregatedClient) advancedsecurity.Client {
	if c == nil {
		return nil
	}
	return c.AdvancedSecurityClient
}
