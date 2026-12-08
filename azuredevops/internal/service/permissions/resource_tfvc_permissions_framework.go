package permissions

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	sdkschema "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ resource.Resource                = &tfvcPermissionsFrameworkResource{}
	_ resource.ResourceWithImportState = &tfvcPermissionsFrameworkResource{}
)

const (
	// tfvcPermissionsRootToken is the root of every version control token: "$/<project id>[/<path>]".
	tfvcPermissionsRootToken = "$/"
)

var (
	// tfvcPermissionsSyncTimeout bounds the wait for a written ACE to become readable. A variable so a
	// unit test can shorten it.
	tfvcPermissionsSyncTimeout = 2 * time.Minute
	// tfvcPermissionsPollInterval is the wait between two reads while the service catches up with a write.
	tfvcPermissionsPollInterval = 3 * time.Second

	tfvcPermissionsUUIDRE = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	// tfvcPermissionsPathRE rejects a path that is blank or a full server path ("$/...").
	tfvcPermissionsPathRE = regexp.MustCompile(`^[^$\s]`)
)

type tfvcPermissionsFrameworkResource struct {
	client *client.AggregatedClient
}

// NewTfvcPermissionsResource returns a new framework resource for betterado_tfvc_permissions.
func NewTfvcPermissionsResource() resource.Resource {
	return &tfvcPermissionsFrameworkResource{}
}

type tfvcPermissionsModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	Path        types.String `tfsdk:"path"`
	Principal   types.String `tfsdk:"principal"`
	Permissions types.Map    `tfsdk:"permissions"`
	Replace     types.Bool   `tfsdk:"replace"`
}

func (r *tfvcPermissionsFrameworkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tfvc_permissions"
}

func (r *tfvcPermissionsFrameworkResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the permissions of one principal on a path of the Team Foundation Version Control (TFVC) repository of a project: the VersionControlItems security namespace.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ACL token and the principal, as \"<token>/<principal>\".",
				PlanModifiers: []planmodifier.String{
					ppUseStateForUnknownString(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project that holds the TFVC repository.",
				PlanModifiers: []planmodifier.String{
					ppRequiresReplaceString(),
				},
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"path": schema.StringAttribute{
				Optional:    true,
				Description: "The path inside the project's TFVC repository, relative to the project root (for example \"src/app\"). Leave unset for the root of the project.",
				PlanModifiers: []planmodifier.String{
					ppRequiresReplaceString(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(tfvcPermissionsPathRE, "must be a path relative to the project root, not blank and not starting with \"$\""),
				},
			},
			"principal": schema.StringAttribute{
				Required:    true,
				Description: "The subject descriptor of the group or user the permissions apply to.",
				PlanModifiers: []planmodifier.String{
					ppRequiresReplaceString(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexp.MustCompile(`\S`), "must not be empty or consist entirely of whitespace"),
				},
			},
			"permissions": schema.MapAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "Maps a VersionControlItems permission name (Read, PendChange, Checkin, Label, Lock, ReviseOther, UnlockOther, UndoOther, LabelOther, AdminProjectRights, CheckinOther, Merge, ManageBranch) to Allow, Deny or NotSet.",
			},
			"replace": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     ppStaticBool(true),
				Description: permissionsReplaceDescription("this path"),
			},
		},
	}
}

func (r *tfvcPermissionsFrameworkResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *tfvcPermissionsFrameworkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model tfvcPermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.applyPermissions(ctx, &model); err != nil {
		resp.Diagnostics.AddError("Create error", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *tfvcPermissionsFrameworkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model tfvcPermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	sn, err := r.newSecurityNamespace(&model)
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	principalPermissions, err := sn.GetPrincipalPermissions(&[]string{model.Principal.ValueString()})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	if principalPermissions == nil {
		log.Printf("[INFO] betterado_tfvc_permissions: ACL token %q not found; removing from state", sn.GetToken())
		resp.State.RemoveResource(ctx)
		return
	}
	// A configured resource reports the permissions it manages; an imported one (no
	// permissions in state yet) reports every permission that is set.
	var configPerms map[string]string
	if !model.Permissions.IsNull() && !model.Permissions.IsUnknown() {
		configPerms = map[string]string{}
		resp.Diagnostics.Append(model.Permissions.ElementsAs(ctx, &configPerms, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	permMap, diags := tfvcPermissionsFromACE(ctx, principalPermissions, configPerms)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.Permissions = permMap
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *tfvcPermissionsFrameworkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var model tfvcPermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.applyPermissions(ctx, &model); err != nil {
		resp.Diagnostics.AddError("Update error", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *tfvcPermissionsFrameworkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model tfvcPermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	sn, err := r.newSecurityNamespace(&model)
	if err != nil {
		resp.Diagnostics.AddError("Delete error", err.Error())
		return
	}
	configPerms := map[string]string{}
	resp.Diagnostics.Append(model.Permissions.ElementsAs(ctx, &configPerms, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	notset := make(map[securityhelper.ActionName]securityhelper.PermissionType, len(configPerms))
	for action := range configPerms {
		notset[securityhelper.ActionName(action)] = securityhelper.PermissionTypeValues.NotSet
	}
	setPerm := []securityhelper.SetPrincipalPermission{{
		Replace: true,
		PrincipalPermission: securityhelper.PrincipalPermission{
			SubjectDescriptor: model.Principal.ValueString(),
			Permissions:       notset,
		},
	}}
	if err := sn.SetPrincipalPermissions(&setPerm); err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("removing principal permissions: %s", err))
	}
}

// ImportState accepts "<token>/<principal>" (the resource id), where the token is
// "$/<project id>[/<path>]" and the principal is a subject descriptor, which never contains a slash.
func (r *tfvcPermissionsFrameworkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, tfvcPath, principal, err := tfvcPermissionsParseID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("principal"), principal)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("replace"), true)...)
	if tfvcPath != "" {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("path"), tfvcPath)...)
	}
}

// tfvcPermissionsParseID splits "$/<project id>[/<path>]/<principal>" into its parts.
func tfvcPermissionsParseID(id string) (projectID, itemPath, principal string, err error) {
	format := fmt.Errorf("import ID %q must be \"$/<project id>[/<path>]/<principal descriptor>\"", id)
	if !strings.HasPrefix(id, tfvcPermissionsRootToken) {
		return "", "", "", format
	}
	segments := strings.Split(strings.TrimPrefix(id, tfvcPermissionsRootToken), "/")
	if len(segments) < 2 {
		return "", "", "", format
	}
	for _, s := range segments {
		if s == "" {
			return "", "", "", format
		}
	}
	projectID = segments[0]
	if !tfvcPermissionsUUIDRE.MatchString(projectID) {
		return "", "", "", fmt.Errorf("import ID %q: the project must be given by its ID (a UUID), got %q", id, projectID)
	}
	principal = segments[len(segments)-1]
	itemPath = strings.Join(segments[1:len(segments)-1], "/")
	return projectID, itemPath, principal, nil
}

// tfvcPermissionsToken builds the ACL token of a path: "$/<project id>[/<path>]". The path is
// relative to the project root; backslashes are read as slashes and surrounding slashes dropped.
func tfvcPermissionsToken(projectID, itemPath string) (string, error) {
	if strings.TrimSpace(projectID) == "" {
		return "", errors.New("project_id is empty")
	}
	rel := strings.Trim(strings.ReplaceAll(itemPath, "\\", "/"), "/")
	token := tfvcPermissionsRootToken + projectID
	if rel == "" {
		return token, nil
	}
	for _, segment := range strings.Split(rel, "/") {
		if segment == "" || segment == ".." {
			return "", fmt.Errorf("path %q has an empty or \"..\" segment", itemPath)
		}
	}
	return token + "/" + rel, nil
}

func (r *tfvcPermissionsFrameworkResource) newSecurityNamespace(model *tfvcPermissionsModel) (*securityhelper.SecurityNamespace, error) {
	itemPath := ""
	if !model.Path.IsNull() && !model.Path.IsUnknown() {
		itemPath = model.Path.ValueString()
	}
	token, err := tfvcPermissionsToken(model.ProjectID.ValueString(), itemPath)
	if err != nil {
		return nil, err
	}
	return securityhelper.NewSecurityNamespace(
		nil,
		r.client,
		securityhelper.SecurityNamespaceIDValues.VersionControlItems,
		func(_ *sdkschema.ResourceData, _ *client.AggregatedClient) (string, error) {
			return token, nil
		},
	)
}

// tfvcPermissionsFromACE reads the permissions of the single principal out of the ACL. With configured
// names it keeps only those, in the letter case the configuration spells them; with none (an import) it keeps every permission that is not NotSet.
func tfvcPermissionsFromACE(ctx context.Context, principalPermissions *[]securityhelper.PrincipalPermission, configPerms map[string]string) (types.Map, diag.Diagnostics) {
	found := map[string]string{}
	for _, pp := range *principalPermissions {
		for action, perm := range pp.Permissions {
			if configPerms == nil {
				if perm != securityhelper.PermissionTypeValues.NotSet {
					found[string(action)] = string(perm)
				}
				continue
			}
			if prior, ok := configPerms[string(action)]; ok {
				found[string(action)] = permissionsValueKeepingCase(prior, string(perm))
			}
		}
	}
	return types.MapValueFrom(ctx, types.StringType, found)
}

func (r *tfvcPermissionsFrameworkResource) applyPermissions(ctx context.Context, model *tfvcPermissionsModel) error {
	sn, err := r.newSecurityNamespace(model)
	if err != nil {
		return fmt.Errorf("creating security namespace: %w", err)
	}
	principal := model.Principal.ValueString()
	configPerms := map[string]string{}
	if diags := model.Permissions.ElementsAs(ctx, &configPerms, false); diags.HasError() {
		return errors.New("reading permissions from plan")
	}
	permMap := make(map[securityhelper.ActionName]securityhelper.PermissionType, len(configPerms))
	for k, v := range configPerms {
		permMap[securityhelper.ActionName(k)] = securityhelper.PermissionType(strings.ToLower(v))
	}
	replace := model.Replace.ValueBool()
	setPerm := []securityhelper.SetPrincipalPermission{{
		Replace:       replace,
		DropUnmanaged: replace,
		PrincipalPermission: securityhelper.PrincipalPermission{
			SubjectDescriptor: principal,
			Permissions:       permMap,
		},
	}}
	if err := sn.SetPrincipalPermissions(&setPerm); err != nil {
		return fmt.Errorf("setting principal permissions: %w", err)
	}
	if err := tfvcPermissionsWaitForSync(ctx, sn, principal, permMap, replace); err != nil {
		return err
	}
	model.ID = types.StringValue(fmt.Sprintf("%s/%s", sn.GetToken(), principal))
	return nil
}

// tfvcPermissionsWaitForSync polls the ACL until it shows every permission that was written, because
// the service answers a read straight after a write with the previous entry. With dropUnmanaged (replace)
// every permission that is not written must also read as not set. It gives up with an error after
// tfvcPermissionsSyncTimeout.
func tfvcPermissionsWaitForSync(ctx context.Context, sn *securityhelper.SecurityNamespace, principal string, want map[securityhelper.ActionName]securityhelper.PermissionType, dropUnmanaged bool) error {
	deadline := time.Now().Add(tfvcPermissionsSyncTimeout)
	for {
		current, err := sn.GetPrincipalPermissions(&[]string{principal})
		if err != nil {
			return fmt.Errorf("polling permissions: %w", err)
		}
		if tfvcPermissionsMatch(current, want, dropUnmanaged) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out after %s waiting for the permissions of %q on %q to be readable as written", tfvcPermissionsSyncTimeout, principal, sn.GetToken())
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(tfvcPermissionsPollInterval):
		}
	}
}

// tfvcPermissionsMatch reports whether the one principal read back holds every wanted permission and, with
// dropUnmanaged, no other.
func tfvcPermissionsMatch(current *[]securityhelper.PrincipalPermission, want map[securityhelper.ActionName]securityhelper.PermissionType, dropUnmanaged bool) bool {
	if current == nil || len(*current) == 0 {
		// no entry at all reads as every permission NotSet
		for _, w := range want {
			if !strings.EqualFold(string(w), string(securityhelper.PermissionTypeValues.NotSet)) {
				return false
			}
		}
		return true
	}
	if len(*current) != 1 {
		return false
	}
	for key, w := range want {
		got, ok := (*current)[0].Permissions[key]
		if !ok || !strings.EqualFold(string(w), string(got)) {
			return false
		}
	}
	if dropUnmanaged {
		for action, got := range (*current)[0].Permissions {
			if _, named := want[action]; !named && got != securityhelper.PermissionTypeValues.NotSet {
				return false
			}
		}
	}
	return true
}
