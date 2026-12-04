package featuremanagement

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	featureavailabilityapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featureavailability"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// featureAvailabilityFlagsListAllID is the data source id when no user narrows the list.
const featureAvailabilityFlagsListAllID = "all"

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*FeatureAvailabilityFlagsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*FeatureAvailabilityFlagsDataSource)(nil)
)

// FeatureAvailabilityFlagsDataSource lists the Azure DevOps service feature
// availability flags (betterado_feature_availability_flags).
type FeatureAvailabilityFlagsDataSource struct {
	client *client.AggregatedClient
}

// NewFeatureAvailabilityFlagsDataSource returns a new datasource.DataSource for
// betterado_feature_availability_flags.
func NewFeatureAvailabilityFlagsDataSource() datasource.DataSource {
	return &FeatureAvailabilityFlagsDataSource{}
}

type featureAvailabilityFlagsListDataModel struct {
	ID        types.String `tfsdk:"id"`
	UserEmail types.String `tfsdk:"user_email"`
	Flags     types.List   `tfsdk:"flags"`
}

var featureAvailabilityFlagsListItemObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"name":            types.StringType,
	"description":     types.StringType,
	"effective_state": types.StringType,
	"explicit_state":  types.StringType,
}}

func (d *FeatureAvailabilityFlagsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_feature_availability_flags"
}

func (d *FeatureAvailabilityFlagsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the Azure DevOps service feature availability flags (`_apis/FeatureFlags`) and their states, " +
			"for the organization or, when `user_email` is given, for that user. " +
			"Listing needs the **View All Feature Flags** permission; without it the service answers 403 and the read fails.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The value of `user_email` when set, otherwise `" + featureAvailabilityFlagsListAllID + "`.",
			},
			"user_email": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "List the flags as the user with this e-mail address sees them. When unset, the flags are listed for the organization.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"flags": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The feature flags, ordered by `name`.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "The name of the feature flag, for example `Packaging.Feed.NewArtifactsWeb`.",
						},
						"description": schema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "The description of the flag, as supplied by the service.",
						},
						"effective_state": schema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "The state the service evaluates the flag to.",
						},
						"explicit_state": schema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "The state set explicitly on the flag: `On`, `Off` or `Undefined`.",
						},
					},
				},
			},
		},
	}
}

func (d *FeatureAvailabilityFlagsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *FeatureAvailabilityFlagsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.FeatureAvailabilityClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feature_availability_flags data source Read: provider client not configured")
		return
	}
	var model featureAvailabilityFlagsListDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := featureavailabilityapi.GetAllFeatureFlagsArgs{}
	id := featureAvailabilityFlagsListAllID
	if !model.UserEmail.IsNull() && !model.UserEmail.IsUnknown() {
		email := model.UserEmail.ValueString()
		args.UserEmail = converter.String(email)
		id = email
	}

	flags, err := d.client.FeatureAvailabilityClient.GetAllFeatureFlags(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error listing feature flags", featureAvailabilityFlagsListErrorDetail(err))
		return
	}
	var listed []featureavailabilityapi.FeatureFlag
	if flags != nil {
		listed = *flags
	}

	list, diags := flattenFeatureAvailabilityFlagsList(listed)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	next := model
	next.ID = types.StringValue(id)
	next.Flags = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &next)...)
}

// featureAvailabilityFlagsListErrorDetail explains a failed list call; the
// usual cause is a token without the View All Feature Flags permission.
func featureAvailabilityFlagsListErrorDetail(err error) string {
	detail := fmt.Sprintf("GetAllFeatureFlags failed: %s", err)
	var status *int
	var wrapped azuredevops.WrappedError
	var wrappedPtr *azuredevops.WrappedError
	switch {
	case errors.As(err, &wrapped):
		status = wrapped.StatusCode
	case errors.As(err, &wrappedPtr) && wrappedPtr != nil:
		status = wrappedPtr.StatusCode
	}
	if status != nil && (*status == http.StatusForbidden || *status == http.StatusUnauthorized) {
		detail += "\n\nListing feature flags needs the \"View All Feature Flags\" permission."
	}
	return detail
}

// flattenFeatureAvailabilityFlagsList builds the flags list ordered by name so
// the plan is stable. Absent fields are empty strings, as in
// betterado_feature_availability_flag.
func flattenFeatureAvailabilityFlagsList(flags []featureavailabilityapi.FeatureFlag) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	ordered := make([]featureavailabilityapi.FeatureFlag, len(flags))
	copy(ordered, flags)
	sort.SliceStable(ordered, func(i, j int) bool {
		return featuresListString(ordered[i].Name) < featuresListString(ordered[j].Name)
	})

	items := make([]attr.Value, 0, len(ordered))
	for _, f := range ordered {
		obj, d := types.ObjectValue(featureAvailabilityFlagsListItemObjectType.AttrTypes, map[string]attr.Value{
			"name":            types.StringValue(featuresListString(f.Name)),
			"description":     types.StringValue(featuresListString(f.Description)),
			"effective_state": types.StringValue(featuresListString(f.EffectiveState)),
			"explicit_state":  types.StringValue(featuresListString(f.ExplicitState)),
		})
		diags.Append(d...)
		items = append(items, obj)
	}
	list, d := types.ListValue(featureAvailabilityFlagsListItemObjectType, items)
	diags.Append(d...)
	return list, diags
}
