package release

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var _ datasource.DataSourceWithConfigure = &releaseFoldersDataSource{}

// releaseFoldersDataSource is the terraform-plugin-framework data source for
// betterado_release_folders: the list of release folders of a project.
type releaseFoldersDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseFoldersDataSource returns a new framework data source for betterado_release_folders.
func NewReleaseFoldersDataSource() datasource.DataSource {
	return &releaseFoldersDataSource{}
}

// releaseFoldersListItem is one element of the folders list.
type releaseFoldersListItem struct {
	Path            types.String `tfsdk:"path"`
	Description     types.String `tfsdk:"description"`
	CreatedBy       types.String `tfsdk:"created_by"`
	CreatedOn       types.String `tfsdk:"created_on"`
	LastChangedBy   types.String `tfsdk:"last_changed_by"`
	LastChangedDate types.String `tfsdk:"last_changed_date"`
}

// releaseFoldersDataModel is the tfsdk model for the data source.
type releaseFoldersDataModel struct {
	ID         types.String             `tfsdk:"id"`
	ProjectID  types.String             `tfsdk:"project_id"`
	Path       types.String             `tfsdk:"path"`
	QueryOrder types.String             `tfsdk:"query_order"`
	Folders    []releaseFoldersListItem `tfsdk:"folders"`
}

func (d *releaseFoldersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_folders"
}

func (d *releaseFoldersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the release folders of an Azure DevOps project, in a chosen order, or reads the folder at one path.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "A stable ID for this data source.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project the release folders belong to.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"path": schema.StringAttribute{
				Optional:    true,
				Description: "Restricts the listing to the folder at this path, for example `\\Team`; the service does not list the folders below it. Omit it to list every folder of the project.",
			},
			"query_order": schema.StringAttribute{
				Optional:    true,
				Description: "The order of the returned folders by folder path: `none` (the service's default), `ascending` or `descending`.",
				Validators: []validator.String{
					stringvalidator.OneOf(
						string(releaseapi.FolderPathQueryOrderValues.None),
						string(releaseapi.FolderPathQueryOrderValues.Ascending),
						string(releaseapi.FolderPathQueryOrderValues.Descending),
					),
				},
			},
			"folders": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The release folders, in the requested order.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"path": schema.StringAttribute{
							Computed:    true,
							Description: "The path of the folder.",
						},
						"description": schema.StringAttribute{
							Computed:    true,
							Description: "The description of the folder.",
						},
						"created_by": schema.StringAttribute{
							Computed:    true,
							Description: "The display name of the identity that created the folder.",
						},
						"created_on": schema.StringAttribute{
							Computed:    true,
							Description: "When the folder was created, in RFC3339 format.",
						},
						"last_changed_by": schema.StringAttribute{
							Computed:    true,
							Description: "The display name of the identity that last changed the folder.",
						},
						"last_changed_date": schema.StringAttribute{
							Computed:    true,
							Description: "When the folder was last changed, in RFC3339 format.",
						},
					},
				},
			},
		},
	}
}

func (d *releaseFoldersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *releaseFoldersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_folders data source Read: provider client not configured")
		return
	}

	var model releaseFoldersDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	args := releaseapi.GetFoldersArgs{Project: &projectID}
	if !model.Path.IsNull() && model.Path.ValueString() != "" {
		path := model.Path.ValueString()
		args.Path = &path
	}
	if !model.QueryOrder.IsNull() && model.QueryOrder.ValueString() != "" {
		order := releaseapi.FolderPathQueryOrder(model.QueryOrder.ValueString())
		args.QueryOrder = &order
	}

	folders, err := d.client.ReleaseClient.GetFolders(d.client.Ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("listing release folders (project: %s, path: %q): %s", projectID, model.Path.ValueString(), err))
		return
	}

	model.Folders = releaseFoldersFlatten(folders)
	model.ID = types.StringValue(fmt.Sprintf("release-folders-%s-%s-%s", projectID, model.Path.ValueString(), model.QueryOrder.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// releaseFoldersFlatten maps the API folders to the list element model. Empty values are
// empty strings, never null, so a re-read of an unchanged folder produces no diff.
func releaseFoldersFlatten(folders *[]releaseapi.Folder) []releaseFoldersListItem {
	items := make([]releaseFoldersListItem, 0)
	if folders == nil {
		return items
	}
	for _, folder := range *folders {
		item := releaseFoldersListItem{
			Path:            types.StringValue(""),
			Description:     types.StringValue(""),
			CreatedBy:       types.StringValue(""),
			CreatedOn:       types.StringValue(""),
			LastChangedBy:   types.StringValue(""),
			LastChangedDate: types.StringValue(""),
		}
		if folder.Path != nil {
			item.Path = types.StringValue(*folder.Path)
		}
		if folder.Description != nil {
			item.Description = types.StringValue(*folder.Description)
		}
		if folder.CreatedBy != nil && folder.CreatedBy.DisplayName != nil {
			item.CreatedBy = types.StringValue(*folder.CreatedBy.DisplayName)
		}
		if folder.CreatedOn != nil {
			item.CreatedOn = types.StringValue(folder.CreatedOn.Time.Format(time.RFC3339))
		}
		if folder.LastChangedBy != nil && folder.LastChangedBy.DisplayName != nil {
			item.LastChangedBy = types.StringValue(*folder.LastChangedBy.DisplayName)
		}
		if folder.LastChangedDate != nil {
			item.LastChangedDate = types.StringValue(folder.LastChangedDate.Time.Format(time.RFC3339))
		}
		items = append(items, item)
	}
	return items
}
