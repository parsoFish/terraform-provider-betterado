package build

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &BuildSourceProvidersDataSource{}
	_ datasource.DataSourceWithConfigure = &BuildSourceProvidersDataSource{}
)

// BuildSourceProvidersDataSource is the framework data source for betterado_build_source_providers.
// It lists the source providers a project's pipelines can build from, with what each supports.
type BuildSourceProvidersDataSource struct {
	client *client.AggregatedClient
}

// NewBuildSourceProvidersDataSource returns a new framework datasource.DataSource for
// betterado_build_source_providers.
func NewBuildSourceProvidersDataSource() datasource.DataSource {
	return &BuildSourceProvidersDataSource{}
}

type buildSourceProvidersModel struct {
	ID        types.String             `tfsdk:"id"`
	ProjectID types.String             `tfsdk:"project_id"`
	Providers []buildSourceProviderRow `tfsdk:"providers"`
}

type buildSourceProviderRow struct {
	Name                  types.String            `tfsdk:"name"`
	SupportedCapabilities map[string]bool         `tfsdk:"supported_capabilities"`
	SupportedTriggers     []buildSourceTriggerRow `tfsdk:"supported_triggers"`
}

type buildSourceTriggerRow struct {
	Type                   types.String      `tfsdk:"type"`
	NotificationType       types.String      `tfsdk:"notification_type"`
	DefaultPollingInterval types.Int64       `tfsdk:"default_polling_interval"`
	SupportedCapabilities  map[string]string `tfsdk:"supported_capabilities"`
}

func (d *BuildSourceProvidersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_source_providers"
}

func (d *BuildSourceProvidersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the source providers a project's pipelines can build from (Azure Repos Git, " +
			"TFVC, GitHub, GitHub Enterprise, Bitbucket and others) and what each one supports.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the project.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project.",
				Validators:  build06NonEmptyValidators(),
			},
			"providers": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The source providers, in the order the service lists them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the source provider, for example `TfsGit` or `GitHub`. It is the `provider_name` of the other source data sources.",
						},
						"supported_capabilities": schema.MapAttribute{
							Computed:    true,
							ElementType: types.BoolType,
							Description: "The capabilities of the provider, for example `queryBranches` and `queryRepositories`.",
						},
						"supported_triggers": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The trigger types the provider supports.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"type": schema.StringAttribute{
										Computed:    true,
										Description: "The type of trigger, for example `continuousIntegration`.",
									},
									"notification_type": schema.StringAttribute{
										Computed:    true,
										Description: "How the trigger is notified of changes, for example `none`, `push` or `polling`.",
									},
									"default_polling_interval": schema.Int64Attribute{
										Computed:    true,
										Description: "The default interval to wait between polls; only meaningful for polling triggers.",
									},
									"supported_capabilities": schema.MapAttribute{
										Computed:    true,
										ElementType: types.StringType,
										Description: "How the trigger supports each capability: `unsupported`, `supported` or `required`.",
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *BuildSourceProvidersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = build06ConfigureClient(req, resp, "betterado_build_source_providers")
}

func (d *BuildSourceProvidersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_source_providers Read: provider client not configured")
		return
	}
	var model buildSourceProvidersModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	list, err := d.client.BuildClient.ListSourceProviders(ctx, build.ListSourceProvidersArgs{
		Project: converter.String(model.ProjectID.ValueString()),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading build source providers", err.Error())
		return
	}

	model.ID = model.ProjectID
	model.Providers = buildSourceProvidersFlatten(list)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// buildSourceProvidersFlatten maps the API providers to schema rows. The result and every map in it
// are never nil, so an empty collection reads as empty rather than null.
func buildSourceProvidersFlatten(list *[]build.SourceProviderAttributes) []buildSourceProviderRow {
	rows := []buildSourceProviderRow{}
	if list == nil {
		return rows
	}
	for _, p := range *list {
		capabilities := map[string]bool{}
		if p.SupportedCapabilities != nil {
			for k, v := range *p.SupportedCapabilities {
				capabilities[k] = v
			}
		}
		triggers := []buildSourceTriggerRow{}
		if p.SupportedTriggers != nil {
			for _, t := range *p.SupportedTriggers {
				triggerCapabilities := map[string]string{}
				if t.SupportedCapabilities != nil {
					for k, v := range *t.SupportedCapabilities {
						triggerCapabilities[k] = string(v)
					}
				}
				triggerType := types.StringNull()
				if t.Type != nil {
					triggerType = types.StringValue(string(*t.Type))
				}
				interval := types.Int64Null()
				if t.DefaultPollingInterval != nil {
					interval = types.Int64Value(int64(*t.DefaultPollingInterval))
				}
				triggers = append(triggers, buildSourceTriggerRow{
					Type:                   triggerType,
					NotificationType:       types.StringPointerValue(t.NotificationType),
					DefaultPollingInterval: interval,
					SupportedCapabilities:  triggerCapabilities,
				})
			}
		}
		rows = append(rows, buildSourceProviderRow{
			Name:                  types.StringPointerValue(p.Name),
			SupportedCapabilities: capabilities,
			SupportedTriggers:     triggers,
		})
	}
	return rows
}
