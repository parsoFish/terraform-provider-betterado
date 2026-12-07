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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TeamSettingsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TeamSettingsDataSource)(nil)
)

// TeamSettingsDataSource is the terraform-plugin-framework implementation of the
// betterado_team_settings data source.
type TeamSettingsDataSource struct {
	client *client.AggregatedClient
}

// NewTeamSettingsDataSource returns a new datasource.DataSource for betterado_team_settings.
func NewTeamSettingsDataSource() datasource.DataSource {
	return &TeamSettingsDataSource{}
}

func (d *TeamSettingsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_team_settings"
}

func (d *TeamSettingsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	uuidValidator := stringvalidator.RegexMatches(teamSettingsUUIDPattern, "must be a valid UUID")
	resp.Schema = schema.Schema{
		Description: "Reads the settings of one team: its backlog iteration, default iteration, bugs behaviour, working days and backlog levels.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The id, `<project_id>/<team_id>`.",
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
			"backlog_iteration_id": schema.StringAttribute{
				Computed:    true,
				Description: "The UUID of the root iteration node of the team's backlog.",
			},
			"backlog_visibilities": schema.MapAttribute{
				Computed:    true,
				ElementType: types.BoolType,
				Description: "Which backlog levels are visible, keyed by the backlog category reference name.",
			},
			"bugs_behavior": schema.StringAttribute{
				Computed:    true,
				Description: "How bugs appear on the team's backlog: `off`, `asRequirements` or `asTasks`.",
			},
			"default_iteration_id": schema.StringAttribute{
				Computed:    true,
				Description: "The UUID of the iteration new work items get by default.",
			},
			"default_iteration_macro": schema.StringAttribute{
				Computed:    true,
				Description: "The macro that picks the default iteration, for example `@currentIteration`.",
			},
			"working_days": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The days the team works, from `monday` to `sunday`.",
			},
			"backlog_iteration_path": schema.StringAttribute{
				Computed:    true,
				Description: "The path of the backlog iteration (empty for the root).",
			},
			"backlog_iteration_name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the backlog iteration.",
			},
			"default_iteration_path": schema.StringAttribute{
				Computed:    true,
				Description: "The path of the iteration new work items get by default.",
			},
			"default_iteration_name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the iteration new work items get by default.",
			},
		},
	}
}

func (d *TeamSettingsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *TeamSettingsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg teamSettingsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, teamID := cfg.ProjectID.ValueString(), cfg.TeamID.ValueString()

	got, err := d.client.WorkClient.GetTeamSettings(ctx, work.GetTeamSettingsArgs{
		Project: converter.String(projectID),
		Team:    converter.String(teamID),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Team not found", fmt.Sprintf("team %s in project %s does not exist", teamID, projectID))
			return
		}
		resp.Diagnostics.AddError("Reading the team settings", err.Error())
		return
	}
	state, diags := teamSettingsFlatten(ctx, projectID, teamID, got, nil)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
