package core

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*ProxiesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ProxiesDataSource)(nil)
)

// ProxiesDataSource is the terraform-plugin-framework implementation of
// data.betterado_proxies.
type ProxiesDataSource struct {
	client *client.AggregatedClient
}

// NewProxiesDataSource returns a new datasource.DataSource for data.betterado_proxies.
func NewProxiesDataSource() datasource.DataSource {
	return &ProxiesDataSource{}
}

type proxiesDataModel struct {
	ID       types.String `tfsdk:"id"`
	ProxyURL types.String `tfsdk:"proxy_url"`
	Proxies  types.List   `tfsdk:"proxies"`
}

func (d *ProxiesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_proxies"
}

func (d *ProxiesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the proxy registrations of the organisation.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source: the `proxy_url` filter, or `proxies` when none is set.",
			},
			"proxy_url": schema.StringAttribute{
				Optional:    true,
				Description: "Return only the proxy registered under this URL.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"proxies": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The proxy registrations.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"url":            schema.StringAttribute{Computed: true, Description: "The URL of the proxy server."},
						"friendly_name":  schema.StringAttribute{Computed: true, Description: "The friendly name of the proxy server."},
						"description":    schema.StringAttribute{Computed: true, Description: "The description of the proxy."},
						"site":           schema.StringAttribute{Computed: true, Description: "The site the proxy server is located in, for example `NA-WA-RED`."},
						"site_default":   schema.BoolAttribute{Computed: true, Description: "Whether the proxy is the default for its site."},
						"global_default": schema.BoolAttribute{Computed: true, Description: "Whether the proxy is the global default."},
					},
				},
			},
		},
	}
}

func (d *ProxiesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *ProxiesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model proxiesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := adocore.GetProxiesArgs{}
	id := "proxies"
	if !model.ProxyURL.IsNull() && !model.ProxyURL.IsUnknown() {
		v := model.ProxyURL.ValueString()
		args.ProxyUrl = &v
		id = v
	}
	proxies, err := d.client.CoreClient.GetProxies(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("reading proxies", err.Error())
		return
	}

	items := []proxyListItemModel{}
	if proxies != nil {
		for _, p := range *proxies {
			items = append(items, flattenProxy(p))
		}
	}
	list, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: proxyListItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(id)
	model.Proxies = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
