package work

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*BoardChartDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*BoardChartDataSource)(nil)
)

// BoardChartDataSource implements the betterado_board_chart data source.
type BoardChartDataSource struct {
	client *client.AggregatedClient
}

// NewBoardChartDataSource returns a new datasource.DataSource.
func NewBoardChartDataSource() datasource.DataSource {
	return &BoardChartDataSource{}
}

func (d *BoardChartDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_board_chart"
}

func (d *BoardChartDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	uuidValidator := []validator.String{validate.UUIDStringCanonical()}
	segmentValidator := []validator.String{stringvalidator.RegexMatches(boardChartSegmentPattern, "must not be empty or contain a slash")}
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the settings of one chart of a team's board, such as the `cumulativeFlow` chart of the `Stories` board.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The id, `<project_id>/<team_id>/<board>/<name>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the project that owns the team.",
				Validators:  uuidValidator,
			},
			"team_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the team whose board holds the chart.",
				Validators:  uuidValidator,
			},
			"board": schema.StringAttribute{
				Required:    true,
				Description: "The board, by its backlog level name (`Stories`, `Features`, `Epics`) or its id.",
				Validators:  segmentValidator,
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the chart, for example `cumulativeFlow`.",
				Validators:  segmentValidator,
			},
			"start_date": schema.StringAttribute{
				Computed:    true,
				Description: "The date the chart starts from, as an RFC 3339 timestamp in UTC. Null when the chart uses the service's default window.",
			},
			"hide_incoming_column": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the chart leaves out the first (incoming) column of the board.",
			},
			"hide_outgoing_column": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the chart leaves out the last (outgoing) column of the board.",
			},
		},
	}
}

func (d *BoardChartDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = agg
}

func (d *BoardChartDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg boardChartModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	chart, err := d.client.WorkClient.GetBoardChart(ctx, work.GetBoardChartArgs{
		Project: converter.String(cfg.ProjectID.ValueString()),
		Team:    converter.String(cfg.TeamID.ValueString()),
		Board:   converter.String(cfg.Board.ValueString()),
		Name:    converter.String(cfg.Name.ValueString()),
	})
	if err != nil {
		resp.Diagnostics.AddError("Reading the board chart", err.Error())
		return
	}
	settings, err := boardChartSettingsFromAPI(chart)
	if err != nil {
		resp.Diagnostics.AddError("Reading the board chart", err.Error())
		return
	}
	cfg.ID = types.StringValue(boardChartResourceID(cfg.ProjectID.ValueString(), cfg.TeamID.ValueString(), cfg.Board.ValueString(), cfg.Name.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, boardChartApplySettings(cfg, settings))...)
}
