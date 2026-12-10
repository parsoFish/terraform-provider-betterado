package build

// datasource_build_folder_framework.go — terraform-plugin-framework implementation of
// data.betterado_build_folder: reads one build (pipeline) folder of a project by path.
//
// No build tag on this production file — only _test.go files carry //go:build.

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &BuildFolderDataSource{}
	_ datasource.DataSourceWithConfigure = &BuildFolderDataSource{}
)

// BuildFolderDataSource is the framework data source for data.betterado_build_folder.
type BuildFolderDataSource struct {
	client *client.AggregatedClient
}

// NewBuildFolderDataSource returns a new framework datasource.DataSource for data.betterado_build_folder.
func NewBuildFolderDataSource() datasource.DataSource {
	return &BuildFolderDataSource{}
}

type buildFolderDataSourceModel struct {
	ID              types.String `tfsdk:"id"`
	ProjectID       types.String `tfsdk:"project_id"`
	Path            types.String `tfsdk:"path"`
	Description     types.String `tfsdk:"description"`
	CreatedBy       types.Object `tfsdk:"created_by"`
	CreatedOn       types.String `tfsdk:"created_on"`
	LastChangedBy   types.Object `tfsdk:"last_changed_by"`
	LastChangedDate types.String `tfsdk:"last_changed_date"`
}

func (d *BuildFolderDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_folder"
}

func (d *BuildFolderDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads a build (pipeline) folder of an Azure DevOps project by path.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the build folder: `<project_id>/<path>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project the build folder belongs to.",
			},
			"path": schema.StringAttribute{
				Required:    true,
				Description: "The folder path within the build definitions tree (e.g. `\\MyFolder`).",
				Validators:  []validator.String{bdFwPathValidator{}},
			},
			"description": schema.StringAttribute{
				Computed:    true,
				Description: "The description of the build folder.",
			},
			"created_by": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The identity that created the folder.",
				Attributes:  buildFolderDataSourceIdentityAttributes(),
			},
			"created_on": schema.StringAttribute{
				Computed:    true,
				Description: "The time the folder was created (RFC 3339, UTC).",
			},
			"last_changed_by": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The identity that last changed the folder.",
				Attributes:  buildFolderDataSourceIdentityAttributes(),
			},
			"last_changed_date": schema.StringAttribute{
				Computed:    true,
				Description: "The time the folder was last changed (RFC 3339, UTC).",
			},
		},
	}
}

func (d *BuildFolderDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("data.betterado_build_folder: expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	d.client = c
}

func (d *BuildFolderDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "data.betterado_build_folder Read: provider client not configured")
		return
	}

	var model buildFolderDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	path := model.Path.ValueString()

	folder, err := buildFolderGet(ctx, d.client, projectID, path)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading build folder (path: %s): %s", path, err))
		return
	}
	if folder == nil {
		resp.Diagnostics.AddError("Build folder not found",
			fmt.Sprintf("project %s has no build folder at path %q", projectID, path))
		return
	}

	audit, diags := buildFolderAuditOf(folder)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	description := ""
	if folder.Description != nil {
		description = *folder.Description
	}
	out := buildFolderDataSourceModel{
		ID:              types.StringValue(buildFolderID(projectID, path)),
		ProjectID:       types.StringValue(projectID),
		Path:            model.Path,
		Description:     types.StringValue(description),
		CreatedBy:       audit.CreatedBy,
		CreatedOn:       audit.CreatedOn,
		LastChangedBy:   audit.LastChangedBy,
		LastChangedDate: audit.LastChangedDate,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &out)...)
}
