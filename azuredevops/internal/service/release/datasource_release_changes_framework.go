package release

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasereads"
)

// Ensure interface compliance.
var _ datasource.DataSourceWithConfigure = &releaseChangesDataSource{}

// releaseChangesDataSource is the data source for betterado_release_changes.
type releaseChangesDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseChangesDataSource returns the betterado_release_changes data source.
func NewReleaseChangesDataSource() datasource.DataSource {
	return &releaseChangesDataSource{}
}

type releaseChangesItemModel struct {
	ID         types.String `tfsdk:"id"`
	Message    types.String `tfsdk:"message"`
	ChangeType types.String `tfsdk:"change_type"`
	AuthorID   types.String `tfsdk:"author_id"`
	AuthorName types.String `tfsdk:"author_name"`
	PushedByID types.String `tfsdk:"pushed_by_id"`
	PushedBy   types.String `tfsdk:"pushed_by_name"`
	Timestamp  types.String `tfsdk:"timestamp"`
	Location   types.String `tfsdk:"location"`
	DisplayURI types.String `tfsdk:"display_uri"`
}

type releaseChangesDataModel struct {
	ID            types.String              `tfsdk:"id"`
	ProjectID     types.String              `tfsdk:"project_id"`
	ReleaseID     types.Int64               `tfsdk:"release_id"`
	BaseReleaseID types.Int64               `tfsdk:"base_release_id"`
	ArtifactAlias types.String              `tfsdk:"artifact_alias"`
	Top           types.Int64               `tfsdk:"top"`
	Changes       []releaseChangesItemModel `tfsdk:"changes"`
}

func (d *releaseChangesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_changes"
}

func (d *releaseChangesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the changes (commits) associated with a release: what went into it since the previous release " +
			"(or since base_release_id).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "A stable ID for this data source (<project_id>/<release_id>).",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
			},
			"release_id": schema.Int64Attribute{
				Required:    true,
				Description: "The numeric ID of the release.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"base_release_id": schema.Int64Attribute{
				Optional:    true,
				Description: "The ID of a release to compare with. Defaults to the previous release.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"artifact_alias": schema.StringAttribute{
				Optional:    true,
				Description: "Only the changes of the artifact with this alias.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"top": schema.Int64Attribute{
				Optional:    true,
				Description: "The maximum number of changes to return. The service default applies when unset.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"changes": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The changes.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":             schema.StringAttribute{Computed: true, Description: "What identifies the change: a commit SHA, or a changeset ID."},
						"message":        schema.StringAttribute{Computed: true, Description: "The commit message or changeset description."},
						"change_type":    schema.StringAttribute{Computed: true, Description: "The kind of change, for example commit."},
						"author_id":      schema.StringAttribute{Computed: true, Description: "The ID of the author's identity."},
						"author_name":    schema.StringAttribute{Computed: true, Description: "The author's display name."},
						"pushed_by_id":   schema.StringAttribute{Computed: true, Description: "The ID of the identity that pushed the change."},
						"pushed_by_name": schema.StringAttribute{Computed: true, Description: "The display name of the identity that pushed the change."},
						"timestamp":      schema.StringAttribute{Computed: true, Description: "When the change was made (RFC3339)."},
						"location":       schema.StringAttribute{Computed: true, Description: "The location of the full representation of the change."},
						"display_uri":    schema.StringAttribute{Computed: true, Description: "The location of a user-friendly representation of the change."},
					},
				},
			},
		},
	}
}

func (d *releaseChangesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := releaseReadsConfigureClient(req, resp); c != nil {
		d.client = c
	}
}

func (d *releaseChangesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.ReleaseReadsClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_changes data source Read: provider client not configured")
		return
	}

	var model releaseChangesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	releaseID := int(model.ReleaseID.ValueInt64())
	args := releasereads.GetReleaseChangesArgs{Project: &projectID, ReleaseID: &releaseID}
	if !model.BaseReleaseID.IsNull() {
		v := int(model.BaseReleaseID.ValueInt64())
		args.BaseReleaseID = &v
	}
	if !model.ArtifactAlias.IsNull() {
		v := model.ArtifactAlias.ValueString()
		args.ArtifactAlias = &v
	}
	if !model.Top.IsNull() {
		v := int(model.Top.ValueInt64())
		args.Top = &v
	}

	changes, err := d.client.ReleaseReadsClient.GetReleaseChanges(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading changes of release %d (project: %s): %+v", releaseID, projectID, err))
		return
	}

	model.ID = releaseReadsStringValue(fmt.Sprintf("%s/%d", projectID, releaseID))
	model.Changes = flattenReleaseChanges(changes)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func flattenReleaseChanges(in *[]releaseapi.Change) []releaseChangesItemModel {
	out := make([]releaseChangesItemModel, 0)
	if in == nil {
		return out
	}
	for _, c := range *in {
		item := releaseChangesItemModel{
			ID:         releaseReadsStringPtr(c.Id),
			Message:    releaseReadsStringPtr(c.Message),
			ChangeType: releaseReadsStringPtr(c.ChangeType),
			Timestamp:  releaseReadsTime(c.Timestamp),
			Location:   releaseReadsStringPtr(c.Location),
			DisplayURI: releaseReadsStringPtr(c.DisplayUri),
		}
		item.AuthorID, item.AuthorName = releaseReadsIdentity(c.Author)
		item.PushedByID, item.PushedBy = releaseReadsIdentity(c.PushedBy)
		out = append(out, item)
	}
	return out
}
