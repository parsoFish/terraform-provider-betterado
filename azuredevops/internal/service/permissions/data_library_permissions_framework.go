package permissions

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var _ datasource.DataSource = &libraryPermissionsDataSource{}

type libraryPermissionsDataSource struct {
	client *client.AggregatedClient
}

// NewLibraryPermissionsDataSource returns the framework data source for betterado_library_permissions.
func NewLibraryPermissionsDataSource() datasource.DataSource {
	return &libraryPermissionsDataSource{}
}

type libraryPermissionsDataModel struct {
	ID                   types.String `tfsdk:"id"`
	ProjectID            types.String `tfsdk:"project_id"`
	Principal            types.String `tfsdk:"principal"`
	Permissions          types.Map    `tfsdk:"permissions"`
	InheritPermissions   types.Bool   `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map    `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map    `tfsdk:"inherited_permissions"`
}

func (d *libraryPermissionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_library_permissions"
}

func (d *libraryPermissionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the permissions of a principal on a project's library: the ones set on the library token, the ones it inherits and the effective result.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<acl token>/<principal>`, the same ID `betterado_library_permissions` uses.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"principal": schema.StringAttribute{
				Required:    true,
				Description: "The subject descriptor of the user or group.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(libraryPermissionsNotBlankRegex, "must not be empty or consist entirely of whitespace"),
				},
			},
			"permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The permissions set on the library token itself: every permission of the namespace mapped to `allow`, `deny` or `notset`.",
			},
			"inherit_permissions": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the ACL of the library token inherits permissions from its parent token. Null when the token has no ACL.",
			},
			"effective_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The explicit and inherited permissions combined. Null when the token has no ACL.",
			},
			"inherited_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The permissions inherited from parent tokens. Null when the token has no ACL.",
			},
		},
	}
}

func (d *libraryPermissionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *libraryPermissionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model libraryPermissionsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	sn, err := newLibraryPermissionsNamespace(d.client, model.ProjectID.ValueString())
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
	model.Permissions, diags = libraryPermissionsMap(ctx, details.Explicit)
	resp.Diagnostics.Append(diags...)
	model.EffectivePermissions, diags = libraryPermissionsMap(ctx, details.Effective)
	resp.Diagnostics.Append(diags...)
	model.InheritedPermissions, diags = libraryPermissionsMap(ctx, details.Inherited)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
