package work

import (
	"context"
	"time"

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

// teamIterationsTimeframeCurrent is the only time frame the service accepts as a filter.
const teamIterationsTimeframeCurrent = "current"

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TeamIterationsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TeamIterationsDataSource)(nil)
)

// TeamIterationsDataSource implements the betterado_team_iterations data source: the iterations a
// team has subscribed to, optionally only the current one.
type TeamIterationsDataSource struct {
	client *client.AggregatedClient
}

// NewTeamIterationsDataSource returns a new datasource.DataSource.
func NewTeamIterationsDataSource() datasource.DataSource {
	return &TeamIterationsDataSource{}
}

type teamIterationsModel struct {
	ID         types.String `tfsdk:"id"`
	ProjectID  types.String `tfsdk:"project_id"`
	TeamID     types.String `tfsdk:"team_id"`
	Timeframe  types.String `tfsdk:"timeframe"`
	Iterations types.List   `tfsdk:"iterations"`
}

var teamIterationsItemAttrTypes = map[string]attr.Type{
	"id":          types.StringType,
	"name":        types.StringType,
	"path":        types.StringType,
	"start_date":  types.StringType,
	"finish_date": types.StringType,
	"time_frame":  types.StringType,
}

func (d *TeamIterationsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_team_iterations"
}

func (d *TeamIterationsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	uuidValidator := []validator.String{validate.UUIDStringCanonical()}
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the iterations a team has subscribed to, with the dates and time frame the team sees. Use `betterado_team_iteration` to read one of them.",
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
			"timeframe": schema.StringAttribute{
				Optional:    true,
				Description: "Lists only the iterations in this time frame. The service accepts `current` and nothing else. Leave it out to list every iteration of the team.",
				Validators:  []validator.String{stringvalidator.OneOfCaseInsensitive(teamIterationsTimeframeCurrent)},
			},
			"iterations": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The iterations, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "The UUID of the iteration (its classification node identifier).",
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
							Description: "The start of the iteration as an RFC 3339 timestamp in UTC; null when the iteration has no dates.",
						},
						"finish_date": schema.StringAttribute{
							Computed:    true,
							Description: "The end of the iteration as an RFC 3339 timestamp in UTC; null when the iteration has no dates.",
						},
						"time_frame": schema.StringAttribute{
							Computed:    true,
							Description: "Where the iteration lies in time: `past`, `current` or `future`.",
						},
					},
				},
			},
		},
	}
}

func (d *TeamIterationsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	boardListsConfigure(req, resp, &d.client)
}

func (d *TeamIterationsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg teamIterationsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, teamID := cfg.ProjectID.ValueString(), cfg.TeamID.ValueString()
	args := adowork.GetTeamIterationsArgs{
		Project: converter.String(projectID),
		Team:    converter.String(teamID),
	}
	if !cfg.Timeframe.IsNull() && !cfg.Timeframe.IsUnknown() {
		args.Timeframe = converter.String(cfg.Timeframe.ValueString())
	}
	got, err := d.client.WorkClient.GetTeamIterations(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Listing the iterations of the team", err.Error())
		return
	}
	iterations, diags := teamIterationsList(got)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg.ID = types.StringValue(projectID + "/" + teamID)
	cfg.Iterations = iterations
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

// teamIterationsDate renders a date the service returned as an RFC 3339 timestamp in UTC, or null
// when the iteration has none.
func teamIterationsDate(value *time.Time) types.String {
	if value == nil || value.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(value.UTC().Format(time.RFC3339))
}

// teamIterationsList builds the iterations list of the state.
func teamIterationsList(got *[]adowork.TeamSettingsIteration) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: teamIterationsItemAttrTypes}
	elems := []attr.Value{}
	if got != nil {
		for _, it := range *got {
			id := types.StringNull()
			if it.Id != nil {
				id = types.StringValue(it.Id.String())
			}
			start, finish, frame := types.StringNull(), types.StringNull(), types.StringNull()
			if attrs := it.Attributes; attrs != nil {
				if attrs.StartDate != nil {
					start = teamIterationsDate(&attrs.StartDate.Time)
				}
				if attrs.FinishDate != nil {
					finish = teamIterationsDate(&attrs.FinishDate.Time)
				}
				if attrs.TimeFrame != nil {
					frame = types.StringValue(string(*attrs.TimeFrame))
				}
			}
			obj, diags := types.ObjectValue(teamIterationsItemAttrTypes, map[string]attr.Value{
				"id":          id,
				"name":        boardListsStringOrNull(it.Name),
				"path":        boardListsStringOrNull(it.Path),
				"start_date":  start,
				"finish_date": finish,
				"time_frame":  frame,
			})
			if diags.HasError() {
				return types.ListNull(elemType), diags
			}
			elems = append(elems, obj)
		}
	}
	return types.ListValue(elemType, elems)
}
