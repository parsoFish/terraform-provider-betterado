package feed

import (
	"context"
	"fmt"
	"math"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/upackpackaging"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var _ datasource.DataSource = &feedUniversalPackageMetadataDataSource{}

// feedUniversalPackageMetadataDataSource implements
// data.betterado_feed_universal_package_metadata.
type feedUniversalPackageMetadataDataSource struct {
	client *client.AggregatedClient
}

// NewFeedUniversalPackageMetadataDataSource returns a new framework data source
// for data.betterado_feed_universal_package_metadata.
func NewFeedUniversalPackageMetadataDataSource() datasource.DataSource {
	return &feedUniversalPackageMetadataDataSource{}
}

type feedUniversalPackageMetadataDataSourceModel struct {
	ID             types.String `tfsdk:"id"`
	FeedID         types.String `tfsdk:"feed_id"`
	ProjectID      types.String `tfsdk:"project_id"`
	PackageName    types.String `tfsdk:"package_name"`
	PackageVersion types.String `tfsdk:"package_version"`
	Description    types.String `tfsdk:"description"`
	ManifestID     types.String `tfsdk:"manifest_id"`
	PackageSize    types.Int64  `tfsdk:"package_size"`
	SuperRootID    types.String `tfsdk:"super_root_id"`
	Version        types.String `tfsdk:"version"`
}

func (d *feedUniversalPackageMetadataDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_universal_package_metadata"
}

func (d *feedUniversalPackageMetadataDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the metadata of one Universal Package version in an Azure DevOps Artifacts " +
			"feed: the manifest id, the super-root id and the size of the package, which is what a download is resolved from.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The feed_id, package_name and package_version, joined by slashes.",
			},
			"feed_id": schema.StringAttribute{
				Required:    true,
				Description: "The name or ID of the feed.",
				Validators:  []validator.String{stringNotWhiteSpace()},
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID (UUID) of the project the feed belongs to. Omit for an organisation-scoped feed.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"package_name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the Universal Package.",
				Validators:  []validator.String{stringNotWhiteSpace()},
			},
			"package_version": schema.StringAttribute{
				Required:    true,
				Description: "The version of the Universal Package. The service does not list the versions of a Universal Package, so the version has to be named.",
				Validators:  []validator.String{stringNotWhiteSpace()},
			},
			"description": schema.StringAttribute{
				Computed:    true,
				Description: "The description the version was published with; empty when it has none.",
			},
			"manifest_id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the manifest of the package content.",
			},
			"package_size": schema.Int64Attribute{
				Computed:    true,
				Description: "The size of the package, in bytes.",
			},
			"super_root_id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the super root of the package content.",
			},
			"version": schema.StringAttribute{
				Computed:    true,
				Description: "The version as the service reports it.",
			},
		},
	}
}

func (d *feedUniversalPackageMetadataDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *feedUniversalPackageMetadataDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg feedUniversalPackageMetadataDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil || d.client.UniversalPackagesClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_feed_universal_package_metadata.")
		return
	}

	feedID, name, version := cfg.FeedID.ValueString(), cfg.PackageName.ValueString(), cfg.PackageVersion.ValueString()
	meta, err := d.client.UniversalPackagesClient.GetPackageMetadata(ctx, upackpackaging.GetPackageMetadataArgs{
		FeedId:         &feedID,
		PackageName:    &name,
		PackageVersion: &version,
		Project:        nilIfEmpty(cfg.ProjectID.ValueString()),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Universal package not found",
				fmt.Sprintf("feed %q has no Universal Package %q version %q: %s", feedID, name, version, err))
			return
		}
		resp.Diagnostics.AddError("Read error",
			fmt.Sprintf("reading the metadata of Universal Package %q version %q in feed %q: %s", name, version, feedID, err))
		return
	}
	if meta == nil {
		resp.Diagnostics.AddError("Read error",
			fmt.Sprintf("the service returned no metadata for Universal Package %q version %q in feed %q", name, version, feedID))
		return
	}

	size := types.Int64Value(0)
	if meta.PackageSize != nil {
		if *meta.PackageSize > math.MaxInt64 {
			resp.Diagnostics.AddError("Read error", fmt.Sprintf("the package size %d does not fit a number", *meta.PackageSize))
			return
		}
		size = types.Int64Value(int64(*meta.PackageSize))
	}

	cfg.ID = types.StringValue(feedID + "/" + name + "/" + version)
	cfg.Description = types.StringValue(feedUniversalDeref(meta.Description))
	cfg.ManifestID = types.StringValue(feedUniversalDeref(meta.ManifestId))
	cfg.PackageSize = size
	cfg.SuperRootID = types.StringValue(feedUniversalDeref(meta.SuperRootId))
	cfg.Version = types.StringValue(feedUniversalDeref(meta.Version))
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

func feedUniversalDeref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
