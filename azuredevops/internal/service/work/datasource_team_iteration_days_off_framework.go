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
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TeamIterationDaysOffDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TeamIterationDaysOffDataSource)(nil)
)

// TeamIterationDaysOffDataSource implements the betterado_team_iteration_days_off data source.
type TeamIterationDaysOffDataSource struct {
	client *client.AggregatedClient
}

// NewTeamIterationDaysOffDataSource returns a new datasource.DataSource.
func NewTeamIterationDaysOffDataSource() datasource.DataSource {
	return &TeamIterationDaysOffDataSource{}
}

func (d *TeamIterationDaysOffDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_team_iteration_days_off"
}

func (d *TeamIterationDaysOffDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	uuidValidator := []validator.String{stringvalidator.RegexMatches(boardChartUUIDPattern, "must be a valid UUID")}
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the days the whole team is off in one of its iterations.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The id, `<project_id>/<team_id>/<iteration_id>`.",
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
			"iteration_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the iteration.",
				Validators:  uuidValidator,
			},
			"days_off": schema.SetNestedAttribute{
				Computed:    true,
				Description: "The ranges of days off.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"start": schema.StringAttribute{
							Computed:    true,
							Description: "The start of the range, as an RFC 3339 timestamp in UTC.",
						},
						"end": schema.StringAttribute{
							Computed:    true,
							Description: "The end of the range, as an RFC 3339 timestamp in UTC.",
						},
					},
				},
			},
		},
	}
}

func (d *TeamIterationDaysOffDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *TeamIterationDaysOffDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg teamIterationDaysOffModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	iteration, err := teamIterationDaysOffParseIteration(cfg.IterationID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Reading the days off", err.Error())
		return
	}
	got, err := d.client.WorkClient.GetTeamDaysOff(ctx, work.GetTeamDaysOffArgs{
		Project:     converter.String(cfg.ProjectID.ValueString()),
		Team:        converter.String(cfg.TeamID.ValueString()),
		IterationId: &iteration,
	})
	if err != nil {
		resp.Diagnostics.AddError("Reading the days off", err.Error())
		return
	}
	ranges, err := teamIterationDaysOffFromAPI(got)
	if err != nil {
		resp.Diagnostics.AddError("Reading the days off", err.Error())
		return
	}
	set, diags := teamIterationDaysOffToSet(ranges)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg.ID = types.StringValue(teamIterationDaysOffResourceID(cfg.ProjectID.ValueString(), cfg.TeamID.ValueString(), cfg.IterationID.ValueString()))
	cfg.DaysOff = set
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
