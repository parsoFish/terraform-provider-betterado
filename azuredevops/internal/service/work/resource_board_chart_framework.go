package work

import (
	"context"
	"fmt"
	"log"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*BoardChartResource)(nil)
	_ resource.ResourceWithConfigure   = (*BoardChartResource)(nil)
	_ resource.ResourceWithImportState = (*BoardChartResource)(nil)
)

// BoardChartResource is the terraform-plugin-framework implementation of
// betterado_board_chart: the settings of one chart (cumulative flow) of one
// team's board.
type BoardChartResource struct {
	client *client.AggregatedClient
	settle boardChartSettleConfig
}

// NewBoardChartResource returns a new resource.Resource for betterado_board_chart.
func NewBoardChartResource() resource.Resource {
	return &BoardChartResource{settle: boardChartDefaultSettle}
}

func (r *BoardChartResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_board_chart"
}

func (r *BoardChartResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	uuidValidator := validate.UUIDStringCanonical()
	segmentValidator := stringvalidator.RegexMatches(boardChartSegmentPattern, "must not be empty or contain a slash")
	resp.Schema = schema.Schema{
		Description: "Manages the settings of one chart of a team's board, such as the `cumulativeFlow` chart of the `Stories` board. " +
			"Every board has its charts from the day the team is created, so creating the resource adopts the chart: it records " +
			"the settings the chart has and sets what the configuration names. Destroying the resource puts the recorded settings back " +
			"(a resource that was imported has no record and leaves the chart as it is).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The resource id, `<project_id>/<team_id>/<board>/<name>`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the project that owns the team.",
				Validators:    []validator.String{uuidValidator},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"team_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the team whose board holds the chart.",
				Validators:    []validator.String{uuidValidator},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"board": schema.StringAttribute{
				Required:      true,
				Description:   "The board, by its backlog level name (`Stories`, `Features`, `Epics`) or its id.",
				Validators:    []validator.String{segmentValidator},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Required:      true,
				Description:   "The name of the chart, for example `cumulativeFlow`.",
				Validators:    []validator.String{segmentValidator},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"start_date": schema.StringAttribute{
				Optional: true,
				Description: "The date the chart starts from, as an RFC 3339 timestamp in UTC such as " +
					"`2026-01-05T00:00:00Z`. Leave it out for the service's default window.",
				Validators: []validator.String{boardChartTimestampValidator{}},
			},
			"hide_incoming_column": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Whether the chart leaves out the first (incoming) column of the board. Defaults to `false`.",
			},
			"hide_outgoing_column": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Whether the chart leaves out the last (outgoing) column of the board. Defaults to `false`.",
			},
		},
	}
}

func (r *BoardChartResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	r.client = agg
}

func (r *BoardChartResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan boardChartModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.adopt(ctx, resp, plan)
	if resp.Diagnostics.HasError() {
		return
	}
	state, err := r.apply(ctx, plan, &resp.State)
	if err != nil {
		resp.Diagnostics.AddError("Setting the board chart", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *BoardChartResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var prior boardChartModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	chart, err := r.getChart(ctx, prior)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			log.Printf("[DEBUG] betterado_board_chart: chart %s no longer exists, removing from state", prior.ID.ValueString())
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Reading the board chart", err.Error())
		return
	}
	settings, err := boardChartSettingsFromAPI(chart)
	if err != nil {
		resp.Diagnostics.AddError("Reading the board chart", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, boardChartApplySettings(prior, settings))...)
}

func (r *BoardChartResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan boardChartModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, err := r.apply(ctx, plan, nil)
	if err != nil {
		resp.Diagnostics.AddError("Updating the board chart", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Delete puts the chart back to the settings it had when the resource first
// managed it and reads them back: a chart cannot be removed from a board. A
// resource that was imported has no record and leaves the chart as it is.
func (r *BoardChartResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state boardChartModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.restore(ctx, req.Private, state)...)
}

// ImportState adopts a chart, by "<project_id>/<team_id>/<board>/<name>".
func (r *BoardChartResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, teamID, board, name, err := boardChartParseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), boardChartResourceID(projectID, teamID, board, name))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team_id"), teamID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("board"), board)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), name)...)
}

// apply writes the planned settings and returns the state they produce. The service is
// eventually consistent after a write, so the chart is read until it shows what was written
// (within the settle bound) before the state is built, and the reads that follow agree with it.
// The write's own response is the state when it is the only thing that shows the settings.
// When kept is not nil the plan is saved to it as soon as the service has accepted the write,
// before the wait, so that a failed wait still leaves the resource tracked with its record.
func (r *BoardChartResource) apply(ctx context.Context, plan boardChartModel, kept *tfsdk.State) (boardChartModel, error) {
	want, err := boardChartSettingsFromModel(plan)
	if err != nil {
		return boardChartModel{}, err
	}
	written, err := r.patchChart(ctx, plan, want)
	if err != nil {
		return boardChartModel{}, err
	}
	plan.ID = types.StringValue(boardChartResourceID(plan.ProjectID.ValueString(), plan.TeamID.ValueString(), plan.Board.ValueString(), plan.Name.ValueString()))
	if kept != nil {
		if diags := adoption.Keep(ctx, kept, &plan); diags.HasError() {
			return boardChartModel{}, fmt.Errorf("saving the state of the chart that was just written: %s", diags.Errors()[0].Detail())
		}
	}
	got, _ := boardChartSettingsIfReadable(written)
	pollErr := retry.Until(ctx, r.settle.options("the board chart to show the new settings"), func(ctx context.Context) (bool, error) {
		chart, getErr := r.getChart(ctx, plan)
		if getErr != nil {
			return false, getErr
		}
		seen, readable := boardChartSettingsIfReadable(chart)
		if !readable {
			return false, nil
		}
		got = seen
		return seen.equal(want), nil
	})
	if pollErr != nil {
		return boardChartModel{}, pollErr
	}
	return boardChartApplySettings(plan, got), nil
}

func (r *BoardChartResource) patchChart(ctx context.Context, id boardChartModel, s boardChartSettings) (*work.BoardChart, error) {
	return r.client.WorkClient.UpdateBoardChart(ctx, work.UpdateBoardChartArgs{
		Chart:   s.patch(),
		Project: converter.String(id.ProjectID.ValueString()),
		Team:    converter.String(id.TeamID.ValueString()),
		Board:   converter.String(id.Board.ValueString()),
		Name:    converter.String(id.Name.ValueString()),
	})
}

func (r *BoardChartResource) getChart(ctx context.Context, id boardChartModel) (*work.BoardChart, error) {
	return r.client.WorkClient.GetBoardChart(ctx, work.GetBoardChartArgs{
		Project: converter.String(id.ProjectID.ValueString()),
		Team:    converter.String(id.TeamID.ValueString()),
		Board:   converter.String(id.Board.ValueString()),
		Name:    converter.String(id.Name.ValueString()),
	})
}
