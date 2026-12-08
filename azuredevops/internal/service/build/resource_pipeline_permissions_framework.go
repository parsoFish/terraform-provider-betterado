package build

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ resource.Resource                = (*PipelinePermissionsResource)(nil)
	_ resource.ResourceWithConfigure   = (*PipelinePermissionsResource)(nil)
	_ resource.ResourceWithImportState = (*PipelinePermissionsResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*PipelinePermissionsResource)(nil)
)

// PipelinePermissionsResource manages the authoritative set of pipelines authorised to use one
// resource: betterado_pipeline_permissions.
type PipelinePermissionsResource struct {
	client *client.AggregatedClient
}

// NewPipelinePermissionsResource returns the betterado_pipeline_permissions resource.
func NewPipelinePermissionsResource() resource.Resource {
	return &PipelinePermissionsResource{}
}

type pipelinePermissionsModel struct {
	ID           types.String `tfsdk:"id"`
	ProjectID    types.String `tfsdk:"project_id"`
	ResourceType types.String `tfsdk:"resource_type"`
	ResourceID   types.String `tfsdk:"resource_id"`
	AllPipelines types.Bool   `tfsdk:"all_pipelines"`
	PipelineIDs  types.Set    `tfsdk:"pipeline_ids"`
}

func (m *pipelinePermissionsModel) target() pipelinePermissionsTarget {
	return pipelinePermissionsTarget{
		ProjectID:    m.ProjectID.ValueString(),
		ResourceType: m.ResourceType.ValueString(),
		ResourceID:   m.ResourceID.ValueString(),
	}
}

// pipelinePermissionsID is the id of the resource: "<project_id>/<resource_type>/<resource_id>".
func pipelinePermissionsID(t pipelinePermissionsTarget) string {
	return t.ProjectID + "/" + t.ResourceType + "/" + t.ResourceID
}

// pipelinePermissionsEmptyIDs is the default of pipeline_ids: an empty set.
type pipelinePermissionsEmptyIDs struct{}

func (pipelinePermissionsEmptyIDs) Description(_ context.Context) string {
	return "defaults to an empty set"
}

func (pipelinePermissionsEmptyIDs) MarkdownDescription(_ context.Context) string {
	return "defaults to an empty set"
}

func (pipelinePermissionsEmptyIDs) DefaultSet(_ context.Context, _ defaults.SetRequest, resp *defaults.SetResponse) {
	resp.PlanValue = types.SetValueMust(types.Int64Type, []attr.Value{})
}

func pipelinePermissionsToModelSet(s pipelinePermissionsSet) (types.Bool, types.Set) {
	elems := make([]attr.Value, 0, len(s.PipelineIDs))
	for _, id := range pipelinePermissionsSorted(s.PipelineIDs) {
		elems = append(elems, types.Int64Value(int64(id)))
	}
	return types.BoolValue(s.AllPipelines), types.SetValueMust(types.Int64Type, elems)
}

// pipelinePermissionsFromModel reads the wanted authorisation from the plan.
func pipelinePermissionsFromModel(ctx context.Context, m *pipelinePermissionsModel) (pipelinePermissionsSet, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := pipelinePermissionsSet{AllPipelines: m.AllPipelines.ValueBool()}
	if !m.PipelineIDs.IsNull() && !m.PipelineIDs.IsUnknown() {
		var ids []int64
		diags.Append(m.PipelineIDs.ElementsAs(ctx, &ids, false)...)
		for _, id := range ids {
			out.PipelineIDs = append(out.PipelineIDs, int(id))
		}
		sort.Ints(out.PipelineIDs)
	}
	return out, diags
}

func (r *PipelinePermissionsResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_pipeline_permissions"
}

func (r *PipelinePermissionsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	r.client = agg
}

