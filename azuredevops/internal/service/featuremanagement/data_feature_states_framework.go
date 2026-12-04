package featuremanagement

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	featuremanagementapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featuremanagement"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*FeatureStatesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*FeatureStatesDataSource)(nil)
)

const (
	featureStatesUserScopeHost = "host"
	featureStatesUserScopeMe   = "me"
)

// FeatureStatesDataSource is the terraform-plugin-framework data source for
// betterado_feature_states: the batch effective-state query
// (POST _apis/FeatureManagement/FeatureStatesQuery).
type FeatureStatesDataSource struct {
	client *client.AggregatedClient
}

// NewFeatureStatesDataSource returns a new datasource.DataSource for
// betterado_feature_states.
func NewFeatureStatesDataSource() datasource.DataSource {
	return &FeatureStatesDataSource{}
}

// featureStatesDataModel is the Terraform state model for the
// betterado_feature_states data source.
type featureStatesDataModel struct {
	FeatureIDs    types.Set    `tfsdk:"feature_ids"`
	ScopeValues   types.Map    `tfsdk:"scope_values"`
	UserScope     types.String `tfsdk:"user_scope"`
	ScopeName     types.String `tfsdk:"scope_name"`
	ScopeValue    types.String `tfsdk:"scope_value"`
	FeatureStates types.Map    `tfsdk:"feature_states"`
}

