package feed

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pypiapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var _ datasource.DataSource = &feedPyPiPackageVersionDataSource{}

// feedPyPiPackageVersionDataSource is data.betterado_feed_pypi_package_version:
// the PyPI-specific state of one published package version.
type feedPyPiPackageVersionDataSource struct {
	client *client.AggregatedClient
}

// NewFeedPyPiPackageVersionDataSource returns the framework data source for
// data.betterado_feed_pypi_package_version.
func NewFeedPyPiPackageVersionDataSource() datasource.DataSource {
	return &feedPyPiPackageVersionDataSource{}
}

type feedPyPiPackageVersionModel struct {
	ID                     types.String `tfsdk:"id"`
	FeedID                 types.String `tfsdk:"feed_id"`
	ProjectID              types.String `tfsdk:"project_id"`
	PackageName            types.String `tfsdk:"package_name"`
	PackageVersion         types.String `tfsdk:"package_version"`
	ShowDeleted            types.Bool   `tfsdk:"show_deleted"`
	PackageID              types.String `tfsdk:"package_id"`
	DeletedDate            types.String `tfsdk:"deleted_date"`
	PermanentlyDeletedDate types.String `tfsdk:"permanently_deleted_date"`
	SourceChain            types.List   `tfsdk:"source_chain"`
}

func (d *feedPyPiPackageVersionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_pypi_package_version"
}

func (d *feedPyPiPackageVersionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the PyPI-specific state of one package version in an Azure DevOps Artifacts feed: whether and when it was deleted or permanently deleted, and the upstream sources it was ingested through.",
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
				Required: true, Description: "The name of the Python package.",
				Validators: []validator.String{stringNotWhiteSpace()},
			},
			"package_version": schema.StringAttribute{
				Required: true, Description: "The version of the package, as the feed reports it.",
				Validators: []validator.String{stringNotWhiteSpace()},
			},
			"show_deleted": schema.BoolAttribute{
				Optional: true, Description: "Also return the version when it is in the recycle bin.",
			},
			"package_id":               schema.StringAttribute{Computed: true, Description: "The id of the package version as the PyPI service reports it."},
			"deleted_date":             schema.StringAttribute{Computed: true, Description: "When the version was deleted (RFC 3339); null when it was not."},
			"permanently_deleted_date": schema.StringAttribute{Computed: true, Description: "When the version was permanently deleted (RFC 3339); null when it was not."},
			"source_chain":             feedReadOnlySourceChainSchema(),
		},
	}
}

func (d *feedPyPiPackageVersionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = feedReadOnlyClient(req.ProviderData, &resp.Diagnostics)
}

func (d *feedPyPiPackageVersionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state feedPyPiPackageVersionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil || d.client.FeedPyPiClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_feed_pypi_package_version.")
		return
	}

	feedID, name, version := state.FeedID.ValueString(), state.PackageName.ValueString(), state.PackageVersion.ValueString()
	pkg, err := d.client.FeedPyPiClient.GetPackageVersion(d.client.Ctx, pypiapi.GetPackageVersionArgs{
		FeedId:         &feedID,
		PackageName:    &name,
		PackageVersion: &version,
		Project:        nilIfEmpty(state.ProjectID.ValueString()),
		ShowDeleted:    feedReadOnlyBoolPtr(state.ShowDeleted),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading PyPI package version", fmt.Sprintf("reading %s %s in feed %s: %s", name, version, feedID, err))
		return
	}
	if pkg == nil {
		resp.Diagnostics.AddError("Error reading PyPI package version", "the service returned no package")
		return
	}

	chain := []feedReadOnlySourceChainModel{}
	if pkg.SourceChain != nil {
		for _, src := range *pkg.SourceChain {
			m := feedReadOnlySourceChainModel{
				ID:              feedReadOnlyUUID(src.Id),
				Name:            feedReadOnlyString(src.Name),
				Location:        feedReadOnlyString(src.Location),
				DisplayLocation: feedReadOnlyString(src.DisplayLocation),
				SourceType:      types.StringNull(),
			}
			if src.SourceType != nil {
				m.SourceType = types.StringValue(string(*src.SourceType))
			}
			chain = append(chain, m)
		}
	}
	chainList, diags := feedReadOnlySourceChainList(ctx, chain)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.ID = types.StringValue(feedReadOnlyJoinID(state.ProjectID.ValueString(), feedID, name, version))
	state.PackageID = feedReadOnlyString(pkg.Id)
	state.DeletedDate = feedReadOnlyTime(pkg.DeletedDate)
	state.PermanentlyDeletedDate = feedReadOnlyTime(pkg.PermanentlyDeletedDate)
	state.SourceChain = chainList
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
