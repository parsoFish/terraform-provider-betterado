package core

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// ── Plan-modifier helpers ─────────────────────────────────────────────────────

// projectUseStateForUnknown copies prior state when plan is unknown.
type projectUseStateForUnknown struct{}

func projectStateForUnknown() planmodifier.String { return projectUseStateForUnknown{} }
func (m projectUseStateForUnknown) Description(_ context.Context) string {
	return "use prior state value when plan is unknown"
}

func (m projectUseStateForUnknown) MarkdownDescription(_ context.Context) string {
	return "use prior state value when plan is unknown"
}

func (m projectUseStateForUnknown) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	// Only propagate state when state already exists; on a first-apply there is
	// no prior state (StateValue is null) and the plan value must remain unknown
	// so that downstream resources see a proper unknown reference rather than null.
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// projectRequiresReplace triggers replacement on change.
type projectRequiresReplace struct{}

func projectForceReplace() planmodifier.String { return projectRequiresReplace{} }
func (m projectRequiresReplace) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m projectRequiresReplace) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m projectRequiresReplace) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// ── Resource struct ───────────────────────────────────────────────────────────

// Compile-time interface checks.
var (
	_ resource.Resource                = (*ProjectResource)(nil)
	_ resource.ResourceWithConfigure   = (*ProjectResource)(nil)
	_ resource.ResourceWithImportState = (*ProjectResource)(nil)
)

// ProjectResource is the terraform-plugin-framework implementation of betterado_project.
type ProjectResource struct {
	client *client.AggregatedClient
}

// NewProjectResource returns a new resource.Resource for betterado_project.
func NewProjectResource() resource.Resource {
	return &ProjectResource{}
}

// projectModel is the Terraform state model for betterado_project.
type projectModel struct {
	ID                types.String `tfsdk:"id"`
	Name              types.String `tfsdk:"name"`
	Description       types.String `tfsdk:"description"`
	Visibility        types.String `tfsdk:"visibility"`
	VersionControl    types.String `tfsdk:"version_control"`
	WorkItemTemplate  types.String `tfsdk:"work_item_template"`
	ProcessTemplateID types.String `tfsdk:"process_template_id"`

	Abbreviation        types.String `tfsdk:"abbreviation"`
	State               types.String `tfsdk:"state"`
	Revision            types.Int64  `tfsdk:"revision"`
	LastUpdateTime      types.String `tfsdk:"last_update_time"`
	DefaultTeamID       types.String `tfsdk:"default_team_id"`
	DefaultTeamName     types.String `tfsdk:"default_team_name"`
	WebURL              types.String `tfsdk:"web_url"`
	DefaultTeamImageURL types.String `tfsdk:"default_team_image_url"`

	Timeouts types.Object `tfsdk:"timeouts"`
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *ProjectResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_project"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *ProjectResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					projectStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Required: true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.RegexMatches(
						regexp.MustCompile(`\S`),
						"must not be whitespace-only",
					),
				},
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The project description. Removing it from the configuration clears the description.",
			},
			"visibility": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(string(core.ProjectVisibilityValues.Private)),
				Description: "The project visibility, `private` or `public`. Defaults to `private`.",
				Validators: []validator.String{
					stringvalidator.OneOf("private", "public"),
				},
			},
			"version_control": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Validators: []validator.String{
					stringvalidator.OneOf("Git", "Tfvc"),
				},
				PlanModifiers: []planmodifier.String{
					projectForceReplace(),
					projectStateForUnknown(),
				},
			},
			"work_item_template": schema.StringAttribute{
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					projectForceReplace(),
					projectStateForUnknown(),
				},
			},
			"process_template_id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					projectStateForUnknown(),
				},
			},
			"abbreviation": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The project abbreviation.",
				PlanModifiers: []planmodifier.String{
					projectStateForUnknown(),
				},
			},
			"state": schema.StringAttribute{
				Computed:    true,
				Description: "The lifecycle state of the project, for example `wellFormed`.",
				PlanModifiers: []planmodifier.String{
					projectStateForUnknown(),
				},
			},
			"revision": schema.Int64Attribute{
				Computed:    true,
				Description: "The project revision counter.",
			},
			"last_update_time": schema.StringAttribute{
				Computed:    true,
				Description: "When the project was last updated, as an RFC 3339 timestamp.",
			},
			"default_team_id": schema.StringAttribute{
				Computed:    true,
				Description: "The id of the project's default team.",
				PlanModifiers: []planmodifier.String{
					projectStateForUnknown(),
				},
			},
			"default_team_name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the project's default team.",
			},
			"web_url": schema.StringAttribute{
				Computed:    true,
				Description: "The URL of the project in the Azure DevOps portal.",
			},
			"default_team_image_url": schema.StringAttribute{
				Computed:    true,
				Description: "The URL of the default team's image.",
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": projectTimeoutsBlock(),
		},
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *ProjectResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ── CRUD ──────────────────────────────────────────────────────────────────────

