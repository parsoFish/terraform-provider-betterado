package extensionmanagement

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmgmtdata"
)

// extensionPolicyCaller is the user id the service resolves to the caller.
const extensionPolicyCaller = "me"

var (
	_ datasource.DataSource              = (*extensionPolicyDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*extensionPolicyDataSource)(nil)
)

// extensionPolicyDataSource is the implementation of the
// betterado_extension_policy data source.
type extensionPolicyDataSource struct {
	client *client.AggregatedClient
}

// NewExtensionPolicyDataSource returns the betterado_extension_policy data source.
func NewExtensionPolicyDataSource() datasource.DataSource {
	return &extensionPolicyDataSource{}
}

type extensionPolicyModel struct {
	ID                types.String `tfsdk:"id"`
	UserID            types.String `tfsdk:"user_id"`
	DisplayName       types.String `tfsdk:"display_name"`
	InstallPermission types.String `tfsdk:"install_permission"`
	RequestPermission types.String `tfsdk:"request_permission"`
}

func (d *extensionPolicyDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_extension_policy"
}

func (d *extensionPolicyDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads what a user may do with extensions in the organisation: install them and request them.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The id of the user the policy belongs to (the caller's own id when `user_id` is `me`)."},
			"user_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The user to read the policy of. Defaults to `me`, the identity the provider authenticates as; the service refuses other values to a personal access token.",
				Validators:  []validator.String{extensionDataSegmentValidator{}},
			},
			"display_name":       schema.StringAttribute{Computed: true, Description: "The display name of the user."},
			"install_permission": schema.StringAttribute{Computed: true, Description: "The level of permission to install extensions, for example `all` or `none`."},
			"request_permission": schema.StringAttribute{Computed: true, Description: "The level of permission to request extensions, for example `all` or `none`."},
		},
	}
}

func (d *extensionPolicyDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := extensionDataSourceConfigure(req, resp); agg != nil {
		d.client = agg
	}
}

func (d *extensionPolicyDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model extensionPolicyModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	api, ok := extensionDataSourceAPI(d.client, resp)
	if !ok {
		return
	}
	userID := extensionStringOrDefault(model.UserID, extensionPolicyCaller)
	policy, err := api.GetPolicy(ctx, &extensionmgmtdata.PolicyArgs{UserID: &userID})
	if err != nil {
		resp.Diagnostics.AddError("Error reading extension policy", fmt.Sprintf("Reading the extension policy of user %s. Error: %v", userID, err))
		return
	}
	if policy == nil {
		resp.Diagnostics.AddError("Error reading extension policy", fmt.Sprintf("The service returned no policy for user %s.", userID))
		return
	}
	model.UserID = types.StringValue(userID)
	model.ID = types.StringValue(extensionStringOrDefault(types.StringPointerValue(policy.UserID), userID))
	model.DisplayName = types.StringValue(extensionStringValue(policy.DisplayName))
	model.InstallPermission = types.StringValue("")
	model.RequestPermission = types.StringValue("")
	if policy.Permissions != nil {
		model.InstallPermission = types.StringValue(extensionStringValue(policy.Permissions.Install))
		model.RequestPermission = types.StringValue(extensionStringValue(policy.Permissions.Request))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
