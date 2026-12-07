package work

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TeamIterationCapacityDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TeamIterationCapacityDataSource)(nil)
)

// TeamIterationCapacityDataSource is the terraform-plugin-framework implementation
// of the betterado_team_iteration_capacity data source.
type TeamIterationCapacityDataSource struct {
	client *client.AggregatedClient
}

// NewTeamIterationCapacityDataSource returns a new datasource.DataSource for betterado_team_iteration_capacity.
func NewTeamIterationCapacityDataSource() datasource.DataSource {
	return &TeamIterationCapacityDataSource{}
}

func (d *TeamIterationCapacityDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_team_iteration_capacity"
}

func (d *TeamIterationCapacityDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = teamIterationCapacityDataSourceSchema()
}

func (d *TeamIterationCapacityDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

func (d *TeamIterationCapacityDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model teamIterationCapacityModel
	// The data source's `team_members` has the data source's element type, not
	// the resource's: read only the configured keys.
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("project_id"), &model.ProjectID)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("team_id"), &model.TeamID)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("iteration_id"), &model.IterationID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key, err := teamIterationCapacityKeyOf(&model)
	if err != nil {
		resp.Diagnostics.AddError("Error reading team iteration capacity", err.Error())
		return
	}
	got, err := d.client.WorkClient.GetCapacitiesWithIdentityRefAndTotals(ctx, key.getArgs())
	if err != nil {
		if teamIterationCapacityGone(err) {
			resp.Diagnostics.AddError("Team iteration capacity not found",
				fmt.Sprintf("Iteration %s of team %s was not found: %v", model.IterationID.ValueString(), model.TeamID.ValueString(), err))
			return
		}
		resp.Diagnostics.AddError("Error reading team iteration capacity", err.Error())
		return
	}
	if got == nil || got.TeamMembers == nil {
		resp.Diagnostics.AddError("Team iteration capacity not found",
			fmt.Sprintf("The service returned no capacities for iteration %s of team %s.", model.IterationID.ValueString(), model.TeamID.ValueString()))
		return
	}
	resp.Diagnostics.Append(teamIterationCapacityFlatten(ctx, got, &model, true)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Set the attributes one by one: the state's team_members has the data
	// source's element type, which the shared model does not describe.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), model.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), model.ProjectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team_id"), model.TeamID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("iteration_id"), model.IterationID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team_members"), model.TeamMembers)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("total_capacity_per_day"), model.TotalCapacityPerDay)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("total_days_off"), model.TotalDaysOff)...)
}
