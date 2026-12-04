package memberentitlementmanagement

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = (*UserEntitlementDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*UserEntitlementDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*UserEntitlementDataSource)(nil)
)

// UserEntitlementDataSource is the terraform-plugin-framework implementation
// of the betterado_user_entitlement data source. A user entitlement is looked
// up by its ID or by the principal name of the user.
type UserEntitlementDataSource struct {
	client *client.AggregatedClient
}

// NewUserEntitlementDataSource returns a new datasource.DataSource for
// betterado_user_entitlement.
func NewUserEntitlementDataSource() datasource.DataSource {
	return &UserEntitlementDataSource{}
}

func (d *UserEntitlementDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_user_entitlement"
}

func (d *UserEntitlementDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = userEntitlementDataSourceSchema()
}

func (d *UserEntitlementDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("principal_name")),
	}
}

func (d *UserEntitlementDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

func (d *UserEntitlementDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model userEntitlementModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been properly configured with Azure DevOps credentials.")
		return
	}

	var id uuid.UUID
	switch {
	case userEntitlementIsKnown(model.ID):
		parsed, err := uuid.Parse(model.ID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Invalid user entitlement ID", err.Error())
			return
		}
		id = parsed
	case userEntitlementIsKnown(model.PrincipalName):
		found, err := userEntitlementIDByPrincipalName(d.client, model.PrincipalName.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Error finding user entitlement", err.Error())
			return
		}
		id = found
	default:
		resp.Diagnostics.AddError("Missing lookup", "Set either `id` or `principal_name`.")
		return
	}

	ue, gone, err := userEntitlementFetch(d.client, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading user entitlement", err.Error())
		return
	}
	if gone {
		resp.Diagnostics.AddError("User entitlement not found",
			fmt.Sprintf("No user entitlement with id %s exists in the organization.", id))
		return
	}

	model.ID = types.StringValue(id.String())
	resp.Diagnostics.Append(flattenUserEntitlementFramework(ctx, &model, ue)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// userEntitlementFilterLiteral quotes a value for an OData-style filter.
func userEntitlementFilterLiteral(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

// userEntitlementIDByPrincipalName finds the one entitlement whose principal
// name equals name (letter case ignored). The service's name filter matches
// substrings of display names and e-mails, so the candidates are narrowed to
// an exact match; none or several is an error. The SDK's paged list carries no
// continuation token, so only the first page is searched: an exact principal
// name is unique and the filter keeps the page small.
func userEntitlementIDByPrincipalName(c *client.AggregatedClient, name string) (uuid.UUID, error) {
	filter := "name eq " + userEntitlementFilterLiteral(name)
	page, err := c.MemberEntitleManagementClient.SearchUserEntitlements(c.Ctx,
		memberentitlementmanagement.SearchUserEntitlementsArgs{Filter: &filter})
	if err != nil {
		return uuid.Nil, fmt.Errorf("searching user entitlements for %q: %w", name, err)
	}
	var matches []uuid.UUID
	if page != nil && page.Members != nil {
		for _, m := range *page.Members {
			if m.Id == nil || m.User == nil || m.User.PrincipalName == nil {
				continue
			}
			if strings.EqualFold(*m.User.PrincipalName, name) {
				matches = append(matches, *m.Id)
			}
		}
	}
	switch len(matches) {
	case 0:
		return uuid.Nil, fmt.Errorf("no user entitlement with principal name %q exists in the organization", name)
	case 1:
		return matches[0], nil
	default:
		return uuid.Nil, fmt.Errorf("%d user entitlements have principal name %q", len(matches), name)
	}
}
