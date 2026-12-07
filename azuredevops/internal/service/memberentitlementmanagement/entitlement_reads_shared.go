package memberentitlementmanagement

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/entitlementreads"
)

// This file holds the helpers shared by the read-only entitlement data sources
// betterado_user_entitlements, betterado_member_entitlements,
// betterado_users_summary, betterado_licensing_extension_status and
// betterado_licensing_user_extension_entitlements. Every name carries the
// entitlementReads prefix.

// entitlementReadsClient resolves the aggregated client a data source was
// configured with, or reports why it could not.
func entitlementReadsClient(req datasource.ConfigureRequest, d *diag.Diagnostics) *client.AggregatedClient {
	if req.ProviderData == nil {
		return nil
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		d.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return nil
	}
	return agg
}

// entitlementReadsAccessLevelModel is a licence: its source, type and status.
type entitlementReadsAccessLevelModel struct {
	AccountLicenseType types.String `tfsdk:"account_license_type"`
	AssignmentSource   types.String `tfsdk:"assignment_source"`
	GitHubLicenseType  types.String `tfsdk:"github_license_type"`
	LicenseDisplayName types.String `tfsdk:"license_display_name"`
	LicensingSource    types.String `tfsdk:"licensing_source"`
	MsdnLicenseType    types.String `tfsdk:"msdn_license_type"`
	Status             types.String `tfsdk:"status"`
	StatusMessage      types.String `tfsdk:"status_message"`
}

// entitlementReadsAccessLevelAttributes is the nested schema of an access level.
func entitlementReadsAccessLevelAttributes() map[string]schema.Attribute {
	computed := func(description string) schema.Attribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}
	return map[string]schema.Attribute{
		"account_license_type": computed("Account licence type, for example express, advanced, stakeholder or none."),
		"assignment_source":    computed("How the licence was assigned, for example unknown, groupRule or none."),
		"github_license_type":  computed("GitHub licence type, for example none or advanced."),
		"license_display_name": computed("Display name of the licence, for example Basic."),
		"licensing_source":     computed("Where the licence comes from, for example account, msdn or none."),
		"msdn_license_type":    computed("Visual Studio subscription licence type, for example none, professional or enterprise."),
		"status":               computed("Licence status, for example active, pending or disabled."),
		"status_message":       computed("Message that explains the status, when the service sends one."),
	}
}

// entitlementReadsFlattenAccessLevel maps an access level; an absent one is null.
func entitlementReadsFlattenAccessLevel(in *entitlementreads.AccessLevel) *entitlementReadsAccessLevelModel {
	if in == nil {
		return nil
	}
	return &entitlementReadsAccessLevelModel{
		AccountLicenseType: types.StringPointerValue(in.AccountLicenseType),
		AssignmentSource:   types.StringPointerValue(in.AssignmentSource),
		GitHubLicenseType:  types.StringPointerValue(in.GitHubLicenseType),
		LicenseDisplayName: types.StringPointerValue(in.LicenseDisplayName),
		LicensingSource:    types.StringPointerValue(in.LicensingSource),
		MsdnLicenseType:    types.StringPointerValue(in.MsdnLicenseType),
		Status:             types.StringPointerValue(in.Status),
		StatusMessage:      types.StringPointerValue(in.StatusMessage),
	}
}

// entitlementReadsRefModel names a project or a team.
type entitlementReadsRefModel struct {
	ID   types.String `tfsdk:"id"`
	Name types.String `tfsdk:"name"`
}

// entitlementReadsRefAttributes is the nested schema of a project or team reference.
func entitlementReadsRefAttributes(what string) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":   schema.StringAttribute{Computed: true, Description: "Id of the " + what + "."},
		"name": schema.StringAttribute{Computed: true, Description: "Name of the " + what + "."},
	}
}

// entitlementReadsFlattenRefs maps references; absent ones yield an empty (never null) list.
func entitlementReadsFlattenRefs(in *[]entitlementreads.Ref) []entitlementReadsRefModel {
	out := make([]entitlementReadsRefModel, 0)
	if in == nil {
		return out
	}
	for _, ref := range *in {
		out = append(out, entitlementReadsRefModel{
			ID:   types.StringPointerValue(ref.Id),
			Name: types.StringPointerValue(ref.Name),
		})
	}
	return out
}
