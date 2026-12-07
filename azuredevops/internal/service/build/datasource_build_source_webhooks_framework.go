package build

// datasource_build_source_webhooks_framework.go — terraform-plugin-framework data source
// data.betterado_build_source_webhooks: the webhooks registered for a source-provider
// repository (GET {project}/_apis/sourceProviders/{providerName}/webhooks).

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*BuildSourceWebhooksDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*BuildSourceWebhooksDataSource)(nil)
)

var buildSourceWebhooksUUIDPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// BuildSourceWebhooksDataSource is the framework data source for data.betterado_build_source_webhooks.
type BuildSourceWebhooksDataSource struct {
	client *client.AggregatedClient
}

// NewBuildSourceWebhooksDataSource returns the framework data source for betterado_build_source_webhooks.
func NewBuildSourceWebhooksDataSource() datasource.DataSource {
	return &BuildSourceWebhooksDataSource{}
}

// buildSourceWebhooksDataModel is the state model for betterado_build_source_webhooks.
type buildSourceWebhooksDataModel struct {
	ID                types.String               `tfsdk:"id"`
	ProjectID         types.String               `tfsdk:"project_id"`
	ProviderName      types.String               `tfsdk:"provider_name"`
	ServiceEndpointID types.String               `tfsdk:"service_endpoint_id"`
	Repository        types.String               `tfsdk:"repository"`
	Webhooks          []buildSourceWebhooksEntry `tfsdk:"webhooks"`
}

// buildSourceWebhooksEntry is one webhook in the webhooks list.
type buildSourceWebhooksEntry struct {
	Name  types.String   `tfsdk:"name"`
	Types []types.String `tfsdk:"types"`
	URL   types.String   `tfsdk:"url"`
}

func (d *BuildSourceWebhooksDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_source_webhooks"
}

func (d *BuildSourceWebhooksDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the webhooks registered for a repository of a source provider (GitHub, Bitbucket, Azure Repos and so on) that builds in an Azure DevOps project can be triggered from.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project, provider, service endpoint and repository the webhooks were listed for, joined with `/`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project.",
			},
			"provider_name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the source provider, for example `github`, `bitbucket` or `TfsGit`.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"service_endpoint_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of the service connection to query the provider with. Omit it for providers that use none, such as `TfsGit`.",
				Validators: []validator.String{stringvalidator.RegexMatches(
					buildSourceWebhooksUUIDPattern, "value must be a valid UUID (xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx)",
				)},
			},
			"repository": schema.StringAttribute{
				Optional:    true,
				Description: "The provider's identifier or name of the repository to list webhooks for. Omit it for providers that hold one repository only.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"webhooks": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The webhooks registered for the repository. Empty when there are none.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{Computed: true, Description: "The friendly name of the repository."},
						"types": schema.ListAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The trigger types the webhook is registered for, for example `continuousIntegration` or `pullRequest`.",
						},
						"url": schema.StringAttribute{Computed: true, Description: "The URL of the repository."},
					},
				},
			},
		},
	}
}

func (d *BuildSourceWebhooksDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *BuildSourceWebhooksDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}

	var config buildSourceWebhooksDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := build.ListWebhooksArgs{
		Project:      converter.String(config.ProjectID.ValueString()),
		ProviderName: converter.String(config.ProviderName.ValueString()),
	}
	if !config.ServiceEndpointID.IsNull() {
		endpointID, err := uuid.Parse(config.ServiceEndpointID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Invalid service_endpoint_id", fmt.Sprintf("%q is not a UUID: %v", config.ServiceEndpointID.ValueString(), err))
			return
		}
		args.ServiceEndpointId = &endpointID
	}
	if !config.Repository.IsNull() {
		args.Repository = converter.String(config.Repository.ValueString())
	}

	hooks, err := d.client.BuildClient.ListWebhooks(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error listing source webhooks", fmt.Sprintf(
			"Listing %q webhooks of project %q failed: %v", config.ProviderName.ValueString(), config.ProjectID.ValueString(), err,
		))
		return
	}

	entries := make([]buildSourceWebhooksEntry, 0)
	if hooks != nil {
		for i := range *hooks {
			entries = append(entries, flattenBuildSourceWebhook(&(*hooks)[i]))
		}
	}

	state := config
	state.ID = types.StringValue(buildSourceWebhooksID(config))
	state.Webhooks = entries
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// buildSourceWebhooksID joins the lookup arguments that are set into the data source ID.
func buildSourceWebhooksID(config buildSourceWebhooksDataModel) string {
	parts := []string{config.ProjectID.ValueString(), config.ProviderName.ValueString()}
	if !config.ServiceEndpointID.IsNull() {
		parts = append(parts, config.ServiceEndpointID.ValueString())
	}
	if !config.Repository.IsNull() {
		parts = append(parts, config.Repository.ValueString())
	}
	return strings.Join(parts, "/")
}

// flattenBuildSourceWebhook maps an API webhook into one list entry.
func flattenBuildSourceWebhook(h *build.RepositoryWebhook) buildSourceWebhooksEntry {
	entry := buildSourceWebhooksEntry{
		Name:  types.StringPointerValue(h.Name),
		URL:   types.StringPointerValue(h.Url),
		Types: []types.String{},
	}
	if h.Types != nil {
		for _, t := range *h.Types {
			entry.Types = append(entry.Types, types.StringValue(string(t)))
		}
	}
	return entry
}
