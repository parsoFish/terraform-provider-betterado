package permissions

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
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
	_ resource.Resource                = &releaseDefinitionPermissionsFrameworkResource{}
	_ resource.ResourceWithImportState = &releaseDefinitionPermissionsFrameworkResource{}
)

const (
	// releaseDefinitionPermissionsDefaultTimeout bounds the wait for the service to
	// reflect a write; the `timeouts` block overrides it.
	releaseDefinitionPermissionsDefaultTimeout = 5 * time.Minute
	// releaseDefinitionPermissionsPollInterval is the pause between two reads of the ACL.
	releaseDefinitionPermissionsPollInterval = 3 * time.Second
)

// releaseDefinitionPermissionsFrameworkResource is the terraform-plugin-framework
// implementation of betterado_release_definition_permissions.
type releaseDefinitionPermissionsFrameworkResource struct {
	client *client.AggregatedClient
	// pollInterval overrides releaseDefinitionPermissionsPollInterval when non-zero.
	pollInterval time.Duration
}

// NewReleaseDefinitionPermissionsResource returns a new framework resource for
// betterado_release_definition_permissions.
func NewReleaseDefinitionPermissionsResource() resource.Resource {
	return &releaseDefinitionPermissionsFrameworkResource{}
}

// ── Model ─────────────────────────────────────────────────────────────────────

type releaseDefinitionPermissionsModel struct {
	ID                  types.String   `tfsdk:"id"`
	ProjectID           types.String   `tfsdk:"project_id"`
	Principal           types.String   `tfsdk:"principal"`
	ReleaseDefinitionID types.Int64    `tfsdk:"release_definition_id"`
	Permissions         types.Map      `tfsdk:"permissions"`
	Replace             types.Bool     `tfsdk:"replace"`
	InheritPermissions  types.Bool     `tfsdk:"inherit_permissions"`
	EffectivePerms      types.Map      `tfsdk:"effective_permissions"`
	InheritedPerms      types.Map      `tfsdk:"inherited_permissions"`
	Timeouts            timeouts.Value `tfsdk:"timeouts"`
}

// ── Metadata / Schema ─────────────────────────────────────────────────────────

func (r *releaseDefinitionPermissionsFrameworkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_definition_permissions"
}

func (r *releaseDefinitionPermissionsFrameworkResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages release definition ACL permissions in Azure DevOps (ReleaseManagement2 security namespace).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The resource ID, formed as `<token>/<principal>`.",
				PlanModifiers: []planmodifier.String{
					rdpUseStateForUnknownString(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the Azure DevOps project.",
				PlanModifiers: []planmodifier.String{
					rdpRequiresReplaceString(),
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
					rdpRequiresReplaceString(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						regexp.MustCompile(`\S`),
						"must not be empty or consist entirely of whitespace",
					),
				},
			},
			"release_definition_id": schema.Int64Attribute{
				Optional:    true,
				Description: "The ID of the release definition. If omitted, permissions apply at project level.",
				PlanModifiers: []planmodifier.Int64{
					rdpRequiresReplaceInt64(),
				},
			},
			"permissions": schema.MapAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "Map of permission bit names to `allow`, `deny`, or `notset`. The values are matched case-insensitively and kept as written.",
				Validators: []validator.Map{
					mapvalidator.ValueStringsAre(
						stringvalidator.OneOfCaseInsensitive(
							string(securityhelper.PermissionTypeValues.Allow),
							string(securityhelper.PermissionTypeValues.Deny),
							string(securityhelper.PermissionTypeValues.NotSet),
						),
					),
				},
			},
			"replace": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     rdpStaticBool(true),
				Description: "If true (default), the principal's entry on the token is replaced: permissions not listed in `permissions` are cleared. If false, the listed permissions are merged into the entry the principal already holds.",
			},
			"inherit_permissions": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the token inherits permissions from its parent. A property of the token, not of the principal; it is changed with `betterado_security_acl`.",
			},
			"effective_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The permissions listed in `permissions`, as the principal effectively holds them on the token once inheritance is resolved: `allow`, `deny` or `notset`.",
			},
			"inherited_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The permissions listed in `permissions`, as the principal inherits them from the parent token: `allow`, `deny` or `notset`.",
			},
			"timeouts": timeouts.Attributes(ctx, timeouts.Opts{
				Create: true,
				Update: true,
			}),
		},
	}
}

// ── Provider data injection ───────────────────────────────────────────────────

