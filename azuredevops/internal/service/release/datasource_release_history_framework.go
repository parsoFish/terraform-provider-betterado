package release

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseruntimereads"
)

var (
	_ datasource.DataSource              = &releaseHistoryDataSource{}
	_ datasource.DataSourceWithConfigure = &releaseHistoryDataSource{}
)

// releaseHistoryDataSource is the data source betterado_release_history: the change history of one
// release (not of its definition; see betterado_release_definition_history for that).
type releaseHistoryDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseHistoryDataSource returns a new framework data source for betterado_release_history.
func NewReleaseHistoryDataSource() datasource.DataSource {
	return &releaseHistoryDataSource{}
}

type releaseHistoryRevisionModel struct {
	ChangeType                 types.String `tfsdk:"change_type"`
	ChangeDetails              types.String `tfsdk:"change_details"`
	Comment                    types.String `tfsdk:"comment"`
	ChangedBy                  types.String `tfsdk:"changed_by"`
	ChangedDate                types.String `tfsdk:"changed_date"`
	DefinitionSnapshotRevision types.Int64  `tfsdk:"definition_snapshot_revision"`
}

type releaseHistoryDataModel struct {
	ID        types.String                  `tfsdk:"id"`
	ProjectID types.String                  `tfsdk:"project_id"`
	ReleaseID types.Int64                   `tfsdk:"release_id"`
	Revisions []releaseHistoryRevisionModel `tfsdk:"revisions"`
}

func (d *releaseHistoryDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_history"
}

func (d *releaseHistoryDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the change history of a release from Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id":         releaseRuntimeIDAttribute(),
			"project_id": releaseRuntimeProjectIDAttribute(),
			"release_id": releaseRuntimeRequiredIDAttribute("The numeric ID of the release."),
			"revisions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The revisions of the release, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"change_type":                  releaseRuntimeComputedString("The type of change, typically Add or Update."),
						"change_details":               releaseRuntimeComputedString("The details of the change."),
						"comment":                      releaseRuntimeComputedString("The comment of the revision."),
						"changed_by":                   releaseRuntimeComputedString("The display name of the identity that made the change."),
						"changed_date":                 releaseRuntimeComputedString("The date and time of the change in RFC3339 format."),
						"definition_snapshot_revision": releaseRuntimeComputedInt64("The revision of the release definition snapshot the release was at."),
					},
				},
			},
		},
	}
}

func (d *releaseHistoryDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := releaseRuntimeConfigure(req.ProviderData, &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *releaseHistoryDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.ReleaseRuntimeReadsClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_history data source Read: provider client not configured")
		return
	}

	var model releaseHistoryDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	releaseID := int(model.ReleaseID.ValueInt64())
	revisions, err := d.client.ReleaseRuntimeReadsClient.GetReleaseHistory(ctx, releaseruntimereads.GetReleaseHistoryArgs{
		Project:   &projectID,
		ReleaseId: &releaseID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading the history of release %d (project: %s): %+v", releaseID, projectID, err))
		return
	}

	items := make([]releaseHistoryRevisionModel, 0)
	if revisions != nil {
		for _, rev := range *revisions {
			items = append(items, releaseHistoryRevisionModel{
				ChangeType:                 types.StringValue(converter.ToString(rev.ChangeType, "")),
				ChangeDetails:              types.StringValue(converter.ToString(rev.ChangeDetails, "")),
				Comment:                    types.StringValue(converter.ToString(rev.Comment, "")),
				ChangedBy:                  types.StringValue(releaseRuntimeIdentityName(rev.ChangedBy)),
				ChangedDate:                types.StringValue(releaseRuntimeTime(rev.ChangedDate)),
				DefinitionSnapshotRevision: types.Int64Value(int64(converter.ToInt(rev.DefinitionSnapshotRevision, 0))),
			})
		}
	}

	model.Revisions = items
	model.ID = types.StringValue(fmt.Sprintf("release-history-%s-%d", projectID, releaseID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
