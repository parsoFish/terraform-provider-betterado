package featuremanagement

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = (*FeatureAvailabilityFlagDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*FeatureAvailabilityFlagDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*FeatureAvailabilityFlagDataSource)(nil)
)

// FeatureAvailabilityFlagDataSource reads one Azure DevOps service feature flag.
type FeatureAvailabilityFlagDataSource struct {
	client *client.AggregatedClient
}

// NewFeatureAvailabilityFlagDataSource returns a new datasource.DataSource for
// betterado_feature_availability_flag.
func NewFeatureAvailabilityFlagDataSource() datasource.DataSource {
	return &FeatureAvailabilityFlagDataSource{}
}

type featureAvailabilityFlagDataModel struct {
	ID             types.String `tfsdk:"id"`
	Name           types.String `tfsdk:"name"`
	UserEmail      types.String `tfsdk:"user_email"`
	UserID         types.String `tfsdk:"user_id"`
	ExplicitState  types.String `tfsdk:"explicit_state"`
	EffectiveState types.String `tfsdk:"effective_state"`
	Description    types.String `tfsdk:"description"`
}

func (d *FeatureAvailabilityFlagDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_feature_availability_flag"
}

func (d *FeatureAvailabilityFlagDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads one Azure DevOps service feature availability flag (`_apis/FeatureFlags/{name}`): its explicit and effective state, " +
			"for the organization or, when `user_email` or `user_id` is given, for that user.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The flag name.",
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The name of the feature flag, for example `Packaging.Feed.NewArtifactsWeb`.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"user_email": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Read the flag for the user with this e-mail address. Conflicts with `user_id`.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"user_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Read the flag for the user with this identity id (a UUID). Conflicts with `user_email`.",
				Validators:          []validator.String{validate.UUIDString()},
			},
			"explicit_state": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The state set explicitly on the flag: `On`, `Off` or `Undefined`.",
			},
			"effective_state": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The state the service evaluates the flag to.",
			},
			"description": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The description of the flag, as supplied by the service.",
			},
		},
	}
}

func (d *FeatureAvailabilityFlagDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.Conflicting(path.MatchRoot("user_email"), path.MatchRoot("user_id")),
	}
}

func (d *FeatureAvailabilityFlagDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = agg
}

func (d *FeatureAvailabilityFlagDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feature_availability_flag data source Read: provider client not configured")
		return
	}
	var model featureAvailabilityFlagDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	flag, err := featureAvailabilityFlagGet(ctx, d.client.FeatureAvailabilityClient, featureAvailabilityFlagLookup{
		Name:      model.Name.ValueString(),
		UserEmail: model.UserEmail.ValueString(),
		UserID:    model.UserID.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading feature flag", fmt.Sprintf("Reading feature flag %q failed: %s", model.Name.ValueString(), err))
		return
	}
	view, err := featureAvailabilityFlagFromAPI(flag)
	if err != nil {
		resp.Diagnostics.AddError("Error reading feature flag", fmt.Sprintf("Reading feature flag %q: %s", model.Name.ValueString(), err))
		return
	}

	next := model
	next.ID = model.Name
	next.ExplicitState = types.StringValue(view.ExplicitState)
	next.EffectiveState = types.StringValue(view.EffectiveState)
	next.Description = types.StringValue(view.Description)
	resp.Diagnostics.Append(resp.State.Set(ctx, &next)...)
}
