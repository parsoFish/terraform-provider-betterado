package feed

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/maven"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var _ datasource.DataSource = &feedMavenPackageVersionDataSource{}

// feedMavenPackageVersionDataSource is
// data.betterado_feed_maven_package_version: the Maven-specific state of one
// published package version.
type feedMavenPackageVersionDataSource struct {
	client *client.AggregatedClient
}

// NewFeedMavenPackageVersionDataSource returns the framework data source for
// data.betterado_feed_maven_package_version.
func NewFeedMavenPackageVersionDataSource() datasource.DataSource {
	return &feedMavenPackageVersionDataSource{}
}

type feedMavenPackageVersionModel struct {
	ID                     types.String `tfsdk:"id"`
	FeedID                 types.String `tfsdk:"feed_id"`
	ProjectID              types.String `tfsdk:"project_id"`
	GroupID                types.String `tfsdk:"group_id"`
	ArtifactID             types.String `tfsdk:"artifact_id"`
	PackageVersion         types.String `tfsdk:"package_version"`
	ShowDeleted            types.Bool   `tfsdk:"show_deleted"`
	PackageID              types.String `tfsdk:"package_id"`
	Name                   types.String `tfsdk:"name"`
	DeletedDate            types.String `tfsdk:"deleted_date"`
	PermanentlyDeletedDate types.String `tfsdk:"permanently_deleted_date"`
	SourceChain            types.List   `tfsdk:"source_chain"`
}

func (d *feedMavenPackageVersionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_maven_package_version"
}

func (d *feedMavenPackageVersionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the Maven-specific state of one package version in an Azure DevOps Artifacts feed: whether and when it was deleted or permanently deleted, and the upstream sources it was ingested through.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The feed, group, artifact and version joined with \"/\" (prefixed by the project id for a project feed)."},
			"feed_id": schema.StringAttribute{
				Required: true, Description: "The name or ID of the feed.",
				Validators: []validator.String{stringNotWhiteSpace()},
			},
			"project_id": schema.StringAttribute{
				Optional: true, Description: "The ID of the project the feed belongs to. Omit for an organisation-scoped feed.",
				Validators: []validator.String{validate.UUIDStringCanonical()},
			},
			"group_id": schema.StringAttribute{
				Required: true, Description: "The Maven group id of the package.",
				Validators: []validator.String{stringNotWhiteSpace()},
			},
			"artifact_id": schema.StringAttribute{
				Required: true, Description: "The Maven artifact id of the package.",
				Validators: []validator.String{stringNotWhiteSpace()},
			},
			"package_version": schema.StringAttribute{
				Required: true, Description: "The version of the package.",
				Validators: []validator.String{stringNotWhiteSpace()},
			},
			"show_deleted": schema.BoolAttribute{
				Optional: true, Description: "Also return the version when it is in the recycle bin.",
			},
			"package_id":               schema.StringAttribute{Computed: true, Description: "The id of the package version as the Maven service reports it."},
			"name":                     schema.StringAttribute{Computed: true, Description: "The display name of the package as the Maven service reports it."},
			"deleted_date":             schema.StringAttribute{Computed: true, Description: "When the version was deleted (RFC 3339); null when it was not."},
			"permanently_deleted_date": schema.StringAttribute{Computed: true, Description: "When the version was permanently deleted (RFC 3339); null when it was not."},
			"source_chain":             feedPackageSourceChainSchema(),
		},
	}
}

func (d *feedMavenPackageVersionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = feedPackageClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *feedMavenPackageVersionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state feedMavenPackageVersionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil || d.client.FeedPackagesClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_feed_maven_package_version.")
		return
	}

	feedID, group, artifact, version := state.FeedID.ValueString(), state.GroupID.ValueString(), state.ArtifactID.ValueString(), state.PackageVersion.ValueString()
	pkg, err := d.client.FeedPackagesClient.GetMavenPackageVersion(d.client.Ctx, maven.GetPackageVersionArgs{
		Feed:        &feedID,
		GroupId:     &group,
		ArtifactId:  &artifact,
		Version:     &version,
		Project:     nilIfEmpty(state.ProjectID.ValueString()),
		ShowDeleted: feedPackageBoolPtr(state.ShowDeleted),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading Maven package version", fmt.Sprintf("reading %s:%s %s in feed %s: %s", group, artifact, version, feedID, err))
		return
	}
	if pkg == nil {
		resp.Diagnostics.AddError("Error reading Maven package version", "the service returned no package")
		return
	}

	chain, diags := feedPackageSourceChainList(ctx, pkg.SourceChain)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.ID = types.StringValue(feedPackageJoinID(state.ProjectID.ValueString(), feedID, group, artifact, version))
	state.PackageID = feedPackageStringOrNull(pkg.Id)
	state.Name = feedPackageStringOrNull(pkg.Name)
	state.DeletedDate = feedPackageTimeOrNull(pkg.DeletedDate)
	state.PermanentlyDeletedDate = feedPackageTimeOrNull(pkg.PermanentlyDeletedDate)
	state.SourceChain = chain
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
