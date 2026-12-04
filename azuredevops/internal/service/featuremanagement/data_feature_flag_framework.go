package featuremanagement

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*FeatureFlagDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*FeatureFlagDataSource)(nil)

	_ datasource.DataSourceWithValidateConfig = (*FeatureFlagDataSource)(nil)
)

// FeatureFlagDataSource is the terraform-plugin-framework data source for
// betterado_feature_flag.
type FeatureFlagDataSource struct {
	client *client.AggregatedClient
}

// NewFeatureFlagDataSource returns a new datasource.DataSource for
// betterado_feature_flag.
func NewFeatureFlagDataSource() datasource.DataSource {
	return &FeatureFlagDataSource{}
}

// featureFlagDataModel is the Terraform state model for the
// betterado_feature_flag data source.
type featureFlagDataModel struct {
	FeatureID  types.String `tfsdk:"feature_id"`
	ScopeName  types.String `tfsdk:"scope_name"`
	ScopeValue types.String `tfsdk:"scope_value"`
	State      types.String `tfsdk:"state"`
	Overridden types.Bool   `tfsdk:"overridden"`
	Reason     types.String `tfsdk:"reason"`
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (d *FeatureFlagDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_feature_flag"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (d *FeatureFlagDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Use this data source to read the current state of an Azure DevOps Feature Management feature flag for a project, or for the whole organization when scope_name and scope_value are omitted.",
		Attributes: map[string]schema.Attribute{
			"feature_id": schema.StringAttribute{
				Required:    true,
				Description: "The full contribution id of the feature (e.g. \"ms.vss-work.agile\").",
			},
			"scope_name": schema.StringAttribute{
				Optional:    true,
				Description: "The setting scope name. The only named scope is \"project\". Omit together with scope_value to read the organization-wide state.",
				Validators: []validator.String{
					stringvalidator.OneOf(featureFlagScopeProject),
				},
			},
			"scope_value": schema.StringAttribute{
				Optional:    true,
				Description: "The scope value: the project id (UUID) when scope_name is \"project\". Omit together with scope_name to read the organization-wide state.",
			},
			"state": schema.StringAttribute{
				Computed:    true,
				Description: "The current feature state: \"enabled\", \"disabled\", or \"undefined\".",
			},
			"overridden": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the feature state has been set by an override rule.",
			},
			"reason": schema.StringAttribute{
				Computed:    true,
				Description: "Reason the service reports for the feature state (output only).",
			},
		},
	}
}

// ValidateConfig checks the scope_name / scope_value pair at plan time.
func (d *FeatureFlagDataSource) ValidateConfig(ctx context.Context, req datasource.ValidateConfigRequest, resp *datasource.ValidateConfigResponse) {
	var name, value types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("scope_name"), &name)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("scope_value"), &value)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(featureFlagValidateScope(name, value)...)
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (d *FeatureFlagDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *FeatureFlagDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feature_flag data source Read: provider client not configured")
		return
	}

	var model featureFlagDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	featureID := model.FeatureID.ValueString()
	scope := featureFlagScopeOf(model.ScopeName, model.ScopeValue)

	state, err := featureFlagGet(ctx, d.client.FeatureManagementClient, featureID, scope)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading feature flag",
			fmt.Sprintf("reading feature %q at scope %s failed: %s", featureID, scope, err),
		)
		return
	}

	if state == nil || state.State == nil {
		resp.Diagnostics.AddError(
			"Feature flag not found",
			fmt.Sprintf("the service returned no state for feature %q at scope %s", featureID, scope),
		)
		return
	}

	model.State = types.StringValue(string(*state.State))

	if state.Overridden != nil {
		model.Overridden = types.BoolValue(*state.Overridden)
	} else {
		model.Overridden = types.BoolValue(false)
	}

	if state.Reason != nil {
		model.Reason = types.StringValue(*state.Reason)
	} else {
		model.Reason = types.StringValue("")
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
