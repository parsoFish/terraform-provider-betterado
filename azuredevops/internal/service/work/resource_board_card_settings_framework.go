package work

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*BoardCardSettingsResource)(nil)
	_ resource.ResourceWithConfigure   = (*BoardCardSettingsResource)(nil)
	_ resource.ResourceWithImportState = (*BoardCardSettingsResource)(nil)
)

const (
	// boardCardSettingsSettleTimeout bounds the wait for the service to show a
	// write; boardCardSettingsSettleInterval is the pause between reads.
	boardCardSettingsSettleTimeout  = 60 * time.Second
	boardCardSettingsSettleInterval = 2 * time.Second

	// boardCardSettingsPriorKey names the private state entry that records the
	// card fields the board had when the resource first managed it.
	boardCardSettingsPriorKey = "board_card_settings_prior"
)

// BoardCardSettingsResource implements betterado_board_card_settings: the
// fields shown on the cards of one board of a team. The settings of a board are
// a singleton the platform creates with defaults; create adopts it, destroy puts
// back the fields the board had when the resource first managed it.
type BoardCardSettingsResource struct {
	client         *client.AggregatedClient
	settleTimeout  time.Duration
	settleInterval time.Duration
}

// NewBoardCardSettingsResource returns a new resource.Resource.
func NewBoardCardSettingsResource() resource.Resource {
	return &BoardCardSettingsResource{}
}

type boardCardSettingsResourceModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	TeamID    types.String `tfsdk:"team_id"`
	Board     types.String `tfsdk:"board"`
	Cards     types.List   `tfsdk:"cards"`
}

func (r *BoardCardSettingsResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_board_card_settings"
}

func (r *BoardCardSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	uuidValidator := []validator.String{validate.UUIDStringCanonical()}
	requiresReplace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "Manages which fields are shown on the cards of one Kanban board of an Azure DevOps team. " +
			"The card settings of a board are a singleton the platform creates with defaults: creating this resource adopts it and sets the fields, " +
			"destroying it puts back the fields the board had when the resource first managed it (an imported resource leaves them as they are).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of this resource, `project_id/team_id/board`.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the project. Changing it forces a new resource.",
				Validators:    uuidValidator,
				PlanModifiers: requiresReplace,
			},
			"team_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID (GUID) of the team that owns the board. Changing it forces a new resource.",
				Validators:    uuidValidator,
				PlanModifiers: requiresReplace,
			},
			"board": schema.StringAttribute{
				Required:      true,
				Description:   "The board, by its backlog level name (for example `Stories`, `Features` or `Epics`) or its ID (GUID). Changing it forces a new resource.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: requiresReplace,
			},
			"cards": schema.ListNestedAttribute{
				Required: true,
				Description: "The fields shown on the cards, one element per field, in the order they appear on the card. " +
					"The fields of one work item type must be listed together, and the fields of every type must include `System.Title`. " +
					"List every work item type the board shows.",
				Validators: []validator.List{listvalidator.SizeAtLeast(1), boardCardSettingsContiguousValidator{}, boardCardSettingsTitleRequiredValidator{}},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"work_item_type": schema.StringAttribute{
							Required:    true,
							Description: "The name of the work item type whose cards show the field, for example `User Story`.",
							Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
						},
						"field_identifier": schema.StringAttribute{
							Required:    true,
							Description: "The reference name of the work item field shown on the card, for example `System.Title` or `System.AssignedTo`.",
							Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
						},
						"display_format": schema.StringAttribute{
							Optional:    true,
							Description: "How an identity field is shown, for example `AvatarAndFullName`. Leave unset for any other field.",
						},
					},
				},
			},
		},
	}
}

func (r *BoardCardSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
	r.client = agg
}

func (r *BoardCardSettingsResource) get(project, team, board string) (*adowork.BoardCardSettings, error) {
	return r.client.WorkClient.GetBoardCardSettings(r.client.Ctx, adowork.GetBoardCardSettingsArgs{
		Project: converter.String(project),
		Team:    converter.String(team),
		Board:   converter.String(board),
	})
}

func (r *BoardCardSettingsResource) put(project, team, board string, cards map[string][]adowork.FieldSetting) (*adowork.BoardCardSettings, error) {
	return r.client.WorkClient.UpdateBoardCardSettings(r.client.Ctx, adowork.UpdateBoardCardSettingsArgs{
		Project:                 converter.String(project),
		Team:                    converter.String(team),
		Board:                   converter.String(board),
		BoardCardSettingsToSave: &adowork.BoardCardSettings{Cards: &cards},
	})
}