// featureStatesObjectType is the element type of the computed feature_states map.
func featureStatesObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"feature_id":          types.StringType,
		"state":               types.StringType,
		"overridden":          types.BoolType,
		"reason":              types.StringType,
		"scope_setting_scope": types.StringType,
		"scope_user_scoped":   types.BoolType,
	}}
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (d *FeatureStatesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_feature_states"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (d *FeatureStatesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Use this data source to read the effective state of several Azure DevOps Feature Management features in one query.\n\n" +
			"Without `user_scope` and `scope_name` the plain query route is used and `scope_values` carries the scopes (for example `project`). " +
			"With only `user_scope` the default-scope route is used. With `scope_name` and `scope_value` the named-scope route is used (`user_scope` then defaults to `host`).",
		Attributes: map[string]schema.Attribute{
			"feature_ids": schema.SetAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "The full contribution ids of the features to query (for example \"ms.vss-work.agile\").",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
				},
			},
			"scope_values": schema.MapAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "A map of scope name to scope value (for example `project` to a project id) sent in the query body.",
			},
			"user_scope": schema.StringAttribute{
				Optional:    true,
				Description: "The user scope route value, `host` (all users) or `me` (the calling user). Selects the default-scope route; defaults to `host` when `scope_name` is set.",
				Validators: []validator.String{
					stringvalidator.OneOf(featureStatesUserScopeHost, featureStatesUserScopeMe),
				},
			},
			"scope_name": schema.StringAttribute{
				Optional:    true,
				Description: "The setting scope name (for example \"project\") selecting the named-scope route. Requires `scope_value`.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.AlsoRequires(path.MatchRoot("scope_value")),
				},
			},
			"scope_value": schema.StringAttribute{
				Optional:    true,
				Description: "The value of the named scope (for example a project id). Requires `scope_name`.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.AlsoRequires(path.MatchRoot("scope_name")),
				},
			},
			"feature_states": schema.MapNestedAttribute{
				Computed:    true,
				Description: "The effective state of each queried feature, keyed by feature id.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"feature_id": schema.StringAttribute{
							Computed:    true,
							Description: "The full contribution id of the feature.",
						},
						"state": schema.StringAttribute{
							Computed:    true,
							Description: "The effective state: \"enabled\", \"disabled\" or \"undefined\".",
						},
						"overridden": schema.BoolAttribute{
							Computed:    true,
							Description: "True if the effective state was set by an override rule and cannot be managed by the end user.",
						},
						"reason": schema.StringAttribute{
							Computed:    true,
							Description: "Reason the state was set by a plugin or rule; empty when none.",
						},
						"scope_setting_scope": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the settings scope the effective value came from; empty when not reported.",
						},
						"scope_user_scoped": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether that scope is user-scoped (true) or host-wide (false).",
						},
					},
				},
			},
		},
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (d *FeatureStatesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *FeatureStatesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feature_states data source Read: provider client not configured")
		return
	}

	var model featureStatesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(readFeatureStates(ctx, d.client.FeatureManagementClient, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// readFeatureStates runs the batch query selected by the model's scope fields
// and writes the effective states into model.FeatureStates.
func readFeatureStates(ctx context.Context, fc featuremanagementapi.Client, model *featureStatesDataModel) diag.Diagnostics {
	var diags diag.Diagnostics

	query, qd := featureStatesExpandQuery(ctx, model)
	diags.Append(qd...)
	if diags.HasError() {
		return diags
	}

	var (
		result *featuremanagementapi.ContributedFeatureStateQuery
		err    error
	)
	switch {
	case !model.ScopeName.IsNull() && !model.ScopeName.IsUnknown():
		userScope := featureStatesUserScopeHost
		if !model.UserScope.IsNull() && !model.UserScope.IsUnknown() {
			userScope = model.UserScope.ValueString()
		}
		result, err = fc.QueryFeatureStatesForNamedScope(ctx, featuremanagementapi.QueryFeatureStatesForNamedScopeArgs{
			Query:      query,
			UserScope:  converter.String(userScope),
			ScopeName:  converter.String(model.ScopeName.ValueString()),
			ScopeValue: converter.String(model.ScopeValue.ValueString()),
		})
	case !model.UserScope.IsNull() && !model.UserScope.IsUnknown():
		result, err = fc.QueryFeatureStatesForDefaultScope(ctx, featuremanagementapi.QueryFeatureStatesForDefaultScopeArgs{
			Query:     query,
			UserScope: converter.String(model.UserScope.ValueString()),
		})
	default:
		result, err = fc.QueryFeatureStates(ctx, featuremanagementapi.QueryFeatureStatesArgs{Query: query})
	}
	if err != nil {
		diags.AddError("Error querying feature states", fmt.Sprintf("Querying the feature states failed: %s", err))
		return diags
	}
	if result == nil {
		diags.AddError("Error querying feature states", "The feature states query returned no result")
		return diags
	}

	states, fd := featureStatesFlatten(result)
	diags.Append(fd...)
	model.FeatureStates = states
	return diags
}

// featureStatesExpandQuery builds the request body from the model.
func featureStatesExpandQuery(ctx context.Context, model *featureStatesDataModel) (*featuremanagementapi.ContributedFeatureStateQuery, diag.Diagnostics) {
	var diags diag.Diagnostics

	var ids []string
	diags.Append(model.FeatureIDs.ElementsAs(ctx, &ids, false)...)
	query := &featuremanagementapi.ContributedFeatureStateQuery{FeatureIds: &ids}

	if !model.ScopeValues.IsNull() && !model.ScopeValues.IsUnknown() {
		scopeValues := map[string]string{}
		diags.Append(model.ScopeValues.ElementsAs(ctx, &scopeValues, false)...)
		query.ScopeValues = &scopeValues
	}
	return query, diags
}

// featureStatesFlatten converts the response map into the computed
// feature_states value.
func featureStatesFlatten(result *featuremanagementapi.ContributedFeatureStateQuery) (types.Map, diag.Diagnostics) {
	var diags diag.Diagnostics
	objType := featureStatesObjectType()

	elems := map[string]attr.Value{}
	if result.FeatureStates != nil {
		for key, fs := range *result.FeatureStates {
			state := ""
			if fs.State != nil {
				state = string(*fs.State)
			}
			featureID := key
			if fs.FeatureId != nil {
				featureID = *fs.FeatureId
			}
			obj, od := types.ObjectValue(objType.AttrTypes, map[string]attr.Value{
				"feature_id":          types.StringValue(featureID),
				"state":               types.StringValue(state),
				"overridden":          types.BoolValue(fs.Overridden != nil && *fs.Overridden),
				"reason":              types.StringValue(converter.ToString(fs.Reason, "")),
				"scope_setting_scope": types.StringValue(featureStatesSettingScope(fs.Scope)),
				"scope_user_scoped":   types.BoolValue(fs.Scope != nil && fs.Scope.UserScoped != nil && *fs.Scope.UserScoped),
			})
			diags.Append(od...)
			elems[key] = obj
		}
	}

	m, md := types.MapValue(objType, elems)
	diags.Append(md...)
	return m, diags
}

func featureStatesSettingScope(scope *featuremanagementapi.ContributedFeatureSettingScope) string {
	if scope == nil || scope.SettingScope == nil {
		return ""
	}
	return *scope.SettingScope
}
