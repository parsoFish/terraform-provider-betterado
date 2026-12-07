package work

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*DeliveryPlansDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*DeliveryPlansDataSource)(nil)
)

var deliveryPlansUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// DeliveryPlansDataSource implements the betterado_delivery_plans data source: the
// delivery plans (timeline views) of a project. Read-only.
type DeliveryPlansDataSource struct {
	client *client.AggregatedClient
}

// NewDeliveryPlansDataSource returns a new datasource.DataSource.
func NewDeliveryPlansDataSource() datasource.DataSource {
	return &DeliveryPlansDataSource{}
}

type deliveryPlansModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Plans     types.List   `tfsdk:"plans"`
}

type deliveryPlansPlanModel struct {
	ID                  types.String `tfsdk:"id"`
	Name                types.String `tfsdk:"name"`
	Type                types.String `tfsdk:"type"`
	Description         types.String `tfsdk:"description"`
	Revision            types.Int64  `tfsdk:"revision"`
	CreatedDate         types.String `tfsdk:"created_date"`
	ModifiedDate        types.String `tfsdk:"modified_date"`
	LastAccessed        types.String `tfsdk:"last_accessed"`
	CreatedBy           types.Object `tfsdk:"created_by"`
	ModifiedBy          types.Object `tfsdk:"modified_by"`
	UserPermissions     types.String `tfsdk:"user_permissions"`
	TeamBacklogMappings types.List   `tfsdk:"team_backlog_mappings"`
}

type deliveryPlansIdentityModel struct {
	ID          types.String `tfsdk:"id"`
	DisplayName types.String `tfsdk:"display_name"`
}

type deliveryPlansMappingModel struct {
	TeamID                types.String `tfsdk:"team_id"`
	CategoryReferenceName types.String `tfsdk:"category_reference_name"`
}

var (
	deliveryPlansIdentityAttrTypes = map[string]attr.Type{"id": types.StringType, "display_name": types.StringType}
	deliveryPlansMappingAttrTypes  = map[string]attr.Type{"team_id": types.StringType, "category_reference_name": types.StringType}
	deliveryPlansPlanAttrTypes     = map[string]attr.Type{
		"id":                    types.StringType,
		"name":                  types.StringType,
		"type":                  types.StringType,
		"description":           types.StringType,
		"revision":              types.Int64Type,
		"created_date":          types.StringType,
		"modified_date":         types.StringType,
		"last_accessed":         types.StringType,
		"created_by":            types.ObjectType{AttrTypes: deliveryPlansIdentityAttrTypes},
		"modified_by":           types.ObjectType{AttrTypes: deliveryPlansIdentityAttrTypes},
		"user_permissions":      types.StringType,
		"team_backlog_mappings": types.ListType{ElemType: types.ObjectType{AttrTypes: deliveryPlansMappingAttrTypes}},
	}
)

func (d *DeliveryPlansDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_delivery_plans"
}

func (d *DeliveryPlansDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	identity := map[string]schema.Attribute{
		"id":           schema.StringAttribute{Computed: true, Description: "The ID of the identity."},
		"display_name": schema.StringAttribute{Computed: true, Description: "The display name of the identity."},
	}
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the delivery plans of an Azure DevOps project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The data source ID, the project ID.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the project.",
				Validators:  []validator.String{stringvalidator.RegexMatches(deliveryPlansUUIDPattern, "must be a valid UUID")},
			},
			"plans": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The delivery plans of the project. Empty when the project has none.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":            schema.StringAttribute{Computed: true, Description: "The ID of the plan."},
						"name":          schema.StringAttribute{Computed: true, Description: "The name of the plan."},
						"type":          schema.StringAttribute{Computed: true, Description: "The type of the plan, `deliveryTimelineView`."},
						"description":   schema.StringAttribute{Computed: true, Description: "The description of the plan."},
						"revision":      schema.Int64Attribute{Computed: true, Description: "The revision of the plan; it changes with every edit."},
						"created_date":  schema.StringAttribute{Computed: true, Description: "When the plan was created, an RFC 3339 timestamp."},
						"modified_date": schema.StringAttribute{Computed: true, Description: "When the plan was last modified, an RFC 3339 timestamp."},
						"last_accessed": schema.StringAttribute{Computed: true, Description: "When the plan was last opened, an RFC 3339 timestamp. Null when it never was."},
						"created_by": schema.SingleNestedAttribute{
							Computed:    true,
							Description: "The identity that created the plan. Null for plans created before the service recorded it.",
							Attributes:  identity,
						},
						"modified_by": schema.SingleNestedAttribute{
							Computed:    true,
							Description: "The identity that last modified the plan. Null for plans created before the service recorded it.",
							Attributes:  identity,
						},
						"user_permissions": schema.StringAttribute{Computed: true, Description: "What the calling identity may do with the plan: `none`, `allPermissions` or the permitted flags joined by commas (`view`, `edit`, `delete`, `manage`)."},
						"team_backlog_mappings": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The teams of the plan and the backlog level shown for each.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"team_id":                 schema.StringAttribute{Computed: true, Description: "The ID of the team."},
									"category_reference_name": schema.StringAttribute{Computed: true, Description: "The reference name of the backlog level category, for example `Microsoft.FeatureCategory`."},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *DeliveryPlansDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *DeliveryPlansDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg deliveryPlansModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	plans, err := d.client.WorkClient.GetPlans(d.client.Ctx, adowork.GetPlansArgs{
		Project: converter.String(cfg.ProjectID.ValueString()),
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"reading delivery plans",
			fmt.Sprintf("List the delivery plans of project %q: %v", cfg.ProjectID.ValueString(), err),
		)
		return
	}

	state, diags := deliveryPlansFlatten(ctx, cfg, plans)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// deliveryPlansFlatten builds the data source state from the configured project
