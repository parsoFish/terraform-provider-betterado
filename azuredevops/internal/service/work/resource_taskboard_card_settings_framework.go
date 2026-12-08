package work

import (
	"context"
	"fmt"
	"log"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                   = (*TaskboardCardSettingsResource)(nil)
	_ resource.ResourceWithConfigure      = (*TaskboardCardSettingsResource)(nil)
	_ resource.ResourceWithValidateConfig = (*TaskboardCardSettingsResource)(nil)
)

// TaskboardCardSettingsResource implements betterado_taskboard_card_settings: the
// fields shown on the cards of a team's taskboard.
//
// The service takes the settings with a PUT and offers no way to read them back
// (a GET answers 405), so the resource is write-only: its state is its
// configuration, it cannot detect drift, it cannot be imported, it cannot
// record what the taskboard had (so it adopts nothing and restores nothing), and
// destroying it leaves the last written settings in place.
type TaskboardCardSettingsResource struct {
	client *client.AggregatedClient
}

// NewTaskboardCardSettingsResource returns a new resource.Resource.
func NewTaskboardCardSettingsResource() resource.Resource {
	return &TaskboardCardSettingsResource{}
}

type taskboardCardSettingsModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	TeamID    types.String `tfsdk:"team_id"`
	Cards     types.List   `tfsdk:"cards"`
}

func (r *TaskboardCardSettingsResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_taskboard_card_settings"
}

func (r *TaskboardCardSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	uuidValidator := []validator.String{validate.UUIDStringCanonical()}
	resp.Schema = schema.Schema{
		Description: "Manages the fields shown on the cards of a team's taskboard. " +
			"The service cannot return these settings, so this resource cannot adopt them on create or restore them on destroy: " +
			"nothing is recorded, and destroying the resource leaves the last written settings in place. " +
			"It is write-only: it sends its configuration on every create and update, does not detect changes made outside Terraform, " +
			"and cannot be imported.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The resource ID, `project_id/team_id`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the project. Changing it creates a new resource.",
				Validators:    uuidValidator,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"team_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID (GUID) of the team whose taskboard is configured. Changing it creates a new resource.",
				Validators:    uuidValidator,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"cards": schema.ListNestedAttribute{
				Required: true,
				Description: "The fields shown on the cards, in the order they appear. " +
					"The fields of every work item type listed must include `System.Title`.",
				Validators: []validator.List{listvalidator.SizeAtLeast(1)},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"work_item_type": schema.StringAttribute{
							Required:    true,
							Description: "The name of the work item type the field is shown on, for example `Task`.",
							Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
						},
						"field_identifier": schema.StringAttribute{
							Required:    true,
							Description: "The reference name of the field, for example `System.Title`.",
							Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
						},
						"display_format": schema.StringAttribute{
							Optional:    true,
							Description: "How an identity field is shown, for example `AvatarAndFullName`. Leave unset for other fields.",
						},
					},
				},
			},
		},
	}
}

func (r *TaskboardCardSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *TaskboardCardSettingsResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cards types.List
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("cards"), &cards)...)
	if resp.Diagnostics.HasError() {
		return
	}
	models, diags := taskboardCardSettingsModels(ctx, cards)
	resp.Diagnostics.Append(diags...)
	if diags.HasError() {
		return
	}
	if err := taskboardCardSettingsValidate(models); err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("cards"), "Invalid taskboard card settings", err.Error())
	}
}

func (r *TaskboardCardSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan taskboardCardSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.write(ctx, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue(taskboardCardSettingsID(plan.ProjectID.ValueString(), plan.TeamID.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Read keeps the state as it is: the service offers no read of the settings.
func (r *TaskboardCardSettingsResource) Read(_ context.Context, _ resource.ReadRequest, _ *resource.ReadResponse) {
}

func (r *TaskboardCardSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan taskboardCardSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.write(ctx, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue(taskboardCardSettingsID(plan.ProjectID.ValueString(), plan.TeamID.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete leaves the settings as they were last written: the service cannot return
// them, so create recorded nothing to put back, and it has no call that clears them.
func (r *TaskboardCardSettingsResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
	log.Printf("[DEBUG] betterado_taskboard_card_settings: the settings cannot be read back, so none were recorded; leaving the last written settings in place")
}

// write sends the planned settings. The call answers with no body, so there is
// nothing to build state from but the plan, and no read to wait for.
func (r *TaskboardCardSettingsResource) write(ctx context.Context, plan taskboardCardSettingsModel) (diags diag.Diagnostics) {
	cards, expandDiags := taskboardCardSettingsExpand(ctx, plan.Cards)
	diags.Append(expandDiags...)
	if diags.HasError() {
		return diags
	}
	err := r.client.WorkClient.UpdateTaskboardCardSettings(r.client.Ctx, adowork.UpdateTaskboardCardSettingsArgs{
		BoardCardSettingsToSave: &adowork.BoardCardSettings{Cards: &cards},
		Project:                 converter.String(plan.ProjectID.ValueString()),
		Team:                    converter.String(plan.TeamID.ValueString()),
	})
	if err != nil {
		diags.AddError(
			"writing taskboard card settings",
			fmt.Sprintf("Update the taskboard card settings of team %q in project %q: %v", plan.TeamID.ValueString(), plan.ProjectID.ValueString(), err),
		)
	}
	return diags
}
