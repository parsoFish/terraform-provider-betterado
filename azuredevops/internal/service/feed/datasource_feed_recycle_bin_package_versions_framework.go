package feed

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var _ datasource.DataSource = &feedRecycleBinPackageVersionsDataSource{}

// feedRecycleBinPackageVersionsDataSource is
// data.betterado_feed_recycle_bin_package_versions: every deleted version of
// one package in a feed's recycle bin.
type feedRecycleBinPackageVersionsDataSource struct {
	client *client.AggregatedClient
}

// NewFeedRecycleBinPackageVersionsDataSource returns the framework data source
// for data.betterado_feed_recycle_bin_package_versions.
func NewFeedRecycleBinPackageVersionsDataSource() datasource.DataSource {
	return &feedRecycleBinPackageVersionsDataSource{}
}

type feedRecycleBinPackageVersionsDSModel struct {
	ID        types.String `tfsdk:"id"`
	FeedID    types.String `tfsdk:"feed_id"`
	ProjectID types.String `tfsdk:"project_id"`
	PackageID types.String `tfsdk:"package_id"`
	Versions  types.List   `tfsdk:"versions"`
}

func (d *feedRecycleBinPackageVersionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_recycle_bin_package_versions"
}

func (d *feedRecycleBinPackageVersionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	nested := feedRecycleBinVersionAttributes()
	nested["id"] = schema.StringAttribute{Computed: true, Description: "The ID (UUID) of the package version."}
	resp.Schema = schema.Schema{
		Description: "Lists the deleted versions of one package in the recycle bin of an Azure DevOps Artifacts feed, each with when the service will delete it permanently.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The feed and package id joined with \"/\" (prefixed by the project id for a project feed)."},
			"feed_id": schema.StringAttribute{
				Required: true, Description: "The name or ID of the feed.",
				Validators: []validator.String{stringNotWhiteSpace()},
			},
			"project_id": schema.StringAttribute{
				Optional: true, Description: "The ID of the project the feed belongs to. Omit for an organisation-scoped feed.",
				Validators: []validator.String{validate.UUIDStringCanonical()},
			},
			"package_id": schema.StringAttribute{
				Required: true, Description: "The ID (UUID) of the package, not its name.",
				Validators: []validator.String{validate.UUIDStringCanonical()},
			},
			"versions": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "The deleted versions of the package.",
				NestedObject: schema.NestedAttributeObject{Attributes: nested},
			},
		},
	}
}

func (d *feedRecycleBinPackageVersionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = feedReadOnlyClient(req.ProviderData, &resp.Diagnostics)
}

func (d *feedRecycleBinPackageVersionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state feedRecycleBinPackageVersionsDSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil || d.client.FeedClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_feed_recycle_bin_package_versions.")
		return
	}

	feedID := state.FeedID.ValueString()
	packageID, err := feedRecycleBinParseID("package_id", state.PackageID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid package_id", err.Error())
		return
	}
	versions, err := d.client.FeedClient.GetRecycleBinPackageVersions(d.client.Ctx, feedapi.GetRecycleBinPackageVersionsArgs{
		FeedId:    &feedID,
		Project:   nilIfEmpty(state.ProjectID.ValueString()),
		PackageId: &packageID,
	})
	if err != nil {
		feedRecycleBinReadError(&resp.Diagnostics, fmt.Sprintf("the versions of package %s in feed %s", packageID, feedID), err)
		return
	}

	models := []feedRecycleBinVersionModel{}
	if versions != nil {
		for _, v := range *versions {
			m, diags := feedRecycleBinVersionFrom(ctx, v)
			resp.Diagnostics.Append(diags...)
			if resp.Diagnostics.HasError() {
				return
			}
			models = append(models, m)
		}
	}
	list, diags := types.ListValueFrom(ctx, feedRecycleBinVersionObjectType(), models)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.ID = types.StringValue(feedReadOnlyJoinID(state.ProjectID.ValueString(), feedID, packageID.String()))
	state.Versions = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
