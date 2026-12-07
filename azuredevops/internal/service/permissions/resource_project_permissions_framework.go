package permissions

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	sdkschema "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// Ensure interface compliance.
var (
	_ resource.Resource                = &projectPermissionsFrameworkResource{}
	_ resource.ResourceWithImportState = &projectPermissionsFrameworkResource{}
)

// projectPermissionsFrameworkResource is the terraform-plugin-framework
// implementation of betterado_project_permissions.
type projectPermissionsFrameworkResource struct {
	client *client.AggregatedClient
	// pollInterval is the pause between two reads while waiting for a write to
	// show; zero means projectPermissionsDefaultPollInterval.
	pollInterval time.Duration
}

// NewProjectPermissionsResource returns a new framework resource for
// betterado_project_permissions.
func NewProjectPermissionsResource() resource.Resource {
	return &projectPermissionsFrameworkResource{}
}

// ── Model ─────────────────────────────────────────────────────────────────────

type projectPermissionsModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	Principal   types.String `tfsdk:"principal"`
	Permissions types.Map    `tfsdk:"permissions"`
	Replace     types.Bool   `tfsdk:"replace"`

	InheritPermissions   types.Bool     `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map      `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map      `tfsdk:"inherited_permissions"`
	Timeouts             timeouts.Value `tfsdk:"timeouts"`
}

// ── Metadata / Schema ─────────────────────────────────────────────────────────

func (r *projectPermissionsFrameworkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project_permissions"
}

func (r *projectPermissionsFrameworkResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages project-level ACL permissions in Azure DevOps (Project security namespace).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The resource ID, formed as `<token>/<principal>`.",
				PlanModifiers: []planmodifier.String{
					ppUseStateForUnknownString(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the Azure DevOps project.",
				PlanModifiers: []planmodifier.String{
					ppRequiresReplaceString(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`),
						"must be a valid UUID",
					),
				},
			},
			"principal": schema.StringAttribute{
				Required:    true,
				Description: "The group or user descriptor to assign permissions to.",
				PlanModifiers: []planmodifier.String{
					ppRequiresReplaceString(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						regexp.MustCompile(`\S`),
						"must not be empty or consist entirely of whitespace",
					),
				},
			},
			"permissions": schema.MapAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "Map of permission bit names to `allow`, `deny` or `notset`. The values are matched ignoring case and keep the spelling of the configuration.",
				Validators: []validator.Map{
					mapvalidator.ValueStringsAre(
						stringvalidator.OneOfCaseInsensitive("allow", "deny", "notset"),
					),
				},
			},
			"replace": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     ppStaticBool(true),
				Description: "If true (default), the entry of the principal on the project ends up holding exactly the permissions in `permissions`: every permission bit not named there is cleared. If false, only the named permissions change and the others are left as they are.",
			},
			"inherit_permissions": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the project token inherits permissions from its parent. A property of the token, shared by every principal; it is changed with `betterado_security_acl`, not here.",
			},
			"effective_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "For each permission named in `permissions`, the inheritance-resolved result (`allow`, `deny` or `notset`) the principal holds on the project.",
			},
			"inherited_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "For each permission named in `permissions`, what the principal inherits from parent tokens (`allow`, `deny` or `notset`).",
			},
			"timeouts": timeouts.Attributes(ctx, timeouts.Opts{
				Create: true,
				Update: true,
			}),
		},
	}
}

// ── Provider data injection ───────────────────────────────────────────────────

func (r *projectPermissionsFrameworkResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ── Create ────────────────────────────────────────────────────────────────────

func (r *projectPermissionsFrameworkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_project_permissions Create: provider client not configured")
		return
	}

	var model projectPermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	timeout, diags := model.Timeouts.Create(ctx, projectPermissionsDefaultSyncTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	ace, err := r.applyPermissions(ctx, &model, timeout)
	if err != nil {
		resp.Diagnostics.AddError("Create error", err.Error())
		return
	}
	resp.Diagnostics.Append(r.setComputedFromACE(ctx, &model, ace)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Read ──────────────────────────────────────────────────────────────────────

func (r *projectPermissionsFrameworkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_project_permissions Read: provider client not configured")
		return
	}

	var model projectPermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	sn, err := r.newSecurityNamespace(&model)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("creating security namespace: %s", err))
		return
	}

	principal := model.Principal.ValueString()
	ace, err := projectPermissionsReadACE(sn, r.client, principal)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}

	// Only the keys the state declares are managed.
	configPerms := map[string]string{}
	resp.Diagnostics.Append(model.Permissions.ElementsAs(ctx, &configPerms, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	read := projectPermissionsKeepCase(projectPermissionsRestrictTo(ace.Explicit, configPerms), configPerms)
	if !ace.PrincipalFound || (!ace.ACLExists && len(projectPermissionsOnlySet(configPerms)) > 0) {
		log.Printf("[INFO] Permissions for ACL token %q not found. Removing from state", sn.GetToken())
		resp.State.RemoveResource(ctx)
		return
	}

	permMap, diags := types.MapValueFrom(ctx, types.StringType, read)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.Permissions = permMap
	resp.Diagnostics.Append(r.setComputedFromACE(ctx, &model, ace)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Update ────────────────────────────────────────────────────────────────────

func (r *projectPermissionsFrameworkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_project_permissions Update: provider client not configured")
		return
	}

	var model projectPermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	timeout, diags := model.Timeouts.Update(ctx, projectPermissionsDefaultSyncTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	ace, err := r.applyPermissions(ctx, &model, timeout)
	if err != nil {
		resp.Diagnostics.AddError("Update error", err.Error())
		return
	}
	resp.Diagnostics.Append(r.setComputedFromACE(ctx, &model, ace)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Delete ────────────────────────────────────────────────────────────────────

func (r *projectPermissionsFrameworkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_project_permissions Delete: provider client not configured")
		return
	}

	var model projectPermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	sn, err := r.newSecurityNamespace(&model)
	if err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("creating security namespace: %s", err))
		return
	}

	principal := model.Principal.ValueString()

	// Build a notset permission map covering all declared permissions.
	configPerms := map[string]string{}
	resp.Diagnostics.Append(model.Permissions.ElementsAs(ctx, &configPerms, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	notsetMap := make(map[securityhelper.ActionName]securityhelper.PermissionType, len(configPerms))
	for action := range configPerms {
		notsetMap[securityhelper.ActionName(action)] = securityhelper.PermissionTypeValues.NotSet
	}

	setPerm := []securityhelper.SetPrincipalPermission{
		{
			Replace: true,
			PrincipalPermission: securityhelper.PrincipalPermission{
				SubjectDescriptor: principal,
				Permissions:       notsetMap,
			},
		},
	}

	if err := sn.SetPrincipalPermissions(&setPerm); err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("removing principal permissions: %s", err))
	}
}

// ── Helpers ───────────────────────────────────────────────────────────────────

// newSecurityNamespace builds a SecurityNamespace for the Project namespace using
// the token derived from model. Token format: "$PROJECT:vstfs:///Classification/TeamProject/{projectId}"
func (r *projectPermissionsFrameworkResource) newSecurityNamespace(model *projectPermissionsModel) (*securityhelper.SecurityNamespace, error) {
	token := buildProjectToken(model)
	return securityhelper.NewSecurityNamespace(
		nil,
		r.client,
		securityhelper.SecurityNamespaceIDValues.Project,
		// TokenCreatorFunc — ignores *sdkschema.ResourceData (nil); returns captured token.
		func(_ *sdkschema.ResourceData, _ *client.AggregatedClient) (string, error) {
			return token, nil
		},
	)
}

// buildProjectToken produces the ACL token for a project:
//
//	"$PROJECT:vstfs:///Classification/TeamProject/{projectId}"
func buildProjectToken(model *projectPermissionsModel) string {
	return fmt.Sprintf("$PROJECT:vstfs:///Classification/TeamProject/%s", model.ProjectID.ValueString())
}

// applyPermissions writes the permissions and waits, up to timeout, until the
// service reads them back. It sets model.ID and returns the ACE it last read.
func (r *projectPermissionsFrameworkResource) applyPermissions(ctx context.Context, model *projectPermissionsModel, timeout time.Duration) (*projectPermissionsACE, error) {
	sn, err := r.newSecurityNamespace(model)
	if err != nil {
		return nil, fmt.Errorf("creating security namespace: %w", err)
	}
	actions, err := sn.GetActionDefinitions()
	if err != nil {
		return nil, fmt.Errorf("loading the Project namespace actions: %w", err)
	}

	principal := model.Principal.ValueString()
	configPerms := map[string]string{}
	if diags := model.Permissions.ElementsAs(ctx, &configPerms, false); diags.HasError() {
		return nil, fmt.Errorf("reading permissions from plan")
	}

	replace := model.Replace.ValueBool()
	permMap := projectPermissionsWantedACE(configPerms, actions, replace)

	setPerm := []securityhelper.SetPrincipalPermission{
		{
			Replace: replace,
			PrincipalPermission: securityhelper.PrincipalPermission{
				SubjectDescriptor: principal,
				Permissions:       permMap,
			},
		},
	}

	if err := sn.SetPrincipalPermissions(&setPerm); err != nil {
		return nil, fmt.Errorf("setting principal permissions: %w", err)
	}

	interval := r.pollInterval
	if interval <= 0 {
		interval = projectPermissionsDefaultPollInterval
	}
	ace, err := projectPermissionsWaitForSync(ctx, timeout, interval, func() (*projectPermissionsACE, error) {
		return projectPermissionsReadACE(sn, r.client, principal)
	}, permMap)
	if err != nil {
		return nil, err
	}

	model.ID = types.StringValue(projectPermissionsID(model.ProjectID.ValueString(), principal))
	return ace, nil
}

// setComputedFromACE fills the computed attributes from what the ACL says.
// effective_permissions and inherited_permissions name the keys of permissions.
func (r *projectPermissionsFrameworkResource) setComputedFromACE(ctx context.Context, model *projectPermissionsModel, ace *projectPermissionsACE) diag.Diagnostics {
	var diags diag.Diagnostics
	configPerms := map[string]string{}
	diags.Append(model.Permissions.ElementsAs(ctx, &configPerms, false)...)
	if diags.HasError() {
		return diags
	}

	model.InheritPermissions = types.BoolNull()
	if ace.InheritPermissions != nil {
		model.InheritPermissions = types.BoolValue(*ace.InheritPermissions)
	}

	var d diag.Diagnostics
	model.EffectivePermissions, d = projectPermissionsMapValue(ctx, projectPermissionsRestrictTo(ace.Effective, configPerms))
	diags.Append(d...)
	model.InheritedPermissions, d = projectPermissionsMapValue(ctx, projectPermissionsRestrictTo(ace.Inherited, configPerms))
	diags.Append(d...)
	return diags
}

// projectPermissionsMapValue converts a string map; nil becomes a null map.
func projectPermissionsMapValue(ctx context.Context, in map[string]string) (types.Map, diag.Diagnostics) {
	if in == nil {
		return types.MapNull(types.StringType), nil
	}
	return types.MapValueFrom(ctx, types.StringType, in)
}

// ── Import ────────────────────────────────────────────────────────────────────

// ImportState adopts an existing entry. The id is "<token>/<principal>" with the
// project token "$PROJECT:vstfs:///Classification/TeamProject/<project id>". The
// token holds slashes, so the principal is cut off at the last one. permissions
// is filled with every permission the entry sets (allow or deny), because Read
// only reports the keys the state already declares.
func (r *projectPermissionsFrameworkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_project_permissions ImportState: provider client not configured")
		return
	}

	projectID, principal, err := projectPermissionsParseID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}

	model := projectPermissionsModel{ProjectID: types.StringValue(projectID), Principal: types.StringValue(principal)}
	sn, err := r.newSecurityNamespace(&model)
	if err != nil {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("creating security namespace: %s", err))
		return
	}
	ace, err := projectPermissionsReadACE(sn, r.client, principal)
	if err != nil {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	if !ace.PrincipalFound {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("no active identity exists for the principal %q", principal))
		return
	}
	if !ace.ACEFound {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("the project %s holds no access control entry for the principal %q", projectID, principal))
		return
	}

	permMap, diags := types.MapValueFrom(ctx, types.StringType, projectPermissionsOnlySet(ace.Explicit))
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("principal"), principal)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("permissions"), permMap)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("replace"), true)...)
}

// ── Inline plan modifiers ─────────────────────────────────────────────────────

// ppRequiresReplaceString forces resource replacement when a string attribute changes.
func ppRequiresReplaceString() planmodifier.String {
	return ppRequiresReplaceStringModifier{}
}

type ppRequiresReplaceStringModifier struct{}

func (m ppRequiresReplaceStringModifier) Description(_ context.Context) string {
	return "Forces replacement when the value changes."
}

func (m ppRequiresReplaceStringModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m ppRequiresReplaceStringModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.StateValue.IsNull() && !req.PlanValue.Equal(req.StateValue) {
		resp.RequiresReplace = true
	}
}

// ppUseStateForUnknownString keeps the prior state value when the plan value is unknown (computed).
func ppUseStateForUnknownString() planmodifier.String {
	return ppUseStateForUnknownStringModifier{}
}

type ppUseStateForUnknownStringModifier struct{}

func (m ppUseStateForUnknownStringModifier) Description(_ context.Context) string {
	return "Use state value when plan value is unknown."
}

func (m ppUseStateForUnknownStringModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m ppUseStateForUnknownStringModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// ppStaticBool provides a schema default value for a bool attribute.
func ppStaticBool(val bool) defaults.Bool {
	return ppStaticBoolDefault{value: val}
}

type ppStaticBoolDefault struct {
	value bool
}

func (d ppStaticBoolDefault) Description(_ context.Context) string {
	return fmt.Sprintf("Defaults to %v.", d.value)
}

func (d ppStaticBoolDefault) MarkdownDescription(ctx context.Context) string {
	return d.Description(ctx)
}

func (d ppStaticBoolDefault) DefaultBool(_ context.Context, _ defaults.BoolRequest, resp *defaults.BoolResponse) {
	resp.PlanValue = types.BoolValue(d.value)
}
