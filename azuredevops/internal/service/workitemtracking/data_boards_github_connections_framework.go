package workitemtracking

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*BoardsGithubConnectionsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*BoardsGithubConnectionsDataSource)(nil)
)

// BoardsGithubConnectionsDataSource is the framework implementation of the betterado_boards_github_connections data source.
type BoardsGithubConnectionsDataSource struct {
	client *client.AggregatedClient
}

// NewBoardsGithubConnectionsDataSource returns a new datasource.DataSource for betterado_boards_github_connections.
func NewBoardsGithubConnectionsDataSource() datasource.DataSource {
	return &BoardsGithubConnectionsDataSource{}
}

// boardsGithubConnectionsModel is the model of the betterado_boards_github_connections data source.
type boardsGithubConnectionsModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	Connections types.List   `tfsdk:"connections"`
}

// boardsGithubConnectionAttrTypes is the attribute type map of one element of `connections`.
var boardsGithubConnectionAttrTypes = map[string]attr.Type{
	"id":                      types.StringType,
	"name":                    types.StringType,
	"authorization_type":      types.StringType,
	"is_connection_valid":     types.BoolType,
	"created_by_id":           types.StringType,
	"created_by_display_name": types.StringType,
}

func (d *BoardsGithubConnectionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_boards_github_connections"
}

func (d *BoardsGithubConnectionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the Azure Boards GitHub connections of a project. A connection is made in Azure DevOps (project settings, GitHub connections) and cannot be created through the API; a project without one has an empty list.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the data source: the project ID.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
				Validators:  []validator.String{stringvalidator.RegexMatches(witMiscUUIDRegexp, witMiscUUIDMessage)},
			},
			"connections": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The GitHub connections of the project.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                      schema.StringAttribute{Computed: true, Description: "The ID of the connection."},
						"name":                    schema.StringAttribute{Computed: true, Description: "The name of the connection (the GitHub organization or user)."},
						"authorization_type":      schema.StringAttribute{Computed: true, Description: "How the connection is authorized, for example `PAT` or `OAuth`."},
						"is_connection_valid":     schema.BoolAttribute{Computed: true, Description: "Whether the connection is currently valid."},
						"created_by_id":           schema.StringAttribute{Computed: true, Description: "The ID of the identity that made the connection."},
						"created_by_display_name": schema.StringAttribute{Computed: true, Description: "The display name of the identity that made the connection."},
					},
				},
			},
		},
	}
}

func (d *BoardsGithubConnectionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := witMiscClientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *BoardsGithubConnectionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_boards_github_connections data source Read: provider client not configured")
		return
	}
	var model boardsGithubConnectionsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := model.ProjectID.ValueString()
	connections, err := d.client.WorkItemTrackingClient.GetGithubConnections(ctx, workitemtracking.GetGithubConnectionsArgs{Project: &project})
	if err != nil {
		resp.Diagnostics.AddError("Error reading Boards GitHub connections", fmt.Sprintf("GetGithubConnections(%s): %v", project, err))
		return
	}

	items := []attr.Value{}
	if connections != nil {
		for _, c := range *connections {
			id := types.StringNull()
			if c.Id != nil {
				id = types.StringValue(c.Id.String())
			}
			createdByID, createdByName := types.StringNull(), types.StringNull()
			if c.CreatedBy != nil {
				createdByID = types.StringPointerValue(c.CreatedBy.Id)
				createdByName = types.StringPointerValue(c.CreatedBy.DisplayName)
			}
			obj, diags := types.ObjectValue(boardsGithubConnectionAttrTypes, map[string]attr.Value{
				"id":                      id,
				"name":                    types.StringPointerValue(c.Name),
				"authorization_type":      types.StringPointerValue(c.AuthorizationType),
				"is_connection_valid":     types.BoolPointerValue(c.IsConnectionValid),
				"created_by_id":           createdByID,
				"created_by_display_name": createdByName,
			})
			resp.Diagnostics.Append(diags...)
			items = append(items, obj)
		}
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: boardsGithubConnectionAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(project)
	model.Connections = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
