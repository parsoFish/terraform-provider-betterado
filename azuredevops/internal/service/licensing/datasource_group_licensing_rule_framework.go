package licensing

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensingrule"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

var (
	_ datasource.DataSource              = (*GroupLicensingRuleDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*GroupLicensingRuleDataSource)(nil)
)

// GroupLicensingRuleDataSource is the betterado_group_licensing_rule data
// source: the licence and extensions an Azure DevOps group gives its members.
type GroupLicensingRuleDataSource struct {
	client *client.AggregatedClient
}

// NewGroupLicensingRuleDataSource returns the betterado_group_licensing_rule data source.
func NewGroupLicensingRuleDataSource() datasource.DataSource {
	return &GroupLicensingRuleDataSource{}
}

// groupLicensingRuleDataModel is the state of the data source.
type groupLicensingRuleDataModel struct {
	ID                types.String                  `tfsdk:"id"`
	SubjectDescriptor types.String                  `tfsdk:"subject_descriptor"`
	RuleExists        types.Bool                    `tfsdk:"rule_exists"`
	License           types.String                  `tfsdk:"license"`
	Status            types.String                  `tfsdk:"status"`
	LastExecuted      types.String                  `tfsdk:"last_executed"`
	LastUpdated       types.String                  `tfsdk:"last_updated"`
	ExtensionRules    []licensingExtensionRuleModel `tfsdk:"extension_rules"`
}

func (d *GroupLicensingRuleDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_group_licensing_rule"
}

func (d *GroupLicensingRuleDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := licensingRuleAttributes()
	attrs["id"] = schema.StringAttribute{Computed: true, Description: "The subject descriptor of the group."}
	attrs["subject_descriptor"] = schema.StringAttribute{
		Required:    true,
		Description: "The descriptor of the group, for example the `descriptor` of a `betterado_group` or of an entry of `betterado_group_entitlements`.",
	}
	attrs["rule_exists"] = schema.BoolAttribute{
		Computed:    true,
		Description: "Whether the group has a licensing rule. A group without one is not an error: the other attributes are then null or empty.",
	}
	resp.Schema = schema.Schema{
		Description: "Reads the licensing rule of an Azure DevOps group: the licence and extensions its members are given.",
		Attributes:  attrs,
	}
}

func (d *GroupLicensingRuleDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := licensingDataSourceClient(req.ProviderData, &resp.Diagnostics); agg != nil {
		d.client = agg
	}
}

func (d *GroupLicensingRuleDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg groupLicensingRuleDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been properly configured with Azure DevOps credentials.")
		return
	}

	descriptor := cfg.SubjectDescriptor.ValueString()
	rule, err := d.client.LicensingRuleClient.GetGroupLicensingRule(d.client.Ctx, licensingrule.GetGroupLicensingRuleArgs{SubjectDescriptor: &descriptor})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Group not found", fmt.Sprintf("The service knows no group with descriptor %q: %s", descriptor, err))
			return
		}
		resp.Diagnostics.AddError("Error reading group licensing rule", err.Error())
		return
	}

	flat := licensingFlattenRule(descriptor, rule)
	state := groupLicensingRuleDataModel{
		ID:                types.StringValue(descriptor),
		SubjectDescriptor: types.StringValue(descriptor),
		RuleExists:        types.BoolValue(licensingRuleHasContent(rule)),
		License:           flat.License,
		Status:            flat.Status,
		LastExecuted:      flat.LastExecuted,
		LastUpdated:       flat.LastUpdated,
		ExtensionRules:    flat.ExtensionRules,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
