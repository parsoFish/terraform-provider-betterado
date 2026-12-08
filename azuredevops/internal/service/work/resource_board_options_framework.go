package work

import (
	"context"
	"fmt"
	"log"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*BoardOptionsResource)(nil)
	_ resource.ResourceWithConfigure   = (*BoardOptionsResource)(nil)
	_ resource.ResourceWithImportState = (*BoardOptionsResource)(nil)
)

// BoardOptionsResource is the terraform-plugin-framework implementation of betterado_board_options:
// the options map of one team's board, written with the Set Board Options call.
type BoardOptionsResource struct {
	client *client.AggregatedClient
}

// NewBoardOptionsResource returns a new resource.Resource for betterado_board_options.
func NewBoardOptionsResource() resource.Resource {
	return &BoardOptionsResource{}
}

func (r *BoardOptionsResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_board_options"
}

func (r *BoardOptionsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	uuidValidator := validate.UUIDStringCanonical()
	resp.Schema = schema.Schema{
		Description: "Sets the options of one team's board with the Set Board Options call of the Work API. " +
			"The API reference documents neither the keys nor a way to read the options back (the board itself does not return them), " +
			"so the provider keeps what the configuration says and cannot detect a change made outside Terraform. " +
			"Removing a key from the map does not unset it, and destroying the resource only forgets it: the API has no call that deletes options.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The resource id, `<project_id>/<team_id>/<board>`.",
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
				Description:   "The UUID of the team whose board is changed.",
				Validators:    []validator.String{uuidValidator},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"board": schema.StringAttribute{
				Required:      true,
				Description:   "The board, by its backlog level name (`Stories`, `Features`, `Epics`) or its id.",
				Validators:    []validator.String{stringvalidator.RegexMatches(boardListsSegmentPattern, "must not be empty or contain a slash")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"options": schema.MapAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "The options to set, key to value. Every value is sent as a string.",
				Validators:  []validator.Map{mapvalidator.SizeAtLeast(1)},
			},
		},
	}
}

func (r *BoardOptionsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	agg, err := boardListsResolveClient(req.ProviderData)
	if err != nil {
		resp.Diagnostics.AddError("Unexpected Provider Data", err.Error())
		return
	}
	if agg != nil {
		r.client = agg
	}
}

func (r *BoardOptionsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan boardOptionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, plan); err != nil {
		resp.Diagnostics.AddError("Setting the board options", err.Error())
		return
	}
	plan.ID = types.StringValue(boardOptionsResourceID(plan.ProjectID.ValueString(), plan.TeamID.ValueString(), plan.Board.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Read checks that the board still exists. The options themselves cannot be read, so the state is
// kept as it is.
func (r *BoardOptionsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var prior boardOptionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.client.WorkClient.GetBoard(ctx, adowork.GetBoardArgs{
		Project: converter.String(prior.ProjectID.ValueString()),
		Team:    converter.String(prior.TeamID.ValueString()),
		Id:      converter.String(prior.Board.ValueString()),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			log.Printf("[DEBUG] betterado_board_options: board %s no longer exists, removing from state", prior.ID.ValueString())
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Reading the board", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &prior)...)
}

func (r *BoardOptionsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan boardOptionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, plan); err != nil {
		resp.Diagnostics.AddError("Updating the board options", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete forgets the resource: the API has no call that removes board options.
func (r *BoardOptionsResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
	log.Printf("[DEBUG] betterado_board_options: the API cannot delete board options, the resource is only removed from state")
}

// ImportState adopts the options of a board by "<project_id>/<team_id>/<board>". The options are
// unreadable, so they start empty and the first apply writes the configured ones.
func (r *BoardOptionsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, teamID, board, err := boardOptionsParseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), boardOptionsResourceID(projectID, teamID, board))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team_id"), teamID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("board"), board)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("options"), types.MapValueMust(types.StringType, map[string]attr.Value{}))...)
}

// write sends the planned options and checks the service's answer against them. The state is the
// plan: there is no read to build it from, so no stale read can contradict it.
func (r *BoardOptionsResource) write(ctx context.Context, plan boardOptionsModel) error {
	var options map[string]string
	if diags := plan.Options.ElementsAs(ctx, &options, false); diags.HasError() {
		return fmt.Errorf("reading the options of the configuration: %v", diags)
	}
	echo, err := r.client.WorkClient.SetBoardOptions(ctx, adowork.SetBoardOptionsArgs{
		Options: &options,
		Project: converter.String(plan.ProjectID.ValueString()),
		Team:    converter.String(plan.TeamID.ValueString()),
		Id:      converter.String(plan.Board.ValueString()),
	})
	if err != nil {
		return err
	}
	return boardOptionsCheckEcho(options, echo)
}
