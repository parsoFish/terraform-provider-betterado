package permissions

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Ensure interface compliance.
var _ datasource.DataSource = &releaseDefinitionPermissionsDataSource{}

// releaseDefinitionPermissionsDataSource is the terraform-plugin-framework data source
// for betterado_release_definition_permissions.
type releaseDefinitionPermissionsDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseDefinitionPermissionsDataSource returns a new framework data source for
// betterado_release_definition_permissions.
func NewReleaseDefinitionPermissionsDataSource() datasource.DataSource {
	return &releaseDefinitionPermissionsDataSource{}
}

type releaseDefinitionPermissionsDataSourceModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	Principal           types.String `tfsdk:"principal"`
	ReleaseDefinitionID types.Int64  `tfsdk:"release_definition_id"`
	Permissions         types.Map    `tfsdk:"permissions"`
	InheritPermissions  types.Bool   `tfsdk:"inherit_permissions"`
	EffectivePerms      types.Map    `tfsdk:"effective_permissions"`
	InheritedPerms      types.Map    `tfsdk:"inherited_permissions"`
}

func (d *releaseDefinitionPermissionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_definition_permissions"
}

func (d *releaseDefinitionPermissionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the permissions a principal holds on a release definition (or on the project's release definitions) in Azure DevOps (ReleaseManagement2 security namespace).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The data source ID, formed as `<token>/<principal>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the Azure DevOps project.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"principal": schema.StringAttribute{
				Required:    true,
				Description: "The group or user descriptor whose permissions are read.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexp.MustCompile(`\S`), "must not be empty or consist entirely of whitespace"),
				},
			},
			"release_definition_id": schema.Int64Attribute{
				Optional:    true,
				Description: "The ID of the release definition. If omitted, the permissions on the project's release definitions are read.",
			},
			"permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Every permission of the namespace, set explicitly for the principal on the token: `allow`, `deny` or `notset`.",
			},
			"inherit_permissions": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the token inherits permissions from its parent.",
			},
			"effective_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Every permission of the namespace as the principal effectively holds it on the token once inheritance is resolved: `allow`, `deny` or `notset`.",
			},
			"inherited_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Every permission of the namespace as the principal inherits it from the parent token: `allow`, `deny` or `notset`.",
			},
		},
	}
}

func (d *releaseDefinitionPermissionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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
	d.client = c
}

func (d *releaseDefinitionPermissionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_definition_permissions data source Read: provider client not configured")
		return
	}

	var model releaseDefinitionPermissionsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tokenModel := releaseDefinitionPermissionsModel{ProjectID: model.ProjectID, ReleaseDefinitionID: model.ReleaseDefinitionID}
	sn, err := newReleaseDefinitionPermissionsNamespace(d.client, &tokenModel)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("creating security namespace: %s", err))
		return
	}

	principal := model.Principal.ValueString()
	info, err := sn.GetPrincipalACLInfo(&[]string{principal})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	if info == nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("no access control list exists for token %q", sn.GetToken()))
		return
	}

	entry, found := releaseDefinitionPermissionsEntry(info, principal)
	if !found {
		// The token has an ACL but the principal has no entry on it: it sets nothing.
		entry.Explicit = make(map[securityhelper.ActionName]securityhelper.PermissionType, len(info.Actions))
		for _, action := range info.Actions {
			entry.Explicit[action] = securityhelper.PermissionTypeValues.NotSet
		}
	}
	permissions, diags := releaseDefinitionPermissionsAllMap(ctx, entry.Explicit)
	resp.Diagnostics.Append(diags...)
	effective, diags := releaseDefinitionPermissionsAllMap(ctx, entry.Effective)
	resp.Diagnostics.Append(diags...)
	inherited, diags := releaseDefinitionPermissionsAllMap(ctx, entry.Inherited)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(fmt.Sprintf("%s/%s", sn.GetToken(), principal))
	model.Permissions = permissions
	model.EffectivePerms = effective
	model.InheritedPerms = inherited
	model.InheritPermissions = types.BoolValue(info.InheritPermissions)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// releaseDefinitionPermissionsAllMap turns a permission map into a Terraform map. A nil
// source (no extended information) is a null map.
func releaseDefinitionPermissionsAllMap(ctx context.Context, source map[securityhelper.ActionName]securityhelper.PermissionType) (types.Map, diag.Diagnostics) {
	if source == nil {
		return types.MapNull(types.StringType), nil
	}
	out := make(map[string]string, len(source))
	for action, value := range source {
		out[string(action)] = string(value)
	}
	return types.MapValueFrom(ctx, types.StringType, out)
}
