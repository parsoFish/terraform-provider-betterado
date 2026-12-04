package taskagent

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*taskHubLicenseDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*taskHubLicenseDataSource)(nil)
)

// taskHubLicenseDataSource is the data source for betterado_task_hub_license.
type taskHubLicenseDataSource struct {
	client *client.AggregatedClient
}

// NewTaskHubLicenseDataSource returns the data source for betterado_task_hub_license.
func NewTaskHubLicenseDataSource() datasource.DataSource {
	return &taskHubLicenseDataSource{}
}

func (d *taskHubLicenseDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_task_hub_license"
}

func (d *taskHubLicenseDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{Computed: true, Description: "The id of the data source: the hub name."},
		"hub_name": schema.StringAttribute{
			Required:    true,
			Description: "The name of the hub, `build` or `release`.",
			Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
		},
		"hosted_licenses_are_premium": schema.BoolAttribute{Computed: true, Description: "Whether the hosted licences are premium."},
		"purchased_hosted_license_count": schema.Int64Attribute{
			Computed:    true,
			Description: "The number of Microsoft-hosted parallel jobs purchased.",
		},
		"purchased_license_count": schema.Int64Attribute{Computed: true, Description: "The number of self-hosted parallel jobs purchased."},
	}
	for name, description := range taskHubLicenseComputedDescriptions {
		if name == "failed_to_reach_all_providers" || name == "has_license_count_ever_updated" {
			attrs[name] = schema.BoolAttribute{Computed: true, Description: description}
			continue
		}
		attrs[name] = schema.Int64Attribute{Computed: true, Description: description}
	}
	resp.Schema = schema.Schema{
		Description: "Reads the parallel-job licence details of a pipeline hub: free, purchased and total counts and hosted minutes.",
		Attributes:  attrs,
	}
}

func (d *taskHubLicenseDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	agg, diags := orgExtrasClientFrom(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = agg
}

func (d *taskHubLicenseDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg taskHubLicenseModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	hub := cfg.HubName.ValueString()
	details, err := d.client.TaskAgentOrgExtrasClient.GetHubLicense(ctx, hub)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the task hub licence", fmt.Sprintf("reading the licence of hub %q: %v", hub, err))
		return
	}

	model := taskHubLicenseFromAPI(hub, details)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
