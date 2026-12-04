package extensionmanagement

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmgmtreads"
)

// extensionStatesDataSourceID is the fixed id of the (organisation-wide) list.
const extensionStatesDataSourceID = "extension-states"

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*ExtensionStatesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ExtensionStatesDataSource)(nil)
)

// ExtensionStatesDataSource is the terraform-plugin-framework implementation of
// the betterado_extension_states data source.
type ExtensionStatesDataSource struct {
	client *client.AggregatedClient
}

// NewExtensionStatesDataSource returns a new datasource.DataSource for betterado_extension_states.
func NewExtensionStatesDataSource() datasource.DataSource {
	return &ExtensionStatesDataSource{}
}

// extensionStatesItemModel is the state of one installed extension.
type extensionStatesItemModel struct {
	PublisherName      types.String               `tfsdk:"publisher_name"`
	ExtensionName      types.String               `tfsdk:"extension_name"`
	Version            types.String               `tfsdk:"version"`
	Flags              types.String               `tfsdk:"flags"`
	LastUpdated        types.String               `tfsdk:"last_updated"`
	LastVersionCheck   types.String               `tfsdk:"last_version_check"`
	InstallationIssues []extensionReadsIssueModel `tfsdk:"installation_issues"`
}

// extensionStatesDataModel is the Terraform state model of the data source.
type extensionStatesDataModel struct {
	ID                        types.String               `tfsdk:"id"`
	IncludeDisabled           types.Bool                 `tfsdk:"include_disabled"`
	IncludeErrors             types.Bool                 `tfsdk:"include_errors"`
	IncludeInstallationIssues types.Bool                 `tfsdk:"include_installation_issues"`
	States                    []extensionStatesItemModel `tfsdk:"states"`
}

func (d *ExtensionStatesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_extension_states"
}

func (d *ExtensionStatesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the state (version, flags, last update and last version check) of every extension installed in the organisation.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Fixed identifier of the list.",
			},
			"include_disabled": schema.BoolAttribute{
				Optional:    true,
				Description: "Include disabled extensions. The service default is true.",
			},
			"include_errors": schema.BoolAttribute{
				Optional:    true,
				Description: "Include extensions that are in an error state.",
			},
			"include_installation_issues": schema.BoolAttribute{
				Optional:    true,
				Description: "Include the installation issues of each extension.",
			},
			"states": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The state of each installed extension, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"publisher_name": schema.StringAttribute{
							Computed:    true,
							Description: "Name of the extension's publisher.",
						},
						"extension_name": schema.StringAttribute{
							Computed:    true,
							Description: "Name of the extension.",
						},
						"version": schema.StringAttribute{
							Computed:    true,
							Description: "Installed version of the extension.",
						},
						"flags": schema.StringAttribute{
							Computed:    true,
							Description: "State flags as returned by the service, for example none, or builtIn, multiVersion, trusted.",
						},
						"last_updated": schema.StringAttribute{
							Computed:    true,
							Description: "When this installation was last updated (RFC 3339).",
						},
						"last_version_check": schema.StringAttribute{
							Computed:    true,
							Description: "When the version was last checked (RFC 3339).",
						},
						"installation_issues": schema.ListNestedAttribute{
							Computed:    true,
							Description: "Installation issues; populated only when include_installation_issues is true.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: extensionReadsIssueAttributes(),
							},
						},
					},
				},
			},
		},
	}
}

func (d *ExtensionStatesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := extensionReadsClient(req, &resp.Diagnostics); agg != nil {
		d.client = agg
	}
}

func (d *ExtensionStatesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model extensionStatesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := extensionmgmtreads.GetExtensionStatesArgs{
		IncludeDisabled:           extensionReadsBool(model.IncludeDisabled),
		IncludeErrors:             extensionReadsBool(model.IncludeErrors),
		IncludeInstallationIssues: extensionReadsBool(model.IncludeInstallationIssues),
	}
	states, err := d.client.ExtensionMgmtReadsClient.GetExtensionStates(d.client.Ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading extension states", err.Error())
		return
	}

	model.ID = types.StringValue(extensionStatesDataSourceID)
	model.States = extensionStatesFlatten(states)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// extensionStatesFlatten maps the API list to the state model; a nil list is
// an empty one.
func extensionStatesFlatten(states *[]extensionmanagement.ExtensionState) []extensionStatesItemModel {
	out := make([]extensionStatesItemModel, 0)
	if states == nil {
		return out
	}
	for _, s := range *states {
		out = append(out, extensionStatesItemModel{
			PublisherName:      types.StringPointerValue(s.PublisherName),
			ExtensionName:      types.StringPointerValue(s.ExtensionName),
			Version:            types.StringPointerValue(s.Version),
			Flags:              extensionReadsFlags(s.Flags),
			LastUpdated:        extensionReadsTime(s.LastUpdated),
			LastVersionCheck:   extensionReadsTime(s.LastVersionCheck),
			InstallationIssues: extensionReadsFlattenIssues(s.InstallationIssues),
		})
	}
	return out
}
