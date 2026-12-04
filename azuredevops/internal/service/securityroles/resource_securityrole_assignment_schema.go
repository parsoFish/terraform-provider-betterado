package securityroles

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var identityIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// securityRoleAssignmentModel is the state/plan model of
// betterado_securityrole_assignment.
type securityRoleAssignmentModel struct {
	ID         types.String `tfsdk:"id"`
	Scope      types.String `tfsdk:"scope"`
	ResourceID types.String `tfsdk:"resource_id"`
	IdentityID types.String `tfsdk:"identity_id"`
	RoleName   types.String `tfsdk:"role_name"`

	IdentityDisplayName types.String `tfsdk:"identity_display_name"`
	IdentityUniqueName  types.String `tfsdk:"identity_unique_name"`
	RoleDisplayName     types.String `tfsdk:"role_display_name"`
	RoleAllowPerms      types.Int64  `tfsdk:"role_allow_permissions"`
	RoleDenyPerms       types.Int64  `tfsdk:"role_deny_permissions"`
	RoleIdentifier      types.String `tfsdk:"role_identifier"`
	RoleDescription     types.String `tfsdk:"role_description"`
	Access              types.String `tfsdk:"access"`
	AccessDisplayName   types.String `tfsdk:"access_display_name"`

	Timeouts timeouts.Value `tfsdk:"timeouts"`
}

func (r *securityRoleAssignmentFrameworkResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a security role assignment in Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The resource ID, formed as `<scope>/<resource_id>/<identity_id>`.",
				PlanModifiers: []planmodifier.String{
					sraUseStateForUnknown(),
				},
			},
			"scope": schema.StringAttribute{
				Required:    true,
				Description: "The security role scope (e.g. `distributedtask.environmentreferencerole`). Changing this forces a new resource.",
				PlanModifiers: []planmodifier.String{
					sraRequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"resource_id": schema.StringAttribute{
				Required:    true,
				Description: "The resource ID within the scope. Changing this forces a new resource.",
				PlanModifiers: []planmodifier.String{
					sraRequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"identity_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the identity (user or group) to assign the role to. Changing this forces a new resource.",
				PlanModifiers: []planmodifier.String{
					sraRequiresReplaceFold(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(identityIDPattern, "must be a valid UUID"),
				},
			},
			"role_name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the security role to assign (e.g. `Administrator`, `User`, `Reader`). The name is case-sensitive and must exist for the scope.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"identity_display_name": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the assigned identity.",
				PlanModifiers: []planmodifier.String{
					sraUseStateForUnknown(),
				},
			},
			"identity_unique_name": schema.StringAttribute{
				Computed:    true,
				Description: "The unique name of the assigned identity (a UPN, or `[project]\\group`).",
				PlanModifiers: []planmodifier.String{
					sraUseStateForUnknown(),
				},
			},
			"role_display_name": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the assigned role.",
			},
			"role_allow_permissions": schema.Int64Attribute{
				Computed:    true,
				Description: "The permission bitmask the assigned role grants.",
			},
			"role_deny_permissions": schema.Int64Attribute{
				Computed:    true,
				Description: "The permission bitmask the assigned role denies.",
			},
			"role_identifier": schema.StringAttribute{
				Computed:    true,
				Description: "The role identifier, formed as `<scope>.<role name>`.",
			},
			"role_description": schema.StringAttribute{
				Computed:    true,
				Description: "The description of the assigned role.",
			},
			"access": schema.StringAttribute{
				Computed:    true,
				Description: "How the identity holds the role: `assigned` (explicit, managed by this resource) or `inherited`. A resource whose assignment is only inherited is removed from state on refresh.",
			},
			"access_display_name": schema.StringAttribute{
				Computed:    true,
				Description: "The display text of the access type.",
			},
			"timeouts": timeouts.Attributes(ctx, timeouts.Opts{
				Create: true,
				Update: true,
				Delete: true,
			}),
		},
	}
}
