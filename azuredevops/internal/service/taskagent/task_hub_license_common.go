package taskagent

import (
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
)

// taskHubLicenseModel is the tfsdk model shared by the betterado_task_hub_license
// resource and data source.
type taskHubLicenseModel struct {
	ID                          types.String `tfsdk:"id"`
	HubName                     types.String `tfsdk:"hub_name"`
	EnterpriseUsersCount        types.Int64  `tfsdk:"enterprise_users_count"`
	FailedToReachAllProviders   types.Bool   `tfsdk:"failed_to_reach_all_providers"`
	FreeHostedLicenseCount      types.Int64  `tfsdk:"free_hosted_license_count"`
	FreeLicenseCount            types.Int64  `tfsdk:"free_license_count"`
	HasLicenseCountEverUpdated  types.Bool   `tfsdk:"has_license_count_ever_updated"`
	HostedAgentMinutesFreeCount types.Int64  `tfsdk:"hosted_agent_minutes_free_count"`
	HostedAgentMinutesUsedCount types.Int64  `tfsdk:"hosted_agent_minutes_used_count"`
	HostedLicensesArePremium    types.Bool   `tfsdk:"hosted_licenses_are_premium"`
	MsdnUsersCount              types.Int64  `tfsdk:"msdn_users_count"`
	PurchasedHostedLicenseCount types.Int64  `tfsdk:"purchased_hosted_license_count"`
	PurchasedLicenseCount       types.Int64  `tfsdk:"purchased_license_count"`
	TotalHostedLicenseCount     types.Int64  `tfsdk:"total_hosted_license_count"`
	TotalLicenseCount           types.Int64  `tfsdk:"total_license_count"`
	TotalPrivateLicenseCount    types.Int64  `tfsdk:"total_private_license_count"`
}

// taskHubLicenseFromAPI maps the licence details of a hub onto the model. The id
// of a hub licence is the hub name.
func taskHubLicenseFromAPI(hubName string, d *taskagent.TaskHubLicenseDetails) taskHubLicenseModel {
	return taskHubLicenseModel{
		ID:                          types.StringValue(hubName),
		HubName:                     types.StringValue(hubName),
		EnterpriseUsersCount:        orgExtrasInt64(d.EnterpriseUsersCount),
		FailedToReachAllProviders:   orgExtrasBool(d.FailedToReachAllProviders),
		FreeHostedLicenseCount:      orgExtrasInt64(d.FreeHostedLicenseCount),
		FreeLicenseCount:            orgExtrasInt64(d.FreeLicenseCount),
		HasLicenseCountEverUpdated:  orgExtrasBool(d.HasLicenseCountEverUpdated),
		HostedAgentMinutesFreeCount: orgExtrasInt64(d.HostedAgentMinutesFreeCount),
		HostedAgentMinutesUsedCount: orgExtrasInt64(d.HostedAgentMinutesUsedCount),
		HostedLicensesArePremium:    orgExtrasBool(d.HostedLicensesArePremium),
		MsdnUsersCount:              orgExtrasInt64(d.MsdnUsersCount),
		PurchasedHostedLicenseCount: orgExtrasInt64(d.PurchasedHostedLicenseCount),
		PurchasedLicenseCount:       orgExtrasInt64(d.PurchasedLicenseCount),
		TotalHostedLicenseCount:     orgExtrasInt64(d.TotalHostedLicenseCount),
		TotalLicenseCount:           orgExtrasInt64(d.TotalLicenseCount),
		TotalPrivateLicenseCount:    orgExtrasInt64(d.TotalPrivateLicenseCount),
	}
}

// taskHubLicenseComputedDescriptions describes the read-only attributes both
// the resource and the data source expose.
var taskHubLicenseComputedDescriptions = map[string]string{
	"enterprise_users_count":          "The number of Visual Studio Enterprise subscribers.",
	"failed_to_reach_all_providers":   "Whether the service failed to reach every provider when it computed the licence.",
	"free_hosted_license_count":       "The number of free Microsoft-hosted parallel jobs.",
	"free_license_count":              "The number of free self-hosted parallel jobs.",
	"has_license_count_ever_updated":  "Whether the licence counts were ever updated.",
	"hosted_agent_minutes_free_count": "The number of free hosted agent minutes.",
	"hosted_agent_minutes_used_count": "The number of hosted agent minutes used.",
	"msdn_users_count":                "The number of MSDN subscribers.",
	"total_hosted_license_count":      "The total number of Microsoft-hosted parallel jobs.",
	"total_license_count":             "The total number of parallel jobs.",
	"total_private_license_count":     "The total number of self-hosted parallel jobs.",
}
