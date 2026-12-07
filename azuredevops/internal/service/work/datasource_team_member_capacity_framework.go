package work

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TeamMemberCapacityDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TeamMemberCapacityDataSource)(nil)
)

// TeamMemberCapacityDataSource is the terraform-plugin-framework implementation
// of the betterado_team_member_capacity data source.
type TeamMemberCapacityDataSource struct {
	client *client.AggregatedClient
}

// NewTeamMemberCapacityDataSource returns a new datasource.DataSource.
func NewTeamMemberCapacityDataSource() datasource.DataSource {
	return &TeamMemberCapacityDataSource{}
}

func (d *TeamMemberCapacityDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_team_member_capacity"
}

func (d *TeamMemberCapacityDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = teamMemberCapacityDataSourceSchema()
}

func (d *TeamMemberCapacityDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *TeamMemberCapacityDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model teamMemberCapacityModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key, err := teamMemberCapacityKeyOf(&model)
	if err != nil {
		resp.Diagnostics.AddError("Error reading team member capacity", err.Error())
		return
	}
	got, err := d.client.WorkClient.GetCapacityWithIdentityRef(ctx, key.getArgs())
	if err != nil {
		if teamMemberCapacityNotSet(err) {
			resp.Diagnostics.AddError("Team member capacity not found",
				fmt.Sprintf("Member %s has no capacity set in iteration %s of team %s: %v",
					model.TeamMemberID.ValueString(), model.IterationID.ValueString(), model.TeamID.ValueString(), err))
			return
		}
		resp.Diagnostics.AddError("Error reading team member capacity", err.Error())
		return
	}
	if got == nil || got.TeamMember == nil || got.TeamMember.Id == nil {
		resp.Diagnostics.AddError("Team member capacity not found",
			fmt.Sprintf("The service returned no capacity for member %s in iteration %s of team %s.",
				model.TeamMemberID.ValueString(), model.IterationID.ValueString(), model.TeamID.ValueString()))
		return
	}
	resp.Diagnostics.Append(teamMemberCapacityFlatten(ctx, got, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
