package accounts

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = &accountsDataSource{}
	_ datasource.DataSourceWithConfigure = &accountsDataSource{}
)

// accountsDataSource implements the betterado_accounts framework data source.
type accountsDataSource struct {
	client *client.AggregatedClient
}

// NewAccountsDataSource returns a new framework data source for betterado_accounts.
func NewAccountsDataSource() datasource.DataSource {
	return &accountsDataSource{}
}

// accountModel represents a single ADO account in Terraform state.
type accountModel struct {
	AccountID        types.String `tfsdk:"account_id"`
	AccountName      types.String `tfsdk:"account_name"`
	AccountURI       types.String `tfsdk:"account_uri"`
	AccountType      types.String `tfsdk:"account_type"`
	OrganizationName types.String `tfsdk:"organization_name"`
}

// accountsDataModel is the tfsdk model for the betterado_accounts data source.
type accountsDataModel struct {
	ID       types.String   `tfsdk:"id"`
	MemberID types.String   `tfsdk:"member_id"`
	Accounts []accountModel `tfsdk:"accounts"`
}

func (d *accountsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_accounts"
}

func (d *accountsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list Azure DevOps accounts accessible to the authenticated user. " +
			"When the accounts list cannot be read with the credential in use (an organization-scoped token is refused there), " +
			"the list holds the single organization of the provider connection and a warning says so.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The data source ID.",
			},
			"member_id": schema.StringAttribute{
				Optional: true,
				Description: "The identity ID (a GUID, as returned by the `id` of the `betterado_profile` data source) of the member whose accounts are listed. " +
					"This is not a graph subject descriptor. If omitted, the accounts of the signed-in identity are listed. " +
					"When the credential cannot read the accounts list, only the signed-in identity can be answered, from the organization of this connection.",
				Validators: []validator.String{accountsMemberIDValidator{}},
			},
			"accounts": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The list of ADO accounts accessible to the authenticated user.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"account_id": schema.StringAttribute{
							Computed:    true,
							Description: "The UUID identifier of the account.",
						},
						"account_name": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the account (organization name slug).",
						},
						"account_uri": schema.StringAttribute{
							Computed:    true,
							Description: "The URI of the account.",
						},
						"account_type": schema.StringAttribute{
							Computed:    true,
							Description: "The type of account: personal or organization.",
						},
						"organization_name": schema.StringAttribute{
							Computed:    true,
							Description: "The organization name associated with the account.",
						},
					},
				},
			},
		},
	}
}

func (d *accountsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *accountsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_accounts data source Read: provider client not configured")
		return
	}

	var model accountsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var memberID *uuid.UUID
	if !model.MemberID.IsNull() && !model.MemberID.IsUnknown() && model.MemberID.ValueString() != "" {
		parsed, err := uuid.Parse(model.MemberID.ValueString())
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("member_id"), "Invalid member_id", fmt.Sprintf("member_id must be a valid UUID: %s", err))
			return
		}
		memberID = &parsed
	}

	outcome, err := accountsSourcesFrom(d.client).resolve(ctx, memberID)
	if err != nil {
		resp.Diagnostics.AddError("Reading accounts failed", err.Error())
		return
	}
	if outcome.fallback != "" {
		resp.Diagnostics.AddWarning(
			"The accounts list is not readable with this credential",
			fmt.Sprintf("Only the organization of this provider connection is returned, built from %s. The accounts list failed:\n- %s",
				outcome.fallback, strings.Join(outcome.attempts, "\n- ")),
		)
	}

	model.ID = types.StringValue("accounts")
	model.Accounts = outcome.accounts
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// accountsMemberIDValidator rejects a member_id that is not a UUID, at validate
// and plan time. The service takes the member as a GUID and rejects anything else.
type accountsMemberIDValidator struct{}

func (accountsMemberIDValidator) Description(_ context.Context) string {
	return "value must be a UUID (an identity ID, not a graph subject descriptor)"
}

func (v accountsMemberIDValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (accountsMemberIDValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() || req.ConfigValue.ValueString() == "" {
		return
	}
	if _, err := uuid.Parse(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid member_id",
			fmt.Sprintf("%q is not a valid UUID: %s. member_id is an identity ID (a GUID), not a graph subject descriptor.", req.ConfigValue.ValueString(), err),
		)
	}
}
