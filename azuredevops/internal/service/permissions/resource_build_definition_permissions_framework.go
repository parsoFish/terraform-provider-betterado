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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ resource.Resource                = &buildDefinitionPermissionsFrameworkResource{}
	_ resource.ResourceWithImportState = &buildDefinitionPermissionsFrameworkResource{}
)

// buildDefinitionPermissionsDefaultTimeout bounds how long Create and Update wait for
// the service to report the permissions that were written.
const buildDefinitionPermissionsDefaultTimeout = 10 * time.Minute

var (
	buildDefinitionPermissionsUUIDRegex     = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	buildDefinitionPermissionsNotBlankRegex = regexp.MustCompile(`\S`)
)

type buildDefinitionPermissionsFrameworkResource struct {
	client *client.AggregatedClient
}

// NewBuildDefinitionPermissionsResource returns a new framework resource for betterado_build_definition_permissions.
func NewBuildDefinitionPermissionsResource() resource.Resource {
	return &buildDefinitionPermissionsFrameworkResource{}
}

type buildDefinitionPermissionsModel struct {
	ID                   types.String   `tfsdk:"id"`
	ProjectID            types.String   `tfsdk:"project_id"`
	BuildDefinitionID    types.String   `tfsdk:"build_definition_id"`
	Principal            types.String   `tfsdk:"principal"`
	Permissions          types.Map      `tfsdk:"permissions"`
	Replace              types.Bool     `tfsdk:"replace"`
	InheritPermissions   types.Bool     `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map      `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map      `tfsdk:"inherited_permissions"`
	Timeouts             timeouts.Value `tfsdk:"timeouts"`
}

func (r *buildDefinitionPermissionsFrameworkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_definition_permissions"
}

func (r *buildDefinitionPermissionsFrameworkResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages build definition ACL permissions in Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				// No UseStateForUnknown: the token holds the folder of the definition, so
				// the ID changes when the definition moves to another folder.
				Computed:    true,
				Description: "`<acl token>/<principal>`; the token is `<project id>/[<folder>/]<build definition id>`.",
			},
			"project_id": schema.StringAttribute{
				Required: true,
				PlanModifiers: []planmodifier.String{
					ppRequiresReplaceString(),
				},
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"build_definition_id": schema.StringAttribute{
				Required: true,
				PlanModifiers: []planmodifier.String{
					ppRequiresReplaceString(),
				},
			},
			"principal": schema.StringAttribute{
				Required: true,
				PlanModifiers: []planmodifier.String{
					ppRequiresReplaceString(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(buildDefinitionPermissionsNotBlankRegex, "must not be empty or consist entirely of whitespace"),
				},
			},
			"permissions": schema.MapAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "Permission name to `allow`, `deny` or `notset` (any letter case).",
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
				Default:     ppStaticBool(true),
				Description: "When true (the default) permissions the principal holds on this token that `permissions` does not name are cleared; when false they are kept and only the named ones change.",
			},
			"inherit_permissions": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the ACL of this token inherits permissions from its parent token. It is a property of the token, not of the principal; manage it with `betterado_security_acl`.",
			},
			"effective_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The permissions the principal ends up with on this token (explicit and inherited, combined): every permission of the namespace mapped to `allow`, `deny` or `notset`.",
			},
			"inherited_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The permissions the principal inherits from parent tokens: every permission of the namespace mapped to `allow`, `deny` or `notset`.",
			},
			"timeouts": timeouts.Attributes(ctx, timeouts.Opts{
				Create: true,
				Update: true,
			}),
		},
	}
}

func (r *buildDefinitionPermissionsFrameworkResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *buildDefinitionPermissionsFrameworkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model buildDefinitionPermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, diags := model.Timeouts.Create(ctx, buildDefinitionPermissionsDefaultTimeout)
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

func (r *buildDefinitionPermissionsFrameworkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model buildDefinitionPermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	token, err := buildDefinitionPermissionsToken(ctx, r.client, model.ProjectID.ValueString(), model.BuildDefinitionID.ValueString())
	if utils.ResponseWasNotFound(err) {
		log.Printf("[INFO] betterado_build_definition_permissions: build definition %s not found; removing from state", model.BuildDefinitionID.ValueString())
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("getting build definition: %s", err))
		return
	}
	sn, err := newBuildDefinitionPermissionsNamespace(r.client, token)
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	details, err := sn.GetPrincipalACEDetails(model.Principal.ValueString())
	if utils.ResponseWasNotFound(err) {
		log.Printf("[INFO] betterado_build_definition_permissions: ACL token %q not found; removing from state", sn.GetToken())
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	if !details.ACLExists {
		log.Printf("[INFO] betterado_build_definition_permissions: ACL token %q not found; removing from state", sn.GetToken())
		resp.State.RemoveResource(ctx)
		return
	}
	configPerms := map[string]string{}
	resp.Diagnostics.Append(model.Permissions.ElementsAs(ctx, &configPerms, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(buildDefinitionPermissionsSetManaged(ctx, &model, details, configPerms)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *buildDefinitionPermissionsFrameworkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var model buildDefinitionPermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, diags := model.Timeouts.Update(ctx, buildDefinitionPermissionsDefaultTimeout)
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

func (r *buildDefinitionPermissionsFrameworkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model buildDefinitionPermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	token, err := buildDefinitionPermissionsToken(ctx, r.client, model.ProjectID.ValueString(), model.BuildDefinitionID.ValueString())
	if utils.ResponseWasNotFound(err) {
		// The build definition is gone, and its permissions went with it.
		log.Printf("[INFO] betterado_build_definition_permissions: build definition %s not found; nothing to remove", model.BuildDefinitionID.ValueString())
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("getting build definition: %s", err))
		return
	}
	sn, err := newBuildDefinitionPermissionsNamespace(r.client, token)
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

// ImportState adopts an existing ACE. The ID is "<acl token>/<principal descriptor>"
// (the token holds slashes, so it is split at the last one). Read only returns the
// permissions that state names, so the import itself names every permission the ACE
// sets (allow or deny).
func (r *buildDefinitionPermissionsFrameworkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, buildDefinitionID, principal, err := parseBuildDefinitionPermissionsID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", err.Error())
		return
	}
	token, err := buildDefinitionPermissionsToken(ctx, r.client, projectID, buildDefinitionID)
	if err != nil {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("getting build definition: %s", err))
		return
	}
	sn, err := newBuildDefinitionPermissionsNamespace(r.client, token)
	if err != nil {
		resp.Diagnostics.AddError("Import error", err.Error())
		return
	}
	details, err := sn.GetPrincipalACEDetails(principal)
	if err != nil {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	if !details.ACLExists {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("ACL token %q has no access control list", token))
		return
	}
	model := buildDefinitionPermissionsModel{
		ID:                types.StringValue(fmt.Sprintf("%s/%s", token, principal)),
		ProjectID:         types.StringValue(projectID),
		BuildDefinitionID: types.StringValue(buildDefinitionID),
		Principal:         types.StringValue(principal),
		Replace:           types.BoolValue(true),
		Timeouts: timeouts.Value{Object: types.ObjectNull(map[string]attr.Type{
			"create": types.StringType,
			"update": types.StringType,
		})},
	}
	set := map[string]string{}
	for action, perm := range details.Explicit {
		if perm != securityhelper.PermissionTypeValues.NotSet {
			set[string(action)] = string(perm)
		}
	}
	resp.Diagnostics.Append(buildDefinitionPermissionsSetManaged(ctx, &model, details, set)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
