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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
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
	_ resource.Resource                   = (*TaskboardCardRulesResource)(nil)
	_ resource.ResourceWithConfigure      = (*TaskboardCardRulesResource)(nil)
	_ resource.ResourceWithValidateConfig = (*TaskboardCardRulesResource)(nil)
)

// TaskboardCardRulesResource implements betterado_taskboard_card_rules: the card
// styling and tag colour rules of a team's taskboard.
//
// The service takes the rules with a PATCH and offers no way to read them back
// (a GET answers 405), so the resource is write-only: its state is its
// configuration, it cannot detect drift, it cannot be imported, it cannot
// record what the taskboard had (so it adopts nothing and restores nothing), and
// destroying it leaves the last written rules in place.
type TaskboardCardRulesResource struct {
	client *client.AggregatedClient
}

// NewTaskboardCardRulesResource returns a new resource.Resource.
func NewTaskboardCardRulesResource() resource.Resource {
	return &TaskboardCardRulesResource{}
}

type taskboardCardRulesModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	TeamID    types.String `tfsdk:"team_id"`
	Rules     types.List   `tfsdk:"rules"`
}

func (r *TaskboardCardRulesResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_taskboard_card_rules"
}

func (r *TaskboardCardRulesResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	uuidValidator := []validator.String{validate.UUIDStringCanonical()}
	resp.Schema = schema.Schema{
		Description: "Manages the card styling and tag colour rules of a team's taskboard. " +
			"The service cannot return these rules, so this resource cannot adopt them on create or restore them on destroy: " +
			"nothing is recorded, and destroying the resource leaves the last written rules in place. " +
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
			"rules": schema.ListNestedAttribute{
				Required:    true,
				Description: "The rules to set. Within a kind the first matching rule wins.",
				Validators:  []validator.List{listvalidator.SizeAtLeast(1)},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"kind": schema.StringAttribute{
							Required:    true,
							Description: "The kind of rule: `fill` styles the cards that match the filter, `tagStyle` colours a tag.",
							Validators: []validator.String{
								stringvalidator.OneOf(taskboardCardRulesKindFill, taskboardCardRulesKindTagStyle),
							},
						},
						"name": schema.StringAttribute{
							Required:    true,
							Description: "The name of the rule. For a `tagStyle` rule it is the tag.",
							Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
						},
						"is_enabled": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     booldefault.StaticBool(true),
							Description: "Whether the rule applies. Defaults to `true`.",
						},
						"filter": schema.StringAttribute{
							Optional:    true,
							Description: "The WIQL filter that selects the cards a `fill` rule styles, for example `[System.Tags] contains 'urgent'`. A `tagStyle` rule takes none.",
						},
						"settings": schema.MapAttribute{
							Optional:    true,
							ElementType: types.StringType,
							Description: "The style the rule applies, for example `background-color` and `title-color`, as hex colours.",
						},
					},
				},
			},
		},
	}
}

func (r *TaskboardCardRulesResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *TaskboardCardRulesResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var rules types.List
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("rules"), &rules)...)
	if resp.Diagnostics.HasError() {
		return
	}
	models, diags := taskboardCardRulesModels(ctx, rules)
	resp.Diagnostics.Append(diags...)
	if diags.HasError() {
		return
	}
	if err := taskboardCardRulesValidate(models); err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("rules"), "Invalid taskboard card rules", err.Error())
	}
}

func (r *TaskboardCardRulesResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan taskboardCardRulesModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.write(ctx, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue(taskboardCardRulesID(plan.ProjectID.ValueString(), plan.TeamID.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Read keeps the state as it is: the service offers no read of the rules.
func (r *TaskboardCardRulesResource) Read(_ context.Context, _ resource.ReadRequest, _ *resource.ReadResponse) {
}

func (r *TaskboardCardRulesResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan taskboardCardRulesModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.write(ctx, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue(taskboardCardRulesID(plan.ProjectID.ValueString(), plan.TeamID.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete leaves the rules as they were last written: the service cannot return
// them, so create recorded nothing to put back, and it has no call that clears them.
func (r *TaskboardCardRulesResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
	log.Printf("[DEBUG] betterado_taskboard_card_rules: the rules cannot be read back, so none were recorded; leaving the last written rules in place")
}

// write sends the planned rules. The call answers with no body, so there is
// nothing to build state from but the plan, and no read to wait for.
func (r *TaskboardCardRulesResource) write(ctx context.Context, plan taskboardCardRulesModel) (diags diag.Diagnostics) {
	rules, expandDiags := taskboardCardRulesExpand(ctx, plan.Rules)
	diags.Append(expandDiags...)
	if diags.HasError() {
		return diags
	}
	err := r.client.WorkClient.UpdateTaskboardCardRuleSettings(r.client.Ctx, adowork.UpdateTaskboardCardRuleSettingsArgs{
		BoardCardRuleSettings: &adowork.BoardCardRuleSettings{Rules: &rules},
		Project:               converter.String(plan.ProjectID.ValueString()),
		Team:                  converter.String(plan.TeamID.ValueString()),
	})
	if err != nil {
		diags.AddError(
			"writing taskboard card rules",
			fmt.Sprintf("Update the taskboard card rules of team %q in project %q: %v", plan.TeamID.ValueString(), plan.ProjectID.ValueString(), err),
		)
	}
	return diags
}
