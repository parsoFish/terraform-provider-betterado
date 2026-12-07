package licensing

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*AccountUsageDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*AccountUsageDataSource)(nil)
)

// licensingAccountUsageID is the id of the data source: the usage is one
// document per organisation.
const licensingAccountUsageID = "licensing_account_usage"

// AccountUsageDataSource is the betterado_licensing_account_usage data source:
// how many licences of each kind the organisation holds and uses.
type AccountUsageDataSource struct {
	client *client.AggregatedClient
}

// NewAccountUsageDataSource returns the betterado_licensing_account_usage data source.
func NewAccountUsageDataSource() datasource.DataSource {
	return &AccountUsageDataSource{}
}

// accountUsageRowModel is the usage of one licence.
type accountUsageRowModel struct {
	LicenseType             types.String `tfsdk:"license_type"`
	LicenseCode             types.Int64  `tfsdk:"license_code"`
	LicensingSource         types.String `tfsdk:"licensing_source"`
	ProvisionedCount        types.Int64  `tfsdk:"provisioned_count"`
	UsedCount               types.Int64  `tfsdk:"used_count"`
	MsdnExpiredCount        types.Int64  `tfsdk:"msdn_expired_count"`
	DisabledCount           types.Int64  `tfsdk:"disabled_count"`
	PendingProvisionedCount types.Int64  `tfsdk:"pending_provisioned_count"`
}

// accountUsageDataModel is the state of the data source.
type accountUsageDataModel struct {
	ID    types.String           `tfsdk:"id"`
	Usage []accountUsageRowModel `tfsdk:"usage"`
}

func (d *AccountUsageDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_licensing_account_usage"
}

func (d *AccountUsageDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	count := func(desc string) schema.Int64Attribute {
		return schema.Int64Attribute{Computed: true, Description: desc}
	}
	resp.Schema = schema.Schema{
		Description: "Reads how many licences of each kind the Azure DevOps organization holds, has provisioned and uses.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "A fixed id: the usage is one document per organization."},
			"usage": schema.ListNestedAttribute{
				Computed:    true,
				Description: "One row per licence kind and licensing source, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"license_type": schema.StringAttribute{
						Computed:    true,
						Description: "The licence kind, using the values of `account_license_type` (express, stakeholder, advanced, professional, earlyAdopter, none). Null when the service sends a code this provider does not know.",
					},
					"license_code": count("The numeric code the service sends for the licence kind."),
					"licensing_source": schema.StringAttribute{
						Computed:    true,
						Description: "Where the licence comes from, for example account or msdn.",
					},
					"provisioned_count":         count("The number of licences provisioned."),
					"used_count":                count("The number of licences in use."),
					"msdn_expired_count":        count("The number of licences held by subscribers whose subscription has expired."),
					"disabled_count":            count("The number of licences that are disabled."),
					"pending_provisioned_count": count("The number of licences provisioned and not yet in use."),
				}},
			},
		},
	}
}

func (d *AccountUsageDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := licensingDataSourceClient(req.ProviderData, &resp.Diagnostics); agg != nil {
		d.client = agg
	}
}

func (d *AccountUsageDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been properly configured with Azure DevOps credentials.")
		return
	}
	rows, err := d.client.LicensingClient.GetAccountLicensesUsage(d.client.Ctx, licensing.GetAccountLicensesUsageArgs{})
	if err != nil {
		resp.Diagnostics.AddError("Error reading licence usage", fmt.Sprintf("reading the licence usage of the organization: %s", err))
		return
	}
	state := accountUsageDataModel{
		ID:    types.StringValue(licensingAccountUsageID),
		Usage: accountUsageFlatten(rows),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// accountUsageLicenseTypes names the numeric licence codes the usage route
// sends (the values of the service's AccountLicenseType enumeration).
var accountUsageLicenseTypes = map[int]licensing.AccountLicenseType{
	0: licensing.AccountLicenseTypeValues.None,
	1: licensing.AccountLicenseTypeValues.EarlyAdopter,
	2: licensing.AccountLicenseTypeValues.Express,
	3: licensing.AccountLicenseTypeValues.Professional,
	4: licensing.AccountLicenseTypeValues.Advanced,
	5: licensing.AccountLicenseTypeValues.Stakeholder,
}

// accountUsageFlatten maps the API rows to the state rows; a nil list is empty.
func accountUsageFlatten(rows *[]licensing.AccountLicenseUsage) []accountUsageRowModel {
	out := make([]accountUsageRowModel, 0)
	if rows == nil {
		return out
	}
	for _, r := range *rows {
		row := accountUsageRowModel{
			LicenseType:             types.StringNull(),
			LicenseCode:             types.Int64Null(),
			LicensingSource:         types.StringNull(),
			ProvisionedCount:        licensingIntValue(r.ProvisionedCount),
			UsedCount:               licensingIntValue(r.UsedCount),
			MsdnExpiredCount:        licensingIntValue(r.MsdnExpiredCount),
			DisabledCount:           licensingIntValue(r.DisabledCount),
			PendingProvisionedCount: licensingIntValue(r.PendingProvisionedCount),
		}
		if r.License != nil {
			row.LicenseCode = licensingIntValue(r.License.License)
			row.LicensingSource = licensingStringOf(r.License.Source)
			if r.License.License != nil {
				if name, ok := accountUsageLicenseTypes[*r.License.License]; ok {
					row.LicenseType = types.StringValue(string(name))
				}
			}
		}
		out = append(out, row)
	}
	return out
}
