package licensing

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/licensingreads"
)

const (
	// licensingAccountEntitlementsPageSize is the page size of the list route
	// (the service allows up to 10000, and defaults to 100).
	licensingAccountEntitlementsPageSize = 500
	// licensingAccountEntitlementsMaxPages bounds the paging loops so a service
	// that never ends a listing cannot hang the read.
	licensingAccountEntitlementsMaxPages = 1000
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*LicensingAccountEntitlementsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*LicensingAccountEntitlementsDataSource)(nil)
)

// LicensingAccountEntitlementsDataSource is the terraform-plugin-framework
// implementation of betterado_licensing_account_entitlements: the licences of
// the account, optionally narrowed by a filter.
type LicensingAccountEntitlementsDataSource struct {
	client *client.AggregatedClient
}

// NewLicensingAccountEntitlementsDataSource returns a new datasource.DataSource for betterado_licensing_account_entitlements.
func NewLicensingAccountEntitlementsDataSource() datasource.DataSource {
	return &LicensingAccountEntitlementsDataSource{}
}

// licensingAccountEntitlementsDataModel is the Terraform state model of the data source.
type licensingAccountEntitlementsDataModel struct {
	ID           types.String                        `tfsdk:"id"`
	Filter       types.String                        `tfsdk:"filter"`
	Entitlements []licensingAccountEntitlementFields `tfsdk:"entitlements"`
}

func (d *LicensingAccountEntitlementsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_licensing_account_entitlements"
}

func (d *LicensingAccountEntitlementsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := licensingAccountEntitlementComputedAttributes()
	attrs["user_id"] = schema.StringAttribute{
		Computed:    true,
		Description: "Id of the user the licence belongs to.",
	}
	resp.Schema = schema.Schema{
		Description: "Lists the licences (account entitlements) of the Azure DevOps organization, optionally narrowed by a filter.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The filter, or all when no filter is set.",
			},
			"filter": schema.StringAttribute{
				Optional:    true,
				Description: "A filter expression passed to the licensing search, for example name eq 'jane'. Without it every licence is listed.",
			},
			"entitlements": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "The licences, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{Attributes: attrs},
			},
		},
	}
}

func (d *LicensingAccountEntitlementsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := licensingAccountEntitlementClient(req, &resp.Diagnostics); agg != nil {
		d.client = agg
	}
}

func (d *LicensingAccountEntitlementsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model licensingAccountEntitlementsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var (
		all []licensingreads.AccountEntitlement
		err error
	)
	if model.Filter.IsNull() || model.Filter.ValueString() == "" {
		all, err = d.listAll(ctx)
	} else {
		all, err = d.searchAll(ctx, model.Filter.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading account entitlements", err.Error())
		return
	}

	model.ID = types.StringValue("all")
	if !model.Filter.IsNull() && model.Filter.ValueString() != "" {
		model.ID = model.Filter
	}
	model.Entitlements = make([]licensingAccountEntitlementFields, 0, len(all))
	for i := range all {
		model.Entitlements = append(model.Entitlements, licensingAccountEntitlementFlatten(&all[i]))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// listAll pages through the list route until a short page ends the listing.
func (d *LicensingAccountEntitlementsDataSource) listAll(ctx context.Context) ([]licensingreads.AccountEntitlement, error) {
	var all []licensingreads.AccountEntitlement
	top := licensingAccountEntitlementsPageSize
	for page := 0; page < licensingAccountEntitlementsMaxPages; page++ {
		skip := len(all)
		got, err := d.client.LicensingReadsClient.ListAccountEntitlements(ctx, licensingreads.ListAccountEntitlementsArgs{Top: &top, Skip: &skip})
		if err != nil {
			return nil, err
		}
		if got == nil {
			return all, nil
		}
		all = append(all, *got...)
		if len(*got) < top {
			return all, nil
		}
	}
	return nil, fmt.Errorf("the licence listing did not end after %d pages", licensingAccountEntitlementsMaxPages)
}

// searchAll follows the continuation token of the filtered search until it ends.
func (d *LicensingAccountEntitlementsDataSource) searchAll(ctx context.Context, filter string) ([]licensingreads.AccountEntitlement, error) {
	var (
		all   []licensingreads.AccountEntitlement
		token *string
	)
	for page := 0; page < licensingAccountEntitlementsMaxPages; page++ {
		got, err := d.client.LicensingReadsClient.SearchAccountEntitlements(ctx, licensingreads.SearchAccountEntitlementsArgs{Filter: &filter, ContinuationToken: token})
		if err != nil {
			return nil, err
		}
		if got == nil {
			return all, nil
		}
		if got.AccountEntitlements != nil {
			all = append(all, *got.AccountEntitlements...)
		}
		next := got.ContinuationToken
		if next == nil || *next == "" {
			return all, nil
		}
		if token != nil && *token == *next {
			return nil, fmt.Errorf("the licence search returned the continuation token %q twice", *next)
		}
		token = next
	}
	return nil, fmt.Errorf("the licence search did not end after %d pages", licensingAccountEntitlementsMaxPages)
}
