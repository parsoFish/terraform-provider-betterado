package work

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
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
			"name": schema.StringAttribute{Computed: true, Description: "The plan name."},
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
			"created_by": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The identity that created the plan.",
				Attributes: map[string]schema.Attribute{
					"display_name": schema.StringAttribute{Computed: true, Description: "The display name of the creator."},
				},
			},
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
