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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/feedpackages"
)

var _ datasource.DataSource = &feedNpmPackageVersionDataSource{}

// feedNpmPackageVersionDataSource is data.betterado_feed_npm_package_version:
// the npm-specific state of one published package version.
type feedNpmPackageVersionDataSource struct {
	client *client.AggregatedClient
}

// NewFeedNpmPackageVersionDataSource returns the framework data source for
// data.betterado_feed_npm_package_version.
func NewFeedNpmPackageVersionDataSource() datasource.DataSource {
	return &feedNpmPackageVersionDataSource{}
}

type feedNpmPackageVersionModel struct {
	ID                     types.String `tfsdk:"id"`
	FeedID                 types.String `tfsdk:"feed_id"`
	ProjectID              types.String `tfsdk:"project_id"`
	PackageName            types.String `tfsdk:"package_name"`
	PackageVersion         types.String `tfsdk:"package_version"`
	PackageID              types.String `tfsdk:"package_id"`
	DeprecateMessage       types.String `tfsdk:"deprecate_message"`
	UnpublishedDate        types.String `tfsdk:"unpublished_date"`
	PermanentlyDeletedDate types.String `tfsdk:"permanently_deleted_date"`
	SourceChain            types.List   `tfsdk:"source_chain"`
}

func (d *feedNpmPackageVersionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_npm_package_version"
}

func (d *feedNpmPackageVersionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the npm-specific state of one package version in an Azure DevOps Artifacts feed: its deprecation message, whether and when it was unpublished or permanently deleted, and the upstream sources it was ingested through.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The feed, package name and version joined with \"/\" (prefixed by the project id for a project feed)."},
			"feed_id": schema.StringAttribute{
				Required: true, Description: "The name or ID of the feed.",
				Validators: []validator.String{stringNotWhiteSpace()},
			},
			"project_id": schema.StringAttribute{
				Optional: true, Description: "The ID of the project the feed belongs to. Omit for an organisation-scoped feed.",
				Validators: []validator.String{validate.UUIDStringCanonical()},
			},
			"package_name": schema.StringAttribute{
				Required: true, Description: "The name of the npm package, with its scope for a scoped package (\"@scope/name\").",
				Validators: []validator.String{stringNotWhiteSpace()},
			},
			"package_version": schema.StringAttribute{
				Required: true, Description: "The version of the package.",
				Validators: []validator.String{stringNotWhiteSpace()},
			},
			"package_id":               schema.StringAttribute{Computed: true, Description: "The id of the package version as the npm service reports it."},
			"deprecate_message":        schema.StringAttribute{Computed: true, Description: "The deprecation message of the version; null when it is not deprecated."},
			"unpublished_date":         schema.StringAttribute{Computed: true, Description: "When the version was unpublished (RFC 3339); null when it was not."},
			"permanently_deleted_date": schema.StringAttribute{Computed: true, Description: "When the version was permanently deleted (RFC 3339); null when it was not."},
			"source_chain":             feedPackageSourceChainSchema(),
		},
	}
}

func (d *feedNpmPackageVersionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = feedPackageClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *feedNpmPackageVersionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state feedNpmPackageVersionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil || d.client.FeedPackagesClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_feed_npm_package_version.")
		return
	}

	pkg, err := d.client.FeedPackagesClient.GetNpmPackageVersion(d.client.Ctx, feedpackages.NpmVersionArgs{
		Project:     state.ProjectID.ValueString(),
		FeedID:      state.FeedID.ValueString(),
		PackageName: state.PackageName.ValueString(),
		Version:     state.PackageVersion.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading npm package version",
			fmt.Sprintf("reading %s@%s in feed %s: %s", state.PackageName.ValueString(), state.PackageVersion.ValueString(), state.FeedID.ValueString(), err))
		return
	}
	if pkg == nil {
		resp.Diagnostics.AddError("Error reading npm package version", "the service returned no package")
		return
	}

	chain, diags := feedPackageSourceChainList(ctx, pkg.SourceChain)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.ID = types.StringValue(feedPackageJoinID(state.ProjectID.ValueString(), state.FeedID.ValueString(), state.PackageName.ValueString(), state.PackageVersion.ValueString()))
	state.PackageID = feedPackageStringOrNull(pkg.Id)
	state.DeprecateMessage = feedPackageStringOrNull(pkg.DeprecateMessage)
	state.UnpublishedDate = feedPackageTimeOrNull(pkg.UnpublishedDate)
	state.PermanentlyDeletedDate = feedPackageTimeOrNull(pkg.PermanentlyDeletedDate)
	state.SourceChain = chain
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