func (r *releaseDefinitionPermissionsFrameworkResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *releaseDefinitionPermissionsFrameworkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_definition_permissions Create: provider client not configured")
		return
	}

	var model releaseDefinitionPermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	timeout, diags := model.Timeouts.Create(ctx, releaseDefinitionPermissionsDefaultTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.applyPermissions(ctx, &model, timeout); err != nil {
		resp.Diagnostics.AddError("Create error", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Read ──────────────────────────────────────────────────────────────────────

func (r *releaseDefinitionPermissionsFrameworkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_definition_permissions Read: provider client not configured")
		return
	}

	var model releaseDefinitionPermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	sn, err := r.newSecurityNamespace(&model)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("creating security namespace: %s", err))
		return
	}

	info, err := sn.GetPrincipalACLInfo(&[]string{model.Principal.ValueString()})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	if info == nil {
		log.Printf("[INFO] Permissions for ACL token %q not found. Removing from state", sn.GetToken())
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(releaseDefinitionPermissionsFlatten(ctx, &model, info)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Update ────────────────────────────────────────────────────────────────────

func (r *releaseDefinitionPermissionsFrameworkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_definition_permissions Update: provider client not configured")
		return
	}

	var model releaseDefinitionPermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	timeout, diags := model.Timeouts.Update(ctx, releaseDefinitionPermissionsDefaultTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.applyPermissions(ctx, &model, timeout); err != nil {
		resp.Diagnostics.AddError("Update error", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Delete ────────────────────────────────────────────────────────────────────

func (r *releaseDefinitionPermissionsFrameworkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_definition_permissions Delete: provider client not configured")
		return
	}

	var model releaseDefinitionPermissionsModel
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

// newSecurityNamespace builds a SecurityNamespace for the ReleaseManagement2
// namespace using the token derived from model.
// The TokenCreatorFunc signature requires *schema.ResourceData but this framework
// resource bypasses SDKv2 — we pass nil for d and capture the token via closure.
func (r *releaseDefinitionPermissionsFrameworkResource) newSecurityNamespace(model *releaseDefinitionPermissionsModel) (*securityhelper.SecurityNamespace, error) {
	return newReleaseDefinitionPermissionsNamespace(r.client, model)
}

// newReleaseDefinitionPermissionsNamespace is newSecurityNamespace for the resource and
// the data source alike.
func newReleaseDefinitionPermissionsNamespace(c *client.AggregatedClient, model *releaseDefinitionPermissionsModel) (*securityhelper.SecurityNamespace, error) {
	token := buildReleaseDefinitionToken(model)
	return securityhelper.NewSecurityNamespace(
		nil,
		c,
		securityhelper.SecurityNamespaceIDValues.ReleaseManagement2,
		// TokenCreatorFunc — ignores *sdkschema.ResourceData (nil); returns captured token.
		func(_ *sdkschema.ResourceData, _ *client.AggregatedClient) (string, error) {
			return token, nil
		},
	)
}

// buildReleaseDefinitionToken produces the ACL token in the confirmed format:
//
//	Definition-level: "{projectId}/{releaseDefinitionId}"
//	Project-level:    "{projectId}"
func buildReleaseDefinitionToken(model *releaseDefinitionPermissionsModel) string {
	if model.ReleaseDefinitionID.IsNull() || model.ReleaseDefinitionID.IsUnknown() {
		return model.ProjectID.ValueString()
	}
	return fmt.Sprintf("%s/%d", model.ProjectID.ValueString(), model.ReleaseDefinitionID.ValueInt64())
}

// applyPermissions writes the permissions, then reads the ACL until the service
// reports what was written, and builds the state from that read. The service is
// eventually consistent after a write, so a read issued straight after it can still
// show the old entry. It fails with a clear error when the timeout passes first.
func (r *releaseDefinitionPermissionsFrameworkResource) applyPermissions(ctx context.Context, model *releaseDefinitionPermissionsModel, timeout time.Duration) error {
	sn, err := r.newSecurityNamespace(model)
	if err != nil {
		return fmt.Errorf("creating security namespace: %w", err)
	}

	principal := model.Principal.ValueString()
	configPerms := map[string]string{}
	if diags := model.Permissions.ElementsAs(ctx, &configPerms, false); diags.HasError() {
		return fmt.Errorf("reading permissions from plan")
	}

	replace := model.Replace.ValueBool()

	permMap := make(map[securityhelper.ActionName]securityhelper.PermissionType, len(configPerms))
	for k, v := range configPerms {
		permMap[securityhelper.ActionName(k)] = securityhelper.PermissionType(v)
	}

	setPerm := []securityhelper.SetPrincipalPermission{
		{
			Replace: replace,
			// A replace starts the entry from nothing, so permissions the config does
			// not list are cleared, as they are by betterado_security_acl.
			DiscardExisting: replace,
			PrincipalPermission: securityhelper.PrincipalPermission{
				SubjectDescriptor: principal,
				Permissions:       permMap,
			},
		},
	}

	if err := sn.SetPrincipalPermissions(&setPerm); err != nil {
		return fmt.Errorf("setting principal permissions: %w", err)
	}

	interval := r.pollInterval
	if interval <= 0 {
		interval = releaseDefinitionPermissionsPollInterval
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	for {
		info, err := sn.GetPrincipalACLInfo(&[]string{principal})
		if err != nil {
			return fmt.Errorf("polling permissions: %w", err)
		}
		if releaseDefinitionPermissionsReflect(info, principal, permMap) {
			if diags := releaseDefinitionPermissionsFlatten(ctx, model, info); diags.HasError() {
				return fmt.Errorf("building state from the ACL: %s", diags.Errors()[0].Detail())
			}
			// Set the resource ID: "<token>/<principal>"
			model.ID = types.StringValue(fmt.Sprintf("%s/%s", sn.GetToken(), principal))
			return nil
		}
		select {
		case <-waitCtx.Done():
			return fmt.Errorf("timed out after %s waiting for the service to reflect the permissions written for principal %q on token %q: %w", timeout, principal, sn.GetToken(), waitCtx.Err())
		case <-time.After(interval):
		}
	}
}

// releaseDefinitionPermissionsReflect reports whether the principal's entry on the ACL
// holds every permission in want (compared case-insensitively). A principal with no
// entry on the token holds nothing, which reflects a want of only `notset`.
func releaseDefinitionPermissionsReflect(info *securityhelper.ACLInfo, principal string, want map[securityhelper.ActionName]securityhelper.PermissionType) bool {
	entry, _ := releaseDefinitionPermissionsEntry(info, principal)
	for key, w := range want {
		got, found := entry.Explicit[key]
		if !found {
			got = securityhelper.PermissionTypeValues.NotSet
		}
		if !strings.EqualFold(string(w), string(got)) {
			return false
		}
	}
	return true
}

// ── Inline plan modifiers ─────────────────────────────────────────────────────

// rdpRequiresReplaceString forces resource replacement when a string attribute changes.
func rdpRequiresReplaceString() planmodifier.String {
	return rdpRequiresReplaceStringModifier{}
}

type rdpRequiresReplaceStringModifier struct{}

func (m rdpRequiresReplaceStringModifier) Description(_ context.Context) string {
	return "Forces replacement when the value changes."
}

func (m rdpRequiresReplaceStringModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m rdpRequiresReplaceStringModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.StateValue.IsNull() && !req.PlanValue.Equal(req.StateValue) {
		resp.RequiresReplace = true
	}
}

// rdpUseStateForUnknownString keeps the prior state value when the plan value is unknown (computed).
func rdpUseStateForUnknownString() planmodifier.String {
	return rdpUseStateForUnknownStringModifier{}
}

type rdpUseStateForUnknownStringModifier struct{}

func (m rdpUseStateForUnknownStringModifier) Description(_ context.Context) string {
	return "Use state value when plan value is unknown."
}

func (m rdpUseStateForUnknownStringModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m rdpUseStateForUnknownStringModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// rdpRequiresReplaceInt64 forces resource replacement when an int64 attribute changes.
func rdpRequiresReplaceInt64() planmodifier.Int64 {
	return rdpRequiresReplaceInt64Modifier{}
}

type rdpRequiresReplaceInt64Modifier struct{}

func (m rdpRequiresReplaceInt64Modifier) Description(_ context.Context) string {
	return "Forces replacement when the value changes."
}

func (m rdpRequiresReplaceInt64Modifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m rdpRequiresReplaceInt64Modifier) PlanModifyInt64(_ context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if !req.StateValue.IsNull() && !req.PlanValue.Equal(req.StateValue) {
		resp.RequiresReplace = true
	}
}

// rdpStaticBool provides a schema default value for a bool attribute.
func rdpStaticBool(val bool) defaults.Bool {
	return rdpStaticBoolDefault{value: val}
}

type rdpStaticBoolDefault struct {
	value bool
}

func (d rdpStaticBoolDefault) Description(_ context.Context) string {
	return fmt.Sprintf("Defaults to %v.", d.value)
}

func (d rdpStaticBoolDefault) MarkdownDescription(ctx context.Context) string {
	return d.Description(ctx)
}

func (d rdpStaticBoolDefault) DefaultBool(_ context.Context, _ defaults.BoolRequest, resp *defaults.BoolResponse) {
	resp.PlanValue = types.BoolValue(d.value)
}
