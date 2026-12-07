package work

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TeamFieldValuesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TeamFieldValuesDataSource)(nil)
)

// TeamFieldValuesDataSource implements the betterado_team_field_values data source:
// the area paths one team owns.
type TeamFieldValuesDataSource struct {
	client *client.AggregatedClient
}

// NewTeamFieldValuesDataSource returns a new datasource.DataSource.
func NewTeamFieldValuesDataSource() datasource.DataSource {
	return &TeamFieldValuesDataSource{}
}

func (d *TeamFieldValuesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_team_field_values"
}

func (d *TeamFieldValuesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	uuidValidator := stringvalidator.RegexMatches(teamFieldValuesUUIDPattern, "must be a valid UUID")
	resp.Schema = schema.Schema{
		Description: "Reads the area paths a team owns: the default one and the list, with whether the areas below " +
			"each belong to the team as well. A team created through the API has none.",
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
			"default_value": schema.StringAttribute{
				Computed:    true,
				Description: "The default area path of the team; null when the team has none.",
			},
			"values": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The area paths the team owns, in the order the service lists them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"value": schema.StringAttribute{
							Computed:    true,
							Description: "The area path.",
						},
						"include_children": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the areas below this area path belong to the team as well.",
						},
					},
				},
			},
			"field_reference_name": schema.StringAttribute{
				Computed:    true,
				Description: "The reference name of the work item field the area paths are values of: `System.AreaPath`.",
			},
		},
	}
}

func (d *TeamFieldValuesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *TeamFieldValuesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg teamFieldValuesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, teamID := cfg.ProjectID.ValueString(), cfg.TeamID.ValueString()
	got, err := teamFieldValuesGet(ctx, d.client, projectID, teamID)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Team not found",
				fmt.Sprintf("project %s has no team %s", projectID, teamID))
			return
		}
		resp.Diagnostics.AddError("Reading the area paths of the team", err.Error())
		return
	}
	state, diags := teamFieldValuesFlattenDataSource(projectID, teamID, got)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
