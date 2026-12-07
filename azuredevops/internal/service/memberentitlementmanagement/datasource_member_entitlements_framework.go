package memberentitlementmanagement

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/entitlementreads"
)

// memberEntitlementsDataSourceID is the fixed id of the search.
const memberEntitlementsDataSourceID = "member-entitlements"

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*MemberEntitlementsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*MemberEntitlementsDataSource)(nil)
)

// MemberEntitlementsDataSource is the terraform-plugin-framework implementation
// of the betterado_member_entitlements data source.
type MemberEntitlementsDataSource struct {
	client *client.AggregatedClient
}

// NewMemberEntitlementsDataSource returns a new datasource.DataSource for betterado_member_entitlements.
func NewMemberEntitlementsDataSource() datasource.DataSource {
	return &MemberEntitlementsDataSource{}
}

// memberEntitlementsDataModel is the Terraform state model of the data source.
type memberEntitlementsDataModel struct {
	ID         types.String                       `tfsdk:"id"`
	Filter     types.String                       `tfsdk:"filter"`
	OrderBy    types.String                       `tfsdk:"order_by"`
	Select     types.String                       `tfsdk:"select"`
	TotalCount types.Int64                        `tfsdk:"total_count"`
	Members    []entitlementReadsEntitlementModel `tfsdk:"members"`
}

func (d *MemberEntitlementsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_member_entitlements"
}

func (d *MemberEntitlementsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := entitlementReadsSearchInputs("Comma separated parts to read for each entitlement: license, extensions, projects, groupRules. Without projects, extensions or groupRules the matching lists of an entitlement come back empty.")
	attributes["members"] = schema.ListNestedAttribute{
		Computed:     true,
		Description:  "The matching member entitlements, in the order the service returns them. Every page of the search is read.",
		NestedObject: schema.NestedAttributeObject{Attributes: entitlementReadsEntitlementAttributes()},
	}
	resp.Schema = schema.Schema{
		Description: "Searches the member entitlements (user or service principal, licence and project membership) of the organisation, by licence, name or any other filter the service supports.",
		Attributes:  attributes,
	}
}

func (d *MemberEntitlementsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := entitlementReadsClient(req, &resp.Diagnostics); agg != nil {
		d.client = agg
	}
}

func (d *MemberEntitlementsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model memberEntitlementsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	rows, total, err := entitlementReadsSearchAll(ctx, d.client.EntitlementReadsClient.SearchMemberEntitlements, entitlementreads.SearchEntitlementsArgs{
		Filter:  entitlementReadsStringPointer(model.Filter),
		OrderBy: entitlementReadsStringPointer(model.OrderBy),
		Select:  entitlementReadsStringPointer(model.Select),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error searching the member entitlements", err.Error())
		return
	}

	model.ID = types.StringValue(memberEntitlementsDataSourceID)
	model.TotalCount = entitlementReadsTotal(total)
	model.Members = entitlementReadsFlattenEntitlements(rows)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
