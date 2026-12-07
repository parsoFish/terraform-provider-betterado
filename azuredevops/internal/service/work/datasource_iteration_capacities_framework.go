package work

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*IterationCapacitiesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*IterationCapacitiesDataSource)(nil)
)

// IterationCapacitiesDataSource implements the betterado_iteration_capacities data source:
// the capacity of one iteration rolled up over every team that uses it.
type IterationCapacitiesDataSource struct {
	client *client.AggregatedClient
}

// NewIterationCapacitiesDataSource returns a new datasource.DataSource.
func NewIterationCapacitiesDataSource() datasource.DataSource {
	return &IterationCapacitiesDataSource{}
}

func (d *IterationCapacitiesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_iteration_capacities"
}

func (d *IterationCapacitiesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	uuidValidator := stringvalidator.RegexMatches(iterationCapacitiesUUIDPattern, "must be a valid UUID")
	resp.Schema = schema.Schema{
		Description: "Reads the capacity of one iteration rolled up across every team that uses it: " +
			"the total capacity and days off of the iteration, and each team's share. " +
			"An iteration no team uses reads as zero totals and no teams.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The id, `<project_id>/<iteration_id>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the project that owns the iteration.",
				Validators:  []validator.String{uuidValidator},
			},
			"iteration_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the iteration (its classification node identifier).",
				Validators:  []validator.String{uuidValidator},
			},
			"total_iteration_capacity_per_day": schema.Float64Attribute{
				Computed:    true,
				Description: "The capacity per day of the iteration, summed over all teams.",
			},
			"total_iteration_days_off": schema.Int64Attribute{
				Computed:    true,
				Description: "The days off in the iteration, summed over all teams.",
			},
			"teams": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The capacity totals of each team that uses the iteration, ordered by team id.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"team_id": schema.StringAttribute{
							Computed:    true,
							Description: "The UUID of the team.",
						},
						"team_capacity_per_day": schema.Float64Attribute{
							Computed:    true,
							Description: "The capacity per day of the team in the iteration.",
						},
						"team_total_days_off": schema.Int64Attribute{
							Computed:    true,
							Description: "The days off of the team in the iteration.",
						},
					},
				},
			},
		},
	}
}

func (d *IterationCapacitiesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *IterationCapacitiesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg iterationCapacitiesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, iterationID := cfg.ProjectID.ValueString(), cfg.IterationID.ValueString()
	iterationUUID, err := iterationCapacitiesParseUUID(iterationID)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("iteration_id"), "Invalid iteration_id", err.Error())
		return
	}
	got, err := d.client.WorkClient.GetTotalIterationCapacities(ctx, adowork.GetTotalIterationCapacitiesArgs{
		Project:     converter.String(projectID),
		IterationId: &iterationUUID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Project not found",
				fmt.Sprintf("project %s or iteration %s does not exist", projectID, iterationID))
			return
		}
		resp.Diagnostics.AddError("Reading the iteration capacities", err.Error())
		return
	}
	state, err := iterationCapacitiesFlatten(projectID, iterationID, got)
	if err != nil {
		resp.Diagnostics.AddError("Reading the iteration capacities", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
