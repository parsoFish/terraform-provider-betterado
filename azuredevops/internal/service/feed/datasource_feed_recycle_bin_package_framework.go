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

var _ datasource.DataSource = &feedRecycleBinPackageDataSource{}

// feedRecycleBinPackageDataSource is data.betterado_feed_recycle_bin_package:
// one package in a feed's recycle bin and its versions.
type feedRecycleBinPackageDataSource struct {
	client *client.AggregatedClient
}

// NewFeedRecycleBinPackageDataSource returns the framework data source for
// data.betterado_feed_recycle_bin_package.
func NewFeedRecycleBinPackageDataSource() datasource.DataSource {
	return &feedRecycleBinPackageDataSource{}
}

type feedRecycleBinPackageDSModel struct {
	ID             types.String `tfsdk:"id"`
	FeedID         types.String `tfsdk:"feed_id"`
	ProjectID      types.String `tfsdk:"project_id"`
	PackageID      types.String `tfsdk:"package_id"`
	Name           types.String `tfsdk:"name"`
	NormalizedName types.String `tfsdk:"normalized_name"`
	ProtocolType   types.String `tfsdk:"protocol_type"`
	Versions       types.List   `tfsdk:"versions"`
}

// feedRecycleBinPackageVersionEntry is one version listed on a recycle bin package.
type feedRecycleBinPackageVersionEntry struct {
	ID                     types.String `tfsdk:"id"`
	Version                types.String `tfsdk:"version"`
	NormalizedVersion      types.String `tfsdk:"normalized_version"`
	Description            types.String `tfsdk:"description"`
	IsLatest               types.Bool   `tfsdk:"is_latest"`
	IsListed               types.Bool   `tfsdk:"is_listed"`
	IsDeleted              types.Bool   `tfsdk:"is_deleted"`
	PublishDate            types.String `tfsdk:"publish_date"`
	DirectUpstreamSourceID types.String `tfsdk:"direct_upstream_source_id"`
}

func feedRecycleBinPackageVersionEntryType() attr.Type {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"id":                        types.StringType,
		"version":                   types.StringType,
		"normalized_version":        types.StringType,
		"description":               types.StringType,
		"is_latest":                 types.BoolType,
		"is_listed":                 types.BoolType,
		"is_deleted":                types.BoolType,
		"publish_date":              types.StringType,
		"direct_upstream_source_id": types.StringType,
	}}
}

func (d *feedRecycleBinPackageDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_recycle_bin_package"
}

func (d *feedRecycleBinPackageDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads one package from the recycle bin of an Azure DevOps Artifacts feed, with the versions the service lists for it. It is an error when the package is not in the recycle bin.",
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
			"name":            schema.StringAttribute{Computed: true, Description: "The display name of the package."},
			"normalized_name": schema.StringAttribute{Computed: true, Description: "The normalized name of the package within its package type."},
			"protocol_type":   schema.StringAttribute{Computed: true, Description: "The package type, such as NuGet, Npm, Maven, PyPI, Cargo or UPack."},
			"versions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The versions of the package the service lists.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                        schema.StringAttribute{Computed: true, Description: "The ID (UUID) of the package version."},
						"version":                   schema.StringAttribute{Computed: true, Description: "The version as published."},
						"normalized_version":        schema.StringAttribute{Computed: true, Description: "The version in the normal form of the package type."},
						"description":               schema.StringAttribute{Computed: true, Description: "The package description."},
						"is_latest":                 schema.BoolAttribute{Computed: true, Description: "Whether this is the latest version of the package."},
						"is_listed":                 schema.BoolAttribute{Computed: true, Description: "Whether the version is listed (NuGet and Cargo only)."},
						"is_deleted":                schema.BoolAttribute{Computed: true, Description: "Whether the version is deleted."},
						"publish_date":              schema.StringAttribute{Computed: true, Description: "When the version was published to the feed (RFC 3339)."},
						"direct_upstream_source_id": schema.StringAttribute{Computed: true, Description: "The id of the upstream source the version was ingested from; null for a version published directly."},
					},
				},
			},
		},
	}
}

func (d *feedRecycleBinPackageDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = feedReadOnlyClient(req.ProviderData, &resp.Diagnostics)
}

func (d *feedRecycleBinPackageDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state feedRecycleBinPackageDSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil || d.client.FeedClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_feed_recycle_bin_package.")
		return
	}

	feedID := state.FeedID.ValueString()
	packageID, err := feedRecycleBinParseID("package_id", state.PackageID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid package_id", err.Error())
		return
	}
	pkg, err := d.client.FeedClient.GetRecycleBinPackage(d.client.Ctx, feedapi.GetRecycleBinPackageArgs{
		FeedId:    &feedID,
		Project:   nilIfEmpty(state.ProjectID.ValueString()),
		PackageId: &packageID,
	})
	if err != nil {
		feedRecycleBinReadError(&resp.Diagnostics, fmt.Sprintf("package %s in feed %s", packageID, feedID), err)
		return
	}
	if pkg == nil {
		resp.Diagnostics.AddError("Error reading the recycle bin", "the service returned no package")
		return
	}

	entries := []feedRecycleBinPackageVersionEntry{}
	if pkg.Versions != nil {
		for _, v := range *pkg.Versions {
			entries = append(entries, feedRecycleBinPackageVersionEntry{
				ID:                     feedReadOnlyUUID(v.Id),
				Version:                feedReadOnlyString(v.Version),
				NormalizedVersion:      feedReadOnlyString(v.NormalizedVersion),
				Description:            feedReadOnlyString(v.PackageDescription),
				IsLatest:               feedReadOnlyBool(v.IsLatest),
				IsListed:               feedReadOnlyBool(v.IsListed),
				IsDeleted:              feedReadOnlyBool(v.IsDeleted),
				PublishDate:            feedReadOnlyTime(v.PublishDate),
				DirectUpstreamSourceID: feedReadOnlyUUID(v.DirectUpstreamSourceId),
			})
		}
	}
	list, diags := types.ListValueFrom(ctx, feedRecycleBinPackageVersionEntryType(), entries)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.ID = types.StringValue(feedReadOnlyJoinID(state.ProjectID.ValueString(), feedID, packageID.String()))
	state.Name = feedReadOnlyString(pkg.Name)
	state.NormalizedName = feedReadOnlyString(pkg.NormalizedName)
	state.ProtocolType = feedReadOnlyString(pkg.ProtocolType)
	state.Versions = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