func (r *BoardCardSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan boardCardSettingsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project, team, board := plan.ProjectID.ValueString(), plan.TeamID.ValueString(), plan.Board.ValueString()

	prior, err := r.get(project, team, board)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("creating board card settings", fmt.Sprintf("board %q of team %q in project %q does not exist", board, team, project))
			return
		}
		resp.Diagnostics.AddError("creating board card settings", fmt.Sprintf("Get card settings of board %q of team %q: %v", board, team, err))
		return
	}
	resp.Diagnostics.Append(adoption.Record(ctx, resp.Private, boardCardSettingsPriorKey, boardCardSettingsRecordable(prior))...)
	if resp.Diagnostics.HasError() {
		return
	}

	state, ok := r.write(ctx, plan, "creating", &resp.Diagnostics, &resp.State)
	if !ok {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *BoardCardSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan boardCardSettingsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, ok := r.write(ctx, plan, "updating", &resp.Diagnostics, nil)
	if !ok {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// write sets the planned fields and returns the state built from the service's
// own answer to the write. An answer that does not yet show the write is read
// again until it does, within the settle timeout. When kept is not nil the plan
// is saved to it as soon as the service has accepted the write, before the wait,
// so that a failed wait still leaves the resource tracked with its record.
func (r *BoardCardSettingsResource) write(ctx context.Context, plan boardCardSettingsResourceModel, action string, diags *diag.Diagnostics, kept *tfsdk.State) (boardCardSettingsResourceModel, bool) {
	title := action + " board card settings"
	cards, expandDiags := boardCardSettingsExpand(ctx, plan.Cards)
	diags.Append(expandDiags...)
	if diags.HasError() {
		return plan, false
	}

	project, team, board := plan.ProjectID.ValueString(), plan.TeamID.ValueString(), plan.Board.ValueString()
	got, err := r.put(project, team, board, cards)
	if err != nil {
		diags.AddError(title, fmt.Sprintf("Put card settings of board %q of team %q: %v", board, team, err))
		return plan, false
	}
	if kept != nil {
		provisional := plan
		provisional.ID = types.StringValue(boardCardSettingsID(project, team, board))
		diags.Append(adoption.Keep(ctx, kept, &provisional)...)
		if diags.HasError() {
			return plan, false
		}
	}
	if !boardCardSettingsSettled(cards, got) {
		got, err = r.settle(ctx, project, team, board, cards)
		if err != nil {
			diags.AddError(title, err.Error())
			return plan, false
		}
	}

	list, flattenDiags := boardCardSettingsFlatten(ctx, got, plan.Cards)
	diags.Append(flattenDiags...)
	if diags.HasError() {
		return plan, false
	}
	return boardCardSettingsResourceModel{
		ID:        types.StringValue(boardCardSettingsID(project, team, board)),
		ProjectID: plan.ProjectID,
		TeamID:    plan.TeamID,
		Board:     plan.Board,
		Cards:     list,
	}, true
}

// settle reads the card settings until they show what was written.
func (r *BoardCardSettingsResource) settle(ctx context.Context, project, team, board string, want map[string][]adowork.FieldSetting) (*adowork.BoardCardSettings, error) {
	timeout, interval := r.settleTimeout, r.settleInterval
	if timeout == 0 {
		timeout = boardCardSettingsSettleTimeout
	}
	if interval == 0 {
		interval = boardCardSettingsSettleInterval
	}
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		got, err := r.get(project, team, board)
		if err != nil {
			return nil, fmt.Errorf("get card settings of board %q of team %q: %w", board, team, err)
		}
		if boardCardSettingsSettled(want, got) {
			return got, nil
		}
		last := boardCardSettingsSummary(got)
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("card settings of board %q of team %q: %w", board, team, ctx.Err())
		case <-deadline.C:
			return nil, fmt.Errorf("card settings of board %q of team %q: the service still shows %s %s after the write", board, team, last, timeout)
		case <-ticker.C:
		}
	}
}

func (r *BoardCardSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state boardCardSettingsResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project, team, board := state.ProjectID.ValueString(), state.TeamID.ValueString(), state.Board.ValueString()

	got, err := r.get(project, team, board)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("reading board card settings", fmt.Sprintf("Get card settings of board %q of team %q: %v", board, team, err))
		return
	}

	list, diags := boardCardSettingsFlatten(ctx, got, state.Cards)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.Cards = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Delete puts the card settings back to what they were when the resource first
// managed them and reads them back. The card settings of a board cannot be
// deleted, so a resource without that record (an imported one) leaves them as
// they are.
func (r *BoardCardSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state boardCardSettingsResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project, team, board := state.ProjectID.ValueString(), state.TeamID.ValueString(), state.Board.ValueString()
	resp.Diagnostics.Append(adoption.Restore(ctx, req.Private, adoption.Plan[map[string][]adowork.FieldSetting]{
		What: fmt.Sprintf("card settings of board %q of team %q", board, team),
		Key:  boardCardSettingsPriorKey,
		Put: func(_ context.Context, recorded map[string][]adowork.FieldSetting) error {
			if len(recorded) == 0 {
				return nil
			}
			_, err := r.put(project, team, board, recorded)
			return err
		},
		Get: func(_ context.Context) (map[string][]adowork.FieldSetting, error) {
			got, err := r.get(project, team, board)
			if err != nil {
				return nil, err
			}
			return boardCardSettingsRecordable(got), nil
		},
		Matches: func(want, got map[string][]adowork.FieldSetting) bool {
			return boardCardSettingsSettled(want, &adowork.BoardCardSettings{Cards: &got})
		},
		Gone:     utils.ResponseWasNotFound,
		Timeout:  r.settleTimeout,
		Interval: r.settleInterval,
	})...)
}

func (r *BoardCardSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	project, team, board, err := boardCardSettingsParseID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("importing board card settings", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team_id"), team)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("board"), board)...)
}

// boardCardSettingsRecordable returns the card fields a board has now, as they
// are recorded for Delete to put back.
func boardCardSettingsRecordable(prior *adowork.BoardCardSettings) map[string][]adowork.FieldSetting {
	if prior != nil && prior.Cards != nil {
		return *prior.Cards
	}
	return map[string][]adowork.FieldSetting{}
}
