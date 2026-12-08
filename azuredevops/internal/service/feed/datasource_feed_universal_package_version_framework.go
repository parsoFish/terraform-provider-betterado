package feed

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/universal"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var _ datasource.DataSource = &feedUniversalPackageVersionDataSource{}

// feedUniversalPackageVersionDataSource implements
// data.betterado_feed_universal_package_version.
type feedUniversalPackageVersionDataSource struct {
	client *client.AggregatedClient
}

// NewFeedUniversalPackageVersionDataSource returns a new framework data source
// for data.betterado_feed_universal_package_version.
func NewFeedUniversalPackageVersionDataSource() datasource.DataSource {
	return &feedUniversalPackageVersionDataSource{}
}

type feedUniversalPackageVersionDataSourceModel struct {
	ID                     types.String `tfsdk:"id"`
	FeedID                 types.String `tfsdk:"feed_id"`
	ProjectID              types.String `tfsdk:"project_id"`
	PackageName            types.String `tfsdk:"package_name"`
	PackageVersion         types.String `tfsdk:"package_version"`
	ShowDeleted            types.Bool   `tfsdk:"show_deleted"`
	PackageID              types.String `tfsdk:"package_id"`
	Name                   types.String `tfsdk:"name"`
	Version                types.String `tfsdk:"version"`
	DeletedDate            types.String `tfsdk:"deleted_date"`
	PermanentlyDeletedDate types.String `tfsdk:"permanently_deleted_date"`
}

func (d *feedUniversalPackageVersionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_universal_package_version"
}

func (d *feedUniversalPackageVersionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to read one Universal Package version of an Azure DevOps Artifacts feed, " +
			"including when it was deleted and when it was permanently deleted.",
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
				Description: "The version of the Universal Package.",
				Validators:  []validator.String{stringNotWhiteSpace()},
			},
			"show_deleted": schema.BoolAttribute{
				Optional:    true,
				Description: "Whether a deleted version is returned too. Without it a deleted version is reported as not found.",
			},
			"package_id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the package.",
			},
			"name": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the package.",
			},
			"version": schema.StringAttribute{
				Computed:    true,
				Description: "The version as the service reports it.",
			},
			"deleted_date": schema.StringAttribute{
				Computed:    true,
				Description: "When the version was deleted (RFC 3339); empty when it was not.",
			},
			"permanently_deleted_date": schema.StringAttribute{
				Computed:    true,
				Description: "When the version was permanently deleted (RFC 3339); empty when it was not.",
			},
		},
	}
}

func (d *feedUniversalPackageVersionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *feedUniversalPackageVersionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg feedUniversalPackageVersionDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil || d.client.UniversalPackagesClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_feed_universal_package_version.")
		return
	}

	feedID, name, version := cfg.FeedID.ValueString(), cfg.PackageName.ValueString(), cfg.PackageVersion.ValueString()
	args := universal.GetPackageVersionArgs{
		FeedId:         &feedID,
		PackageName:    &name,
		PackageVersion: &version,
		Project:        nilIfEmpty(cfg.ProjectID.ValueString()),
	}
	if !cfg.ShowDeleted.IsNull() && !cfg.ShowDeleted.IsUnknown() {
		v := cfg.ShowDeleted.ValueBool()
		args.ShowDeleted = &v
	}

	pkg, err := d.client.UniversalPackagesClient.GetPackageVersion(ctx, args)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Universal package version not found",
				fmt.Sprintf("feed %q has no Universal Package %q version %q: %s", feedID, name, version, err))
			return
		}
		resp.Diagnostics.AddError("Read error",
			fmt.Sprintf("reading Universal Package %q version %q in feed %q: %s", name, version, feedID, err))
		return
	}
	if pkg == nil {
		resp.Diagnostics.AddError("Read error",
			fmt.Sprintf("the service returned nothing for Universal Package %q version %q in feed %q", name, version, feedID))
		return
	}

	cfg.ID = types.StringValue(feedID + "/" + name + "/" + version)
	cfg.PackageID = types.StringValue(feedUniversalDeref(pkg.Id))
	cfg.Name = types.StringValue(feedUniversalDeref(pkg.Name))
	cfg.Version = types.StringValue(feedUniversalDeref(pkg.Version))
	cfg.DeletedDate = feedUniversalTime(pkg.DeletedDate)
	cfg.PermanentlyDeletedDate = feedUniversalTime(pkg.PermanentlyDeletedDate)
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

func feedUniversalTime(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringValue("")
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}
