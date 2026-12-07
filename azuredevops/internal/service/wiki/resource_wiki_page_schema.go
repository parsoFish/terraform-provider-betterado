package wiki

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

var wikiPageUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// ── Schema validators ─────────────────────────────────────────────────────────

// wikiPageUUIDValidator validates that a string is a valid UUID.
type wikiPageUUIDValidator struct{}

func (v wikiPageUUIDValidator) Description(_ context.Context) string {
	return "value must be a valid UUID"
}

func (v wikiPageUUIDValidator) MarkdownDescription(_ context.Context) string {
	return "value must be a valid UUID"
}

func (v wikiPageUUIDValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	val := req.ConfigValue.ValueString()
	if !wikiPageUUIDPattern.MatchString(val) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid UUID", fmt.Sprintf("%q is not a valid UUID", val))
	}
}

// wikiPageNotEmptyValidator validates that a string is not empty.
type wikiPageNotEmptyValidator struct{}

func (v wikiPageNotEmptyValidator) Description(_ context.Context) string {
	return "value must not be empty"
}

func (v wikiPageNotEmptyValidator) MarkdownDescription(_ context.Context) string {
	return "value must not be empty"
}

func (v wikiPageNotEmptyValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if req.ConfigValue.ValueString() == "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Empty value", "value must not be empty")
	}
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *WikiPageResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a page in an Azure DevOps wiki (project wiki or code wiki).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The numeric ID of the wiki page.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					wikiUseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Description: "The ID of the project that holds the wiki. Changing this forces a new resource.",
				Required:    true,
				Validators: []validator.String{
					wikiPageUUIDValidator{},
				},
				PlanModifiers: []planmodifier.String{
					wikiRequiresReplace(),
				},
			},
			"wiki_id": schema.StringAttribute{
				Description: "The ID of the wiki that holds the page. Changing this forces a new resource.",
				Required:    true,
				Validators: []validator.String{
					wikiPageUUIDValidator{},
				},
				PlanModifiers: []planmodifier.String{
					wikiRequiresReplace(),
				},
			},
			"path": schema.StringAttribute{
				Description: "The path of the page, for example `/Parent/Child`. Changing it moves the page in place and keeps its ID.",
				Required:    true,
				Validators: []validator.String{
					wikiPageNotEmptyValidator{},
				},
			},
			"content": schema.StringAttribute{
				Description: "The markdown content of the page.",
				Required:    true,
			},
			"version": schema.StringAttribute{
				Description: "The branch of a code wiki the page lives on. When set, the page is read, written, moved and deleted by path on that branch. " +
					"Leave it unset for a project wiki. Changing it forces a new resource.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					wikiUseStateForUnknown(),
					stringplanmodifier.RequiresReplaceIfConfigured(),
				},
			},
			"comment": schema.StringAttribute{
				Description: "The commit comment recorded for each create, edit, move or delete of the page. It is not returned by the API, so it is never refreshed from it.",
				Optional:    true,
			},
			"order": schema.Int64Attribute{
				Description: "The position of the page among its siblings (zero based). When set, the page is moved to that position. When unset, the position the server assigns is tracked.",
				Optional:    true,
				Computed:    true,
			},
			"etag": schema.StringAttribute{
				Description: "The ETag (version) of the page as last returned by the API.",
				Computed:    true,
			},
			"git_item_path": schema.StringAttribute{
				Description: "The path of the git item that backs the page in the wiki repository.",
				Computed:    true,
			},
			"is_parent_page": schema.BoolAttribute{
				Description: "True when the page has sub-pages.",
				Computed:    true,
			},
			"is_non_conformant": schema.BoolAttribute{
				Description: "True when the page name or its entry in the order file violates the wiki naming rules.",
				Computed:    true,
			},
			"remote_url": schema.StringAttribute{
				Description: "The URL of the page in the Azure DevOps web portal.",
				Computed:    true,
			},
		},
	}
}
