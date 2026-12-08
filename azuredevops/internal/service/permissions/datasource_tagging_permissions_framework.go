package permissions

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	sdkschema "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var _ datasource.DataSourceWithConfigure = &taggingPermissionsDataSource{}

// taggingPermissionsDataSource reads the tagging permissions a principal holds on a
// project (or the organisation root) without managing them.
type taggingPermissionsDataSource struct {
	client *client.AggregatedClient
}

// NewTaggingPermissionsDataSource returns the framework data source for
// betterado_tagging_permissions.
func NewTaggingPermissionsDataSource() datasource.DataSource {
	return &taggingPermissionsDataSource{}
}

type taggingPermissionsDataModel struct {
	ID                 types.String `tfsdk:"id"`
	ProjectID          types.String `tfsdk:"project_id"`
	Principal          types.String `tfsdk:"principal"`
	Permissions        types.Map    `tfsdk:"permissions"`
	InheritPermissions types.Bool   `tfsdk:"inherit_permissions"`
	EffectivePerms     types.Map    `tfsdk:"effective_permissions"`
	InheritedPerms     types.Map    `tfsdk:"inherited_permissions"`
}

func (d *taggingPermissionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tagging_permissions"
}

func (d *taggingPermissionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the tagging permissions one principal holds on a project, or on the organisation root when `project_id` is unset.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<token>/<principal>`, the id `betterado_tagging_permissions` is imported with.",
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The id of the project whose tagging token is read. Unset reads the organisation root token.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"principal": schema.StringAttribute{
				Required:    true,
				Description: "The subject descriptor of the group or user.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexp.MustCompile(`\S`), "must not be empty or consist entirely of whitespace"),
				},
			},
			"permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Every tagging action the principal sets explicitly on the token: `allow`, `deny` or `notset`.",
			},
			"inherit_permissions": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the token inherits permissions from its parent.",
			},
			"effective_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Every tagging action the principal effectively holds after inheritance is resolved.",
			},
			"inherited_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Every tagging action the principal inherits on the token.",
			},
		},
	}
}

func (d *taggingPermissionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *taggingPermissionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model taggingPermissionsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	token := ""
	if !model.ProjectID.IsNull() {
		token = taggingTokenForProject(model.ProjectID.ValueString())
	}
	sn, err := securityhelper.NewSecurityNamespace(nil, d.client, securityhelper.SecurityNamespaceIDValues.Tagging,
		func(_ *sdkschema.ResourceData, _ *client.AggregatedClient) (string, error) { return token, nil })
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	principal := model.Principal.ValueString()
	info, found, err := taggingReadACE(ctx, d.client, sn, principal)
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	if !found {
		resp.Diagnostics.AddError("Principal or token not found",
			fmt.Sprintf("no access control list for tagging token %q and principal %q", token, principal))
		return
	}
	perms, diags := taggingStringMap(ctx, info.Explicit)
	resp.Diagnostics.Append(diags...)
	effective, diags := taggingStringMap(ctx, info.Effective)
	resp.Diagnostics.Append(diags...)
	inherited, diags := taggingStringMap(ctx, info.Inherited)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(fmt.Sprintf("%s/%s", token, principal))
	model.Permissions = perms
	model.EffectivePerms = effective
	model.InheritedPerms = inherited
	model.InheritPermissions = types.BoolValue(info.InheritPermissions)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
