package build

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &BuildFoldersDataSource{}
	_ datasource.DataSourceWithConfigure = &BuildFoldersDataSource{}
)

// BuildFoldersDataSource is the framework data source for betterado_build_folders. It lists the
// build folders of a project under a path prefix (GetFolders).
type BuildFoldersDataSource struct {
	client *client.AggregatedClient
}

// NewBuildFoldersDataSource returns a new framework datasource.DataSource for betterado_build_folders.
func NewBuildFoldersDataSource() datasource.DataSource {
	return &BuildFoldersDataSource{}
}

type buildFoldersModel struct {
	ID         types.String            `tfsdk:"id"`
	ProjectID  types.String            `tfsdk:"project_id"`
	Path       types.String            `tfsdk:"path"`
	QueryOrder types.String            `tfsdk:"query_order"`
	Folders    []buildFoldersFolderRow `tfsdk:"folders"`
}

type buildFoldersFolderRow struct {
	Path                     types.String `tfsdk:"path"`
	Description              types.String `tfsdk:"description"`
	CreatedOn                types.String `tfsdk:"created_on"`
	CreatedByID              types.String `tfsdk:"created_by_id"`
	CreatedByDisplayName     types.String `tfsdk:"created_by_display_name"`
	LastChangedDate          types.String `tfsdk:"last_changed_date"`
	LastChangedByID          types.String `tfsdk:"last_changed_by_id"`
	LastChangedByDisplayName types.String `tfsdk:"last_changed_by_display_name"`
}

func (d *BuildFoldersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_folders"
}

func (d *BuildFoldersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the build folders of a project under a path. Without `path` every folder of the project is returned.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>`, or `<project_id>/<path>` when `path` is set.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"path": schema.StringAttribute{
				Optional:    true,
				Description: `The path to start with, for example "\\MyFolder" (a backslash is written twice in HCL). The folder at this path and the folders below it are returned. Without it every folder of the project is returned.`,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"query_order": schema.StringAttribute{
				Optional:    true,
				Description: "The order of the folders: `none`, `folderAscending` or `folderDescending`. Without it the service's own order applies.",
				Validators: []validator.String{stringvalidator.OneOf(
					string(build.FolderQueryOrderValues.None),
					string(build.FolderQueryOrderValues.FolderAscending),
					string(build.FolderQueryOrderValues.FolderDescending),
				)},
			},
			"folders": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The folders found, empty when none match.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"path":                         schema.StringAttribute{Computed: true, Description: "The full path of the folder."},
						"description":                  schema.StringAttribute{Computed: true, Description: "The description of the folder."},
						"created_on":                   schema.StringAttribute{Computed: true, Description: "When the folder was created (RFC 3339)."},
						"created_by_id":                schema.StringAttribute{Computed: true, Description: "The ID of the identity that created the folder."},
						"created_by_display_name":      schema.StringAttribute{Computed: true, Description: "The display name of the identity that created the folder."},
						"last_changed_date":            schema.StringAttribute{Computed: true, Description: "When the folder was last changed (RFC 3339)."},
						"last_changed_by_id":           schema.StringAttribute{Computed: true, Description: "The ID of the identity that last changed the folder."},
						"last_changed_by_display_name": schema.StringAttribute{Computed: true, Description: "The display name of the identity that last changed the folder."},
					},
				},
			},
		},
	}
}

func (d *BuildFoldersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := build05Client(req.ProviderData, "betterado_build_folders")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *BuildFoldersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_folders Read: provider client not configured")
		return
	}
	var model buildFoldersModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	args := build.GetFoldersArgs{Project: converter.String(project)}
	id := project
	if p := model.Path.ValueString(); p != "" {
		args.Path = converter.String(p)
		id = fmt.Sprintf("%s/%s", project, p)
	}
	if order := model.QueryOrder.ValueString(); order != "" {
		o := build.FolderQueryOrder(order)
		args.QueryOrder = &o
	}
	list, err := d.client.BuildClient.GetFolders(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading build folders", err.Error())
		return
	}

	rows := []buildFoldersFolderRow{}
	if list != nil {
		for _, f := range *list {
			rows = append(rows, buildFoldersFolderRow{
				Path:                     types.StringPointerValue(f.Path),
				Description:              types.StringPointerValue(f.Description),
				CreatedOn:                build05Time(f.CreatedOn),
				CreatedByID:              build05IdentityID(f.CreatedBy),
				CreatedByDisplayName:     build05IdentityName(f.CreatedBy),
				LastChangedDate:          build05Time(f.LastChangedDate),
				LastChangedByID:          build05IdentityID(f.LastChangedBy),
				LastChangedByDisplayName: build05IdentityName(f.LastChangedBy),
			})
		}
	}
	model.ID = types.StringValue(id)
	model.Folders = rows
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
