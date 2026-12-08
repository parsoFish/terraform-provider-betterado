package licensing

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/licensingreads"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                   = (*LicensingAccountEntitlementDataSource)(nil)
	_ datasource.DataSourceWithConfigure      = (*LicensingAccountEntitlementDataSource)(nil)
	_ datasource.DataSourceWithValidateConfig = (*LicensingAccountEntitlementDataSource)(nil)
)

// LicensingAccountEntitlementDataSource is the terraform-plugin-framework
// implementation of betterado_licensing_account_entitlement: the licence of one
// user in the account, selected by user_id or, for the calling identity, me.
type LicensingAccountEntitlementDataSource struct {
	client *client.AggregatedClient
}

// NewLicensingAccountEntitlementDataSource returns a new datasource.DataSource for betterado_licensing_account_entitlement.
func NewLicensingAccountEntitlementDataSource() datasource.DataSource {
	return &LicensingAccountEntitlementDataSource{}
}

// licensingAccountEntitlementDataModel is the Terraform state model of the data source.
type licensingAccountEntitlementDataModel struct {
	ID types.String `tfsdk:"id"`
	Me types.Bool   `tfsdk:"me"`
	licensingAccountEntitlementFields
}

func (d *LicensingAccountEntitlementDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_licensing_account_entitlement"
}

func (d *LicensingAccountEntitlementDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := licensingAccountEntitlementComputedAttributes()
	attrs["id"] = schema.StringAttribute{
		Computed:    true,
		Description: "The user id of the licence.",
	}
	attrs["user_id"] = schema.StringAttribute{
		Optional:    true,
		Computed:    true,
		Validators:  []validator.String{validate.UUIDString()},
		Description: "Id of the user whose licence to read. Set either user_id or me.",
	}
	attrs["me"] = schema.BoolAttribute{
		Optional:    true,
		Description: "Set to true to read the licence of the identity the provider authenticates as. Set either user_id or me.",
	}
	resp.Schema = schema.Schema{
		Description: "Reads the licence (account entitlement) of one user in the Azure DevOps organization, selected by user_id or, for the calling identity, me.",
		Attributes:  attrs,
	}
}

func (d *LicensingAccountEntitlementDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := licensingAccountEntitlementClient(req, &resp.Diagnostics); agg != nil {
		d.client = agg
	}
}

func (d *LicensingAccountEntitlementDataSource) ValidateConfig(ctx context.Context, req datasource.ValidateConfigRequest, resp *datasource.ValidateConfigResponse) {
	var userID types.String
	var me types.Bool
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("user_id"), &userID)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("me"), &me)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, diags := licensingAccountEntitlementSelect(userID, me)
	resp.Diagnostics.Append(diags...)
}

// licensingAccountEntitlementSelect validates the selector: exactly one of
// user_id (a UUID) or me = true. It returns the user id, nil for me. Unknown
// values pass: they are checked again once known.
func licensingAccountEntitlementSelect(userID types.String, me types.Bool) (*uuid.UUID, diag.Diagnostics) {
	var diags diag.Diagnostics
	if userID.IsUnknown() || me.IsUnknown() {
		return nil, diags
	}
	wantMe := !me.IsNull() && me.ValueBool()
	switch {
	case wantMe && !userID.IsNull():
		diags.AddAttributeError(path.Root("me"), "Conflicting attributes", "Set either user_id or me = true, not both.")
	case !wantMe && userID.IsNull():
		diags.AddError("Missing attribute", "Set either user_id or me = true.")
	case !wantMe:
		id, err := uuid.Parse(userID.ValueString())
		if err != nil {
			diags.AddAttributeError(path.Root("user_id"), "Invalid user_id", fmt.Sprintf("user_id %q is not a UUID: %s", userID.ValueString(), err))
			return nil, diags
		}
		return &id, diags
	}
	return nil, diags
}

func (d *LicensingAccountEntitlementDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model licensingAccountEntitlementDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	userID, diags := licensingAccountEntitlementSelect(model.UserID, model.Me)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	var (
		entitlement *licensingreads.AccountEntitlement
		err         error
	)
	if userID == nil {
		entitlement, err = d.client.LicensingReadsClient.GetMyAccountEntitlement(d.client.Ctx)
	} else {
		entitlement, err = d.client.LicensingReadsClient.GetAccountEntitlement(d.client.Ctx, licensingreads.GetAccountEntitlementArgs{UserId: userID})
	}
	if err != nil {
		if userID != nil && utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Account entitlement not found", fmt.Sprintf("User %s has no licence in this organization: %s", userID, err))
			return
		}
		resp.Diagnostics.AddError("Error reading account entitlement", err.Error())
		return
	}

	fields := licensingAccountEntitlementFlatten(entitlement)
	if fields.UserID.IsNull() && userID != nil {
		fields.UserID = types.StringValue(userID.String())
	}
	model.licensingAccountEntitlementFields = fields
	model.ID = fields.UserID
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
