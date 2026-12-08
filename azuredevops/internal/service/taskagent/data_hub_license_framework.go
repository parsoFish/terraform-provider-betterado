package taskagent

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentusage"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = (*HubLicenseDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*HubLicenseDataSource)(nil)
)

// hubLicenseHubNamePattern allows the hub names the service knows (Build, Release, ...) and nothing
// that could change the route the name is placed in.
var hubLicenseHubNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]*$`)

// HubLicenseDataSource is the terraform-plugin-framework data source for
// betterado_hub_license.
type HubLicenseDataSource struct {
	client *client.AggregatedClient
}

// NewHubLicenseDataSource returns a new framework data source for betterado_hub_license.
func NewHubLicenseDataSource() datasource.DataSource {
	return &HubLicenseDataSource{}
}

// hubLicenseDataModel is the tfsdk model for the betterado_hub_license data source.
type hubLicenseDataModel struct {
	ID                          types.String `tfsdk:"id"`
	HubName                     types.String `tfsdk:"hub_name"`
	IncludeEnterpriseUsersCount types.Bool   `tfsdk:"include_enterprise_users_count"`
	IncludeHostedAgentMinutes   types.Bool   `tfsdk:"include_hosted_agent_minutes"`

	EnterpriseUsersCount        types.Int64 `tfsdk:"enterprise_users_count"`
	FailedToReachAllProviders   types.Bool  `tfsdk:"failed_to_reach_all_providers"`
	FreeHostedLicenseCount      types.Int64 `tfsdk:"free_hosted_license_count"`
	FreeLicenseCount            types.Int64 `tfsdk:"free_license_count"`
	HasLicenseCountEverUpdated  types.Bool  `tfsdk:"has_license_count_ever_updated"`
	HostedAgentMinutesFreeCount types.Int64 `tfsdk:"hosted_agent_minutes_free_count"`
	HostedAgentMinutesUsedCount types.Int64 `tfsdk:"hosted_agent_minutes_used_count"`
	HostedLicensesArePremium    types.Bool  `tfsdk:"hosted_licenses_are_premium"`
	MsdnUsersCount              types.Int64 `tfsdk:"msdn_users_count"`
	PurchasedHostedLicenseCount types.Int64 `tfsdk:"purchased_hosted_license_count"`
	PurchasedLicenseCount       types.Int64 `tfsdk:"purchased_license_count"`
	TotalHostedLicenseCount     types.Int64 `tfsdk:"total_hosted_license_count"`
	TotalLicenseCount           types.Int64 `tfsdk:"total_license_count"`
	TotalPrivateLicenseCount    types.Int64 `tfsdk:"total_private_license_count"`
}

func (d *HubLicenseDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hub_license"
}

func (d *HubLicenseDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computedInt := func(description string) schema.Int64Attribute {
		return schema.Int64Attribute{Computed: true, Description: description}
	}
	computedBool := func(description string) schema.BoolAttribute {
		return schema.BoolAttribute{Computed: true, Description: description}
	}
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the pipeline licence (parallel job) counts of a hub of the organization. " +
			"It only reads the counts; purchasing parallel jobs is not managed. " +
			"It reads the licence the `betterado_task_hub_license` resource manages.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the data source (the hub name).",
			},
			"hub_name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the hub, for example Build or Release.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(hubLicenseHubNamePattern, "must start with a letter and contain only letters, digits, '.', '_' or '-'"),
				},
			},
			"include_enterprise_users_count": schema.BoolAttribute{
				Optional:    true,
				Description: "Ask the service to include the count of enterprise users.",
			},
			"include_hosted_agent_minutes": schema.BoolAttribute{
				Optional:    true,
				Description: "Ask the service to include the Microsoft-hosted agent minutes.",
			},
			"enterprise_users_count":          computedInt("The number of enterprise users."),
			"failed_to_reach_all_providers":   computedBool("Whether the service could not reach every licence provider, so the counts may be incomplete."),
			"free_hosted_license_count":       computedInt("The number of free Microsoft-hosted parallel jobs."),
			"free_license_count":              computedInt("The number of free self-hosted parallel jobs."),
			"has_license_count_ever_updated":  computedBool("Whether the licence count was ever updated."),
			"hosted_agent_minutes_free_count": computedInt("The free Microsoft-hosted agent minutes."),
			"hosted_agent_minutes_used_count": computedInt("The Microsoft-hosted agent minutes used."),
			"hosted_licenses_are_premium":     computedBool("Whether the Microsoft-hosted licences are premium."),
			"msdn_users_count":                computedInt("The number of users with a Visual Studio subscription."),
			"purchased_hosted_license_count":  computedInt("The number of Microsoft-hosted parallel jobs purchased."),
			"purchased_license_count":         computedInt("The number of self-hosted parallel jobs purchased."),
			"total_hosted_license_count":      computedInt("The total number of Microsoft-hosted parallel jobs."),
			"total_license_count":             computedInt("The total number of parallel jobs."),
			"total_private_license_count":     computedInt("The total number of self-hosted parallel jobs."),
		},
	}
}

func (d *HubLicenseDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

func (d *HubLicenseDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model hubLicenseDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	hubName := model.HubName.ValueString()
	args := taskagentusage.GetHubLicenseArgs{HubName: &hubName}
	if !model.IncludeEnterpriseUsersCount.IsNull() && !model.IncludeEnterpriseUsersCount.IsUnknown() {
		value := model.IncludeEnterpriseUsersCount.ValueBool()
		args.IncludeEnterpriseUsersCount = &value
	}
	if !model.IncludeHostedAgentMinutes.IsNull() && !model.IncludeHostedAgentMinutes.IsUnknown() {
		value := model.IncludeHostedAgentMinutes.ValueBool()
		args.IncludeHostedAgentMinutes = &value
	}

	license, err := d.client.TaskAgentUsageClient.GetHubLicense(d.client.Ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading hub license",
			fmt.Sprintf("reading the licence of hub %q: %+v", hubName, err))
		return
	}
	if license == nil {
		resp.Diagnostics.AddError("Error reading hub license",
			fmt.Sprintf("the service returned no licence for hub %q", hubName))
		return
	}

	model.ID = types.StringValue(hubName)
	model.EnterpriseUsersCount = int64Ptr(license.EnterpriseUsersCount)
	model.FailedToReachAllProviders = boolPtr(license.FailedToReachAllProviders)
	model.FreeHostedLicenseCount = int64Ptr(license.FreeHostedLicenseCount)
	model.FreeLicenseCount = int64Ptr(license.FreeLicenseCount)
	model.HasLicenseCountEverUpdated = boolPtr(license.HasLicenseCountEverUpdated)
	model.HostedAgentMinutesFreeCount = int64Ptr(license.HostedAgentMinutesFreeCount)
	model.HostedAgentMinutesUsedCount = int64Ptr(license.HostedAgentMinutesUsedCount)
	model.HostedLicensesArePremium = boolPtr(license.HostedLicensesArePremium)
	model.MsdnUsersCount = int64Ptr(license.MsdnUsersCount)
	model.PurchasedHostedLicenseCount = int64Ptr(license.PurchasedHostedLicenseCount)
	model.PurchasedLicenseCount = int64Ptr(license.PurchasedLicenseCount)
	model.TotalHostedLicenseCount = int64Ptr(license.TotalHostedLicenseCount)
	model.TotalLicenseCount = int64Ptr(license.TotalLicenseCount)
	model.TotalPrivateLicenseCount = int64Ptr(license.TotalPrivateLicenseCount)

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
