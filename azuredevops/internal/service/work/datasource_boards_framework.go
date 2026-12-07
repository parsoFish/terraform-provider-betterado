package work

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*BoardsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*BoardsDataSource)(nil)
)

// BoardsDataSource implements the betterado_boards data source: the Kanban boards of a team, one
// per backlog level (Stories, Features, Epics).
type BoardsDataSource struct {
	client *client.AggregatedClient
}

// NewBoardsDataSource returns a new datasource.DataSource.
func NewBoardsDataSource() datasource.DataSource {
	return &BoardsDataSource{}
}

type boardsModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	TeamID    types.String `tfsdk:"team_id"`
	Boards    types.List   `tfsdk:"boards"`
}

var boardsItemAttrTypes = map[string]attr.Type{
	"id":   types.StringType,
	"name": types.StringType,
}

func (d *BoardsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_boards"
}

func (d *BoardsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	uuidValidator := []validator.String{stringvalidator.RegexMatches(boardListsUUIDPattern, "must be a valid UUID")}
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the Kanban boards of a team: one board per backlog level, such as Stories, Features and Epics. Use `betterado_board` to read one of them in full.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The id, `<project_id>/<team_id>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the project that owns the team.",
				Validators:  uuidValidator,
			},
			"team_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the team.",
				Validators:  uuidValidator,
			},
			"boards": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The boards of the team, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "The UUID of the board.",
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the board: the name of its backlog level.",
						},
					},
				},
			},
		},
	}
}

func (d *BoardsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	boardListsConfigure(req, resp, &d.client)
}

func (d *BoardsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg boardsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, teamID := cfg.ProjectID.ValueString(), cfg.TeamID.ValueString()
	got, err := d.client.WorkClient.GetBoards(ctx, adowork.GetBoardsArgs{
		Project: converter.String(projectID),
		Team:    converter.String(teamID),
	})
	if err != nil {
		resp.Diagnostics.AddError("Listing the boards of the team", err.Error())
		return
	}
	boards, diags := boardsList(got)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg.ID = types.StringValue(projectID + "/" + teamID)
	cfg.Boards = boards
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

// boardsList builds the boards list of the state.
func boardsList(got *[]adowork.BoardReference) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: boardsItemAttrTypes}
	elems := []attr.Value{}
	if got != nil {
		for _, b := range *got {
			id := types.StringNull()
			if b.Id != nil {
				id = types.StringValue(b.Id.String())
			}
			obj, diags := types.ObjectValue(boardsItemAttrTypes, map[string]attr.Value{
				"id":   id,
				"name": boardListsStringOrNull(b.Name),
			})
			if diags.HasError() {
				return types.ListNull(elemType), diags
			}
			elems = append(elems, obj)
		}
	}
	return types.ListValue(elemType, elems)
}
