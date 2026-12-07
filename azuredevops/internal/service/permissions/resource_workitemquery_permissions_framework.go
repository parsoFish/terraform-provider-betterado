package permissions

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

var (
	_ resource.Resource                = &workitemqueryPermissionsFrameworkResource{}
	_ resource.ResourceWithImportState = &workitemqueryPermissionsFrameworkResource{}
)

type workitemqueryPermissionsFrameworkResource struct {
	client *client.AggregatedClient
}

// NewWorkItemQueryPermissionsResource returns a new framework resource for betterado_workitemquery_permissions.
func NewWorkItemQueryPermissionsResource() resource.Resource {
	return &workitemqueryPermissionsFrameworkResource{}
}

type workitemqueryPermissionsModel struct {
	ID                   types.String   `tfsdk:"id"`
	ProjectID            types.String   `tfsdk:"project_id"`
	Path                 types.String   `tfsdk:"path"`
	Principal            types.String   `tfsdk:"principal"`
	Permissions          types.Map      `tfsdk:"permissions"`
	Replace              types.Bool     `tfsdk:"replace"`
	InheritPermissions   types.Bool     `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map      `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map      `tfsdk:"inherited_permissions"`
	Timeouts             timeouts.Value `tfsdk:"timeouts"`
}

func (r *workitemqueryPermissionsFrameworkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemquery_permissions"
}

func (r *workitemqueryPermissionsFrameworkResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the permissions of one principal on a work item query folder (or on the project's query root) in Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<acl token>/<principal>`; the token holds slashes, the principal descriptor none.",
				PlanModifiers: []planmodifier.String{
					ppUseStateForUnknownString(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
				PlanModifiers: []planmodifier.String{
					ppRequiresReplaceString(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(workitemqueryPermissionsUUIDRegex, "must be a valid UUID"),
				},
			},
			"path": schema.StringAttribute{
				Optional:    true,
				Description: "The path of the query folder below `Shared Queries` (`/` is `Shared Queries` itself). Without it the permissions are set on the project's query root.",
				PlanModifiers: []planmodifier.String{
					ppRequiresReplaceString(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						regexp.MustCompile(`^$|\S`),
						"must not consist entirely of whitespace",
					),
				},
			},
			"principal": schema.StringAttribute{
				Required:    true,
				Description: "The subject descriptor of the user or group.",
				PlanModifiers: []planmodifier.String{
					ppRequiresReplaceString(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						workitemqueryPermissionsNotBlankRegex,
						"must not be empty or consist entirely of whitespace",
					),
				},
			},
			"permissions": schema.MapAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "The permissions to set, by name: each is `allow`, `deny` or `notset` (any case; the case written in the configuration is kept).",
				Validators: []validator.Map{
					mapvalidator.ValueStringsAre(
						stringvalidator.OneOfCaseInsensitive(
							string(securityhelper.PermissionTypeValues.Allow),
							string(securityhelper.PermissionTypeValues.Deny),
							workitemqueryPermissionNotSet,
						),
					),
				},
			},
			"replace": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     ppStaticBool(true),
				Description: "With `true` (the default) the principal's entry on the query folder is replaced: permissions not named in `permissions` are cleared. With `false` the named permissions are merged into the existing entry and every other permission is left as it is.",
			},
			"inherit_permissions": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the ACL of the query folder inherits permissions from its parent. It is a property of the folder, not of the principal; `betterado_security_acl` changes it. Null when the folder has no ACL.",
			},
			"effective_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The explicit and inherited permissions combined, as the service resolves them: every permission of the namespace mapped to `allow`, `deny` or `notset`. Null when the service sends no extended information.",
			},
			"inherited_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The permissions the principal inherits from parent folders: every permission of the namespace mapped to `allow`, `deny` or `notset`. Null when the service sends no extended information.",
			},
			"timeouts": timeouts.Attributes(ctx, timeouts.Opts{
				Create: true,
				Update: true,
			}),
		},
	}
}

func (r *workitemqueryPermissionsFrameworkResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *workitemqueryPermissionsFrameworkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model workitemqueryPermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, diags := model.Timeouts.Create(ctx, workitemqueryPermissionsDefaultTimeout)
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

func (r *workitemqueryPermissionsFrameworkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model workitemqueryPermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The token comes from the ID, not from a lookup of the query it was derived
	// from: a query deleted outside Terraform must not make Read fail.
	token, principal, err := workitemqueryPermissionsSplitID(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	gone, err := workitemqueryPermissionsParentGone(ctx, r.client, token)
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	if gone {
		log.Printf("[INFO] betterado_workitemquery_permissions: the query behind ACL token %q is gone; removing from state", token)
		resp.State.RemoveResource(ctx)
		return
	}
	sn, err := newWorkItemQueryPermissionsNamespaceForToken(r.client, token)
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	ace, err := workitemqueryPermissionsReadACE(ctx, r.client, sn, principal)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	if !ace.PrincipalFound {
		log.Printf("[INFO] betterado_workitemquery_permissions: principal %q is gone; removing from state", principal)
		resp.State.RemoveResource(ctx)
		return
	}
	managed := map[string]string{}
	resp.Diagnostics.Append(model.Permissions.ElementsAs(ctx, &managed, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	permMap, diags := types.MapValueFrom(ctx, types.StringType, workitemqueryPermissionsKeepCase(managed, ace.Explicit))
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(workitemqueryPermissionsSetComputed(ctx, &model, ace)...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.Permissions = permMap
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *workitemqueryPermissionsFrameworkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var model workitemqueryPermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, diags := model.Timeouts.Update(ctx, workitemqueryPermissionsDefaultTimeout)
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

func (r *workitemqueryPermissionsFrameworkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model workitemqueryPermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	token, principal, err := workitemqueryPermissionsSplitID(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Delete error", err.Error())
		return
	}
	// Permissions on a query that is already gone went with it.
	gone, err := workitemqueryPermissionsParentGone(ctx, r.client, token)
	if err != nil {
		resp.Diagnostics.AddError("Delete error", err.Error())
		return
	}
	if gone {
		return
	}
	sn, err := newWorkItemQueryPermissionsNamespaceForToken(r.client, token)
	if err != nil {
		resp.Diagnostics.AddError("Delete error", err.Error())
		return
	}
	ace, err := workitemqueryPermissionsReadACE(ctx, r.client, sn, principal)
	if err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	if !ace.PrincipalFound || !ace.ACLExists {
		return
	}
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

// workitemqueryPermissionsSetComputed fills the attributes the service reports.
func workitemqueryPermissionsSetComputed(ctx context.Context, model *workitemqueryPermissionsModel, ace *workitemqueryPermissionsACE) diag.Diagnostics {
	var diags, d diag.Diagnostics
	model.InheritPermissions = types.BoolNull()
	if ace.Inherit != nil {
		model.InheritPermissions = types.BoolValue(*ace.Inherit)
	}
	model.EffectivePermissions, d = workitemqueryPermissionsMapValue(ctx, ace.Effective)
	diags.Append(d...)
	model.InheritedPermissions, d = workitemqueryPermissionsMapValue(ctx, ace.Inherited)
	diags.Append(d...)
	return diags
}

// ImportState adopts an existing entry. The ID is the resource ID
// ("$/<project id>[/<query id>...]/<principal>") or "<project id>[/<path>]/<principal>".
// Every permission the entry sets (allow or deny) becomes part of `permissions`.
func (r *workitemqueryPermissionsFrameworkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parsed, err := workitemqueryPermissionsParseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	queryPath, sn, err := r.importNamespace(ctx, parsed)
	if err != nil {
		resp.Diagnostics.AddError("Import error", err.Error())
		return
	}
	ace, err := workitemqueryPermissionsReadACE(ctx, r.client, sn, parsed.Principal)
	if err != nil {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	if !ace.PrincipalFound {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("the service knows no identity for principal %q", parsed.Principal))
		return
	}
	set := map[string]string{}
	for action, perm := range ace.Explicit {
		if perm != workitemqueryPermissionNotSet {
			set[action] = perm
		}
	}
	model := workitemqueryPermissionsModel{
		ID:        types.StringValue(fmt.Sprintf("%s/%s", sn.GetToken(), parsed.Principal)),
		ProjectID: types.StringValue(parsed.ProjectID),
		Path:      types.StringNull(),
		Principal: types.StringValue(parsed.Principal),
		Replace:   types.BoolValue(true),
		Timeouts:  workitemqueryPermissionsNullTimeouts(),
	}
	if queryPath != "" {
		model.Path = types.StringValue(queryPath)
	}
	var diags diag.Diagnostics
	model.Permissions, diags = types.MapValueFrom(ctx, types.StringType, set)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(workitemqueryPermissionsSetComputed(ctx, &model, ace)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// importNamespace resolves the namespace of an import ID and the `path` value the
// imported resource gets ("" for the project's query root, "/" for Shared Queries).
func (r *workitemqueryPermissionsFrameworkResource) importNamespace(ctx context.Context, parsed workitemqueryPermissionsImportID) (string, *securityhelper.SecurityNamespace, error) {
	if !parsed.FromToken {
		queryPath := strings.Join(parsed.Segments, "/")
		sn, err := newWorkItemQueryPermissionsNamespaceForPath(ctx, r.client, parsed.ProjectID, queryPath)
		return queryPath, sn, err
	}
	token := workitemqueryPermissionsTokenPrefix + strings.Join(append([]string{parsed.ProjectID}, parsed.Segments...), "/")
	names := make([]string, 0, len(parsed.Segments))
	for i, id := range parsed.Segments {
		if i == 0 {
			continue // Shared Queries, the root every path is relative to
		}
		query, err := r.client.WorkItemTrackingClient.GetQuery(ctx, workitemtracking.GetQueryArgs{Project: &parsed.ProjectID, Query: &id})
		if err != nil {
			return "", nil, fmt.Errorf("looking up query %s of the token: %w", id, err)
		}
		if query == nil || query.Name == nil {
			return "", nil, fmt.Errorf("query %s of the token has no name", id)
		}
		names = append(names, *query.Name)
	}
	queryPath := strings.Join(names, "/")
	if len(parsed.Segments) == 1 {
		queryPath = "/"
	}
	sn, err := newWorkItemQueryPermissionsNamespaceForToken(r.client, token)
	return queryPath, sn, err
}
