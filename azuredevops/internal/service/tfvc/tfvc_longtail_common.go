// tfvc_longtail_common.go: helpers of the TFVC changeset, item, label and shelveset
// data sources and the TFVC file resource.

package tfvc

import (
	"fmt"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	// tfvcPageSize is how many records one request to a listing route asks the service for.
	tfvcPageSize = 100
	// tfvcDefaultMax is how many records a listing reads when max_results is not set.
	tfvcDefaultMax = 100
	// tfvcMaxResults is the most max_results may ask for.
	tfvcMaxResults = 5000
)

// tfvcServerPathRE matches a TFVC server path: it starts at the root ($/).
var tfvcServerPathRE = regexp.MustCompile(`^\$/`)

var tfvcIdentityAttrTypes = map[string]attr.Type{
	"id":           types.StringType,
	"display_name": types.StringType,
	"unique_name":  types.StringType,
}

// tfvcNonEmpty is the validator of every free-text filter: an empty string would send an empty criterion.
func tfvcNonEmpty() []validator.String {
	return []validator.String{stringvalidator.LengthAtLeast(1)}
}

// tfvcServerPathValidators accept a version control server path such as $/Project/folder/file.txt.
func tfvcServerPathValidators() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(tfvcServerPathRE, "must be a server path starting with $/")}
}

// tfvcConfigure reads the aggregated client out of the provider data.
func tfvcConfigure(providerData any, diags *diag.Diagnostics) *client.AggregatedClient {
	if providerData == nil {
		return nil
	}
	c, ok := providerData.(*client.AggregatedClient)
	if !ok {
		diags.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", providerData))
		return nil
	}
	return c
}

// tfvcProject is the project route value: nil when the attribute is not set, which addresses the
// whole organisation (the service serves changesets, items and shelvesets without a project).
func tfvcProject(v types.String) *string {
	if v.IsNull() || v.IsUnknown() || v.ValueString() == "" {
		return nil
	}
	s := v.ValueString()
	return &s
}

// tfvcFlag reads a flag the service leaves out of its answer when it is false.
func tfvcFlag(b *bool) types.Bool {
	return types.BoolValue(converter.ToBool(b, false))
}

func tfvcUint64Size(u *uint64) types.Int64 {
	if u == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*u))
}

// tfvcIdentityRef maps an identity reference; a reference without a name or id is null.
func tfvcIdentityRef(ref *webapi.IdentityRef, diags *diag.Diagnostics) types.Object {
	null := types.ObjectNull(tfvcIdentityAttrTypes)
	if ref == nil || (ref.Id == nil && ref.DisplayName == nil) {
		return null
	}
	obj, d := types.ObjectValue(tfvcIdentityAttrTypes, map[string]attr.Value{
		"id":           tfvcString(ref.Id),
		"display_name": tfvcString(ref.DisplayName),
		"unique_name":  tfvcString(ref.UniqueName),
	})
	diags.Append(d...)
	if d.HasError() {
		return null
	}
	return obj
}

// tfvcParseTime validates an optional RFC 3339 attribute and returns it as the service expects it.
func tfvcParseTime(name string, v types.String, diags *diag.Diagnostics) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	t, err := time.Parse(time.RFC3339, v.ValueString())
	if err != nil {
		diags.AddAttributeError(path.Root(name), "Invalid value",
			fmt.Sprintf("%s must be an RFC 3339 time such as 2026-01-31T10:00:00Z, got %q.", name, v.ValueString()))
		return nil
	}
	s := t.UTC().Format(time.RFC3339)
	return &s
}

// tfvcMaxLimit is the number of records a listing reads.
func tfvcMaxLimit(v types.Int64) int {
	if v.IsNull() || v.IsUnknown() {
		return tfvcDefaultMax
	}
	return int(v.ValueInt64())
}

// tfvcListID is the ID of a listing data source: `<project_id>/<what>`, or `<what>` for the organisation.
func tfvcListID(project types.String, what string) string {
	if p := tfvcProject(project); p != nil {
		return *p + "/" + what
	}
	return what
}
