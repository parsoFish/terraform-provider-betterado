package security

import (
	"context"
	"fmt"
	"regexp"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = &securityPermissionDataSource{}
	_ datasource.DataSourceWithConfigure = &securityPermissionDataSource{}

	securityPermissionUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

// securityPermissionDataSource is the terraform-plugin-framework data source
// for betterado_security_permission: one principal's access control entry on a
// security token.
type securityPermissionDataSource struct {
	client *client.AggregatedClient
}

// NewSecurityPermissionDataSource returns a new framework data source for
// betterado_security_permission.
func NewSecurityPermissionDataSource() datasource.DataSource {
	return &securityPermissionDataSource{}
}

type securityPermissionDataModel struct {
	ID                   types.String `tfsdk:"id"`
	NamespaceID          types.String `tfsdk:"namespace_id"`
	Token                types.String `tfsdk:"token"`
	Principal            types.String `tfsdk:"principal"`
	InheritPermissions   types.Bool   `tfsdk:"inherit_permissions"`
	Permissions          types.Map    `tfsdk:"permissions"`
	EffectivePermissions types.Map    `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map    `tfsdk:"inherited_permissions"`
}

func (d *securityPermissionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_security_permission"
}

func (d *securityPermissionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads one principal's access control entry (ACE) on a token of a security namespace: the permissions set explicitly, those inherited and the effective result.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Formed as `<namespace_id>/<token>/<principal>`.",
			},
			"namespace_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the security namespace.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(securityPermissionUUIDPattern, "must be a valid UUID"),
				},
			},
			"token": schema.StringAttribute{
				Required:    true,
				Description: "The security token the ACE belongs to.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"principal": schema.StringAttribute{
				Required:    true,
				Description: "The subject descriptor of the user or group.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"inherit_permissions": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the token inherits permissions from its parent. Null when the token has no access control list.",
			},
			"permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Every action of the namespace as `allow`, `deny` or `notset`, as set explicitly on the token for the principal.",
			},
			"effective_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Every action of the namespace as `allow`, `deny` or `notset` after inheritance and group membership. All `notset` when the principal has no ACE on the token.",
			},
			"inherited_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Every action of the namespace as `allow`, `deny` or `notset` as inherited by the token. All `notset` when the principal has no ACE on the token.",
			},
		},
	}
}

func (d *securityPermissionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *securityPermissionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_security_permission Read: provider client not configured")
		return
	}
	var model securityPermissionDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	namespaceID, err := uuid.Parse(model.NamespaceID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid namespace_id", err.Error())
		return
	}
	token := model.Token.ValueString()
	principal := model.Principal.ValueString()

	descriptor, err := resolveIdentityDescriptor(d.client, principal)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("resolving principal %q: %s", principal, err))
		return
	}
	actions, err := securityACLActionMap(d.client, namespaceID)
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	withInfo := true
	acls, err := d.client.SecurityClient.QueryAccessControlLists(d.client.Ctx, security.QueryAccessControlListsArgs{
		SecurityNamespaceId: &namespaceID,
		Token:               &token,
		Descriptors:         &descriptor,
		IncludeExtendedInfo: &withInfo,
	})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("querying the ACL: %s", err))
		return
	}

	allow, deny, effAllow, effDeny, inhAllow, inhDeny := 0, 0, 0, 0, 0, 0
	model.InheritPermissions = types.BoolNull()
	if acls != nil && len(*acls) > 0 {
		acl := (*acls)[0]
		if acl.InheritPermissions != nil {
			model.InheritPermissions = types.BoolValue(*acl.InheritPermissions)
		}
		if acl.AcesDictionary != nil {
			if ace, ok := (*acl.AcesDictionary)[descriptor]; ok {
				allow, deny = securityACLInt(ace.Allow), securityACLInt(ace.Deny)
				if info := ace.ExtendedInfo; info != nil {
					effAllow, effDeny = securityACLInt(info.EffectiveAllow), securityACLInt(info.EffectiveDeny)
					inhAllow, inhDeny = securityACLInt(info.InheritedAllow), securityACLInt(info.InheritedDeny)
				}
			}
		}
	}

	diags := &resp.Diagnostics
	mapDiags := func(m map[string]string) types.Map {
		v, dd := types.MapValueFrom(ctx, types.StringType, m)
		diags.Append(dd...)
		return v
	}
	model.Permissions = mapDiags(securityACLDescribe(actions, allow, deny))
	model.EffectivePermissions = mapDiags(securityACLDescribe(actions, effAllow, effDeny))
	model.InheritedPermissions = mapDiags(securityACLDescribe(actions, inhAllow, inhDeny))
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(fmt.Sprintf("%s/%s/%s", namespaceID, token, principal))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
