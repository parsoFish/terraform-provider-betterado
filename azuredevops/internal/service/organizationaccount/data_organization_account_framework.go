package organizationaccount

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*organizationAccountDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*organizationAccountDataSource)(nil)
)

type organizationAccountDataSource struct {
	client *client.AggregatedClient
}

// NewOrganizationAccountDataSource returns the betterado_organization data source.
func NewOrganizationAccountDataSource() datasource.DataSource {
	return &organizationAccountDataSource{}
}

func (d *organizationAccountDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_organization"
}

func (d *organizationAccountDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the Azure DevOps organization the provider is configured for (the account-level object that holds the collections).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The organization id.",
			},
			"name": schema.StringAttribute{
				Computed:    true,
				Description: "The organization name.",
			},
			"type": schema.StringAttribute{
				Computed:    true,
				Description: "The organization type, for example `Organization` or `Personal`.",
			},
			"status": schema.StringAttribute{
				Computed:    true,
				Description: "The organization status, for example `Enabled`.",
			},
			"preferred_region": schema.StringAttribute{
				Computed:    true,
				Description: "The region the organization is hosted in.",
			},
			"preferred_geography": schema.StringAttribute{
				Computed:    true,
				Description: "The geography the organization is hosted in.",
			},
			"collections": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The collections of the organization.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "The collection id.",
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The collection name.",
						},
						"data": schema.MapAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "Extra data of the collection. A value that is not a string is held as its JSON text.",
						},
					},
				},
			},
			"date_created": schema.StringAttribute{
				Computed:    true,
				Description: "When the organization was created (RFC 3339).",
			},
			"last_updated": schema.StringAttribute{
				Computed:    true,
				Description: "When the organization was last updated (RFC 3339).",
			},
			"properties": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The properties of the organization. A value that is not a string is held as its JSON text.",
			},
		},
	}
}

func (d *organizationAccountDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *organizationAccountDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	org, err := organizationAccountRead(ctx, d.client)
	if err != nil {
		resp.Diagnostics.AddError("Reading the organization", err.Error())
		return
	}
	state, diags := organizationAccountFlatten(org)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
