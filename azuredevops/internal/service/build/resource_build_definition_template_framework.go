package build

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// buildDefinitionTemplateIDPattern bounds a template ID to what is safe in a URL path segment.
var buildDefinitionTemplateIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// Compile-time interface checks.
var (
	_ resource.Resource                = &BuildDefinitionTemplateResource{}
	_ resource.ResourceWithConfigure   = &BuildDefinitionTemplateResource{}
	_ resource.ResourceWithImportState = &BuildDefinitionTemplateResource{}
)

// BuildDefinitionTemplateResource is the framework resource for betterado_build_definition_template:
// a custom template new classic build definitions can be started from.
type BuildDefinitionTemplateResource struct {
	client *client.AggregatedClient
}

// NewBuildDefinitionTemplateResource returns a new framework resource.Resource for betterado_build_definition_template.
func NewBuildDefinitionTemplateResource() resource.Resource {
	return &BuildDefinitionTemplateResource{}
}

func (r *BuildDefinitionTemplateResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_definition_template"
}

func (r *BuildDefinitionTemplateResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a custom build definition template of a project. The built-in templates cannot be managed; read them " +
			"with the `betterado_build_definition_template` data source.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "The ID of the template. Chosen by you when set (letters, digits, `.`, `_` and `-`, at most 64 characters; " +
					"it must not belong to an existing template), otherwise a UUID is generated. Changing it replaces the template.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace(), stringplanmodifier.UseStateForUnknown()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(buildDefinitionTemplateIDPattern, "must start with a letter or digit and contain only letters, digits, '.', '_' and '-' (at most 64 characters)"),
				},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project the template belongs to. Changing it replaces the template.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the template.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The description of the template.",
			},
			"category": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The category the template is listed under. The service chooses one when unset.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"default_hosted_queue": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The name of the hosted agent queue the template uses by default.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"icon_task_id": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The ID (a UUID) of the task whose icon is shown for the template.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				Validators:    []validator.String{validate.UUIDStringCanonical()},
			},
			"icons": schema.MapAttribute{
				Computed:      true,
				ElementType:   types.StringType,
				Description:   "The icon links of the template, by content type.",
				PlanModifiers: []planmodifier.Map{mapplanmodifier.UseStateForUnknown()},
			},
			"can_delete": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the template can be deleted.",
			},
			"template": schema.StringAttribute{
				Required: true,
				Description: "The build definition the template starts new definitions from, as a JSON object (use `jsonencode`). " +
					"Its keys are those of a build definition; a key the build definition does not have is rejected. Values the " +
					"service fills in on its own are not drift.",
				Validators: []validator.String{buildDefinitionTemplateBodyValidator{}},
			},
		},
	}
}

func (r *BuildDefinitionTemplateResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("betterado_build_definition_template: expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	r.client = c
}

// buildDefinitionTemplateBodyValidator rejects a `template` that is not a build definition object.
type buildDefinitionTemplateBodyValidator struct{}

func (buildDefinitionTemplateBodyValidator) Description(context.Context) string {
	return "value must be a JSON object with the keys of a build definition"
}

func (v buildDefinitionTemplateBodyValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (buildDefinitionTemplateBodyValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	trimmed := strings.TrimSpace(req.ConfigValue.ValueString())
	if !strings.HasPrefix(trimmed, "{") {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid template", "the template must be a JSON object")
		return
	}
	if _, err := buildDefinitionTemplateParseBody(trimmed); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid template", err.Error())
	}
}

// expand builds the API template from a plan. The ID is the one the template is saved under.
func (r *BuildDefinitionTemplateResource) expand(m buildDefinitionTemplateModel, id string) (*build.BuildDefinitionTemplate, diag.Diagnostics) {
	var diags diag.Diagnostics
	body, err := buildDefinitionTemplateParseBody(m.Template.ValueString())
	if err != nil {
		diags.AddAttributeError(path.Root("template"), "Invalid template", err.Error())
		return nil, diags
	}
	out := &build.BuildDefinitionTemplate{
		Id:          converter.String(id),
		Name:        converter.String(m.Name.ValueString()),
		Description: converter.String(m.Description.ValueString()),
		Template:    body,
	}
	if !m.Category.IsNull() && !m.Category.IsUnknown() {
		out.Category = converter.String(m.Category.ValueString())
	}
	if !m.DefaultHostedQueue.IsNull() && !m.DefaultHostedQueue.IsUnknown() {
		out.DefaultHostedQueue = converter.String(m.DefaultHostedQueue.ValueString())
	}
	if !m.IconTaskID.IsNull() && !m.IconTaskID.IsUnknown() {
		parsed, parseErr := uuid.Parse(m.IconTaskID.ValueString())
		if parseErr != nil {
			diags.AddAttributeError(path.Root("icon_task_id"), "Invalid icon_task_id", parseErr.Error())
			return nil, diags
		}
		out.IconTaskId = &parsed
	}
	return out, diags
}

// save writes the template and records what the service returned. The state is built from the
// write's own response; only `template` stays as configured (see buildDefinitionTemplateBody).
func (r *BuildDefinitionTemplateResource) save(ctx context.Context, plan buildDefinitionTemplateModel, id string) (buildDefinitionTemplateModel, diag.Diagnostics) {
	tpl, diags := r.expand(plan, id)
	if diags.HasError() {
		return plan, diags
	}
	saved, err := r.client.BuildClient.SaveTemplate(ctx, build.SaveTemplateArgs{
		Project:    converter.String(plan.ProjectID.ValueString()),
		TemplateId: converter.String(id),
		Template:   tpl,
	})
	if err != nil {
		diags.AddError("Error saving build definition template", err.Error())
		return plan, diags
	}
	if saved == nil {
		diags.AddError("Error saving build definition template", "the API returned no template")
		return plan, diags
	}
	if saved.Id == nil {
		saved.Id = converter.String(id)
	}
	project := plan.ProjectID.ValueString()
	if err := buildDefinitionTemplateAwait(ctx, saved, func() (*build.BuildDefinitionTemplate, error) {
		return r.client.BuildClient.GetTemplate(ctx, build.GetTemplateArgs{
			Project:    converter.String(project),
			TemplateId: converter.String(id),
		})
	}); err != nil {
		diags.AddError("Error reading build definition template after saving it", err.Error())
		return plan, diags
	}
	if err := buildDefinitionTemplateFlatten(saved, &plan); err != nil {
		diags.AddError("Error reading build definition template", err.Error())
	}
	return plan, diags
}

// The service acknowledges a template write before every replica serves it. buildDefinitionTemplateAwait
// polls until a read shows the template the write returned.
var (
	buildDefinitionTemplatePollInterval time.Duration // zero: the retry package's default
	buildDefinitionTemplatePollTimeout  time.Duration // zero: the retry package's default
)

// buildDefinitionTemplateAwait polls read until the template shows the name and description of the one
// the write returned. A missing template while polling is the write not being served yet.
func buildDefinitionTemplateAwait(ctx context.Context, written *build.BuildDefinitionTemplate, read func() (*build.BuildDefinitionTemplate, error)) error {
	err := retry.Until(ctx, retry.Options{
		What:      "the template to show the saved values",
		Timeout:   buildDefinitionTemplatePollTimeout,
		Interval:  buildDefinitionTemplatePollInterval,
		Retryable: buildDefinitionTemplateMissing,
	}, func(context.Context) (bool, error) {
		got, err := read()
		if err != nil {
			return false, err
		}
		return got != nil && derefOr(got.Name) == derefOr(written.Name) && derefOr(got.Description) == derefOr(written.Description), nil
	})
	return retry.Describe(err, func(t *retry.TimeoutError) string {
		return fmt.Sprintf("the template did not show the saved values within %s", t.Timeout)
	})
}

func (r *BuildDefinitionTemplateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_definition_template Create: provider client not configured")
		return
	}
	var plan buildDefinitionTemplateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := plan.ID.ValueString()
	if plan.ID.IsNull() || plan.ID.IsUnknown() || id == "" {
		id = uuid.NewString()
	}

	// Saving is an upsert by ID: refuse an ID that already names a template, so a built-in or someone
	// else's template is never overwritten.
	existing, err := r.client.BuildClient.GetTemplate(ctx, build.GetTemplateArgs{
		Project:    converter.String(plan.ProjectID.ValueString()),
		TemplateId: converter.String(id),
	})
	switch {
	case err == nil && existing != nil:
		resp.Diagnostics.AddError("Build definition template already exists",
			fmt.Sprintf("Project %q already has a template with ID %q. Import it, or choose another ID.", plan.ProjectID.ValueString(), id))
		return
	case err != nil && !buildDefinitionTemplateMissing(err):
		resp.Diagnostics.AddError("Error checking for an existing build definition template", err.Error())
		return
	}

	saved, diags := r.save(ctx, plan, id)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The configured body is what the state keeps; the service's defaults are not drift.
	saved.Template = plan.Template
	resp.Diagnostics.Append(resp.State.Set(ctx, &saved)...)
}

