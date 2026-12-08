package work

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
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
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*BoardCardRulesResource)(nil)
	_ resource.ResourceWithConfigure   = (*BoardCardRulesResource)(nil)
	_ resource.ResourceWithImportState = (*BoardCardRulesResource)(nil)
)

const (
	// boardCardRulesSettleTimeout bounds the wait for the service to show a
	// write; boardCardRulesSettleInterval is the pause between reads.
	boardCardRulesSettleTimeout  = 60 * time.Second
	boardCardRulesSettleInterval = 2 * time.Second
)

// boardCardRulesKnownKinds are the kinds of rule the service has: card fill
// rules and tag style rules. Delete empties these in addition to any other
// kind found in state.
var boardCardRulesKnownKinds = []string{boardCardRulesKindFill, boardCardRulesKindTagStyle}

const (
	boardCardRulesKindFill     = "fill"
	boardCardRulesKindTagStyle = "tagStyle"
)

// BoardCardRulesResource implements betterado_board_card_rules: the card
// styling rules and tag colour rules of one board of a team. The rules of a
// board are a singleton the platform always has; create adopts it and records
// the rules it held, destroy puts them back.
type BoardCardRulesResource struct {
	client         *client.AggregatedClient
	settleTimeout  time.Duration
	settleInterval time.Duration
}

// NewBoardCardRulesResource returns a new resource.Resource.
func NewBoardCardRulesResource() resource.Resource {
	return &BoardCardRulesResource{}
}

type boardCardRulesResourceModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	TeamID    types.String `tfsdk:"team_id"`
	Board     types.String `tfsdk:"board"`
	Rules     types.List   `tfsdk:"rules"`
}

func (r *BoardCardRulesResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_board_card_rules"
}

func (r *BoardCardRulesResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	uuidValidator := []validator.String{stringvalidator.RegexMatches(boardCardRulesUUIDPattern, "must be a valid UUID")}
	requiresReplace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "Manages the card styling rules and tag colour rules of one Kanban board of an Azure DevOps team. " +
			"Every board has these rules from the day it is created, so creating the resource adopts them: it records the rules the board has " +
			"and sets the rules the configuration names. Destroying the resource puts the recorded rules back " +
			"(a resource that was imported has no record and leaves the rules as they are).",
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
			"rules": schema.ListNestedAttribute{
				Optional:    true,
				Description: "The rules of the board, in evaluation order. Rules of the same `kind` must be listed together; within a kind the first matching rule wins.",
				Validators:  []validator.List{boardCardRulesKindsContiguousValidator{}, boardCardRulesTagStyleNoFilterValidator{}},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"kind": schema.StringAttribute{
							Required:    true,
							Description: "The kind of rule: `fill` for a card styling rule or `tagStyle` for a tag colour rule.",
							Validators:  []validator.String{stringvalidator.OneOf(boardCardRulesKnownKinds...)},
						},
						"name": schema.StringAttribute{
							Required:    true,
							Description: "The name of the rule. For a `tagStyle` rule it is the tag the style applies to.",
							Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
						},
						"is_enabled": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     booldefault.StaticBool(true),
							Description: "Whether the rule is applied. Defaults to `true`.",
						},
						"filter": schema.StringAttribute{
							Optional:    true,
							Description: "The filter that selects the work items the rule applies to, for example `[System.Tags] contains 'urgent'`: one or more `[Field] operator 'value'` comparisons joined by `and`. The service accepts only `and`, and only fields and operators the board supports. It reads the filter back in its own spelling (operators and `and` in lower case); a filter that differs only in that spelling is not a change. Without a filter the rule applies to every card.",
						},
						"clauses": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The comparisons of `filter`, in order, as the service parses them. Read-only: the service derives them from `filter` and ignores clauses written to it.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"field_name":       schema.StringAttribute{Computed: true, Description: "The reference name of the work item field the clause tests, for example `System.Tags`."},
									"index":            schema.Int64Attribute{Computed: true, Description: "The position of the clause in the filter, starting at 1."},
									"logical_operator": schema.StringAttribute{Computed: true, Description: "How the clause joins the one before it: `AND`. Empty for the first clause."},
									"operator":         schema.StringAttribute{Computed: true, Description: "The comparison, for example `=`, `CONTAINS` or `UNDER`."},
									"value":            schema.StringAttribute{Computed: true, Description: "The value the field is compared with."},
								},
							},
						},
						"settings": schema.MapAttribute{
							Required:    true,
							ElementType: types.StringType,
							Description: "The style the rule applies, as the service names its properties, for example `background-color`, `title-color` or `title-font-weight`. At least one property is required: the service refuses a rule without style.",
							Validators:  []validator.Map{mapvalidator.SizeAtLeast(1)},
						},
					},
				},
			},
		},
	}
}

var boardCardRulesUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func (r *BoardCardRulesResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *BoardCardRulesResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan boardCardRulesResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project, team, board := plan.ProjectID.ValueString(), plan.TeamID.ValueString(), plan.Board.ValueString()
	r.adopt(ctx, resp, project, team, board)
	if resp.Diagnostics.HasError() {
		return
	}
	state, ok := r.write(ctx, plan, "creating", &resp.Diagnostics, &resp.State)
	if !ok {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *BoardCardRulesResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan boardCardRulesResourceModel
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

// write sets the planned rules and returns the state built from the service's
// own answer to the write. An answer that does not yet show the write is read
// again until it does, within the settle timeout. When kept is not nil the plan
// is saved to it as soon as the service has accepted the write, before the wait,
// so that a failed wait still leaves the resource tracked with its record.
func (r *BoardCardRulesResource) write(ctx context.Context, plan boardCardRulesResourceModel, action string, diags *diag.Diagnostics, kept *tfsdk.State) (boardCardRulesResourceModel, bool) {
	title := action + " board card rules"
	rules, expandDiags := boardCardRulesExpand(ctx, plan.Rules)
	diags.Append(expandDiags...)
	if diags.HasError() {
		return plan, false
	}
	// A kind the previous write left rules in but this one omits must be emptied
	// explicitly: the service keeps a kind whose key is absent from the body.
	for _, k := range boardCardRulesKnownKinds {
		if _, ok := rules[k]; !ok {
			rules[k] = []adowork.Rule{}
		}
	}

	project, team, board := plan.ProjectID.ValueString(), plan.TeamID.ValueString(), plan.Board.ValueString()
	got, err := r.client.WorkClient.UpdateBoardCardRuleSettings(r.client.Ctx, adowork.UpdateBoardCardRuleSettingsArgs{
		Project:               converter.String(project),
		Team:                  converter.String(team),
		Board:                 converter.String(board),
		BoardCardRuleSettings: &adowork.BoardCardRuleSettings{Rules: &rules},
	})
	if err != nil {
		diags.AddError(title, fmt.Sprintf("Patch card rules of board %q of team %q: %v", board, team, err))
		return plan, false
	}
	if kept != nil {
		provisional := plan
		provisional.ID = types.StringValue(boardCardRulesID(project, team, board))
		diags.Append(adoption.Keep(ctx, kept, &provisional)...)
		if diags.HasError() {
			return plan, false
		}
	}
	if !boardCardRulesSettled(rules, got) {
		got, err = r.settle(ctx, project, team, board, rules)
		if err != nil {
			diags.AddError(title, err.Error())
			return plan, false
		}
	}

	list, flattenDiags := boardCardRulesFlatten(ctx, got, plan.Rules)
	diags.Append(flattenDiags...)
	if diags.HasError() {
		return plan, false
	}
	return boardCardRulesResourceModel{
		ID:        types.StringValue(boardCardRulesID(project, team, board)),
		ProjectID: plan.ProjectID,
		TeamID:    plan.TeamID,
		Board:     plan.Board,
		Rules:     boardCardRulesKeepNull(plan.Rules, list),
	}, true
}

// settle reads the rules until they show what was written.
func (r *BoardCardRulesResource) settle(ctx context.Context, project, team, board string, want map[string][]adowork.Rule) (*adowork.BoardCardRuleSettings, error) {
	timeout, interval := r.settleTimeout, r.settleInterval
	if timeout == 0 {
		timeout = boardCardRulesSettleTimeout
	}
	if interval == 0 {
		interval = boardCardRulesSettleInterval
	}
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var last string
	for {
		got, err := r.client.WorkClient.GetBoardCardRuleSettings(r.client.Ctx, adowork.GetBoardCardRuleSettingsArgs{
			Project: converter.String(project),
			Team:    converter.String(team),
			Board:   converter.String(board),
		})
		if err != nil {
			return nil, fmt.Errorf("get card rules of board %q of team %q: %w", board, team, err)
		}
		if boardCardRulesSettled(want, got) {
			return got, nil
		}
		last = boardCardRulesSummary(got)
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("card rules of board %q of team %q: %w", board, team, ctx.Err())
		case <-deadline.C:
			return nil, fmt.Errorf("card rules of board %q of team %q: the service still shows %s %s after the write", board, team, last, timeout)
		case <-ticker.C:
		}
	}
}

// boardCardRulesKeepNull keeps a null rules attribute null when the board has
// no rules, so a configuration without `rules` does not plan a change.
func boardCardRulesKeepNull(prior, flattened types.List) types.List {
	if prior.IsNull() && len(flattened.Elements()) == 0 {
		return prior
	}
	return flattened
}

func (r *BoardCardRulesResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state boardCardRulesResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	got, err := r.client.WorkClient.GetBoardCardRuleSettings(r.client.Ctx, adowork.GetBoardCardRuleSettingsArgs{
		Project: converter.String(state.ProjectID.ValueString()),
		Team:    converter.String(state.TeamID.ValueString()),
		Board:   converter.String(state.Board.ValueString()),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("reading board card rules", fmt.Sprintf("Get card rules of board %q of team %q: %v", state.Board.ValueString(), state.TeamID.ValueString(), err))
		return
	}

	list, diags := boardCardRulesFlatten(ctx, got, state.Rules)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.Rules = boardCardRulesKeepNull(state.Rules, list)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Delete puts the rules the board had back, as recorded when the resource first
// managed them, and reads them back. The rules of a board cannot be deleted. A
// resource that was imported has no record and leaves the rules as they are.
func (r *BoardCardRulesResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state boardCardRulesResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.restore(ctx, req.Private, state.ProjectID.ValueString(), state.TeamID.ValueString(), state.Board.ValueString())...)
}

func (r *BoardCardRulesResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	project, team, board, err := boardCardRulesParseID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("importing board card rules", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team_id"), team)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("board"), board)...)
}