// and the plans the service returned. An absent answer is an empty list, never null.
func deliveryPlansFlatten(ctx context.Context, cfg deliveryPlansModel, plans *[]adowork.Plan) (deliveryPlansModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	models := []deliveryPlansPlanModel{}
	if plans != nil {
		for _, plan := range *plans {
			m, d := deliveryPlansFlattenPlan(ctx, plan)
			diags.Append(d...)
			models = append(models, m)
		}
	}
	list, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: deliveryPlansPlanAttrTypes}, models)
	diags.Append(d...)
	return deliveryPlansModel{
		ID:        cfg.ProjectID,
		ProjectID: cfg.ProjectID,
		Plans:     list,
	}, diags
}

func deliveryPlansFlattenPlan(ctx context.Context, plan adowork.Plan) (deliveryPlansPlanModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := deliveryPlansPlanModel{
		ID:              types.StringNull(),
		Name:            types.StringPointerValue(plan.Name),
		Type:            types.StringNull(),
		Description:     types.StringPointerValue(plan.Description),
		Revision:        types.Int64Null(),
		CreatedDate:     deliveryPlansTime(plan.CreatedDate),
		ModifiedDate:    deliveryPlansTime(plan.ModifiedDate),
		LastAccessed:    deliveryPlansTime(plan.LastAccessed),
		UserPermissions: types.StringNull(),
	}
	if plan.Id != nil {
		out.ID = types.StringValue(plan.Id.String())
	}
	if plan.Type != nil {
		out.Type = types.StringValue(string(*plan.Type))
	}
	if plan.Revision != nil {
		out.Revision = types.Int64Value(int64(*plan.Revision))
	}
	if plan.UserPermissions != nil {
		out.UserPermissions = types.StringValue(string(*plan.UserPermissions))
	}

	var d diag.Diagnostics
	out.CreatedBy, d = deliveryPlansIdentity(ctx, plan.CreatedByIdentity)
	diags.Append(d...)
	out.ModifiedBy, d = deliveryPlansIdentity(ctx, plan.ModifiedByIdentity)
	diags.Append(d...)

	mappings, err := deliveryPlansMappings(plan.Properties)
	if err != nil {
		diags.AddError("reading delivery plans", fmt.Sprintf("plan %q: %v", converter.ToString(plan.Name, ""), err))
	}
	out.TeamBacklogMappings, d = types.ListValueFrom(ctx, types.ObjectType{AttrTypes: deliveryPlansMappingAttrTypes}, mappings)
	diags.Append(d...)
	return out, diags
}

func deliveryPlansTime(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}

func deliveryPlansIdentity(ctx context.Context, ref *webapi.IdentityRef) (types.Object, diag.Diagnostics) {
	if ref == nil {
		return types.ObjectNull(deliveryPlansIdentityAttrTypes), nil
	}
	return types.ObjectValueFrom(ctx, deliveryPlansIdentityAttrTypes, deliveryPlansIdentityModel{
		ID:          types.StringPointerValue(ref.Id),
		DisplayName: types.StringPointerValue(ref.DisplayName),
	})
}

// deliveryPlansMappings reads the team backlog mappings out of a plan's
// free-form properties value. Only that one key is interpreted. A plan with no
// properties has no mappings; a value of an unexpected shape is an error.
func deliveryPlansMappings(properties interface{}) ([]deliveryPlansMappingModel, error) {
	out := []deliveryPlansMappingModel{}
	if properties == nil {
		return out, nil
	}
	raw, err := json.Marshal(properties)
	if err != nil {
		return out, fmt.Errorf("encoding the plan properties: %w", err)
	}
	var props struct {
		TeamBacklogMappings []struct {
			TeamID                string `json:"teamId"`
			CategoryReferenceName string `json:"categoryReferenceName"`
		} `json:"teamBacklogMappings"`
	}
	if err := json.Unmarshal(raw, &props); err != nil {
		return out, fmt.Errorf("the plan properties are not an object with teamBacklogMappings: %w", err)
	}
	for _, m := range props.TeamBacklogMappings {
		out = append(out, deliveryPlansMappingModel{
			TeamID:                types.StringValue(m.TeamID),
			CategoryReferenceName: types.StringValue(m.CategoryReferenceName),
		})
	}
	return out, nil
}
