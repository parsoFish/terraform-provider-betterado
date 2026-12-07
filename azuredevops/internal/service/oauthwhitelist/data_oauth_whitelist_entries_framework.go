package oauthwhitelist

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/oauthwhitelist"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*oauthWhitelistEntriesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*oauthWhitelistEntriesDataSource)(nil)
)

// NewOAuthWhitelistEntriesDataSource is the constructor for the framework provider.
func NewOAuthWhitelistEntriesDataSource() datasource.DataSource {
	return &oauthWhitelistEntriesDataSource{}
}

// oauthWhitelistEntriesDataSource implements the betterado_oauth_whitelist_entries
// data source: the OAuth applications allowed to reach an organisation that has
// turned third-party OAuth access off.
type oauthWhitelistEntriesDataSource struct {
	entries         oauthwhitelist.Client
	organizationURL string
}

type oauthWhitelistEntriesDataModel struct {
	ID      types.String   `tfsdk:"id"`
	Entries []types.String `tfsdk:"entries"`
}

func (d *oauthWhitelistEntriesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_oauth_whitelist_entries"
}

func (d *oauthWhitelistEntriesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the entries of the OAuth whitelist of the Azure DevOps organization: the OAuth " +
			"applications allowed to reach an organization that has turned third-party OAuth access off. The service has only ever " +
			"served an empty whitelist to the provider's tests, so the fields of an entry are not modelled: each element of " +
			"`entries` is the entry as JSON (compact, keys sorted), for use with `jsondecode()`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The organization URL the whitelist was read from.",
			},
			"entries": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The whitelist entries, each as a JSON object, in ascending text order. Empty when the whitelist is empty.",
			},
		},
	}
}

func (d *oauthWhitelistEntriesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.entries = c.OAuthWhitelistClient
	d.organizationURL = c.OrganizationURL
}

func (d *oauthWhitelistEntriesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.entries == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_oauth_whitelist_entries: provider client not configured")
		return
	}

	listed, err := d.entries.ListEntries(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the OAuth whitelist", err.Error())
		return
	}

	rendered := []string{}
	if listed != nil {
		for i, entry := range *listed {
			text, err := json.Marshal(map[string]interface{}(entry))
			if err != nil {
				resp.Diagnostics.AddError("Error encoding an OAuth whitelist entry", fmt.Sprintf("entry %d: %s", i, err))
				return
			}
			rendered = append(rendered, string(text))
		}
	}
	sort.Strings(rendered)

	entries := make([]types.String, 0, len(rendered))
	for _, text := range rendered {
		entries = append(entries, types.StringValue(text))
	}
	state := oauthWhitelistEntriesDataModel{ID: types.StringValue(d.organizationURL), Entries: entries}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
