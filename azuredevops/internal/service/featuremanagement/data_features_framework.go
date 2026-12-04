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

// featuresListAllID is the data source id when no target contribution narrows the list.
const featuresListAllID = "all"

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*FeaturesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*FeaturesDataSource)(nil)
)

// FeaturesDataSource is the terraform-plugin-framework data source for
// betterado_features: the definitions of all contributed features.
type FeaturesDataSource struct {
	client *client.AggregatedClient
}

// NewFeaturesDataSource returns a new datasource.DataSource for betterado_features.
func NewFeaturesDataSource() datasource.DataSource {
	return &FeaturesDataSource{}
}

// featuresListDataModel is the Terraform state model for betterado_features.
type featuresListDataModel struct {
	ID                   types.String `tfsdk:"id"`
	TargetContributionID types.String `tfsdk:"target_contribution_id"`
	Features             types.List   `tfsdk:"features"`
}

func (d *FeaturesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_features"
}

func (d *FeaturesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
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
		MarkdownDescription: "Use this data source to list the definitions of the contributed Azure DevOps features " +
			"(their names, default states, the scopes they can be set at and the rules that compute their state), " +
			"optionally only those that target one contribution. To read one definition, use `betterado_feature`; " +
			"to read or set the state of a feature, use `betterado_feature_flag`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The value of `target_contribution_id` when set, otherwise `" + featuresListAllID + "`.",
			},
			"target_contribution_id": schema.StringAttribute{
				Optional:    true,
				Description: "Only list the features that target this contribution (e.g. \"ms.vss-work-web.work-hub-group\"). When unset, every feature definition is listed.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"features": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The feature definitions, ordered by `feature_id`.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"feature_id": schema.StringAttribute{
							Computed:    true,
							Description: "The full contribution id of the feature (e.g. \"ms.vss-work.agile\").",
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
				},
			},
		},
	}
}

func (d *FeaturesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *FeaturesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.FeatureManagementClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_features data source Read: provider client not configured")
		return
	}

	var model featuresListDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := featuremanagementapi.GetFeaturesArgs{}
	id := featuresListAllID
	if !model.TargetContributionID.IsNull() && !model.TargetContributionID.IsUnknown() {
		target := model.TargetContributionID.ValueString()
		args.TargetContributionId = converter.String(target)
		id = target
	}

	features, err := d.client.FeatureManagementClient.GetFeatures(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading features", fmt.Sprintf("GetFeatures failed: %s", err))
		return
	}
	var definitions []featuremanagementapi.ContributedFeature
	if features != nil {
		definitions = *features
	}

	list, diags := flattenFeaturesList(ctx, definitions)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	next := model
	next.ID = types.StringValue(id)
	next.Features = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &next)...)
}
