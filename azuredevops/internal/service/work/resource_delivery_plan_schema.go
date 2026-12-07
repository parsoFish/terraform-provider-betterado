package work

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
)

var (
	deliveryPlanNonBlank    = regexp.MustCompile(`\S`)
	deliveryPlanUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

	// deliveryPlanTypes are the plan types the API knows.
	deliveryPlanTypes = []string{string(azwork.PlanTypeValues.DeliveryTimelineView)}

	// deliveryPlanDisplayFormats are the IdentityDisplayFormat values the API accepts.
	deliveryPlanDisplayFormats = []string{
		string(azwork.IdentityDisplayFormatValues.AvatarOnly),
		string(azwork.IdentityDisplayFormatValues.FullName),
		string(azwork.IdentityDisplayFormatValues.AvatarAndFullName),
	}
)

func deliveryPlanNonBlankValidator() validator.String {
	return stringvalidator.RegexMatches(deliveryPlanNonBlank, "must not be empty or blank")
}

func deliveryPlanUUIDValidator() validator.String {
	return stringvalidator.RegexMatches(deliveryPlanUUIDPattern, "must be a valid UUID")
}

func deliveryPlanBoolAttribute(description string) schema.BoolAttribute {
	return schema.BoolAttribute{
		Optional:      true,
		Computed:      true,
		Description:   description,
		PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
	}
}

// deliveryPlanCoreFieldsAttribute is core_fields: the fields the service shows
// on cards. The service derives the list from the show_* settings and ignores
// a list sent to it, so it is read-only.
func deliveryPlanCoreFieldsAttribute() schema.ListNestedAttribute {
	return schema.ListNestedAttribute{
		Computed: true,
		Description: "The core fields shown on cards, in order. The service derives them from the `show_*` settings " +
			"and ignores a list sent to it, so this is read-only.",
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"reference_name": schema.StringAttribute{Computed: true, Description: "The reference name of the field, for example `System.State`."},
				"display_name":   schema.StringAttribute{Computed: true, Description: "The display name of the field."},
				"field_type":     schema.StringAttribute{Computed: true, Description: "The type of the field: `string`, `plainText`, `integer`, `dateTime`, `treePath`, `boolean` or `double`."},
				"is_identity":    schema.BoolAttribute{Computed: true, Description: "Whether the field is an identity field."},
			},
		},
	}
}

func deliveryPlanResourceSchema() schema.Schema {
	return schema.Schema{
		Description: "Manages a delivery plan (a timeline view of the work of several teams) in a project. " +
			"Only the properties this resource exposes are managed; properties set outside Terraform are kept on update.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The plan ID (a UUID).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project the plan belongs to. Changing it forces a new resource.",
				Validators:    []validator.String{deliveryPlanNonBlankValidator()},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The plan name.",
				Validators:  []validator.String{deliveryPlanNonBlankValidator()},
			},
			"description": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The plan description.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"type": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "The type of the plan. The service knows one, `" + string(azwork.PlanTypeValues.DeliveryTimelineView) +
					"`, which is the default. Changing it forces a new resource.",
				Validators:    []validator.String{stringvalidator.OneOf(deliveryPlanTypes...)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()},
			},
			"user_permissions": schema.StringAttribute{
				Computed: true,
				Description: "What the identity Terraform runs as may do with the plan, as the service reports it: " +
					"`none`, or a list of `view`, `edit`, `delete` and `manage` (`allPermissions` when it holds all four).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"card_settings": schema.SingleNestedAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "How the cards of the plan are rendered (the plan's `cardSettings.fields`).",
				PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
				Attributes: map[string]schema.Attribute{
					"core_fields": deliveryPlanCoreFieldsAttribute(),
					"assigned_to_display_format": schema.StringAttribute{
						Optional:      true,
						Computed:      true,
						Description:   "How the assigned-to identity is shown: `avatarOnly`, `fullName` or `avatarAndFullName`.",
						Validators:    []validator.String{stringvalidator.OneOf(deliveryPlanDisplayFormats...)},
						PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
					},
					"show_assigned_to":  deliveryPlanBoolAttribute("Whether cards show the assigned-to field; `assigned_to_display_format` decides how."),
					"show_child_rollup": deliveryPlanBoolAttribute("Whether cards show the child rollup."),
					"show_empty_fields": deliveryPlanBoolAttribute("Whether cards show empty fields."),
					"show_id":           deliveryPlanBoolAttribute("Whether cards show the work item ID."),
					"show_parent":       deliveryPlanBoolAttribute("Whether cards show the parent field."),
					"show_state":        deliveryPlanBoolAttribute("Whether cards show the state field."),
					"show_tags":         deliveryPlanBoolAttribute("Whether cards show tags."),
				},
			},
			"team_backlog_mappings": schema.ListNestedAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The teams shown on the plan and the backlog level of each. The service rejects a plan without any.",
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"team_id": schema.StringAttribute{
							Required:    true,
							Description: "The ID of the team.",
							Validators:  []validator.String{deliveryPlanUUIDValidator()},
						},
						"category_reference_name": schema.StringAttribute{
							Required:    true,
							Description: "The reference name of the backlog category shown for the team, for example `Microsoft.FeatureCategory`.",
							Validators:  []validator.String{deliveryPlanNonBlankValidator()},
						},
					},
				},
			},
			"criteria":           deliveryPlanCriteriaAttribute(),
			"markers":            deliveryPlanMarkersAttribute(),
			"style_settings":     deliveryPlanStyleSettingsAttribute(),
			"tag_style_settings": deliveryPlanTagStyleSettingsAttribute(),
			"created_by":         deliveryPlanIdentityAttribute("The identity that created the plan.", "creator"),
			"created_date": schema.StringAttribute{
				Computed:      true,
				Description:   "When the plan was created, as an RFC 3339 timestamp in UTC.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"modified_by": deliveryPlanIdentityAttribute("The identity that last modified the plan.", "modifier"),
			"modified_date": schema.StringAttribute{
				Computed:    true,
				Description: "When the plan was last modified, as an RFC 3339 timestamp in UTC.",
			},
			"revision": schema.Int64Attribute{
				Computed:    true,
				Description: "The revision of the plan; it grows with every change.",
			},
		},
	}
}

// deliveryPlanRFC3339Check rejects a string that is not an RFC 3339 timestamp.
type deliveryPlanRFC3339Check struct{}

func (deliveryPlanRFC3339Check) Description(context.Context) string {
	return "value must be an RFC 3339 timestamp, for example 2030-01-31T00:00:00Z"
}

func (c deliveryPlanRFC3339Check) MarkdownDescription(ctx context.Context) string {
	return c.Description(ctx)
}

func (c deliveryPlanRFC3339Check) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := time.Parse(time.RFC3339, req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid timestamp",
			fmt.Sprintf("%s: %q is not an RFC 3339 timestamp (%s).", c.Description(ctx), req.ConfigValue.ValueString(), err))
	}
}

func deliveryPlanRFC3339Validator() validator.String { return deliveryPlanRFC3339Check{} }