func (r *BuildDefinitionTemplateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_definition_template Read: provider client not configured")
		return
	}
	var state buildDefinitionTemplateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.client.BuildClient.GetTemplate(ctx, build.GetTemplateArgs{
		Project:    converter.String(state.ProjectID.ValueString()),
		TemplateId: converter.String(state.ID.ValueString()),
	})
	if err != nil {
		if buildDefinitionTemplateMissing(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading build definition template", err.Error())
		return
	}
	if got == nil {
		resp.Diagnostics.AddError("Error reading build definition template", "the API returned no template")
		return
	}
	body, err := buildDefinitionTemplateBody(state.Template, got)
	if err != nil {
		resp.Diagnostics.AddError("Error reading build definition template", err.Error())
		return
	}
	if err := buildDefinitionTemplateFlatten(got, &state); err != nil {
		resp.Diagnostics.AddError("Error reading build definition template", err.Error())
		return
	}
	state.Template = body
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *BuildDefinitionTemplateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_definition_template Update: provider client not configured")
		return
	}
	var plan, state buildDefinitionTemplateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	saved, diags := r.save(ctx, plan, state.ID.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	saved.Template = plan.Template
	resp.Diagnostics.Append(resp.State.Set(ctx, &saved)...)
}

func (r *BuildDefinitionTemplateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_definition_template Delete: provider client not configured")
		return
	}
	var state buildDefinitionTemplateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.BuildClient.DeleteTemplate(ctx, build.DeleteTemplateArgs{
		Project:    converter.String(state.ProjectID.ValueString()),
		TemplateId: converter.String(state.ID.ValueString()),
	})
	if err != nil && !buildDefinitionTemplateMissing(err) {
		resp.Diagnostics.AddError("Error deleting build definition template", err.Error())
	}
}

// ImportState imports a template by "<project ID or name>/<template ID>".
func (r *BuildDefinitionTemplateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	cut := strings.LastIndex(req.ID, "/")
	if cut <= 0 || cut == len(req.ID)-1 {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("expected <project ID or name>/<template ID>, got %q", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), req.ID[:cut])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID[cut+1:])...)
}

// buildDefinitionTemplateMissing reports a template the service does not have. It answers with
// HTTP 500 and the type key DefinitionTemplateNotFoundException, not with 404.
func buildDefinitionTemplateMissing(err error) bool {
	return utils.ResponseWasNotFound(err) || utils.ResponseWasTypeKey(err, "DefinitionTemplateNotFoundException")
}
