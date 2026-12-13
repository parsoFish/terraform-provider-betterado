package feed

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Ensure interface compliance at compile time.
var _ datasource.DataSource = &feedRetentionPolicyDataSource{}

// feedRetentionPolicyDataSource is the terraform-plugin-framework implementation
// of data.betterado_feed_retention_policy.
type feedRetentionPolicyDataSource struct {
	client *client.AggregatedClient
}

// NewFeedRetentionPolicyDataSource returns a new framework data source for
// data.betterado_feed_retention_policy.
func NewFeedRetentionPolicyDataSource() datasource.DataSource {
	return &feedRetentionPolicyDataSource{}
}

type feedRetentionPolicyDataSourceModel struct {
	ID                                   types.String `tfsdk:"id"`
	FeedID                               types.String `tfsdk:"feed_id"`
	ProjectID                            types.String `tfsdk:"project_id"`
	CountLimit                           types.Int64  `tfsdk:"count_limit"`
	DaysToKeepRecentlyDownloadedPackages types.Int64  `tfsdk:"days_to_keep_recently_downloaded_packages"`
}

func (d *feedRetentionPolicyDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_retention_policy"
}

func (d *feedRetentionPolicyDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the retention policy of an Azure DevOps Artifacts feed. " +
			"`count_limit` and `days_to_keep_recently_downloaded_packages` are null when the feed has no retention policy.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The feed ID (same as feed_id).",
			},
			"feed_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the feed whose retention policy is read.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The project ID (UUID) for a project-scoped feed. Omit for org-scoped feeds.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"count_limit": schema.Int64Attribute{
				Computed:    true,
				Description: "The maximum number of versions per package kept.",
			},
			"days_to_keep_recently_downloaded_packages": schema.Int64Attribute{
				Computed:    true,
				Description: "The number of days recently downloaded packages are kept.",
			},
		},
	}
}

func (d *feedRetentionPolicyDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

func (d *feedRetentionPolicyDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state feedRetentionPolicyDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_feed_retention_policy.")
		return
	}

	feedID := state.FeedID.ValueString()
	projectID := state.ProjectID.ValueString()

	policy, err := feedRetentionPolicyFetch(ctx, d.client.FeedClient, feedID, projectID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading feed retention policy", err.Error())
		return
	}

	state.ID = types.StringValue(feedID)
	state.CountLimit = types.Int64Null()
	state.DaysToKeepRecentlyDownloadedPackages = types.Int64Null()
	if policy != nil {
		if policy.CountLimit != nil {
			state.CountLimit = types.Int64Value(int64(*policy.CountLimit))
		}
		if policy.DaysToKeepRecentlyDownloadedPackages != nil {
			state.DaysToKeepRecentlyDownloadedPackages = types.Int64Value(int64(*policy.DaysToKeepRecentlyDownloadedPackages))
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
