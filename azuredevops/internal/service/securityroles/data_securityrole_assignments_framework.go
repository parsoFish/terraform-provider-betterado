package securityroles

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	sdkroles "github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/securityroles"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = &securityRoleAssignmentsDataSource{}
	_ datasource.DataSourceWithConfigure = &securityRoleAssignmentsDataSource{}
)

// securityRoleAssignmentsDataSource is the terraform-plugin-framework
// implementation of betterado_securityrole_assignments.
type securityRoleAssignmentsDataSource struct {
	client *client.AggregatedClient
}

// NewSecurityRoleAssignmentsDataSource returns a new framework data source for
// betterado_securityrole_assignments.
func NewSecurityRoleAssignmentsDataSource() datasource.DataSource {
	return &securityRoleAssignmentsDataSource{}
}

type securityRoleAssignmentsModel struct {
	ID          types.String `tfsdk:"id"`
	Scope       types.String `tfsdk:"scope"`
	ResourceID  types.String `tfsdk:"resource_id"`
	Assignments types.Set    `tfsdk:"assignments"`
}

var assignmentObjectType = types.ObjectType{
	AttrTypes: map[string]attr.Type{
		"identity_id":            types.StringType,
		"identity_display_name":  types.StringType,
		"identity_unique_name":   types.StringType,
		"role_name":              types.StringType,
		"role_display_name":      types.StringType,
		"role_identifier":        types.StringType,
		"role_description":       types.StringType,
		"role_allow_permissions": types.Int64Type,
		"role_deny_permissions":  types.Int64Type,
		"access":                 types.StringType,
		"access_display_name":    types.StringType,
	},
}

func (d *securityRoleAssignmentsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_securityrole_assignments"
}

func (d *securityRoleAssignmentsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computedString := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the security role assignments of a resource within a security role scope in Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of this data source, formed as `<scope>/<resource_id>`.",
			},
			"scope": schema.StringAttribute{
				Required:    true,
				Description: "The security role scope (e.g. `distributedtask.environmentreferencerole`).",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"resource_id": schema.StringAttribute{
				Required:    true,
				Description: "The resource ID within the scope (for example a project ID, or `<project_id>_<environment_id>` for pipeline environments).",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"assignments": schema.SetNestedAttribute{
				Computed:    true,
				Description: "The role assignments found on the resource, including inherited ones.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"identity_id":           computedString("The ID of the identity (user or group) holding the role."),
						"identity_display_name": computedString("The display name of the identity."),
						"identity_unique_name":  computedString("The unique name of the identity."),
						"role_name":             computedString("The name of the assigned role."),
						"role_display_name":     computedString("The display name of the assigned role."),
						"role_identifier":       computedString("The unique identifier of the assigned role."),
						"role_description":      computedString("The description of the assigned role."),
						"role_allow_permissions": schema.Int64Attribute{
							Computed:    true,
							Description: "Bitmask of permissions the role allows.",
						},
						"role_deny_permissions": schema.Int64Attribute{
							Computed:    true,
							Description: "Bitmask of permissions the role denies.",
						},
						"access":              computedString("How the role is held: `assigned` (explicit) or `inherited`."),
						"access_display_name": computedString("The display name of the access kind."),
					},
				},
			},
		},
	}
}

func (d *securityRoleAssignmentsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

func (d *securityRoleAssignmentsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config securityRoleAssignmentsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured with valid credentials.")
		return
	}

	scope := config.Scope.ValueString()
	resourceID := config.ResourceID.ValueString()
	assignments, err := d.client.SecurityRolesClient.ListSecurityRoleAssignments(ctx, &sdkroles.ListSecurityRoleAssignmentsArgs{
		Scope:      &scope,
		ResourceId: &resourceID,
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading security role assignments",
			fmt.Sprintf("Listing assignments for scope %q, resource_id %q. Error: %v", scope, resourceID, err),
		)
		return
	}

	set, diags := flattenSecurityRoleAssignments(assignments)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	config.ID = types.StringValue(scope + "/" + resourceID)
	config.Assignments = set
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

// flattenSecurityRoleAssignments converts API assignments to the state set.
// Fields the API leaves out become empty strings / zero, as in the definitions
// data source.
func flattenSecurityRoleAssignments(assignments *[]sdkroles.SecurityRoleAssignment) (types.Set, diag.Diagnostics) {
	var diags diag.Diagnostics
	elems := []attr.Value{}
	if assignments != nil {
		for _, a := range *assignments {
			var identity sdkroles.SecurityRoleIdentity
			if a.Identity != nil {
				identity = *a.Identity
			}
			var role sdkroles.SecurityRoleDefinition
			if a.Role != nil {
				role = *a.Role
			}
			obj, d := types.ObjectValue(assignmentObjectType.AttrTypes, map[string]attr.Value{
				"identity_id":            types.StringValue(deref(identity.ID)),
				"identity_display_name":  types.StringValue(deref(identity.DisplayName)),
				"identity_unique_name":   types.StringValue(deref(identity.UniqueName)),
				"role_name":              types.StringValue(deref(role.Name)),
				"role_display_name":      types.StringValue(deref(role.DisplayName)),
				"role_identifier":        types.StringValue(deref(role.Identifier)),
				"role_description":       types.StringValue(deref(role.Description)),
				"role_allow_permissions": types.Int64Value(derefInt(role.AllowPermissions)),
				"role_deny_permissions":  types.Int64Value(derefInt(role.DenyPermissions)),
				"access":                 types.StringValue(deref(a.Access)),
				"access_display_name":    types.StringValue(deref(a.AccessDisplayName)),
			})
			diags.Append(d...)
			elems = append(elems, obj)
		}
	}
	if diags.HasError() {
		return types.SetNull(assignmentObjectType), diags
	}
	set, d := types.SetValue(assignmentObjectType, elems)
	diags.Append(d...)
	return set, diags
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func derefInt(i *int) int64 {
	if i == nil {
		return 0
	}
	return int64(*i)
}
