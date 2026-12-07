package memberentitlementmanagement

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/entitlementreads"
)

// userEntitlementsDataSourceID is the fixed id of the search.
const userEntitlementsDataSourceID = "user-entitlements"

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*UserEntitlementsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*UserEntitlementsDataSource)(nil)
)

// UserEntitlementsDataSource is the terraform-plugin-framework implementation
// of the betterado_user_entitlements data source.
type UserEntitlementsDataSource struct {
	client *client.AggregatedClient
}

// NewUserEntitlementsDataSource returns a new datasource.DataSource for betterado_user_entitlements.
func NewUserEntitlementsDataSource() datasource.DataSource {
	return &UserEntitlementsDataSource{}
}

// userEntitlementsDataModel is the Terraform state model of the data source.
type userEntitlementsDataModel struct {
	ID           types.String                       `tfsdk:"id"`
	Filter       types.String                       `tfsdk:"filter"`
	OrderBy      types.String                       `tfsdk:"order_by"`
	Select       types.String                       `tfsdk:"select"`
	TotalCount   types.Int64                        `tfsdk:"total_count"`
	Entitlements []entitlementReadsEntitlementModel `tfsdk:"entitlements"`
}

func (d *UserEntitlementsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_user_entitlements"
}

func (d *UserEntitlementsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := entitlementReadsSearchInputs("Comma separated parts to read for each entitlement: license, extensions, projects, groupRules. Without projects, extensions or groupRules the matching lists of an entitlement come back empty.")
	attributes["entitlements"] = schema.ListNestedAttribute{
		Computed:     true,
		Description:  "The matching user entitlements, in the order the service returns them. Every page of the search is read.",
		NestedObject: schema.NestedAttributeObject{Attributes: entitlementReadsEntitlementAttributes()},
	}
	resp.Schema = schema.Schema{
		Description: "Searches the user entitlements (user, licence and project membership) of the organisation, by licence, name or any other filter the service supports.",
		Attributes:  attributes,
	}
}

func (d *UserEntitlementsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := entitlementReadsClient(req, &resp.Diagnostics); agg != nil {
		d.client = agg
	}
}

func (d *UserEntitlementsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model userEntitlementsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	rows, total, err := entitlementReadsSearchAll(ctx, d.client.EntitlementReadsClient.SearchUserEntitlements, entitlementreads.SearchEntitlementsArgs{
		Filter:  entitlementReadsStringPointer(model.Filter),
		OrderBy: entitlementReadsStringPointer(model.OrderBy),
		Select:  entitlementReadsStringPointer(model.Select),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error searching the user entitlements", err.Error())
		return
	}

	model.ID = types.StringValue(userEntitlementsDataSourceID)
	model.TotalCount = entitlementReadsTotal(total)
	model.Entitlements = entitlementReadsFlattenEntitlements(rows)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
