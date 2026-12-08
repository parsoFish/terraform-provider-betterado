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

var _ datasource.DataSource = &feedRecycleBinPackageVersionDataSource{}

// feedRecycleBinPackageVersionDataSource is
// data.betterado_feed_recycle_bin_package_version: one deleted package version
// in a feed's recycle bin.
type feedRecycleBinPackageVersionDataSource struct {
	client *client.AggregatedClient
}

// NewFeedRecycleBinPackageVersionDataSource returns the framework data source
// for data.betterado_feed_recycle_bin_package_version.
func NewFeedRecycleBinPackageVersionDataSource() datasource.DataSource {
	return &feedRecycleBinPackageVersionDataSource{}
}

// feedRecycleBinPackageVersionDSModel is the configuration plus the flat shape
// of feedRecycleBinVersionModel.
type feedRecycleBinPackageVersionDSModel struct {
	ID                           types.String `tfsdk:"id"`
	FeedID                       types.String `tfsdk:"feed_id"`
	ProjectID                    types.String `tfsdk:"project_id"`
	PackageID                    types.String `tfsdk:"package_id"`
	PackageVersionID             types.String `tfsdk:"package_version_id"`
	Version                      types.String `tfsdk:"version"`
	NormalizedVersion            types.String `tfsdk:"normalized_version"`
	Author                       types.String `tfsdk:"author"`
	Description                  types.String `tfsdk:"description"`
	Summary                      types.String `tfsdk:"summary"`
	IsLatest                     types.Bool   `tfsdk:"is_latest"`
	IsListed                     types.Bool   `tfsdk:"is_listed"`
	IsDeleted                    types.Bool   `tfsdk:"is_deleted"`
	PublishDate                  types.String `tfsdk:"publish_date"`
	DeletedDate                  types.String `tfsdk:"deleted_date"`
	ScheduledPermanentDeleteDate types.String `tfsdk:"scheduled_permanent_delete_date"`
	DirectUpstreamSourceID       types.String `tfsdk:"direct_upstream_source_id"`
	Tags                         types.List   `tfsdk:"tags"`
	Views                        types.List   `tfsdk:"views"`
	SourceChain                  types.List   `tfsdk:"source_chain"`
}

func (d *feedRecycleBinPackageVersionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_recycle_bin_package_version"
}

func (d *feedRecycleBinPackageVersionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := feedRecycleBinVersionAttributes()
	attributes["id"] = schema.StringAttribute{Computed: true, Description: "The feed, package id and package version id joined with \"/\" (prefixed by the project id for a project feed)."}
	attributes["feed_id"] = schema.StringAttribute{
		Required: true, Description: "The name or ID of the feed.",
		Validators: []validator.String{stringNotWhiteSpace()},
	}
	attributes["project_id"] = schema.StringAttribute{
		Optional: true, Description: "The ID of the project the feed belongs to. Omit for an organisation-scoped feed.",
		Validators: []validator.String{validate.UUIDStringCanonical()},
	}
	attributes["package_id"] = schema.StringAttribute{
		Required: true, Description: "The ID (UUID) of the package, not its name.",
		Validators: []validator.String{validate.UUIDStringCanonical()},
	}
	attributes["package_version_id"] = schema.StringAttribute{
		Required: true, Description: "The ID (UUID) of the package version, not its version string.",
		Validators: []validator.String{validate.UUIDStringCanonical()},
	}
	resp.Schema = schema.Schema{
		Description: "Reads one package version from the recycle bin of an Azure DevOps Artifacts feed, including when the service will delete it permanently. It is an error when the version is not in the recycle bin.",
		Attributes:  attributes,
	}
}

func (d *feedRecycleBinPackageVersionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = feedReadOnlyClient(req.ProviderData, &resp.Diagnostics)
}

func (d *feedRecycleBinPackageVersionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state feedRecycleBinPackageVersionDSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil || d.client.FeedClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_feed_recycle_bin_package_version.")
		return
	}

	feedID := state.FeedID.ValueString()
	packageID, err := feedRecycleBinParseID("package_id", state.PackageID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid package_id", err.Error())
		return
	}
	versionID, err := feedRecycleBinParseID("package_version_id", state.PackageVersionID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid package_version_id", err.Error())
		return
	}
	version, err := d.client.FeedClient.GetRecycleBinPackageVersion(d.client.Ctx, feedapi.GetRecycleBinPackageVersionArgs{
		FeedId:           &feedID,
		Project:          nilIfEmpty(state.ProjectID.ValueString()),
		PackageId:        &packageID,
		PackageVersionId: &versionID,
	})
	if err != nil {
		feedRecycleBinReadError(&resp.Diagnostics, fmt.Sprintf("version %s of package %s in feed %s", versionID, packageID, feedID), err)
		return
	}
	if version == nil {
		resp.Diagnostics.AddError("Error reading the recycle bin", "the service returned no package version")
		return
	}

	m, diags := feedRecycleBinVersionFrom(ctx, *version)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.ID = types.StringValue(feedReadOnlyJoinID(state.ProjectID.ValueString(), feedID, packageID.String(), versionID.String()))
	state.Version = m.Version
	state.NormalizedVersion = m.NormalizedVersion
	state.Author = m.Author
	state.Description = m.Description
	state.Summary = m.Summary
	state.IsLatest = m.IsLatest
	state.IsListed = m.IsListed
	state.IsDeleted = m.IsDeleted
	state.PublishDate = m.PublishDate
	state.DeletedDate = m.DeletedDate
	state.ScheduledPermanentDeleteDate = m.ScheduledPermanentDeleteDate
	state.DirectUpstreamSourceID = m.DirectUpstreamSourceID
	state.Tags = m.Tags
	state.Views = m.Views
	state.SourceChain = m.SourceChain
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
