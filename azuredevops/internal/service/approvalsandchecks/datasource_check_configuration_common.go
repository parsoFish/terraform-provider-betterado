package approvalsandchecks

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

var (
	checkConfigNotBlankPattern = regexp.MustCompile(`\S`)
	checkConfigIDPattern       = regexp.MustCompile(`^[0-9]+$`)
)

func checkConfigNotBlankValidators() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(checkConfigNotBlankPattern, "must not be blank")}
}

// checkConfigEntryAttrTypes is the object type of one check configuration as the
// data sources return it.
var checkConfigEntryAttrTypes = map[string]attr.Type{
	"id":                   types.StringType,
	"check_type_id":        types.StringType,
	"check_type_name":      types.StringType,
	"target_resource_id":   types.StringType,
	"target_resource_type": types.StringType,
	"display_name":         types.StringType,
	"timeout":              types.Int64Type,
	"version":              types.Int64Type,
	"settings_json":        types.StringType,
	"created_by":           types.StringType,
	"created_on":           types.StringType,
	"modified_by":          types.StringType,
	"modified_on":          types.StringType,
	"issue":                types.ObjectType{AttrTypes: checkConfigIssueAttrTypes},
}

var checkConfigIssueAttrTypes = map[string]attr.Type{
	"type":             types.StringType,
	"message":          types.StringType,
	"detailed_message": types.StringType,
}

// checkConfigEntry is one check configuration, any type, as the data sources return it.
type checkConfigEntry struct {
	ID                 types.String `tfsdk:"id"`
	CheckTypeID        types.String `tfsdk:"check_type_id"`
	CheckTypeName      types.String `tfsdk:"check_type_name"`
	TargetResourceID   types.String `tfsdk:"target_resource_id"`
	TargetResourceType types.String `tfsdk:"target_resource_type"`
	DisplayName        types.String `tfsdk:"display_name"`
	Timeout            types.Int64  `tfsdk:"timeout"`
	Version            types.Int64  `tfsdk:"version"`
	SettingsJSON       types.String `tfsdk:"settings_json"`
	CreatedBy          types.String `tfsdk:"created_by"`
	CreatedOn          types.String `tfsdk:"created_on"`
	ModifiedBy         types.String `tfsdk:"modified_by"`
	ModifiedOn         types.String `tfsdk:"modified_on"`
	Issue              types.Object `tfsdk:"issue"`
}

// checkConfigEntryDescriptions documents each attribute of a check configuration; the
// data sources build their computed attributes from it so the three stay identical.
var checkConfigEntryDescriptions = map[string]string{
	"id":                   "The id of the check configuration.",
	"check_type_id":        "The id of the check type (for example the task-check type shared by branch control, business hours and Invoke REST API checks).",
	"check_type_name":      "The name of the check type, assigned by the service.",
	"target_resource_id":   "The id of the resource the check is configured on.",
	"target_resource_type": "The type of the resource the check is configured on: endpoint, environment, queue, repository, securefile or variablegroup.",
	"display_name":         "The display name of the check, from its settings; null for a check type that has none.",
	"timeout":              "Minutes before the check times out; null for a check type that has none.",
	"version":              "The version of the check configuration, incremented on every write.",
	"settings_json":        "The settings of the check as JSON (keys sorted). Sensitive: the settings of some check types, such as request headers, can carry secrets.",
	"created_by":           "The display name of the identity that configured the check.",
	"created_on":           "The time the check was configured (RFC 3339, UTC).",
	"modified_by":          "The display name of the identity that last modified the check.",
	"modified_on":          "The time the check was last modified (RFC 3339, UTC).",
}

func checkConfigComputedString(name string) schema.StringAttribute {
	return schema.StringAttribute{
		Computed:    true,
		Description: checkConfigEntryDescriptions[name],
		Sensitive:   name == "settings_json",
	}
}

// checkConfigIssueAttribute is the computed `issue` attribute.
func checkConfigIssueAttribute() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Computed:    true,
		Description: "The error or warning the service reports for the check configuration; null when it reports none.",
		Attributes: map[string]schema.Attribute{
			"type":             schema.StringAttribute{Computed: true, Description: "The severity, `error` or `warning`."},
			"message":          schema.StringAttribute{Computed: true, Description: "A description of the issue."},
			"detailed_message": schema.StringAttribute{Computed: true, Description: "A more detailed description of the issue."},
		},
	}
}

// checkConfigEntryAttributes returns the computed attributes shared by the three data
// sources, minus the ones named in skip (the single data source takes `id` as input).
func checkConfigEntryAttributes(skip ...string) map[string]schema.Attribute {
	skipped := map[string]bool{}
	for _, s := range skip {
		skipped[s] = true
	}
	attrs := map[string]schema.Attribute{}
	for name := range checkConfigEntryAttrTypes {
		if skipped[name] {
			continue
		}
		switch name {
		case "issue":
			attrs[name] = checkConfigIssueAttribute()
		case "timeout", "version":
			attrs[name] = schema.Int64Attribute{Computed: true, Description: checkConfigEntryDescriptions[name]}
		default:
			attrs[name] = checkConfigComputedString(name)
		}
	}
	return attrs
}

