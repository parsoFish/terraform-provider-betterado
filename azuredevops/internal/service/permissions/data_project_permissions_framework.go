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
	sdkschema "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// Ensure interface compliance.
var _ datasource.DataSource = &projectPermissionsDataSource{}

// projectPermissionsDataSource is the data source for betterado_project_permissions:
// the permissions one principal holds on one project.
type projectPermissionsDataSource struct {
	client *client.AggregatedClient
}

// NewProjectPermissionsDataSource returns a new framework data source for
// betterado_project_permissions.
func NewProjectPermissionsDataSource() datasource.DataSource {
	return &projectPermissionsDataSource{}
}

type projectPermissionsDataModel struct {
	ID                   types.String `tfsdk:"id"`
	ProjectID            types.String `tfsdk:"project_id"`
	Principal            types.String `tfsdk:"principal"`
	Permissions          types.Map    `tfsdk:"permissions"`
	InheritPermissions   types.Bool   `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map    `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map    `tfsdk:"inherited_permissions"`
}

func (d *projectPermissionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project_permissions"
}

func (d *projectPermissionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the permissions a group or user holds on an Azure DevOps project (Project security namespace): " +
			"the entry set explicitly on the project, what is inherited, and the effective result.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The id, formed as `<token>/<principal>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the Azure DevOps project.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`),
						"must be a valid UUID",
					),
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
				Description: "Every permission of the Project namespace mapped to what the principal's own entry on the project sets: `allow`, `deny` or `notset`.",
			},
			"inherit_permissions": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the project token inherits permissions from its parent.",
			},
			"effective_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Every permission mapped to the inheritance-resolved result the principal holds on the project.",
			},
			"inherited_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Every permission mapped to what the principal inherits from parent tokens.",
			},
		},
	}
}

func (d *projectPermissionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *projectPermissionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_project_permissions data source: provider client not configured")
		return
	}

	var model projectPermissionsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	principal := model.Principal.ValueString()
	token := projectPermissionsTokenPrefix + projectID
	sn, err := securityhelper.NewSecurityNamespace(
		nil,
		d.client,
		securityhelper.SecurityNamespaceIDValues.Project,
		securityhelper.TokenCreatorFunc(func(_ *sdkschema.ResourceData, _ *client.AggregatedClient) (string, error) {
			return token, nil
		}),
	)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("creating security namespace: %s", err))
		return
	}

	ace, err := projectPermissionsReadACE(sn, d.client, principal)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	if !ace.PrincipalFound {
		resp.Diagnostics.AddError("Principal not found", fmt.Sprintf("no active identity exists for the principal %q", principal))
		return
	}

	var diags diag.Diagnostics
	model.ID = types.StringValue(projectPermissionsID(projectID, principal))
	model.InheritPermissions = types.BoolNull()
	if ace.InheritPermissions != nil {
		model.InheritPermissions = types.BoolValue(*ace.InheritPermissions)
	}
	model.Permissions, diags = projectPermissionsMapValue(ctx, ace.Explicit)
	resp.Diagnostics.Append(diags...)
	model.EffectivePermissions, diags = projectPermissionsMapValue(ctx, ace.Effective)
	resp.Diagnostics.Append(diags...)
	model.InheritedPermissions, diags = projectPermissionsMapValue(ctx, ace.Inherited)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
