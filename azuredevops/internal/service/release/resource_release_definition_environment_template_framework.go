package release

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseenvtemplate"
)

// Ensure interface compliance.
var (
	_ resource.Resource                = &releaseEnvTemplateResource{}
	_ resource.ResourceWithImportState = &releaseEnvTemplateResource{}
	_ resource.ResourceWithModifyPlan  = &releaseEnvTemplateResource{}
)

// releaseEnvTemplateSettle bounds how long a create waits for the service to show
// the template it just wrote.
var (
	releaseEnvTemplateSettleTimeout  time.Duration // zero: the retry package's default
	releaseEnvTemplateSettleInterval time.Duration // zero: the retry package's default
)

// releaseEnvTemplateResource is the terraform-plugin-framework implementation of
// betterado_release_definition_environment_template.
type releaseEnvTemplateResource struct {
	client *client.AggregatedClient
}

// NewReleaseEnvTemplateResource returns a new framework resource for
// betterado_release_definition_environment_template.
func NewReleaseEnvTemplateResource() resource.Resource {
	return &releaseEnvTemplateResource{}
}

func (r *releaseEnvTemplateResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_definition_environment_template"
}

// releaseEnvTemplateStageAttributes returns the attributes of one release
// definition stage, taken from the betterado_release_definition schema so a
// template's `environment` is exactly a stage and cannot drift from it.
func releaseEnvTemplateStageAttributes(ctx context.Context) map[string]schema.Attribute {
	var resp resource.SchemaResponse
	(&releaseDefinitionFrameworkResource{}).Schema(ctx, resource.SchemaRequest{}, &resp)
	stages, ok := resp.Schema.Attributes["stages"].(schema.ListNestedAttribute)
	if !ok {
		panic("betterado_release_definition: `stages` is no longer a nested list attribute")
	}
	attrs := make(map[string]schema.Attribute, len(stages.NestedObject.Attributes))
	for name, attribute := range stages.NestedObject.Attributes {
		attrs[name] = attribute
	}
	// The service blanks the name of a template's stage when it stores the
	// template (the template's own name is what a user sees), so it is read-only.
	attrs["name"] = schema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "The name of the stage. The service stores a template's stage without a name, so this is always empty; set the template's `name` instead.",
		PlanModifiers:       []planmodifier.String{useStateForUnknown()},
	}
	return attrs
}

func (r *releaseEnvTemplateResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a reusable release stage template (a release definition environment template) of an Azure DevOps project. " +
			"The template's `environment` is a stage, with the same attributes as an element of `betterado_release_definition`'s `stages`. " +
			"The service has no operation to change a template, so changing any argument deletes the template and creates a new one with a new `id`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The server-assigned UUID of the template.",
				PlanModifiers:       []planmodifier.String{useStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The ID of the project that owns the template. Changing it recreates the template.",
				PlanModifiers:       []planmodifier.String{requiresReplace()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The name of the template.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"description": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             staticString(""),
				MarkdownDescription: "The description of the template.",
			},
			"category": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The category the template is listed under. The service files every template created through the API under `Custom`, whatever is sent, so this is read-only.",
				PlanModifiers:       []planmodifier.String{useStateForUnknown()},
			},
			"icon_task_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The ID of the task whose icon represents the template. Set by the service (an all-zero UUID when it has no icon task), not by the configuration.",
				PlanModifiers:       []planmodifier.String{useStateForUnknown()},
			},
			"icon_uri": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The URI of the template's icon.",
			},
			"can_delete": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the template can be deleted (false for built-in templates).",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"is_deleted": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the service reports the template as deleted. A template deleted outside Terraform is dropped from state on the next refresh.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"environment": schema.SingleNestedAttribute{
				Required:            true,
				MarkdownDescription: "The stage the template is built from. Same attributes as an element of `stages` in `betterado_release_definition`.",
				Attributes:          releaseEnvTemplateStageAttributes(ctx),
			},
		},
	}
}

func (r *releaseEnvTemplateResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	r.client = c
}