func (r *PipelinePermissionsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		Description: "Manages the whole set of pipelines that are authorised to use one resource " +
			"(service connection, variable group, environment, agent queue, secure file or repository). " +
			"It is authoritative: applying it authorises exactly the listed pipelines and revokes every other, " +
			"including one authorised outside Terraform (a plan warning names those that the plan does not show), and destroying it " +
			"revokes the authorisations it holds. Do not manage the same resource with " +
			"`betterado_pipeline_authorization` as well, which manages one entry of the same set: " +
			"the two undo each other on every apply.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "`<project_id>/<resource_type>/<resource_id>`.",
				PlanModifiers: []planmodifier.String{pipelinePermissionsUseStateForUnknown{}},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The id of the project that holds the resource.",
				PlanModifiers: []planmodifier.String{pipelinePermissionsRequiresReplace{}},
				Validators:    nonEmpty,
			},
			"resource_type": schema.StringAttribute{
				Required:      true,
				Description:   "The type of the resource. One of `" + strings.Join(pipelinePermissionsResourceTypes, "`, `") + "`.",
				PlanModifiers: []planmodifier.String{pipelinePermissionsRequiresReplace{}},
				Validators:    []validator.String{stringvalidator.OneOf(pipelinePermissionsResourceTypes...)},
			},
			"resource_id": schema.StringAttribute{
				Required:      true,
				Description:   "The id of the resource. For a repository, the repository id (the project id prefix is added for you).",
				PlanModifiers: []planmodifier.String{pipelinePermissionsRequiresReplace{}},
				Validators:    nonEmpty,
			},
			"all_pipelines": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Whether every pipeline in the organisation may use the resource. Defaults to `false`.",
			},
			"pipeline_ids": schema.SetAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.Int64Type,
				Default:     pipelinePermissionsEmptyIDs{},
				Description: "The ids of the pipelines that may use the resource. Defaults to none.",
				Validators:  []validator.Set{setvalidator.ValueInt64sAre(int64validator.AtLeast(1))},
			},
		},
	}
}

func (r *PipelinePermissionsResource) apply(ctx context.Context, plan *pipelinePermissionsModel) diag.Diagnostics {
	var diags diag.Diagnostics
	want, d := pipelinePermissionsFromModel(ctx, plan)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	got, err := pipelinePermissionsApply(ctx, r.client.PipelinePermissionsClient, plan.target(), want, pipelinePermissionsDefaultPoller())
	if err != nil {
		diags.AddError("Error setting pipeline permissions", err.Error())
		return diags
	}
	plan.ID = types.StringValue(pipelinePermissionsID(plan.target()))
	plan.AllPipelines, plan.PipelineIDs = pipelinePermissionsToModelSet(got)
	return diags
}

func (r *PipelinePermissionsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan pipelinePermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.apply(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *PipelinePermissionsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan pipelinePermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.apply(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *PipelinePermissionsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state pipelinePermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, notFound, err := pipelinePermissionsRead(ctx, r.client.PipelinePermissionsClient, state.target())
	if err != nil {
		resp.Diagnostics.AddError("Error reading pipeline permissions", err.Error())
		return
	}
	if notFound {
		resp.State.RemoveResource(ctx)
		return
	}
	state.ID = types.StringValue(pipelinePermissionsID(state.target()))
	state.AllPipelines, state.PipelineIDs = pipelinePermissionsToModelSet(got)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *PipelinePermissionsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state pipelinePermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	held, d := pipelinePermissionsFromModel(ctx, &state)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := pipelinePermissionsRevoke(ctx, r.client.PipelinePermissionsClient, state.target(), held); err != nil {
		resp.Diagnostics.AddError("Error revoking pipeline permissions", err.Error())
	}
}

// ImportState imports by "<project_id>/<resource_type>/<resource_id>".
func (r *PipelinePermissionsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.SplitN(req.ID, "/", 3)
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected <project_id>/<resource_type>/<resource_id>, got: %q", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("resource_type"), parts[1])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("resource_id"), parts[2])...)
}

// ── Plan modifiers ───────────────────────────────────────────────────────────

type pipelinePermissionsUseStateForUnknown struct{}

func (pipelinePermissionsUseStateForUnknown) Description(_ context.Context) string {
	return "uses the prior state for an unknown value"
}

func (m pipelinePermissionsUseStateForUnknown) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (pipelinePermissionsUseStateForUnknown) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.PlanValue.IsUnknown() && !req.StateValue.IsNull() {
		resp.PlanValue = req.StateValue
	}
}

type pipelinePermissionsRequiresReplace struct{}

func (pipelinePermissionsRequiresReplace) Description(_ context.Context) string {
	return "forces replacement when the value changes"
}

func (m pipelinePermissionsRequiresReplace) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (pipelinePermissionsRequiresReplace) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}
