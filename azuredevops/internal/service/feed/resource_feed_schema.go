package feed

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// feedDescriptionMaxLength is the longest description the Artifacts service accepts.
const feedDescriptionMaxLength = 255

// feedViewAttrTypes is the object type of the computed `view` attribute.
var feedViewAttrTypes = map[string]attr.Type{
	"id":         types.StringType,
	"name":       types.StringType,
	"type":       types.StringType,
	"visibility": types.StringType,
}

func feedComputedString(description string, stable bool) schema.StringAttribute {
	a := schema.StringAttribute{Computed: true, Description: description}
	if stable {
		a.PlanModifiers = []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	}
	return a
}

func feedOptionalComputedBool(description string) schema.BoolAttribute {
	return schema.BoolAttribute{
		Optional:      true,
		Computed:      true,
		Description:   description,
		PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
	}
}

func (r *feedFrameworkResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an Azure DevOps Artifacts feed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the feed.",
				PlanModifiers: []planmodifier.String{
					useStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the feed. Renaming a feed updates it in place. At most 64 characters, no whitespace, not starting with an underscore or period, not ending with a period, none of @ ~ ; { } \\ + = < > | / ? : & $ * \" # [ ].",
				Validators: []validator.String{
					stringNotWhiteSpace(),
					feedNameRules(),
				},
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of the project the feed belongs to. Omit for an org-scoped feed.",
				PlanModifiers: []planmodifier.String{
					requiresReplace(),
				},
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Description: "A description for the feed (at most 255 characters).",
				Validators: []validator.String{
					stringvalidator.LengthAtMost(feedDescriptionMaxLength),
				},
			},
			"allow_upstream_name_conflict": schema.BoolAttribute{
				Optional:    true,
				Description: "Allow upload of packages whose names already exist on an upstream source. Write-only: the service does not return it, so it is not refreshed from the API and an imported feed leaves it unset.",
			},
			"badges_enabled":                feedOptionalComputedBool("Whether the feed supports generation of package badges."),
			"hide_deleted_package_versions": feedOptionalComputedBool("Whether the feed hides deleted and unpublished package versions."),
			"upstream_enabled":              feedOptionalComputedBool("Whether the feed can fetch packages from its upstream sources. When false, every entry of `upstream_source` is ignored by the service."),
			"is_enabled":                    feedOptionalComputedBool("Whether the feed is enabled. Disabling a feed is sent as its own request because the service does not allow combining it with other changes."),
			"default_view_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the view that is the default experience for readers of the feed.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"upstream_source": schema.ListNestedAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The upstream sources the feed fetches packages from. Setting the attribute replaces the whole list on the service, and `[]` removes every upstream source. A new feed starts with the service's default public sources; leave the attribute unset to keep whatever the feed has.",
				PlanModifiers: []planmodifier.List{
					listplanmodifier.UseStateForUnknown(),
				},
				NestedObject: feedUpstreamSourceNestedObject(),
			},
			"capabilities":                    feedComputedString("The capabilities of the feed: none, upstreamV2, underMaintenance or defaultCapabilities.", true),
			"deleted_date":                    feedComputedString("When the feed was soft-deleted (RFC 3339); null while it exists.", true),
			"fully_qualified_id":              feedComputedString("The feed GUID, or the feed and view GUIDs when addressed through a view.", true),
			"fully_qualified_name":            feedComputedString("The feed name, or feed@view when addressed through a view.", false),
			"permanent_deleted_date":          feedComputedString("When the feed was permanently deleted (RFC 3339); null while it exists.", true),
			"project_name":                    feedComputedString("The name of the project the feed belongs to; null for an org-scoped feed.", true),
			"project_visibility":              feedComputedString("The visibility of the project the feed belongs to; null for an org-scoped feed.", true),
			"scheduled_permanent_delete_date": feedComputedString("When the feed is scheduled to be permanently deleted (RFC 3339); null while it exists.", true),
			"upstream_enabled_changed_date":   feedComputedString("When `upstream_enabled` last changed (RFC 3339); null if it never did.", false),
			"view_id":                         feedComputedString("The view the feed was addressed through; null when read by feed ID.", true),
			"view_name":                       feedComputedString("The name of the view the feed was addressed through; null when read by feed ID.", true),
			"is_read_only": schema.BoolAttribute{
				Computed:      true,
				Description:   "Whether every package in the feed is immutable (always true for a view).",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"view": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The view the feed was addressed through (id, name, type, visibility); null when read by feed ID.",
				PlanModifiers: []planmodifier.Object{
					objectplanmodifier.UseStateForUnknown(),
				},
				Attributes: map[string]schema.Attribute{
					"id":         schema.StringAttribute{Computed: true, Description: "The ID of the view."},
					"name":       schema.StringAttribute{Computed: true, Description: "The name of the view."},
					"type":       schema.StringAttribute{Computed: true, Description: "The type of the view."},
					"visibility": schema.StringAttribute{Computed: true, Description: "The visibility of the view."},
				},
			},
		},
		Blocks: map[string]schema.Block{
			"features": schema.ListNestedBlock{
				Description: "Optional feature flags for the feed.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"permanent_delete": schema.BoolAttribute{
							Optional:    true,
							Description: "If true, permanently delete the feed on destroy.",
						},
						"restore": schema.BoolAttribute{
							Optional:    true,
							Description: "If true, restore a soft-deleted feed with the same name instead of creating.",
						},
					},
				},
			},
		},
	}
}
