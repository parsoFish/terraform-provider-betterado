package workitemtracking

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = (*WorkItemQueryFolderDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*WorkItemQueryFolderDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*WorkItemQueryFolderDataSource)(nil)
)

// WorkItemQueryFolderDataSource is the data source for betterado_workitemquery_folder.
type WorkItemQueryFolderDataSource struct {
	client *client.AggregatedClient
}

// NewWorkItemQueryFolderDataSource returns a new framework data source for betterado_workitemquery_folder.
func NewWorkItemQueryFolderDataSource() datasource.DataSource {
	return &WorkItemQueryFolderDataSource{}
}

// workItemQueryFolderDataModel is the tfsdk model of the betterado_workitemquery_folder data source.
type workItemQueryFolderDataModel struct {
	wiqfFolderFields
	ProjectID types.String `tfsdk:"project_id"`
}

func (d *WorkItemQueryFolderDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemquery_folder"
}

func (d *WorkItemQueryFolderDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads a work item query folder from an Azure DevOps project, by id or by path.",
		Attributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project the folder belongs to.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the folder. Exactly one of 'id' and 'path' must be set.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"path": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The full path of the folder, for example 'Shared Queries/Team'. Exactly one of 'id' and 'path' must be set.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace"),
				},
			},
			"name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the folder.",
			},
			"is_public": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the folder is public (visible to every project member).",
			},
			"is_deleted": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the folder is soft-deleted. Always false: deleted folders are not found.",
			},
			"has_children": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the folder contains any query or sub-folder.",
			},
			"children": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The queries and sub-folders directly inside the folder.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "The ID of the child item.",
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the child item.",
						},
						"is_folder": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the child item is a folder.",
						},
					},
				},
			},
			"created_by": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that created the folder.",
			},
			"created_date": schema.StringAttribute{
				Computed:    true,
				Description: "When the folder was created (RFC 3339).",
			},
			"last_modified_by": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that last modified the folder.",
			},
			"last_modified_date": schema.StringAttribute{
				Computed:    true,
				Description: "When the folder was last modified (RFC 3339).",
			},
		},
	}
}

// ConfigValidators requires exactly one of 'id' and 'path'.
func (d *WorkItemQueryFolderDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(
			path.MatchRoot("id"),
			path.MatchRoot("path"),
		),
	}
}

func (d *WorkItemQueryFolderDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *WorkItemQueryFolderDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemquery_folder data source Read: provider client not configured")
		return
	}

	var model workItemQueryFolderDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	ref := model.ID.ValueString()
	if ref == "" {
		ref = model.Path.ValueString()
	}

	q, err := d.client.WorkItemTrackingClient.GetQuery(d.client.Ctx, workitemtracking.GetQueryArgs{
		Project: &projectID,
		Query:   &ref,
		Depth:   converter.Int(1),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading work item query folder", fmt.Sprintf("GetQuery(%s): %v", ref, err))
		return
	}
	if q == nil || q.Id == nil {
		resp.Diagnostics.AddError("Error reading work item query folder", fmt.Sprintf("GetQuery(%s) returned no folder", ref))
		return
	}
	if q.IsFolder != nil && !*q.IsFolder {
		resp.Diagnostics.AddError("Unexpected item type", fmt.Sprintf("item %s is not a folder", ref))
		return
	}

	resp.Diagnostics.Append(wiqfFlattenFolder(ctx, q, &model.wiqfFolderFields, wiqfFlattenOptions{withChildren: true})...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
