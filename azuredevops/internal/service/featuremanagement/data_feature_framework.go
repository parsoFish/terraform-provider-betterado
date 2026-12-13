package featuremanagement

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	featuremanagementapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featuremanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*FeatureDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*FeatureDataSource)(nil)
)

// FeatureDataSource is the terraform-plugin-framework data source for
// betterado_feature: the definition of one contributed feature.
type FeatureDataSource struct {
	client *client.AggregatedClient
}

// NewFeatureDataSource returns a new datasource.DataSource for betterado_feature.
func NewFeatureDataSource() datasource.DataSource {
	return &FeatureDataSource{}
}

// featureDefinitionDataModel is the Terraform state model for betterado_feature.
type featureDefinitionDataModel struct {
	ID                           types.String `tfsdk:"id"`
	FeatureID                    types.String `tfsdk:"feature_id"`
	ServiceHost                  types.String `tfsdk:"service_host"`
	Name                         types.String `tfsdk:"name"`
	Description                  types.String `tfsdk:"description"`
	DefaultState                 types.Bool   `tfsdk:"default_state"`
	Scopes                       types.List   `tfsdk:"scopes"`
	Tags                         types.List   `tfsdk:"tags"`
	Order                        types.Int64  `tfsdk:"order"`
	IncludeAsClaim               types.Bool   `tfsdk:"include_as_claim"`
	FeatureProperties            types.Map    `tfsdk:"feature_properties"`
	DefaultValueRules            types.List   `tfsdk:"default_value_rules"`
	OverrideRules                types.List   `tfsdk:"override_rules"`
	FeatureStateChangedListeners types.List   `tfsdk:"feature_state_changed_listeners"`
	ServiceInstanceType          types.String `tfsdk:"service_instance_type"`
}

func (d *FeatureDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_feature"
}

func (d *FeatureDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	handlerAttrs := func(what string) map[string]schema.Attribute {
		return map[string]schema.Attribute{
			"name": schema.StringAttribute{
				Computed:    true,
				Description: "Name of the " + what + " handler.",
			},
			"properties": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Properties fed to the " + what + " handler. Every value is JSON-encoded (use jsondecode() to read it).",
			},
		}
	}

	resp.Schema = schema.Schema{
		MarkdownDescription: "Use this data source to read the definition of one contributed Azure DevOps feature " +
			"(its name, default state, the scopes it can be set at and the rules that compute its state). " +
			"To read or set the state of a feature, use `betterado_feature_flag`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The full contribution id of the feature (same as `feature_id`).",
			},
			"feature_id": schema.StringAttribute{
				Required:    true,
				Description: "The full contribution id of the feature (e.g. \"ms.vss-work.agile\").",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"service_host": schema.StringAttribute{
				Optional: true,
				Description: "The service host of the organization that serves the feature definition. " +
					"Definitions are served per host, and some exist on one host only. Defaults to \"dev\", the organization host. " +
					"Must be one of: " + featureDefinitionServiceHostList() + ".",
				Validators: []validator.String{stringvalidator.OneOf(client.FeatureManagementServiceHosts...)},
			},
			"name": schema.StringAttribute{
				Computed:    true,
				Description: "The friendly name of the feature.",
			},
			"description": schema.StringAttribute{
				Computed:    true,
				Description: "The description of the feature.",
			},
			"default_state": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the feature is enabled unless overridden at some scope.",
			},
			"scopes": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The scopes at which the state of the feature can be set.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"setting_scope": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the settings scope (e.g. \"project\"); null for the organization.",
						},
						"user_scoped": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether this is a per-user scope (true) or a host-wide scope (false).",
						},
					},
				},
			},
			"tags": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Tags associated with the feature (e.g. \"product\").",
			},
			"order": schema.Int64Attribute{
				Computed:    true,
				Description: "The suggested order to display the feature in.",
			},
			"include_as_claim": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the id of the feature is added to the claims of a request.",
			},
			"feature_properties": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Extra properties of the feature. Every value is JSON-encoded (use jsondecode() to read it).",
			},
			"default_value_rules": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "Rules that compute the default state when no scope sets it, evaluated in order.",
				NestedObject: schema.NestedAttributeObject{Attributes: handlerAttrs("rule")},
			},
			"override_rules": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "Rules that override the state before any explicit setting is checked, evaluated in order.",
				NestedObject: schema.NestedAttributeObject{Attributes: handlerAttrs("rule")},
			},
			"feature_state_changed_listeners": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "Handlers invoked after the state of the feature was changed.",
				NestedObject: schema.NestedAttributeObject{Attributes: handlerAttrs("listener")},
			},
			"service_instance_type": schema.StringAttribute{
				Computed:    true,
				Description: "The id of the service instance that owns the feature.",
			},
		},
	}
}

func (d *FeatureDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *FeatureDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feature data source Read: provider client not configured")
		return
	}

	var model featureDefinitionDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	featureID := model.FeatureID.ValueString()
	host := model.ServiceHost.ValueString()

	fmClient, err := featureDefinitionClient(ctx, d.client, host)
	if err != nil {
		resp.Diagnostics.AddError("Error selecting the service host", err.Error())
		return
	}

	feature, err := fmClient.GetFeature(ctx, featuremanagementapi.GetFeatureArgs{FeatureId: converter.String(featureID)})
	if err != nil {
		if isFeatureDefinitionNotFound(err) {
			resp.Diagnostics.AddError(
				"Feature not found",
				fmt.Sprintf("No feature definition %q on service host %q: %s", featureID, featureDefinitionHostName(host), err),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Error reading feature",
			fmt.Sprintf("GetFeature failed for feature %q on service host %q: %s", featureID, featureDefinitionHostName(host), err),
		)
		return
	}
	if feature == nil {
		resp.Diagnostics.AddError("Feature not found", fmt.Sprintf("GetFeature returned nothing for feature %q", featureID))
		return
	}

	flattened, diags := flattenFeatureDefinition(ctx, feature, featureID, model.ServiceHost)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &flattened)...)
}
