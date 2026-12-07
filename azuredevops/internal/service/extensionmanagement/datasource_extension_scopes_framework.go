package extensionmanagement

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmgmtreads"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = (*ExtensionScopesDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ExtensionScopesDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ExtensionScopesDataSource)(nil)
)

// ExtensionScopesDataSource is the terraform-plugin-framework implementation of
// the betterado_extension_scopes data source: the OAuth scopes (with titles and
// descriptions) an extension requests.
type ExtensionScopesDataSource struct {
	client *client.AggregatedClient
}

// NewExtensionScopesDataSource returns a new datasource.DataSource for betterado_extension_scopes.
func NewExtensionScopesDataSource() datasource.DataSource {
	return &ExtensionScopesDataSource{}
}

// extensionScopesItemModel is one scope an extension requests.
type extensionScopesItemModel struct {
	Value       types.String `tfsdk:"value"`
	Title       types.String `tfsdk:"title"`
	Description types.String `tfsdk:"description"`
}

// extensionScopesDataModel is the Terraform state model of the data source.
type extensionScopesDataModel struct {
	ID            types.String               `tfsdk:"id"`
	ExtensionID   types.String               `tfsdk:"extension_id"`
	PublisherName types.String               `tfsdk:"publisher_name"`
	ExtensionName types.String               `tfsdk:"extension_name"`
	Version       types.String               `tfsdk:"version"`
	Scopes        []extensionScopesItemModel `tfsdk:"scopes"`
}

func (d *ExtensionScopesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_extension_scopes"
}

func (d *ExtensionScopesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the scopes an extension requests. Select the extension either by extension_id, or by publisher_name, extension_name and version.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The extension_id, or publisher_name/extension_name/version.",
			},
			"extension_id": schema.StringAttribute{
				Optional:    true,
				Description: "Id of the extension. Conflicts with publisher_name, extension_name and version.",
			},
			"publisher_name": schema.StringAttribute{
				Optional:    true,
				Description: "Name of the extension's publisher. Requires extension_name and version.",
			},
			"extension_name": schema.StringAttribute{
				Optional:    true,
				Description: "Name of the extension. Requires publisher_name and version.",
			},
			"version": schema.StringAttribute{
				Optional:    true,
				Description: "Version of the extension. Requires publisher_name and extension_name.",
			},
			"scopes": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The scopes the extension requests, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"value": schema.StringAttribute{
							Computed:    true,
							Description: "The scope value, for example vso.build.",
						},
						"title": schema.StringAttribute{
							Computed:    true,
							Description: "Display title of the scope.",
						},
						"description": schema.StringAttribute{
							Computed:    true,
							Description: "Description of what the scope grants.",
						},
					},
				},
			},
		},
	}
}

// ConfigValidators requires exactly one way of selecting the extension: its id,
// or the publisher/extension/version triple.
func (d *ExtensionScopesDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(
			path.MatchRoot("extension_id"),
			path.MatchRoot("publisher_name"),
		),
		datasourcevalidator.RequiredTogether(
			path.MatchRoot("publisher_name"),
			path.MatchRoot("extension_name"),
			path.MatchRoot("version"),
		),
	}
}

func (d *ExtensionScopesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := extensionReadsClient(req, &resp.Diagnostics); agg != nil {
		d.client = agg
	}
}

func (d *ExtensionScopesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model extensionScopesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var (
		scopes *[]extensionmanagement.Scope
		id     string
		err    error
	)
	if !model.ExtensionID.IsNull() {
		id = model.ExtensionID.ValueString()
		scopes, err = d.client.ExtensionMgmtReadsClient.GetExtensionScopes(d.client.Ctx, extensionmgmtreads.GetExtensionScopesArgs{
			ExtensionId: &id,
		})
	} else {
		publisher := model.PublisherName.ValueString()
		extension := model.ExtensionName.ValueString()
		version := model.Version.ValueString()
		id = fmt.Sprintf("%s/%s/%s", publisher, extension, version)
		scopes, err = d.client.ExtensionMgmtReadsClient.GetExtensionScopesByName(d.client.Ctx, extensionmgmtreads.GetExtensionScopesByNameArgs{
			PublisherName: &publisher,
			ExtensionName: &extension,
			Version:       &version,
		})
	}
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Extension not found", fmt.Sprintf("No scopes found for extension %q: %s", id, err.Error()))
			return
		}
		resp.Diagnostics.AddError("Error reading extension scopes", err.Error())
		return
	}

	model.ID = types.StringValue(id)
	model.Scopes = extensionScopesFlatten(scopes)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// extensionScopesFlatten maps the API list to the state model; a nil list is an empty one.
func extensionScopesFlatten(scopes *[]extensionmanagement.Scope) []extensionScopesItemModel {
	out := make([]extensionScopesItemModel, 0)
	if scopes == nil {
		return out
	}
	for _, s := range *scopes {
		out = append(out, extensionScopesItemModel{
			Value:       types.StringPointerValue(s.Value),
			Title:       types.StringPointerValue(s.Title),
			Description: types.StringPointerValue(s.Description),
		})
	}
	return out
}
