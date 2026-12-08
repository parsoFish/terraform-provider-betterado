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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var _ datasource.DataSource = &areaPermissionsDataSource{}

type areaPermissionsDataSource struct {
	client *client.AggregatedClient
}

// NewAreaPermissionsDataSource returns the framework data source for betterado_area_permissions.
func NewAreaPermissionsDataSource() datasource.DataSource {
	return &areaPermissionsDataSource{}
}

type areaPermissionsDataModel struct {
	ID                   types.String `tfsdk:"id"`
	ProjectID            types.String `tfsdk:"project_id"`
	Path                 types.String `tfsdk:"path"`
	Principal            types.String `tfsdk:"principal"`
	Permissions          types.Map    `tfsdk:"permissions"`
	InheritPermissions   types.Bool   `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map    `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map    `tfsdk:"inherited_permissions"`
}

func (d *areaPermissionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_area_permissions"
}

func (d *areaPermissionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the permissions of a principal on an area: the ones set on that area, the ones it inherits and the effective result.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<acl token>/<principal>`, the same ID `betterado_area_permissions` uses.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"path": schema.StringAttribute{
				Optional:    true,
				Description: "The area path to read. Without it the project's root area is read.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexp.MustCompile(`^$|\S`), "must not consist entirely of whitespace"),
				},
			},
			"principal": schema.StringAttribute{
				Required:    true,
				Description: "The subject descriptor of the user or group.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(areaPermissionsNotBlankRegex, "must not be empty or consist entirely of whitespace"),
				},
			},
			"permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The permissions set on the area itself: every permission of the namespace mapped to `allow`, `deny` or `notset`.",
			},
			"inherit_permissions": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the ACL of the area inherits permissions from its parent area. Null when the area has no ACL.",
			},
			"effective_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The explicit and inherited permissions combined. Null when the area has no ACL.",
			},
			"inherited_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The permissions inherited from parent areas. Null when the area has no ACL.",
			},
		},
	}
}

func (d *areaPermissionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *areaPermissionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model areaPermissionsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	sn, err := newAreaPermissionsNamespace(ctx, d.client, model.ProjectID.ValueString(), model.Path.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	principal := model.Principal.ValueString()
	details, err := sn.GetPrincipalACEDetails(principal)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	model.ID = types.StringValue(fmt.Sprintf("%s/%s", sn.GetToken(), principal))
	model.InheritPermissions = types.BoolNull()
	if details.InheritPermissions != nil {
		model.InheritPermissions = types.BoolValue(*details.InheritPermissions)
	}
	var diags diag.Diagnostics
	model.Permissions, diags = areaPermissionsMap(ctx, details.Explicit)
	resp.Diagnostics.Append(diags...)
	model.EffectivePermissions, diags = areaPermissionsMap(ctx, details.Effective)
	resp.Diagnostics.Append(diags...)
	model.InheritedPermissions, diags = areaPermissionsMap(ctx, details.Inherited)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
