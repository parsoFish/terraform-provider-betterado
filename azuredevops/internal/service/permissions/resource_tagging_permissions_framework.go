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
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	sdkschema "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

var (
	_ resource.Resource                = &taggingPermissionsFrameworkResource{}
	_ resource.ResourceWithImportState = &taggingPermissionsFrameworkResource{}
)

var taggingUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type taggingPermissionsFrameworkResource struct {
	client *client.AggregatedClient
	// pollInterval is the pause between reads while waiting for a write to show.
	// Zero means taggingDefaultPollInterval; tests shorten it.
	pollInterval time.Duration
}

// NewTaggingPermissionsResource returns a new framework resource for betterado_tagging_permissions.
func NewTaggingPermissionsResource() resource.Resource {
	return &taggingPermissionsFrameworkResource{}
}

type taggingPermissionsModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	Principal   types.String `tfsdk:"principal"`
	Permissions types.Map    `tfsdk:"permissions"`
	Replace     types.Bool   `tfsdk:"replace"`

	InheritPermissions types.Bool     `tfsdk:"inherit_permissions"`
	EffectivePerms     types.Map      `tfsdk:"effective_permissions"`
	InheritedPerms     types.Map      `tfsdk:"inherited_permissions"`
	Timeouts           timeouts.Value `tfsdk:"timeouts"`
}

func (r *taggingPermissionsFrameworkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tagging_permissions"
}

func (r *taggingPermissionsFrameworkResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the tagging permissions of one principal on a project (or the organisation root) in Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					ppUseStateForUnknownString(),
				},
			},
			"project_id": schema.StringAttribute{
				Optional: true,
				PlanModifiers: []planmodifier.String{
					ppRequiresReplaceString(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(taggingUUIDPattern, "must be a valid UUID"),
				},
			},
			"principal": schema.StringAttribute{
				Required: true,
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
				Description: "Map of tagging action name to `allow`, `deny` or `notset` (any letter case; the value reads back as written).",
				Validators: []validator.Map{
					mapvalidator.ValueStringsAre(
						stringvalidator.OneOfCaseInsensitive(taggingPermissionAllow, taggingPermissionDeny, taggingPermissionNotSet),
					),
				},
			},
			"replace": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     ppStaticBool(true),
				Description: "When true (the default) the principal's entry is replaced: permissions not named in `permissions` are cleared. When false the entry is merged and unnamed permissions are kept.",
			},
			"inherit_permissions": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the token inherits permissions from its parent. A property of the token, not of the principal; managed with `betterado_security_acl`.",
			},
			"effective_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Every tagging action the principal effectively holds on the token after inheritance is resolved: `allow`, `deny` or `notset`.",
			},
			"inherited_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Every tagging action the principal inherits on the token: `allow`, `deny` or `notset`.",
			},
			"timeouts": timeouts.Attributes(ctx, timeouts.Opts{
				Create:            true,
				Update:            true,
				CreateDescription: "How long to wait for a write to be reflected by the service (default 5m).",
				UpdateDescription: "How long to wait for a write to be reflected by the service (default 5m).",
			}),
		},
	}
}

func (r *taggingPermissionsFrameworkResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	r.client = c
}

func (r *taggingPermissionsFrameworkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model taggingPermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, diags := model.Timeouts.Create(ctx, taggingDefaultWriteTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	info, err := r.applyPermissions(ctx, &model, timeout)
	if err != nil {
		resp.Diagnostics.AddError("Create error", err.Error())
		return
	}
	resp.Diagnostics.Append(r.fillState(ctx, &model, info)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *taggingPermissionsFrameworkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model taggingPermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	sn, err := r.newSecurityNamespace(&model)
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	info, found, err := taggingReadACE(ctx, r.client, sn, model.Principal.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	if !found {
		log.Printf("[INFO] betterado_tagging_permissions: ACL token %q or principal not found; removing from state", sn.GetToken())
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(r.fillState(ctx, &model, info)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *taggingPermissionsFrameworkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var model taggingPermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, diags := model.Timeouts.Update(ctx, taggingDefaultWriteTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	info, err := r.applyPermissions(ctx, &model, timeout)
	if err != nil {
		resp.Diagnostics.AddError("Update error", err.Error())
		return
	}
	resp.Diagnostics.Append(r.fillState(ctx, &model, info)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *taggingPermissionsFrameworkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model taggingPermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	sn, err := r.newSecurityNamespace(&model)
	if err != nil {
		resp.Diagnostics.AddError("Delete error", err.Error())
		return
	}
	principal := model.Principal.ValueString()
	configPerms := map[string]string{}
	resp.Diagnostics.Append(model.Permissions.ElementsAs(ctx, &configPerms, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	notsetMap := make(map[securityhelper.ActionName]securityhelper.PermissionType, len(configPerms))
	for action := range configPerms {
		notsetMap[securityhelper.ActionName(action)] = securityhelper.PermissionTypeValues.NotSet
	}
	setPerm := []securityhelper.SetPrincipalPermission{{
		Replace: true,
		PrincipalPermission: securityhelper.PrincipalPermission{
			SubjectDescriptor: principal,
			Permissions:       notsetMap,
		},
	}}
	if err := sn.SetPrincipalPermissions(&setPerm); err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("removing principal permissions: %s", err))
	}
}

// ImportState adopts an existing entry. The id is "<token>/<principal descriptor>",
// split at the last slash because the token itself contains slashes. Every allow and
// deny bit the entry holds becomes a managed permission, since Read only reports the
// permissions the state already names.
func (r *taggingPermissionsFrameworkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, principal, err := taggingParseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	model := taggingPermissionsModel{
		ProjectID: types.StringNull(),
		Principal: types.StringValue(principal),
	}
	if projectID != "" {
		model.ProjectID = types.StringValue(projectID)
	}
	sn, err := r.newSecurityNamespace(&model)
	if err != nil {
		resp.Diagnostics.AddError("Import error", err.Error())
		return
	}
	info, found, err := taggingReadACE(ctx, r.client, sn, principal)
	if err != nil {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("reading principal permissions: %s", err))
		return
	}
	if !found {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("no tagging permissions entry for principal %q on token %q", principal, sn.GetToken()))
		return
	}
	adopted := taggingSetBits(info.Explicit)
	if len(adopted) == 0 {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("principal %q holds no allow or deny permission on token %q: there is nothing to import", principal, sn.GetToken()))
		return
	}
	permMap, diags := taggingStringMap(ctx, adopted)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.Permissions = permMap
	model.Replace = types.BoolValue(true)
	model.ID = types.StringValue(fmt.Sprintf("%s/%s", sn.GetToken(), principal))
	resp.Diagnostics.Append(r.fillState(ctx, &model, info)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// A resource that is imported has no timeouts block until the configuration adds one.
	model.Timeouts = timeouts.Value{Object: types.ObjectNull(map[string]attr.Type{
		"create": types.StringType,
		"update": types.StringType,
	})}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *taggingPermissionsFrameworkResource) newSecurityNamespace(model *taggingPermissionsModel) (*securityhelper.SecurityNamespace, error) {
	token := ""
	if !model.ProjectID.IsNull() && !model.ProjectID.IsUnknown() {
		token = taggingTokenForProject(model.ProjectID.ValueString())
	}
	return securityhelper.NewSecurityNamespace(
		nil,
		r.client,
		securityhelper.SecurityNamespaceIDValues.Tagging,
		func(_ *sdkschema.ResourceData, _ *client.AggregatedClient) (string, error) {
			return token, nil
		},
	)
}
