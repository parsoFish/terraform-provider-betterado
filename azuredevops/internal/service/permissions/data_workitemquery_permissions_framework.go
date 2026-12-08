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

var _ datasource.DataSource = &workitemqueryPermissionsDataSource{}

type workitemqueryPermissionsDataSource struct {
	client *client.AggregatedClient
}

// NewWorkItemQueryPermissionsDataSource returns the framework data source for betterado_workitemquery_permissions.
func NewWorkItemQueryPermissionsDataSource() datasource.DataSource {
	return &workitemqueryPermissionsDataSource{}
}

type workitemqueryPermissionsDataModel struct {
	ID                   types.String `tfsdk:"id"`
	ProjectID            types.String `tfsdk:"project_id"`
	Path                 types.String `tfsdk:"path"`
	Principal            types.String `tfsdk:"principal"`
	Permissions          types.Map    `tfsdk:"permissions"`
	InheritPermissions   types.Bool   `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map    `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map    `tfsdk:"inherited_permissions"`
}

func (d *workitemqueryPermissionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemquery_permissions"
}

func (d *workitemqueryPermissionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the permissions of a principal on a work item query folder (or on the project's query root): the ones set on the folder, the ones it inherits and the effective result.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<acl token>/<principal>`, the same ID `betterado_workitemquery_permissions` uses.",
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
				Description: "The path of the query folder below `Shared Queries` (`/` is `Shared Queries` itself). Without it the project's query root is read.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexp.MustCompile(`^$|\S`), "must not consist entirely of whitespace"),
				},
			},
			"principal": schema.StringAttribute{
				Required:    true,
				Description: "The subject descriptor of the user or group.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(workitemqueryPermissionsNotBlankRegex, "must not be empty or consist entirely of whitespace"),
				},
			},
			"permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The permissions set on the folder itself: every permission of the namespace mapped to `allow`, `deny` or `notset`.",
			},
			"inherit_permissions": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the ACL of the folder inherits permissions from its parent. Null when the folder has no ACL.",
			},
			"effective_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The explicit and inherited permissions combined. Null when the service sends no extended information.",
			},
			"inherited_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The permissions inherited from parent folders. Null when the service sends no extended information.",
			},
		},
	}
}

func (d *workitemqueryPermissionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *workitemqueryPermissionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model workitemqueryPermissionsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	sn, err := newWorkItemQueryPermissionsNamespaceForPath(ctx, d.client, model.ProjectID.ValueString(), model.Path.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	principal := model.Principal.ValueString()
	ace, err := workitemqueryPermissionsReadACE(ctx, d.client, sn, principal)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	if !ace.PrincipalFound {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("the service knows no identity for principal %q", principal))
		return
	}
	model.ID = types.StringValue(fmt.Sprintf("%s/%s", sn.GetToken(), principal))
	model.InheritPermissions = types.BoolNull()
	if ace.Inherit != nil {
		model.InheritPermissions = types.BoolValue(*ace.Inherit)
	}
	var diags diag.Diagnostics
	model.Permissions, diags = workitemqueryPermissionsMapValue(ctx, ace.Explicit)
	resp.Diagnostics.Append(diags...)
	model.EffectivePermissions, diags = workitemqueryPermissionsMapValue(ctx, ace.Effective)
	resp.Diagnostics.Append(diags...)
	model.InheritedPermissions, diags = workitemqueryPermissionsMapValue(ctx, ace.Inherited)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
