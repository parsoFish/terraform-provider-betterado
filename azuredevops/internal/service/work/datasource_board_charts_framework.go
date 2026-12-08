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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*BoardChartsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*BoardChartsDataSource)(nil)
)

// BoardChartsDataSource implements the betterado_board_charts data source: the charts a team's
// board offers, such as `cumulativeFlow`.
type BoardChartsDataSource struct {
	client *client.AggregatedClient
}

// NewBoardChartsDataSource returns a new datasource.DataSource.
func NewBoardChartsDataSource() datasource.DataSource {
	return &BoardChartsDataSource{}
}

type boardChartsModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	TeamID    types.String `tfsdk:"team_id"`
	Board     types.String `tfsdk:"board"`
	Charts    types.List   `tfsdk:"charts"`
}

var boardChartsItemAttrTypes = map[string]attr.Type{"name": types.StringType}

func (d *BoardChartsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_board_charts"
}

func (d *BoardChartsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	uuidValidator := []validator.String{validate.UUIDStringCanonical()}
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the charts of a team's board, such as the `cumulativeFlow` chart of the `Stories` board. Use `betterado_board_chart` to read the settings of one of them.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The id, `<project_id>/<team_id>/<board>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the project that owns the team.",
				Validators:  uuidValidator,
			},
			"team_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the team whose board is read.",
				Validators:  uuidValidator,
			},
			"board": schema.StringAttribute{
				Required:    true,
				Description: "The board, by its backlog level name (`Stories`, `Features`, `Epics`) or its id.",
				Validators:  []validator.String{stringvalidator.RegexMatches(boardListsSegmentPattern, "must not be empty or contain a slash")},
			},
			"charts": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The charts of the board, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the chart, for example `cumulativeFlow`.",
						},
					},
				},
			},
		},
	}
}

func (d *BoardChartsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	boardListsConfigure(req, resp, &d.client)
}

func (d *BoardChartsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg boardChartsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, teamID, board := cfg.ProjectID.ValueString(), cfg.TeamID.ValueString(), cfg.Board.ValueString()
	got, err := d.client.WorkClient.GetBoardCharts(ctx, adowork.GetBoardChartsArgs{
		Project: converter.String(projectID),
		Team:    converter.String(teamID),
		Board:   converter.String(board),
	})
	if err != nil {
		resp.Diagnostics.AddError("Listing the charts of the board", err.Error())
		return
	}
	charts, diags := boardChartsList(got)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg.ID = types.StringValue(projectID + "/" + teamID + "/" + board)
	cfg.Charts = charts
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

// boardChartsList builds the charts list of the state.
func boardChartsList(got *[]adowork.BoardChartReference) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: boardChartsItemAttrTypes}
	elems := []attr.Value{}
	if got != nil {
		for _, c := range *got {
			obj, diags := types.ObjectValue(boardChartsItemAttrTypes, map[string]attr.Value{"name": boardListsStringOrNull(c.Name)})
			if diags.HasError() {
				return types.ListNull(elemType), diags
			}
			elems = append(elems, obj)
		}
	}
	return types.ListValue(elemType, elems)
}
