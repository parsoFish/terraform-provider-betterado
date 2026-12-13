package feed

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Ensure interface compliance at compile time.
var (
	_ datasource.DataSource              = &feedPackageVersionProvenanceDataSource{}
	_ datasource.DataSourceWithConfigure = &feedPackageVersionProvenanceDataSource{}
)

// feedPackageVersionProvenanceDataSource is the terraform-plugin-framework
// implementation of data.betterado_feed_package_version_provenance: where a
// published package version came from.
type feedPackageVersionProvenanceDataSource struct {
	client *client.AggregatedClient
}

// NewFeedPackageVersionProvenanceDataSource returns a new framework data source
// for data.betterado_feed_package_version_provenance.
func NewFeedPackageVersionProvenanceDataSource() datasource.DataSource {
	return &feedPackageVersionProvenanceDataSource{}
}

type feedPackageVersionProvenanceDataSourceModel struct {
	ID                    types.String `tfsdk:"id"`
	FeedID                types.String `tfsdk:"feed_id"`
	ProjectID             types.String `tfsdk:"project_id"`
	PackageID             types.String `tfsdk:"package_id"`
	PackageVersionID      types.String `tfsdk:"package_version_id"`
	ProvenanceSource      types.String `tfsdk:"provenance_source"`
	PublisherUserIdentity types.String `tfsdk:"publisher_user_identity_id"`
	UserAgent             types.String `tfsdk:"user_agent"`
	Data                  types.Map    `tfsdk:"data"`
}

func (d *feedPackageVersionProvenanceDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_package_version_provenance"
}

func (d *feedPackageVersionProvenanceDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the provenance of a published package version in an Azure DevOps " +
			"Artifacts feed: the build or release that produced it and the identity that published it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "A stable identifier of this provenance."},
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
			"package_version_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID (UUID) of the package version, as `betterado_feed_package_version` reports it.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"provenance_source": feedPackageComputedString("What produced the version, for example an internal build or a release."),
			"publisher_user_identity_id": feedPackageComputedString(
				"The ID (UUID) of the identity that published the version.",
			),
			"user_agent": feedPackageComputedString("The user agent of the tool that published the version."),
			"data": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Source-specific details, for example the build or release that produced the version.",
			},
		},
	}
}

func (d *feedPackageVersionProvenanceDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *feedPackageVersionProvenanceDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state feedPackageVersionProvenanceDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_feed_package_version_provenance.")
		return
	}

	packageID, err := uuid.Parse(state.PackageID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid package_id", err.Error())
		return
	}
	versionID, err := uuid.Parse(state.PackageVersionID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid package_version_id", err.Error())
		return
	}

	got, err := d.client.FeedClient.GetPackageVersionProvenance(ctx, feedapi.GetPackageVersionProvenanceArgs{
		FeedId:           feedPackageStringPtr(state.FeedID),
		Project:          feedPackageStringPtr(state.ProjectID),
		PackageId:        &packageID,
		PackageVersionId: &versionID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Package version not found", fmt.Sprintf(
				"version %s of package %s does not exist in feed %q: %s", versionID, packageID, state.FeedID.ValueString(), err,
			))
			return
		}
		resp.Diagnostics.AddError("Error reading package version provenance", fmt.Sprintf(
			"reading the provenance of version %s of package %s in feed %q: %s", versionID, packageID, state.FeedID.ValueString(), err,
		))
		return
	}

	state.ProvenanceSource = types.StringNull()
	state.PublisherUserIdentity = types.StringNull()
	state.UserAgent = types.StringNull()
	state.Data = types.MapNull(types.StringType)
	if got != nil && got.Provenance != nil {
		p := got.Provenance
		state.ProvenanceSource = feedPackageString(p.ProvenanceSource)
		state.PublisherUserIdentity = feedPackageUUID(p.PublisherUserIdentity)
		state.UserAgent = feedPackageString(p.UserAgent)
		if p.Data != nil {
			data, diags := types.MapValueFrom(ctx, types.StringType, *p.Data)
			resp.Diagnostics.Append(diags...)
			if resp.Diagnostics.HasError() {
				return
			}
			state.Data = data
		}
	}
	state.ID = types.StringValue(feedPackageVersionProvenanceID(state))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func feedPackageVersionProvenanceID(s feedPackageVersionProvenanceDataSourceModel) string {
	id := s.FeedID.ValueString() + "/" + s.PackageID.ValueString() + "/" + s.PackageVersionID.ValueString() + "/provenance"
	if s.ProjectID.ValueString() != "" {
		id = s.ProjectID.ValueString() + "/" + id
	}
	return id
}
