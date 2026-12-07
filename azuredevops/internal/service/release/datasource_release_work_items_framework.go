package release

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseworkitems"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = &releaseWorkItemsDataSource{}
	_ datasource.DataSourceWithConfigure = &releaseWorkItemsDataSource{}
)

// releaseWorkItemsDataSource is the terraform-plugin-framework data source for
// betterado_release_work_items: the work items linked to a release.
type releaseWorkItemsDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseWorkItemsDataSource returns a new framework data source for betterado_release_work_items.
func NewReleaseWorkItemsDataSource() datasource.DataSource {
	return &releaseWorkItemsDataSource{}
}

// releaseWorkItemsItem is one work item linked to the release.
type releaseWorkItemsItem struct {
	ID       types.String `tfsdk:"id"`
	Title    types.String `tfsdk:"title"`
	Type     types.String `tfsdk:"type"`
	State    types.String `tfsdk:"state"`
	Provider types.String `tfsdk:"provider_name"`
}

// releaseWorkItemsDataSourceModel is the tfsdk model for the data source.
type releaseWorkItemsDataSourceModel struct {
	ID            types.String           `tfsdk:"id"`
	ProjectID     types.String           `tfsdk:"project_id"`
	ReleaseID     types.Int64            `tfsdk:"release_id"`
	BaseReleaseID types.Int64            `tfsdk:"base_release_id"`
	Top           types.Int64            `tfsdk:"top"`
	ArtifactAlias types.String           `tfsdk:"artifact_alias"`
	WorkItems     []releaseWorkItemsItem `tfsdk:"work_items"`
}

func (d *releaseWorkItemsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_work_items"
}

func (d *releaseWorkItemsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the work items linked to a release in an Azure DevOps project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "A stable ID computed from the project and the release.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project that holds the release.",
			},
			"release_id": schema.Int64Attribute{
				Required:    true,
				Description: "The numeric ID of the release.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"base_release_id": schema.Int64Attribute{
				Optional:    true,
				Description: "The numeric ID of a base release. When set, only the work items new since that release are returned.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"top": schema.Int64Attribute{
				Optional:    true,
				Description: "The maximum number of work items to return.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"artifact_alias": schema.StringAttribute{
				Optional:    true,
				Description: "The alias of the release artifact whose work items are returned.",
			},
			"work_items": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The work items linked to the release.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "The ID of the work item.",
						},
						"title": schema.StringAttribute{
							Computed:    true,
							Description: "The title of the work item.",
						},
						"type": schema.StringAttribute{
							Computed:    true,
							Description: "The type of the work item, for example Bug or Task.",
						},
						"state": schema.StringAttribute{
							Computed:    true,
							Description: "The state of the work item.",
						},
						"provider_name": schema.StringAttribute{
							Computed:    true,
							Description: "The provider that linked the work item to the release.",
						},
					},
				},
			},
		},
	}
}

func (d *releaseWorkItemsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	d.client = c
}

func (d *releaseWorkItemsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.ReleaseWorkItemsClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_work_items data source Read: provider client not configured")
		return
	}

	var model releaseWorkItemsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	releaseID := int(model.ReleaseID.ValueInt64())
	args := releaseworkitems.GetReleaseWorkItemsRefsArgs{
		Project:   &projectID,
		ReleaseId: &releaseID,
	}
	if !model.BaseReleaseID.IsNull() && !model.BaseReleaseID.IsUnknown() {
		base := int(model.BaseReleaseID.ValueInt64())
		args.BaseReleaseId = &base
	}
	if !model.Top.IsNull() && !model.Top.IsUnknown() {
		top := int(model.Top.ValueInt64())
		args.Top = &top
	}
	if !model.ArtifactAlias.IsNull() && !model.ArtifactAlias.IsUnknown() && model.ArtifactAlias.ValueString() != "" {
		alias := model.ArtifactAlias.ValueString()
		args.ArtifactAlias = &alias
	}

	refs, err := d.client.ReleaseWorkItemsClient.GetReleaseWorkItemsRefs(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading the work items of release %d (project: %s): %+v", releaseID, projectID, err))
		return
	}

	model.WorkItems = flattenReleaseWorkItems(refs)
	model.ID = types.StringValue(fmt.Sprintf("release-work-items-%s-%d", projectID, releaseID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// flattenReleaseWorkItems maps the API references to the nested list; fields the
// service leaves out read as empty strings.
func flattenReleaseWorkItems(refs []releaseapi.ReleaseWorkItemRef) []releaseWorkItemsItem {
	items := make([]releaseWorkItemsItem, 0, len(refs))
	for _, ref := range refs {
		items = append(items, releaseWorkItemsItem{
			ID:       types.StringValue(releaseWorkItemsStringOrEmpty(ref.Id)),
			Title:    types.StringValue(releaseWorkItemsStringOrEmpty(ref.Title)),
			Type:     types.StringValue(releaseWorkItemsStringOrEmpty(ref.Type)),
			State:    types.StringValue(releaseWorkItemsStringOrEmpty(ref.State)),
			Provider: types.StringValue(releaseWorkItemsStringOrEmpty(ref.Provider)),
		})
	}
	return items
}

// releaseWorkItemsStringOrEmpty dereferences an optional API string.
func releaseWorkItemsStringOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
