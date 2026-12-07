package work

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TeamIterationDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TeamIterationDataSource)(nil)
)

// TeamIterationDataSource implements the betterado_team_iteration data source: one
// iteration a team has subscribed to.
type TeamIterationDataSource struct {
	client *client.AggregatedClient
}

// NewTeamIterationDataSource returns a new datasource.DataSource.
func NewTeamIterationDataSource() datasource.DataSource {
	return &TeamIterationDataSource{}
}

func (d *TeamIterationDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_team_iteration"
}

func (d *TeamIterationDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	uuidValidator := stringvalidator.RegexMatches(teamIterationUUIDPattern, "must be a valid UUID")
	resp.Schema = schema.Schema{
		Description: "Reads one iteration of a team: the name, path, dates and time frame the team sees. " +
			"It fails when the team has not added the iteration.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The id, `<project_id>/<team_id>/<iteration_id>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the project that owns the team.",
				Validators:  []validator.String{uuidValidator},
			},
			"team_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the team.",
				Validators:  []validator.String{uuidValidator},
			},
			"iteration_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the iteration (its classification node identifier).",
				Validators:  []validator.String{uuidValidator},
			},
			"name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the iteration.",
			},
			"path": schema.StringAttribute{
				Computed:    true,
				Description: "The path of the iteration.",
			},
			"start_date": schema.StringAttribute{
				Computed:    true,
				Description: "The start of the iteration as an RFC 3339 timestamp in UTC; null when the node has no dates.",
			},
			"finish_date": schema.StringAttribute{
				Computed:    true,
				Description: "The end of the iteration as an RFC 3339 timestamp in UTC; null when the node has no dates.",
			},
			"time_frame": schema.StringAttribute{
				Computed:    true,
				Description: "Where the iteration lies in time: `past`, `current` or `future`.",
			},
		},
	}
}

func (d *TeamIterationDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *TeamIterationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg teamIterationModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, teamID, iterationID := cfg.ProjectID.ValueString(), cfg.TeamID.ValueString(), cfg.IterationID.ValueString()
	iterationUUID, err := teamIterationParseUUID(iterationID)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("iteration_id"), "Invalid iteration_id", err.Error())
		return
	}
	got, err := teamIterationGet(ctx, d.client, projectID, teamID, iterationUUID)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Team iteration not found",
				fmt.Sprintf("team %s of project %s has no iteration %s", teamID, projectID, iterationID))
			return
		}
		resp.Diagnostics.AddError("Reading the team iteration", err.Error())
		return
	}
	state, err := teamIterationFlatten(projectID, teamID, iterationID, got)
	if err != nil {
		resp.Diagnostics.AddError("Reading the team iteration", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
