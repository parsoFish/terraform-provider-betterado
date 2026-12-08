package workitemtracking

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                     = (*WorkItemQueryResource)(nil)
	_ resource.ResourceWithConfigure        = (*WorkItemQueryResource)(nil)
	_ resource.ResourceWithImportState      = (*WorkItemQueryResource)(nil)
	_ resource.ResourceWithConfigValidators = (*WorkItemQueryResource)(nil)
	_ resource.ResourceWithModifyPlan       = (*WorkItemQueryResource)(nil)
)

// WorkItemQueryResource is the terraform-plugin-framework implementation of betterado_workitemquery.
type WorkItemQueryResource struct {
	client *client.AggregatedClient

	// settleInterval and settleTimeout bound the wait for a read to reflect a
	// write; tests shorten them.
	settleInterval time.Duration
	settleTimeout  time.Duration
}

// NewWorkItemQueryResource returns a new resource.Resource for betterado_workitemquery.
func NewWorkItemQueryResource() resource.Resource {
	return &WorkItemQueryResource{}
}

// workItemQueryModel is the Terraform state model for betterado_workitemquery.
type workItemQueryModel struct {
	ID               types.String `tfsdk:"id"`
	ProjectID        types.String `tfsdk:"project_id"`
	Name             types.String `tfsdk:"name"`
	ParentID         types.String `tfsdk:"parent_id"`
	Area             types.String `tfsdk:"area"`
	Wiql             types.String `tfsdk:"wiql"`
	IsPublic         types.Bool   `tfsdk:"is_public"`
	IsDeleted        types.Bool   `tfsdk:"is_deleted"`
	Path             types.String `tfsdk:"path"`
	Columns          types.List   `tfsdk:"columns"`
	SortColumns      types.List   `tfsdk:"sort_columns"`
	QueryType        types.String `tfsdk:"query_type"`
	RecursionOption  types.String `tfsdk:"query_recursion_option"`
	FilterOptions    types.String `tfsdk:"filter_options"`
	Clauses          types.String `tfsdk:"clauses"`
	LinkClauses      types.String `tfsdk:"link_clauses"`
	SourceClauses    types.String `tfsdk:"source_clauses"`
	TargetClauses    types.String `tfsdk:"target_clauses"`
	IsInvalidSyntax  types.Bool   `tfsdk:"is_invalid_syntax"`
	CreatedBy        types.String `tfsdk:"created_by"`
	CreatedDate      types.String `tfsdk:"created_date"`
	LastModifiedBy   types.String `tfsdk:"last_modified_by"`
	LastModifiedDate types.String `tfsdk:"last_modified_date"`
	LastExecutedBy   types.String `tfsdk:"last_executed_by"`
	LastExecutedDate types.String `tfsdk:"last_executed_date"`
}

// ── Plan modifiers ─────────────────────────────────────────────────────────────

// wiqStringRequiresReplace forces replacement when value changes (ForceNew equivalent).
type wiqStringRequiresReplace struct{}

func (m wiqStringRequiresReplace) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m wiqStringRequiresReplace) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m wiqStringRequiresReplace) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// wiqStringUseStateForUnknown copies the prior state value for computed attributes.
type wiqStringUseStateForUnknown struct{}

func (m wiqStringUseStateForUnknown) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m wiqStringUseStateForUnknown) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m wiqStringUseStateForUnknown) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	// Only copy state when there is a known prior state value.
	// On first apply state is null; leaving the plan as unknown allows the
	// provider to set the real value after creation without a consistency error.
	if req.StateValue.IsNull() || req.StateValue.IsUnknown() {
		return
	}
	resp.PlanValue = req.StateValue
}

// wiqBoolUseStateForUnknown copies the prior state bool value for computed attributes.
type wiqBoolUseStateForUnknown struct{}