// ModifyPlan keeps the plan honest about two things.
//
// A plan whose only differences from prior state are the framework's computed-nil
// unknowns is snapped back to prior state, so the nested stage attributes the
// service fills in do not show as a perpetual diff (see betterado_release_definition's
// ModifyPlan, which this mirrors).
//
// Any other difference replaces the template: the service has no operation that
// changes one (a POST that carries an existing id creates a second template), so
// every changed argument is marked as forcing replacement.
func (r *releaseEnvTemplateResource) ModifyPlan(_ context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	if planIsNoOp(req.Plan.Raw, req.State.Raw) {
		resp.Plan.Raw = req.State.Raw.Copy()
		return
	}
	resp.RequiresReplace = append(resp.RequiresReplace, releaseEnvTemplateChangedPaths(req.Plan.Raw, req.State.Raw)...)
}

// releaseEnvTemplateChangedPaths lists the top-level attributes whose planned
// value really differs from prior state (unknown planned values do not count).
func releaseEnvTemplateChangedPaths(plan, state tftypes.Value) path.Paths {
	var planAttrs, stateAttrs map[string]tftypes.Value
	if err := plan.As(&planAttrs); err != nil {
		return nil
	}
	if err := state.As(&stateAttrs); err != nil {
		return nil
	}
	var changed path.Paths
	for name, planned := range planAttrs {
		if prior, ok := stateAttrs[name]; ok && !planIsNoOp(planned, prior) {
			changed = append(changed, path.Root(name))
		}
	}
	return changed
}

func (r *releaseEnvTemplateResource) ready(diags *diag.Diagnostics, op string) bool {
	if r.client == nil || r.client.ReleaseEnvTemplateClient == nil {
		diags.AddError("Client not configured", fmt.Sprintf("betterado_release_definition_environment_template %s: provider client not configured", op))
		return false
	}
	return true
}

func (r *releaseEnvTemplateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !r.ready(&resp.Diagnostics, "Create") {
		return
	}
	var plan releaseEnvTemplateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tpl, err := expandReleaseEnvTemplate(ctx, &plan)
	if err != nil {
		resp.Diagnostics.AddError("Expand error", err.Error())
		return
	}
	projectID := plan.ProjectID.ValueString()
	written, err := r.client.ReleaseEnvTemplateClient.CreateTemplate(ctx, releaseenvtemplate.CreateTemplateArgs{
		Project:  &projectID,
		Template: tpl,
	})
	if err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("creating release environment template %q: %s", plan.Name.ValueString(), err))
		return
	}
	r.saveWritten(ctx, written, projectID, req.Plan.Raw, &plan, &resp.State, &resp.Diagnostics)
}

// Update is never reached: ModifyPlan turns every change into a replacement.
func (r *releaseEnvTemplateResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError(
		"Update not supported",
		"the release service cannot change a template in place; this resource replaces it on any change, so this is a provider bug",
	)
}

func (r *releaseEnvTemplateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !r.ready(&resp.Diagnostics, "Read") {
		return
	}
	var state releaseEnvTemplateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", fmt.Sprintf("cannot parse template ID %q: %s", state.ID.ValueString(), err))
		return
	}
	projectID := state.ProjectID.ValueString()

	tpl, err := r.client.ReleaseEnvTemplateClient.GetTemplate(ctx, releaseenvtemplate.GetTemplateArgs{Project: &projectID, TemplateID: &id})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading release environment template %s: %s", id, err))
		return
	}
	if tpl.IsDeleted != nil && *tpl.IsDeleted {
		resp.State.RemoveResource(ctx)
		return
	}

	model, diags := flattenReleaseEnvTemplate(ctx, tpl, projectID, state.Environment)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *releaseEnvTemplateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !r.ready(&resp.Diagnostics, "Delete") {
		return
	}
	var state releaseEnvTemplateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", fmt.Sprintf("cannot parse template ID %q: %s", state.ID.ValueString(), err))
		return
	}
	projectID := state.ProjectID.ValueString()

	err = r.client.ReleaseEnvTemplateClient.DeleteTemplate(ctx, releaseenvtemplate.DeleteTemplateArgs{Project: &projectID, TemplateID: &id})
	if err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("deleting release environment template %s: %s", id, err))
	}
}

