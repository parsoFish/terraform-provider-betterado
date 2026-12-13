package workitemtracking

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// ── Schema ────────────────────────────────────────────────────────────────────

// operationAttrTypes returns the attr.Type map used for nested supported_operations objects.
var operationAttrTypes = map[string]attr.Type{
	"name":           types.StringType,
	"reference_name": types.StringType,
}

func (r *FieldResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a work item tracking field in Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			// https://learn.microsoft.com/en-us/azure/devops/boards/work-items/work-item-fields?view=azure-devops#field-attributes
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					fieldStringUseStateForUnknown{},
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The friendly name of the field.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace"),
				},
				PlanModifiers: []planmodifier.String{
					fieldStringRequiresReplace{},
				},
			},
			"reference_name": schema.StringAttribute{
				Required:    true,
				Description: "The reference name of the field (e.g., Custom.MyField).",
				Validators: []validator.String{
					stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace"),
					stringvalidator.LengthBetween(1, 128),
					stringvalidator.RegexMatches(referenceNameValidChars, `cannot contain the following characters: ',;~:/\*|?"&%$!+=()[]{}<>-'`),
				},
				PlanModifiers: []planmodifier.String{
					fieldStringRequiresReplace{},
				},
			},
			"type": schema.StringAttribute{
				Required:    true,
				Description: "The type of the field. Possible values: `string`, `integer`, `dateTime`, `plainText`, `html`, `treePath`, `history`, `double`, `guid`, `boolean`, `identity`.",
				Validators: []validator.String{
					stringvalidator.OneOf(
						"string", "integer", "dateTime", "plainText", "html",
						"treePath", "history", "double", "guid", "boolean", "identity",
					),
				},
				PlanModifiers: []planmodifier.String{
					fieldStringRequiresReplace{},
				},
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The description of the field.",
				PlanModifiers: []planmodifier.String{
					fieldStringUseStateForUnknown{},
					fieldStringRequiresReplace{},
				},
			},
			"usage": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The usage of the field. Possible values: `none`, `workItem`, `workItemLink`, `tree`, `workItemTypeExtension`. Default: `workItem`.",
				Validators: []validator.String{
					stringvalidator.OneOf("none", "workItem", "workItemLink", "tree", "workItemTypeExtension"),
				},
				PlanModifiers: []planmodifier.String{
					fieldStringUseStateForUnknown{},
					fieldStringRequiresReplace{},
				},
			},
			"read_only": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Indicates whether the field is read-only. Default: `false`.",
				PlanModifiers: []planmodifier.Bool{
					fieldBoolUseStateForUnknown{},
					fieldBoolRequiresReplace{},
				},
			},
			"can_sort_by": schema.BoolAttribute{
				Computed:    true,
				Description: "Indicates whether the field can be sorted in server queries.",
				PlanModifiers: []planmodifier.Bool{
					fieldBoolUseStateForUnknown{},
				},
			},
			"is_queryable": schema.BoolAttribute{
				Computed:    true,
				Description: "Indicates whether the field can be queried in the server.",
				PlanModifiers: []planmodifier.Bool{
					fieldBoolUseStateForUnknown{},
				},
			},
			"is_identity": schema.BoolAttribute{
				Computed:    true,
				Description: "Indicates whether this field is an identity field.",
				PlanModifiers: []planmodifier.Bool{
					fieldBoolUseStateForUnknown{},
				},
			},
			"is_picklist": schema.BoolAttribute{
				Computed:    true,
				Description: "Indicates whether this field is a picklist.",
				PlanModifiers: []planmodifier.Bool{
					fieldBoolUseStateForUnknown{},
				},
			},
			"is_picklist_suggested": schema.BoolAttribute{
				// NOTE! This should be computed only but is kept as optional for backward compatibility.
				// The service derives it from the picklist's is_suggested flag and cannot update it in
				// place, so a changed value replaces the field.
				Optional:    true,
				Computed:    true,
				Description: "Indicates whether this field is a suggested picklist. The service derives it from the `is_suggested` flag of the picklist in `picklist_id`; a changed value forces a new field.",
				PlanModifiers: []planmodifier.Bool{
					fieldBoolUseStateForUnknown{},
					fieldBoolRequiresReplace{},
				},
			},
			"picklist_id": schema.StringAttribute{
				Optional:    true,
				Description: "The identifier of the picklist associated with this field, if applicable.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
				PlanModifiers: []planmodifier.String{
					fieldStringRequiresReplace{},
				},
			},
			"is_locked": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Indicates whether this field is locked for editing. Default: `false`.",
				PlanModifiers: []planmodifier.Bool{
					fieldBoolUseStateForUnknown{},
				},
			},
			"is_deleted": schema.BoolAttribute{
				Computed:    true,
				Description: "Indicates whether the field is soft-deleted on the server. A field found deleted is restored on the next apply.",
				PlanModifiers: []planmodifier.Bool{
					fieldIsDeletedPlanModifier{},
				},
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of a project to send the create request under. The field itself is organization-wide: the service finds it through a project only once a process of that project uses it. Changing it forces a new field. Import with `<project_id>/<reference_name>` to keep it.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
				PlanModifiers: []planmodifier.String{
					fieldStringRequiresReplace{},
				},
			},
			"url": schema.StringAttribute{
				Computed:    true,
				Description: "The URL of the field resource.",
				PlanModifiers: []planmodifier.String{
					fieldStringUseStateForUnknown{},
				},
			},
			"restore": schema.BoolAttribute{
				Optional:    true,
				WriteOnly:   true,
				Description: "Set to `true` to restore a previously deleted field.",
			},
			"supported_operations": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The supported operations on this field.",
				PlanModifiers: []planmodifier.List{
					fieldListUseStateForUnknown{},
				},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The friendly name of the operation.",
						},
						"reference_name": schema.StringAttribute{
							Computed:    true,
							Description: "The reference name of the operation.",
						},
					},
				},
			},
		},
	}
}