func (r *ProjectResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model projectModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	createTimeout, d := projectTimeout(model.Timeouts, projectTimeoutCreate, defaultProjectCreateTimeout)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := model.Name.ValueString()
	description := model.Description.ValueString()
	visibility := core.ProjectVisibility(model.Visibility.ValueString())
	if string(visibility) == "" {
		visibility = core.ProjectVisibilityValues.Private
	}
	versionControl := model.VersionControl.ValueString()
	if versionControl == "" {
		versionControl = string(core.SourceControlTypesValues.Git)
	}
	workItemTemplate := model.WorkItemTemplate.ValueString()
	if workItemTemplate == "" {
		workItemTemplate = "Agile"
	}

	processTemplateID, err := lookupProcessTemplateID(ctx, r.client, workItemTemplate)
	if err != nil {
		resp.Diagnostics.AddError("lookup process template", err.Error())
		return
	}

	capabilities := map[string]map[string]string{
		"versioncontrol": {
			"sourceControlType": versionControl,
		},
		"processTemplate": {
			"templateTypeId": processTemplateID,
		},
	}

	project := &core.TeamProject{
		Name:         &name,
		Description:  &description,
		Visibility:   &visibility,
		Capabilities: &capabilities,
	}
	if abbreviation := model.Abbreviation.ValueString(); abbreviation != "" {
		project.Abbreviation = &abbreviation
	}

	started := time.Now()
	operationRef, err := r.client.CoreClient.QueueCreateProject(ctx, core.QueueCreateProjectArgs{
		ProjectToCreate: project,
	})
	if err != nil {
		resp.Diagnostics.AddError("creating project", err.Error())
		return
	}

	if err := waitForProjectOperation(ctx, r.client, operationRef, createTimeout); err != nil {
		resp.Diagnostics.AddError("creating project", err.Error())
		return
	}

	created, err := getProject(ctx, r.client, "", name, remainingTimeout(createTimeout, started))
	if err != nil {
		resp.Diagnostics.AddError("reading project after create", err.Error())
		return
	}

	// The service reports the template by id; keep the requested values for the
	// attributes it cannot resolve back, so none is left unknown after apply.
	model.VersionControl = types.StringValue(versionControl)
	model.WorkItemTemplate = types.StringValue(workItemTemplate)
	r.flattenIntoModel(ctx, created, &model, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *ProjectResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model projectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	readTimeout, d := projectTimeout(model.Timeouts, projectTimeoutRead, defaultProjectReadTimeout)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	readCtx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	identifier := model.ID.ValueString()

	project, err := r.client.CoreClient.GetProject(readCtx, core.GetProjectArgs{
		ProjectId:           &identifier,
		IncludeCapabilities: converter.Bool(true),
		IncludeHistory:      converter.Bool(false),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"reading project",
			fmt.Sprintf("looking up project ID %s: %v", identifier, err),
		)
		return
	}

	r.flattenIntoModel(ctx, project, &model, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *ProjectResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan projectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	updateTimeout, d := projectTimeout(plan.Timeouts, projectTimeoutUpdate, defaultProjectUpdateTimeout)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("parsing project ID", err.Error())
		return
	}

	update := &core.TeamProject{Id: &projectID}
	needsUpdate := false

	if !plan.Name.Equal(state.Name) {
		name := plan.Name.ValueString()
		update.Name = &name
		needsUpdate = true
	}
	if !plan.Description.Equal(state.Description) {
		desc := plan.Description.ValueString()
		update.Description = &desc
		needsUpdate = true
	}
	if !plan.Visibility.Equal(state.Visibility) {
		vis := core.ProjectVisibility(plan.Visibility.ValueString())
		update.Visibility = &vis
		needsUpdate = true
	}
	if !plan.Abbreviation.IsUnknown() && !plan.Abbreviation.Equal(state.Abbreviation) {
		abbreviation := plan.Abbreviation.ValueString()
		update.Abbreviation = &abbreviation
		needsUpdate = true
	}

	if needsUpdate {
		if err := updateProject(ctx, r.client, update, updateTimeout); err != nil {
			resp.Diagnostics.AddError("updating project", err.Error())
			return
		}
	}

	// Re-read
	idStr := state.ID.ValueString()
	project, err := r.client.CoreClient.GetProject(ctx, core.GetProjectArgs{
		ProjectId:           &idStr,
		IncludeCapabilities: converter.Bool(true),
		IncludeHistory:      converter.Bool(false),
	})
	if err != nil {
		resp.Diagnostics.AddError("reading project after update", err.Error())
		return
	}

	plan.ID = state.ID
	r.flattenIntoModel(ctx, project, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ProjectResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model projectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	deleteTimeout, d := projectTimeout(model.Timeouts, projectTimeoutDelete, defaultProjectDeleteTimeout)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := model.ID.ValueString()
	if err := deleteProject(ctx, r.client, id, deleteTimeout); err != nil {
		resp.Diagnostics.AddError("deleting project", err.Error())
		return
	}
}

// ── ImportState ───────────────────────────────────────────────────────────────

// ImportState supports import by UUID or by project name.
func (r *ProjectResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	identifier := req.ID

	project, err := r.client.CoreClient.GetProject(ctx, core.GetProjectArgs{
		ProjectId:           &identifier,
		IncludeCapabilities: converter.Bool(true),
		IncludeHistory:      converter.Bool(false),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("project not found", fmt.Sprintf("No project with ID or name %q", identifier))
			return
		}
		resp.Diagnostics.AddError("importing project", err.Error())
		return
	}

	model := projectModel{
		Timeouts: types.ObjectNull(projectTimeoutsAttrTypes()),
	}

	r.flattenIntoModel(ctx, project, &model, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Helpers ───────────────────────────────────────────────────────────────────

// remainingTimeout is what is left of total since started, never less than a minute so
// a follow-up read still gets a fair attempt.
func remainingTimeout(total time.Duration, started time.Time) time.Duration {
	if left := total - time.Since(started); left > time.Minute {
		return left
	}
	return time.Minute
}

// flattenIntoModel populates a projectModel from an ADO TeamProject.
func (r *ProjectResource) flattenIntoModel(ctx context.Context, project *core.TeamProject, model *projectModel, diags *diag.Diagnostics) {
	if project.Id != nil {
		model.ID = types.StringValue(project.Id.String())
	}
	if project.Name != nil {
		model.Name = types.StringValue(*project.Name)
	}
	// The service omits an empty description.
	model.Description = types.StringValue("")
	if project.Description != nil {
		model.Description = types.StringValue(*project.Description)
	}
	if project.Visibility != nil {
		model.Visibility = types.StringValue(strings.ToLower(string(*project.Visibility)))
	}

	if project.Capabilities != nil {
		caps := *project.Capabilities
		if vc, ok := caps["versioncontrol"]; ok {
			model.VersionControl = types.StringValue(vc["sourceControlType"])
		}
		if pt, ok := caps["processTemplate"]; ok {
			ptID := pt["templateTypeId"]
			model.ProcessTemplateID = types.StringValue(ptID)
			// resolve process template name
			if ptID != "" {
				name, err := lookupProcessTemplateName(ctx, r.client, ptID)
				if err != nil {
					diags.AddWarning("resolving work_item_template", err.Error())
				} else {
					model.WorkItemTemplate = types.StringValue(name)
				}
			}
		}
	}

	info, err := readProjectInfo(ctx, r.client, project)
	if err != nil {
		diags.AddError("reading project details", err.Error())
		return
	}
	model.Abbreviation = info.Abbreviation
	model.State = info.State
	model.Revision = info.Revision
	model.LastUpdateTime = info.LastUpdateTime
	model.DefaultTeamID = info.DefaultTeamID
	model.DefaultTeamName = info.DefaultTeamName
	model.WebURL = info.WebURL
	model.DefaultTeamImageURL = info.DefaultTeamImageURL
}
