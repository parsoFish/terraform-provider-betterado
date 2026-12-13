package feed

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Ensure interface compliance at compile time.
var (
	_ datasource.DataSource              = &feedPackageVersionsDataSource{}
	_ datasource.DataSourceWithConfigure = &feedPackageVersionsDataSource{}
)

// feedPackageVersionsDataSource is the terraform-plugin-framework
// implementation of data.betterado_feed_package_versions: the versions of one
// package.
type feedPackageVersionsDataSource struct {
	client *client.AggregatedClient
}

// NewFeedPackageVersionsDataSource returns a new framework data source for
// data.betterado_feed_package_versions.
func NewFeedPackageVersionsDataSource() datasource.DataSource {
	return &feedPackageVersionsDataSource{}
}

type feedPackageVersionsDataSourceModel struct {
	ID        types.String `tfsdk:"id"`
	FeedID    types.String `tfsdk:"feed_id"`
	ProjectID types.String `tfsdk:"project_id"`
	PackageID types.String `tfsdk:"package_id"`
	IsListed  types.Bool   `tfsdk:"is_listed"`
	IsDeleted types.Bool   `tfsdk:"is_deleted"`
	Versions  types.List   `tfsdk:"versions"`
}

func (d *feedPackageVersionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_package_versions"
}

func (d *feedPackageVersionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the versions of one package in an Azure DevOps Artifacts feed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "A stable identifier of this listing."},
			"feed_id": schema.StringAttribute{
				Required:    true,
				Description: "The name or ID of the feed.",
				Validators:  []validator.String{stringNotWhiteSpace()},
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of the project for a project-scoped feed. Omit for an organisation-scoped feed.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"package_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID (UUID) of the package, as `betterado_feed_packages` reports it. It is not the package name.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"is_listed": schema.BoolAttribute{
				Optional:    true,
				Description: "NuGet only: `false` also returns unlisted versions.",
			},
			"is_deleted": schema.BoolAttribute{
				Optional:    true,
				Description: "`true` returns only deleted versions, `false` only versions that are not deleted. By default both are returned.",
			},
			"versions": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "The versions of the package.",
				NestedObject: schema.NestedAttributeObject{Attributes: feedPackageFullVersionSchemaAttrs()},
			},
		},
	}
}

func (d *feedPackageVersionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *feedPackageVersionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state feedPackageVersionsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_feed_package_versions.")
		return
	}

	got, err := d.client.FeedClient.GetPackageVersions(ctx, feedapi.GetPackageVersionsArgs{
		FeedId:    feedPackageStringPtr(state.FeedID),
		Project:   feedPackageStringPtr(state.ProjectID),
		PackageId: feedPackageStringPtr(state.PackageID),
		IsListed:  feedPackageBoolPtr(state.IsListed),
		IsDeleted: feedPackageBoolPtr(state.IsDeleted),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading package versions", fmt.Sprintf(
			"listing the versions of package %s in feed %q: %s", state.PackageID.ValueString(), state.FeedID.ValueString(), err,
		))
		return
	}

	objects := []attr.Value{}
	if got != nil {
		for _, v := range *got {
			obj, diags := feedPackageFullVersionObject(v)
			resp.Diagnostics.Append(diags...)
			objects = append(objects, obj)
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: feedPackageFullVersionTypes()}, objects)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.Versions = list
	state.ID = types.StringValue(feedPackageVersionsID(state))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func feedPackageVersionsID(s feedPackageVersionsDataSourceModel) string {
	id := s.FeedID.ValueString() + "/" + s.PackageID.ValueString() + "/versions"
	if s.ProjectID.ValueString() != "" {
		id = s.ProjectID.ValueString() + "/" + id
	}
	return id
}
