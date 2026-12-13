package workitemtracking

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*WorkItemTemplateResource)(nil)
	_ resource.ResourceWithConfigure   = (*WorkItemTemplateResource)(nil)
	_ resource.ResourceWithImportState = (*WorkItemTemplateResource)(nil)
)

// WorkItemTemplateResource is the framework implementation of betterado_workitem_template.
type WorkItemTemplateResource struct {
	client *client.AggregatedClient
}

// NewWorkItemTemplateResource returns a new resource.Resource for betterado_workitem_template.
func NewWorkItemTemplateResource() resource.Resource {
	return &WorkItemTemplateResource{}
}

// workItemTemplateModel is the Terraform state model of betterado_workitem_template.
type workItemTemplateModel struct {
	ID               types.String `tfsdk:"id"`
	ProjectID        types.String `tfsdk:"project_id"`
	TeamID           types.String `tfsdk:"team_id"`
	Name             types.String `tfsdk:"name"`
	Description      types.String `tfsdk:"description"`
	WorkItemTypeName types.String `tfsdk:"work_item_type_name"`
	Fields           types.Map    `tfsdk:"fields"`
}

func (r *WorkItemTemplateResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitem_template"
}

func (r *WorkItemTemplateResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a work item template of an Azure DevOps team: a named set of default field values for new work items of one type.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID of the template.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project the team belongs to.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"team_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the team the template belongs to. The project's default team is a team like any other.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the template.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(witMiscNonBlankRegexp, witMiscBlankMessage),
				},
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The description of the template. Defaults to empty.",
			},
			"work_item_type_name": schema.StringAttribute{
				Required:      true,
				Description:   "The name of the work item type the template applies to, for example `Task`. Changing it replaces the template.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(witMiscNonBlankRegexp, witMiscBlankMessage),
				},
			},
			"fields": schema.MapAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "The default value of each field, keyed by field reference name (for example `System.Title`).",
			},
		},
	}
}

func (r *WorkItemTemplateResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := witMiscClientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// witTemplateApply copies a template from the API into the model.
func witTemplateApply(model *workItemTemplateModel, t *workitemtracking.WorkItemTemplate) diag.Diagnostics {
	f, diags := witTemplateFlatten(t, model.Fields.IsNull())
	if diags.HasError() {
		return diags
	}
	model.ID = types.StringValue(t.Id.String())
	model.Name = f.Name
	model.Description = f.Description
	model.WorkItemTypeName = f.WorkItemTypeName
	model.Fields = f.Fields
	return diags
}

// Create posts the template and builds state from the template the service answers with.
func (r *WorkItemTemplateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan workItemTemplateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, diags := witTemplateExpand(ctx, plan.Name.ValueString(), plan.Description.ValueString(), plan.WorkItemTypeName.ValueString(), plan.Fields)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	project, team := plan.ProjectID.ValueString(), plan.TeamID.ValueString()
	created, err := r.client.WorkItemTrackingClient.CreateTemplate(ctx, workitemtracking.CreateTemplateArgs{
		Project:  &project,
		Team:     &team,
		Template: body,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating work item template", err.Error())
		return
	}
	resp.Diagnostics.Append(witTemplateApply(&plan, created)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *WorkItemTemplateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state workItemTemplateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading work item template", fmt.Sprintf("the template id %q in state is not a UUID: %v", state.ID.ValueString(), err))
		return
	}
	project, team := state.ProjectID.ValueString(), state.TeamID.ValueString()
	t, err := r.client.WorkItemTrackingClient.GetTemplate(ctx, workitemtracking.GetTemplateArgs{
		Project:    &project,
		Team:       &team,
		TemplateId: &id,
	})
	if err != nil {
		if witTemplateGone(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading work item template", fmt.Sprintf("GetTemplate(%s): %v", id, err))
		return
	}
	resp.Diagnostics.Append(witTemplateApply(&state, t)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update replaces the template and builds state from the template the service answers with.
func (r *WorkItemTemplateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state workItemTemplateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error updating work item template", fmt.Sprintf("the template id %q in state is not a UUID: %v", state.ID.ValueString(), err))
		return
	}
	body, diags := witTemplateExpand(ctx, plan.Name.ValueString(), plan.Description.ValueString(), plan.WorkItemTypeName.ValueString(), plan.Fields)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	project, team := plan.ProjectID.ValueString(), plan.TeamID.ValueString()
	replaced, err := r.client.WorkItemTrackingClient.ReplaceTemplate(ctx, workitemtracking.ReplaceTemplateArgs{
		Project:         &project,
		Team:            &team,
		TemplateId:      &id,
		TemplateContent: body,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating work item template", fmt.Sprintf("ReplaceTemplate(%s): %v", id, err))
		return
	}
	resp.Diagnostics.Append(witTemplateApply(&plan, replaced)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *WorkItemTemplateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state workItemTemplateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error deleting work item template", fmt.Sprintf("the template id %q in state is not a UUID: %v", state.ID.ValueString(), err))
		return
	}
	project, team := state.ProjectID.ValueString(), state.TeamID.ValueString()
	err = r.client.WorkItemTrackingClient.DeleteTemplate(ctx, workitemtracking.DeleteTemplateArgs{
		Project:    &project,
		Team:       &team,
		TemplateId: &id,
	})
	if err != nil && !witTemplateGone(err) {
		resp.Diagnostics.AddError("Error deleting work item template", fmt.Sprintf("DeleteTemplate(%s): %v", id, err))
	}
}

// ImportState accepts "<project id>/<team id>/<template id>".
func (r *WorkItemTemplateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	project, team, templateID, err := witTemplateParseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	for _, v := range []struct{ what, value string }{{"project", project}, {"team", team}, {"template", templateID}} {
		if !witMiscUUIDRegexp.MatchString(v.value) {
			resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("the %s in %q must be an ID (a UUID)", v.what, req.ID))
			return
		}
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team_id"), team)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), templateID)...)
}