func (m wiqBoolUseStateForUnknown) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m wiqBoolUseStateForUnknown) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m wiqBoolUseStateForUnknown) PlanModifyBool(ctx context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	// Only copy state when there is a known prior state value.
	// On first apply state is null; leaving the plan as unknown allows the
	// provider to set the real value after creation without a consistency error.
	if req.StateValue.IsNull() || req.StateValue.IsUnknown() {
		return
	}
	// The service derives is_public from the area: a move can change it.
	for _, p := range []path.Path{path.Root("area"), path.Root("parent_id")} {
		var planned, prior types.String
		resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, p, &planned)...)
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, p, &prior)...)
		if !planned.Equal(prior) {
			return
		}
	}
	resp.PlanValue = req.StateValue
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *WorkItemQueryResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_workitemquery"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *WorkItemQueryResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a work item query in Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the work item query.",
				PlanModifiers: []planmodifier.String{
					wiqStringUseStateForUnknown{},
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
				PlanModifiers: []planmodifier.String{
					wiqStringRequiresReplace{},
				},
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the work item query.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace"),
				},
			},
			"parent_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of the parent folder. Mutually exclusive with 'area'. Changing it moves the query to the new folder in place.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"area": schema.StringAttribute{
				Optional:    true,
				Description: "The root area for the query ('Shared Queries' or 'My Queries'). Mutually exclusive with 'parent_id'. Changing it moves the query to the new area in place.",
				Validators: []validator.String{
					stringvalidator.OneOf(workItemQuerySharedArea, workItemQueryMyArea),
				},
			},
			"wiql": schema.StringAttribute{
				Required:    true,
				Description: "The WIQL query string. It is validated against the service at plan time. The service lowercases WIQL keywords; the configured text is kept when the service text differs from it only in case and whitespace.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 32000),
				},
			},
			"is_public": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Whether the query is public. The service derives it from the area, so a configured value must match it: public under `Shared Queries`, private under `My Queries`.",
				PlanModifiers: []planmodifier.Bool{
					wiqBoolUseStateForUnknown{},
				},
			},
			"is_deleted": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Whether the query is soft-deleted. Only false is accepted: a query that was deleted outside Terraform is restored on the next apply. Destroy the resource to delete the query.",
				Validators: []validator.Bool{
					workItemQueryOnlyFalse{},
				},
			},
			"path": schema.StringAttribute{
				Computed:    true,
				Description: "The full path of the query.",
			},
			"columns": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The reference names of the result columns. Read-only: the service derives them from the WIQL SELECT list.",
			},
			"sort_columns": schema.ListAttribute{
				Computed:    true,
				ElementType: types.ObjectType{AttrTypes: workItemQuerySortColumnAttrTypes},
				Description: "The sort order of the result, each element `{ field, descending }`. Read-only: the service derives it from the WIQL ORDER BY clause.",
			},
			"query_type": schema.StringAttribute{
				Computed:    true,
				Description: "The query type derived by the service from the WIQL: `flat`, `oneHop` or `tree`.",
			},
			"query_recursion_option": schema.StringAttribute{
				Computed:    true,
				Description: "The recursion option of a tree query: `parentFirst` or `childFirst`. Null for other query types.",
			},
			"filter_options": schema.StringAttribute{
				Computed:    true,
				Description: "The link query mode derived by the service from the WIQL, for example `workItems` or `linksOneHopMustContain`.",
			},
			"clauses": schema.StringAttribute{
				Computed:    true,
				Description: "The clause tree of a flat query as the service parsed it from the WIQL, as JSON. Read-only: change `wiql` instead.",
			},
			"link_clauses": schema.StringAttribute{
				Computed:    true,
				Description: "The link clause tree of a link query as the service parsed it from the WIQL, as JSON. Read-only: change `wiql` instead.",
			},
			"source_clauses": schema.StringAttribute{
				Computed:    true,
				Description: "The source clause tree of a link query as the service parsed it from the WIQL, as JSON. Read-only: change `wiql` instead.",
			},
			"target_clauses": schema.StringAttribute{
				Computed:    true,
				Description: "The target clause tree of a link query as the service parsed it from the WIQL, as JSON. Read-only: change `wiql` instead.",
			},
			"is_invalid_syntax": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the service flags the WIQL as invalid, for example because an area or iteration path it names was removed.",
			},
			"created_by": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that created the query.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"created_date": schema.StringAttribute{
				Computed:    true,
				Description: "When the query was created (RFC 3339).",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"last_modified_by": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that last modified the query.",
			},
			"last_modified_date": schema.StringAttribute{
				Computed:    true,
				Description: "When the query was last modified (RFC 3339).",
			},
			"last_executed_by": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that last ran the query. Null until the query has run.",
			},
			"last_executed_date": schema.StringAttribute{
				Computed:    true,
				Description: "When the query last ran (RFC 3339). Null until the query has run.",
			},
		},
	}
}

// workItemQueryOnlyFalse rejects is_deleted = true: a query is deleted by
// destroying the resource, and the attribute exists to restore one.
type workItemQueryOnlyFalse struct{}

func (workItemQueryOnlyFalse) Description(_ context.Context) string {
	return "value must be false"
}

func (v workItemQueryOnlyFalse) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (workItemQueryOnlyFalse) ValidateBool(_ context.Context, req validator.BoolRequest, resp *validator.BoolResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() || !req.ConfigValue.ValueBool() {
		return
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Invalid is_deleted",
		"is_deleted only accepts false (it restores a soft-deleted query). Destroy the resource to delete the query.")
}

// ── ConfigValidators ──────────────────────────────────────────────────────────

// ConfigValidators uses resourcevalidator.ExactlyOneOf from terraform-plugin-framework-validators
// to enforce that exactly one of parent_id or area is set.
func (r *WorkItemQueryResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(
			path.MatchRoot("parent_id"),
			path.MatchRoot("area"),
		),
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *WorkItemQueryResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	r.client = agg
}