// checkConfigListAttribute is the computed `checks` list of the two listing data sources.
func checkConfigListAttribute() schema.ListNestedAttribute {
	return schema.ListNestedAttribute{
		Computed:    true,
		Description: "The check configurations, ordered by id.",
		NestedObject: schema.NestedAttributeObject{
			Attributes: checkConfigEntryAttributes(),
		},
	}
}

func checkConfigStringOrNull(v *string) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

func checkConfigTimeOrNull(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}

func checkConfigIntOrNull(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

// flattenCheckConfigEntry converts one check configuration read with settings expanded.
// A configuration without an id cannot be addressed and is an error.
func flattenCheckConfigEntry(check *pipelineschecksextras.CheckConfiguration) (checkConfigEntry, error) {
	if check == nil || check.Id == nil {
		return checkConfigEntry{}, fmt.Errorf("the service returned a check configuration without an id")
	}
	entry := checkConfigEntry{
		ID:                 types.StringValue(strconv.Itoa(*check.Id)),
		CheckTypeID:        types.StringNull(),
		CheckTypeName:      types.StringNull(),
		TargetResourceID:   types.StringNull(),
		TargetResourceType: types.StringNull(),
		DisplayName:        types.StringNull(),
		Timeout:            checkConfigIntOrNull(check.Timeout),
		Version:            checkConfigIntOrNull(check.Version),
		SettingsJSON:       types.StringNull(),
		CreatedBy:          types.StringNull(),
		CreatedOn:          checkConfigTimeOrNull(check.CreatedOn),
		ModifiedBy:         types.StringNull(),
		ModifiedOn:         checkConfigTimeOrNull(check.ModifiedOn),
		Issue:              types.ObjectNull(checkConfigIssueAttrTypes),
	}
	if check.Type != nil {
		if check.Type.Id != nil {
			entry.CheckTypeID = types.StringValue(check.Type.Id.String())
		}
		entry.CheckTypeName = checkConfigStringOrNull(check.Type.Name)
	}
	if check.Resource != nil {
		entry.TargetResourceID = checkConfigStringOrNull(check.Resource.Id)
		entry.TargetResourceType = checkConfigStringOrNull(check.Resource.Type)
	}
	if check.CreatedBy != nil {
		entry.CreatedBy = checkConfigStringOrNull(check.CreatedBy.DisplayName)
	}
	if check.ModifiedBy != nil {
		entry.ModifiedBy = checkConfigStringOrNull(check.ModifiedBy.DisplayName)
	}
	if check.Settings != nil {
		raw, err := json.Marshal(check.Settings)
		if err != nil {
			return checkConfigEntry{}, fmt.Errorf("encoding the settings of check %d: %w", *check.Id, err)
		}
		entry.SettingsJSON = types.StringValue(string(raw))
		if name, ok := checkConfigDisplayName(check.Settings); ok {
			entry.DisplayName = types.StringValue(name)
		}
	}
	if check.Issue != nil {
		issueType := types.StringNull()
		if check.Issue.Type != nil {
			issueType = types.StringValue(string(*check.Issue.Type))
		}
		entry.Issue = types.ObjectValueMust(checkConfigIssueAttrTypes, map[string]attr.Value{
			"type":             issueType,
			"message":          checkConfigStringOrNull(check.Issue.Message),
			"detailed_message": checkConfigStringOrNull(check.Issue.DetailedMessage),
		})
	}
	return entry, nil
}

// checkConfigDisplayName reads settings.displayName, when the settings are an object that has one.
func checkConfigDisplayName(settings interface{}) (string, bool) {
	m, err := settingsAsMap(settings)
	if err != nil {
		return "", false
	}
	name, ok := m["displayName"].(string)
	return name, ok
}

// flattenCheckConfigList converts a list of check configurations, ordered by id so the
// result does not depend on the order the service answers in.
func flattenCheckConfigList(checks []pipelineschecksextras.CheckConfiguration) (types.List, error) {
	entries := make([]checkConfigEntry, 0, len(checks))
	for i := range checks {
		entry, err := flattenCheckConfigEntry(&checks[i])
		if err != nil {
			return types.ListNull(types.ObjectType{AttrTypes: checkConfigEntryAttrTypes}), err
		}
		entries = append(entries, entry)
	}
	sort.SliceStable(entries, func(i, j int) bool {
		a, _ := strconv.Atoi(entries[i].ID.ValueString()) //nolint:errcheck // ids are formatted from ints just above
		b, _ := strconv.Atoi(entries[j].ID.ValueString()) //nolint:errcheck // ids are formatted from ints just above
		return a < b
	})
	values := make([]attr.Value, 0, len(entries))
	for _, entry := range entries {
		obj, diags := types.ObjectValueFrom(context.Background(), checkConfigEntryAttrTypes, entry)
		if diags.HasError() {
			return types.ListNull(types.ObjectType{AttrTypes: checkConfigEntryAttrTypes}), fmt.Errorf("building check list: %v", diags)
		}
		values = append(values, obj)
	}
	return types.ListValueMust(types.ObjectType{AttrTypes: checkConfigEntryAttrTypes}, values), nil
}

// checkConfigDataClient extracts the aggregated client from the provider data.
func checkConfigDataClient(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) *client.AggregatedClient {
	if req.ProviderData == nil {
		return nil
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return nil
	}
	return agg
}