func (r *releaseEnvTemplateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Import format: "<project_id>/<template_id>".
	projectID, templateID, ok := strings.Cut(req.ID, "/")
	if !ok || projectID == "" || templateID == "" {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected format: <project_id>/<template_id>, got: %q", req.ID))
		return
	}
	if _, err := uuid.Parse(templateID); err != nil {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("template ID %q is not a UUID: %s", templateID, err))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), templateID)...)
}

// saveWritten builds the state of a create. The POST's own response is the base,
// but it is the template as submitted, not as stored: the service fills in the
// stage's defaults (agent queue, agent specification, ...) only in what a read
// returns. The template is therefore read back, polling (bounded, context-aware)
// until the service shows it with the name and description that were written.
//
// The result is plan-faithful: every attribute the plan knows keeps its planned
// value and only the server-assigned computed ones come from the service, so a
// value the service normalises cannot fail the apply as an inconsistent result.
//
// When the read-back never settles the state is still saved from the POST
// response (the template exists: dropping it would orphan it) and the error is
// reported, which leaves the resource tainted for the next apply to replace.
func (r *releaseEnvTemplateResource) saveWritten(
	ctx context.Context,
	written *releaseapi.ReleaseDefinitionEnvironmentTemplate,
	projectID string,
	planRaw tftypes.Value,
	plan *releaseEnvTemplateModel,
	state *tfsdk.State,
	diags *diag.Diagnostics,
) {
	if written == nil || written.Id == nil {
		diags.AddError("Unexpected response", "the service returned no template id when the template was created")
		return
	}
	tpl := written
	settled, err := r.waitForTemplate(ctx, projectID, *written.Id, plan.Name.ValueString(), plan.Description.ValueString())
	if err == nil {
		tpl = settled
	}

	model, d := flattenReleaseEnvTemplate(ctx, tpl, projectID, plan.Environment)
	diags.Append(d...)
	if d.HasError() {
		return
	}
	d = state.Set(ctx, &model)
	diags.Append(d...)
	if d.HasError() {
		return
	}
	state.Raw = stripUnknowns(mergePlanComputed(planRaw, state.Raw))

	if err != nil {
		diags.AddError("Read error", fmt.Sprintf("release environment template %s was created but could not be read back: %s", written.Id, err))
	}
}

// waitForTemplate polls the template until the service shows it with its
// environment and the written name and description, bounded by
// releaseEnvTemplateSettleTimeout and the context.
func (r *releaseEnvTemplateResource) waitForTemplate(ctx context.Context, projectID string, id uuid.UUID, name, description string) (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
	tpl, err := retry.UntilValue(ctx, retry.Options{
		What:      "the template to settle",
		Timeout:   releaseEnvTemplateSettleTimeout,
		Interval:  releaseEnvTemplateSettleInterval,
		Retryable: utils.ResponseWasNotFound,
	}, func(ctx context.Context) (*releaseapi.ReleaseDefinitionEnvironmentTemplate, bool, error) {
		tpl, err := r.client.ReleaseEnvTemplateClient.GetTemplate(ctx, releaseenvtemplate.GetTemplateArgs{Project: &projectID, TemplateID: &id})
		if err != nil {
			return nil, false, err
		}
		return tpl, tpl != nil && tpl.Environment != nil &&
			releaseEnvTemplateStringOrEmpty(tpl.Name) == name &&
			releaseEnvTemplateStringOrEmpty(tpl.Description) == description, nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
			if t.LastError != nil {
				return fmt.Sprintf("timed out waiting for the template to settle: %v", t.LastError)
			}
			return "timed out waiting for the template to settle: the service does not yet show the template as written"
		})
	}
	return tpl, nil
}
