package work

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*DeliveryPlanDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*DeliveryPlanDataSource)(nil)
)

// DeliveryPlanDataSource is the terraform-plugin-framework implementation of
// the betterado_delivery_plan data source.
type DeliveryPlanDataSource struct {
	client *client.AggregatedClient
}

// NewDeliveryPlanDataSource returns a new datasource.DataSource for betterado_delivery_plan.
func NewDeliveryPlanDataSource() datasource.DataSource {
	return &DeliveryPlanDataSource{}
}

func (d *DeliveryPlanDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_delivery_plan"
}

func deliveryPlanDataSourceFieldInfoList(description string) schema.ListNestedAttribute {
	return schema.ListNestedAttribute{
		Computed:    true,
		Description: description,
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"reference_name": schema.StringAttribute{Computed: true, Description: "The reference name of the field."},
				"display_name":   schema.StringAttribute{Computed: true, Description: "The display name of the field."},
				"field_type":     schema.StringAttribute{Computed: true, Description: "The type of the field."},
				"is_identity":    schema.BoolAttribute{Computed: true, Description: "Whether the field is an identity field."},
			},
		},
	}
}

func deliveryPlanDataSourceClauseList(description string) schema.ListNestedAttribute {
	return schema.ListNestedAttribute{
		Computed:    true,
		Description: description,
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"field_name":       schema.StringAttribute{Computed: true, Description: "The reference name of the field compared."},
				"index":            schema.Int64Attribute{Computed: true, Description: "The position of the clause."},
				"logical_operator": schema.StringAttribute{Computed: true, Description: "How the clause joins the one before it."},
				"operator":         schema.StringAttribute{Computed: true, Description: "The comparison operator."},
				"value":            schema.StringAttribute{Computed: true, Description: "The value compared against."},
			},
		},
	}
}

func deliveryPlanDataSourceStyleRuleList(description string) schema.ListNestedAttribute {
	return schema.ListNestedAttribute{
		Computed:    true,
		Description: description,
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"name":       schema.StringAttribute{Computed: true, Description: "The name of the rule."},
				"is_enabled": schema.BoolAttribute{Computed: true, Description: "Whether the rule is applied."},
				"filter":     schema.StringAttribute{Computed: true, Description: "The filter that selects the cards the rule applies to."},
				"clauses":    deliveryPlanDataSourceClauseList("The comparisons of `filter`, as the service parses them."),
				"settings":   schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "The style the rule applies."},
			},
		},
	}
}

func deliveryPlanDataSourceIdentity(description, role string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Computed:    true,
		Description: description,
		Attributes: map[string]schema.Attribute{
			"display_name": schema.StringAttribute{Computed: true, Description: "The display name of the " + role + "."},
			"id":           schema.StringAttribute{Computed: true, Description: "The ID of the " + role + "."},
		},
	}
}

func (d *DeliveryPlanDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Looks up a delivery plan of a project by ID.",
		Attributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project the plan belongs to.",
			},
			"id": schema.StringAttribute{
				Required:    true,
				Description: "The plan ID (a UUID).",
			},
			"name":        schema.StringAttribute{Computed: true, Description: "The plan name."},
			"description": schema.StringAttribute{Computed: true, Description: "The plan description."},
			"type":        schema.StringAttribute{Computed: true, Description: "The type of the plan."},
			"user_permissions": schema.StringAttribute{
				Computed:    true,
				Description: "What the identity Terraform runs as may do with the plan, as the service reports it.",
			},
			"created_date": schema.StringAttribute{Computed: true, Description: "When the plan was created, as an RFC 3339 timestamp in UTC."},
			"modified_date": schema.StringAttribute{
				Computed:    true,
				Description: "When the plan was last modified, as an RFC 3339 timestamp in UTC.",
			},
			"revision":    schema.Int64Attribute{Computed: true, Description: "The revision of the plan."},
			"criteria":    deliveryPlanDataSourceClauseList("The field criteria that select the work items the plan shows, in order."),
			"modified_by": deliveryPlanDataSourceIdentity("The identity that last modified the plan.", "modifier"),
			"markers": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The markers shown on the timeline, in order.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"color": schema.StringAttribute{Computed: true, Description: "The color of the marker."},
						"date":  schema.StringAttribute{Computed: true, Description: "Where the marker sits on the timeline, as an RFC 3339 timestamp."},
						"label": schema.StringAttribute{Computed: true, Description: "The label of the marker."},
					},
				},
			},
			"style_settings": deliveryPlanDataSourceStyleRuleList("The card style rules of the plan, in order."),
			"tag_style_settings": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The tag style rules of the plan (how tags are coloured), in order.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":       schema.StringAttribute{Computed: true, Description: "The name of the rule: the tag it colours."},
						"is_enabled": schema.BoolAttribute{Computed: true, Description: "Whether the rule is applied."},
						"settings":   schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "The style the rule applies."},
					},
				},
			},
			"card_settings": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "How the cards of the plan are rendered.",
				Attributes: map[string]schema.Attribute{
					"core_fields":                deliveryPlanDataSourceFieldInfoList("The core fields shown on cards, in order."),
					"assigned_to_display_format": schema.StringAttribute{Computed: true, Description: "How the assigned-to identity is shown."},
					"show_assigned_to":           schema.BoolAttribute{Computed: true, Description: "Whether cards show the assigned-to field."},
					"show_child_rollup":          schema.BoolAttribute{Computed: true, Description: "Whether cards show the child rollup."},
					"show_empty_fields":          schema.BoolAttribute{Computed: true, Description: "Whether cards show empty fields."},
					"show_id":                    schema.BoolAttribute{Computed: true, Description: "Whether cards show the work item ID."},
					"show_parent":                schema.BoolAttribute{Computed: true, Description: "Whether cards show the parent field."},
					"show_state":                 schema.BoolAttribute{Computed: true, Description: "Whether cards show the state field."},
					"show_tags":                  schema.BoolAttribute{Computed: true, Description: "Whether cards show tags."},
				},
			},
			"team_backlog_mappings": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The teams shown on the plan and the backlog level of each.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"team_id":                 schema.StringAttribute{Computed: true, Description: "The ID of the team."},
						"category_reference_name": schema.StringAttribute{Computed: true, Description: "The reference name of the backlog category shown for the team."},
					},
				},
			},
			"created_by": deliveryPlanDataSourceIdentity("The identity that created the plan.", "creator"),
		},
	}
}

func (d *DeliveryPlanDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *DeliveryPlanDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model deliveryPlanModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	id := model.ID.ValueString()
	got, err := d.client.WorkClient.GetPlan(ctx, azwork.GetPlanArgs{Project: &project, Id: &id})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Delivery plan not found", fmt.Sprintf("No delivery plan %q in project %q.", id, project))
			return
		}
		resp.Diagnostics.AddError("Error reading delivery plan", err.Error())
		return
	}
	if got == nil || got.Id == nil {
		resp.Diagnostics.AddError("Delivery plan not found", fmt.Sprintf("No delivery plan %q in project %q.", id, project))
		return
	}

	resp.Diagnostics.Append(deliveryPlanFlatten(ctx, got, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
