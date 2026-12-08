package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organization"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*ClientConfigDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ClientConfigDataSource)(nil)
)

// ClientConfigDataSource is the terraform-plugin-framework implementation of
// the betterado_client_config data source.
type ClientConfigDataSource struct {
	client *client.AggregatedClient
}

// NewClientConfigDataSource returns a new datasource.DataSource.
func NewClientConfigDataSource() datasource.DataSource {
	return &ClientConfigDataSource{}
}

// clientConfigModel is the Terraform state model for betterado_client_config.
type clientConfigModel struct {
	ID                 types.String `tfsdk:"id"`
	Name               types.String `tfsdk:"name"`
	OrganizationURL    types.String `tfsdk:"organization_url"`
	OwnerID            types.String `tfsdk:"owner_id"`
	Status             types.String `tfsdk:"status"`
	TenantID           types.String `tfsdk:"tenant_id"`
	DateCreated        types.String `tfsdk:"date_created"`
	LastUpdated        types.String `tfsdk:"last_updated"`
	PreferredRegion    types.String `tfsdk:"preferred_region"`
	PreferredGeography types.String `tfsdk:"preferred_geography"`
	Properties         types.Map    `tfsdk:"properties"`
	Data               types.Map    `tfsdk:"data"`
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (d *ClientConfigDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_client_config"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (d *ClientConfigDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the organization the provider is configured for: its name and URL, and the owner, status, tenant, region, creation and update times and property bags the service holds for it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
			},
			"name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the Azure DevOps organization.",
			},
			"organization_url": schema.StringAttribute{
				Computed:    true,
				Description: "The URL of the Azure DevOps organization.",
			},
			"owner_id": schema.StringAttribute{
				Computed:    true,
				Description: "The owner ID of the Azure DevOps organization. Null when the service does not return one.",
			},
			"status": schema.StringAttribute{
				Computed:    true,
				Description: "The status of the Azure DevOps organization. Null when the service does not return one.",
			},
			"tenant_id": schema.StringAttribute{
				Computed:    true,
				Description: "The tenant ID of the Azure DevOps organization. Null when the organization is not backed by a tenant.",
			},
			"date_created": schema.StringAttribute{
				Computed:    true,
				Description: "When the organization was created, as an RFC 3339 timestamp.",
			},
			"last_updated": schema.StringAttribute{
				Computed:    true,
				Description: "When the organization was last updated, as an RFC 3339 timestamp.",
			},
			"preferred_region": schema.StringAttribute{
				Computed:    true,
				Description: "The region the organization is hosted in (for example `EAU`).",
			},
			"preferred_geography": schema.StringAttribute{
				Computed:    true,
				Description: "The geography the organization is hosted in (for example `AU`).",
			},
			"properties": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The property bag of the organization collection. A value that is not a string is JSON encoded.",
			},
			"data": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The data bag of the organization collection. A value that is not a string is JSON encoded.",
			},
		},
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (d *ClientConfigDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// ── Read ──────────────────────────────────────────────────────────────────────

func (d *ClientConfigDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.OrganizationClient == nil {
		resp.Diagnostics.AddError("client not configured", "betterado_client_config: the provider client is not configured")
		return
	}

	orgName, err := clientConfigOrganizationName(d.client.OrganizationURL)
	if err != nil {
		resp.Diagnostics.AddError("invalid organization URL", err.Error())
		return
	}

	orgMeta, err := d.client.OrganizationClient.GetOrganization(d.client.Ctx, orgName)
	if err != nil {
		resp.Diagnostics.AddError("reading organization metadata", err.Error())
		return
	}

	model, diags := clientConfigFlatten(ctx, d.client.OrganizationURL, orgMeta)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// clientConfigOrganizationName returns the organization name, the first path
// segment of the organization URL (https://dev.azure.com/{org}).
func clientConfigOrganizationName(organizationURL string) (string, error) {
	u, err := url.Parse(organizationURL)
	if err != nil {
		return "", fmt.Errorf("unexpected format %q: %w", organizationURL, err)
	}
	name := strings.SplitN(strings.Trim(u.Path, "/"), "/", 2)[0]
	if u.Host == "" || name == "" {
		return "", fmt.Errorf("unexpected format %q: expected https://<host>/<organization>", organizationURL)
	}
	return name, nil
}

// clientConfigFlatten maps the organization collection to the data source model.
// Fields the service omits become null, never an empty string.
func clientConfigFlatten(ctx context.Context, organizationURL string, org *organization.Organization) (clientConfigModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	if org == nil {
		diags.AddError("reading organization metadata", "the service returned no organization")
		return clientConfigModel{}, diags
	}
	if org.Id == nil || *org.Id == "" {
		diags.AddError("reading organization metadata", "the service response carries no organization id")
	}
	if org.Name == nil || *org.Name == "" {
		diags.AddError("reading organization metadata", "the service response carries no organization name")
	}
	if diags.HasError() {
		return clientConfigModel{}, diags
	}

	properties, propDiags := clientConfigBag(ctx, "properties", org.Properties)
	diags.Append(propDiags...)
	data, dataDiags := clientConfigBag(ctx, "data", org.Data)
	diags.Append(dataDiags...)
	if diags.HasError() {
		return clientConfigModel{}, diags
	}

	return clientConfigModel{
		ID:                 types.StringValue(*org.Id),
		Name:               types.StringValue(*org.Name),
		OrganizationURL:    types.StringValue(organizationURL),
		OwnerID:            types.StringPointerValue(org.Owner),
		Status:             types.StringPointerValue(org.Status),
		TenantID:           types.StringPointerValue(org.TenantId),
		DateCreated:        types.StringPointerValue(org.DateCreated),
		LastUpdated:        types.StringPointerValue(org.LastUpdated),
		PreferredRegion:    types.StringPointerValue(org.PreferredRegion),
		PreferredGeography: types.StringPointerValue(org.PreferredGeography),
		Properties:         properties,
		Data:               data,
	}, diags
}

// clientConfigBag turns a decoded JSON object (the service's free-form
// property and data bags) into a map of strings; a value that is not a string
// is JSON encoded. An absent bag is null.
func clientConfigBag(ctx context.Context, name string, bag interface{}) (types.Map, diag.Diagnostics) {
	var diags diag.Diagnostics
	if bag == nil {
		return types.MapNull(types.StringType), diags
	}
	obj, ok := bag.(map[string]interface{})
	if !ok {
		diags.AddError("reading organization metadata", fmt.Sprintf("the %s bag is a %T, expected a JSON object", name, bag))
		return types.MapNull(types.StringType), diags
	}
	values := make(map[string]string, len(obj))
	for k, v := range obj {
		if s, isString := v.(string); isString {
			values[k] = s
			continue
		}
		encoded, err := json.Marshal(v)
		if err != nil {
			diags.AddError("reading organization metadata", fmt.Sprintf("encoding %s[%q]: %s", name, k, err))
			return types.MapNull(types.StringType), diags
		}
		values[k] = string(encoded)
	}
	m, mapDiags := types.MapValueFrom(ctx, types.StringType, values)
	diags.Append(mapDiags...)
	return m, diags
}
