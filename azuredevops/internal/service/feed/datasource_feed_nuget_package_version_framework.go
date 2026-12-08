package feed

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/nuget"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var _ datasource.DataSource = &feedNugetPackageVersionDataSource{}

// feedNugetPackageVersionDataSource is
// data.betterado_feed_nuget_package_version: the NuGet-specific state of one
// published package version.
type feedNugetPackageVersionDataSource struct {
	client *client.AggregatedClient
}

// NewFeedNugetPackageVersionDataSource returns the framework data source for
// data.betterado_feed_nuget_package_version.
func NewFeedNugetPackageVersionDataSource() datasource.DataSource {
	return &feedNugetPackageVersionDataSource{}
}

type feedNugetPackageVersionModel struct {
	ID                     types.String `tfsdk:"id"`
	FeedID                 types.String `tfsdk:"feed_id"`
	ProjectID              types.String `tfsdk:"project_id"`
	PackageName            types.String `tfsdk:"package_name"`
	PackageVersion         types.String `tfsdk:"package_version"`
	ShowDeleted            types.Bool   `tfsdk:"show_deleted"`
	PackageID              types.String `tfsdk:"package_id"`
	Listed                 types.Bool   `tfsdk:"listed"`
	DeletedDate            types.String `tfsdk:"deleted_date"`
	PermanentlyDeletedDate types.String `tfsdk:"permanently_deleted_date"`
	SourceChain            types.List   `tfsdk:"source_chain"`
}

func (d *feedNugetPackageVersionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_nuget_package_version"
}

func (d *feedNugetPackageVersionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the NuGet-specific state of one package version in an Azure DevOps Artifacts feed: whether it is listed, whether and when it was deleted or permanently deleted, and the upstream sources it was ingested through.",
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
				Required: true, Description: "The name (id) of the NuGet package.",
				Validators: []validator.String{stringNotWhiteSpace()},
			},
			"package_version": schema.StringAttribute{
				Required: true, Description: "The version of the package.",
				Validators: []validator.String{stringNotWhiteSpace()},
			},
			"show_deleted": schema.BoolAttribute{
				Optional: true, Description: "Also return the version when it is in the recycle bin.",
			},
			"package_id":               schema.StringAttribute{Computed: true, Description: "The id of the package version as the NuGet service reports it."},
			"listed":                   schema.BoolAttribute{Computed: true, Description: "Whether the version is listed in the NuGet protocol; null when the service does not specify it."},
			"deleted_date":             schema.StringAttribute{Computed: true, Description: "When the version was deleted (RFC 3339); null when it was not."},
			"permanently_deleted_date": schema.StringAttribute{Computed: true, Description: "When the version was permanently deleted (RFC 3339); null when it was not."},
			"source_chain":             feedPackageSourceChainSchema(),
		},
	}
}

func (d *feedNugetPackageVersionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = feedPackageClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *feedNugetPackageVersionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state feedNugetPackageVersionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil || d.client.FeedPackagesClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_feed_nuget_package_version.")
		return
	}

	feedID, name, version := state.FeedID.ValueString(), state.PackageName.ValueString(), state.PackageVersion.ValueString()
	pkg, err := d.client.FeedPackagesClient.GetNugetPackageVersion(d.client.Ctx, nuget.GetPackageVersionArgs{
		FeedId:         &feedID,
		PackageName:    &name,
		PackageVersion: &version,
		Project:        nilIfEmpty(state.ProjectID.ValueString()),
		ShowDeleted:    feedPackageBoolPtr(state.ShowDeleted),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading NuGet package version", fmt.Sprintf("reading %s %s in feed %s: %s", name, version, feedID, err))
		return
	}
	if pkg == nil {
		resp.Diagnostics.AddError("Error reading NuGet package version", "the service returned no package")
		return
	}

	chain, diags := feedPackageSourceChainList(ctx, pkg.SourceChain)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.ID = types.StringValue(feedPackageJoinID(state.ProjectID.ValueString(), feedID, name, version))
	state.PackageID = feedPackageStringOrNull(pkg.Id)
	state.Listed = feedPackageBoolOrNull(pkg.Listed)
	state.DeletedDate = feedPackageTimeOrNull(pkg.DeletedDate)
	state.PermanentlyDeletedDate = feedPackageTimeOrNull(pkg.PermanentlyDeletedDate)
	state.SourceChain = chain
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
