package organizationpolicy

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organizationpolicy"
)

// organizationPolicyPriorKey is the private-state key under which Create
// records the value the policy had before Terraform set it; Delete restores it.
const organizationPolicyPriorKey = "organization_policy_prior"

// Compile-time interface checks.
var (
	_ resource.Resource                = (*OrganizationPolicyResource)(nil)
	_ resource.ResourceWithConfigure   = (*OrganizationPolicyResource)(nil)
	_ resource.ResourceWithImportState = (*OrganizationPolicyResource)(nil)
)

// NewOrganizationPolicyResource is the constructor for the framework provider.
func NewOrganizationPolicyResource() resource.Resource {
	return &OrganizationPolicyResource{}
}

// OrganizationPolicyResource is the terraform-plugin-framework implementation
// of betterado_organization_policy.
type OrganizationPolicyResource struct {
	client   *client.AggregatedClient
	converge organizationPolicyConverge
}

type organizationPolicyModel struct {
	ID             types.String `tfsdk:"id"`
	PolicyName     types.String `tfsdk:"policy_name"`
	Value          types.Bool   `tfsdk:"value"`
	EffectiveValue types.Bool   `tfsdk:"effective_value"`
	Description    types.String `tfsdk:"description"`
	MoreInfoLink   types.String `tfsdk:"more_info_link"`
}

// organizationPolicyPrior is the value recorded before Terraform's first write.
type organizationPolicyPrior struct {
	Value bool `json:"value"`
}

func (r *OrganizationPolicyResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_organization_policy"
}

func (r *OrganizationPolicyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Adopts one organization policy, which always exists: creating the resource records the value the policy has and sets the planned one. " +
			"Destroying it writes that value back; an imported policy has no recorded value, so destroying it only stops managing it. " +
			"Examples are `Policy.AllowAnonymousAccess` (public projects), `Policy.DisallowOAuthAuthentication` (third-party application access via OAuth) and `Policy.DisallowSecureShell` (SSH authentication). " +
			"These policies govern how people and tokens get into the organization: changing one takes effect for everyone at once. " +
			"Only the policies the organization settings page lists can be managed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The policy name.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"policy_name": schema.StringAttribute{
				Required:      true,
				Description:   "The name of the policy, for example `Policy.AllowAnonymousAccess`. Changing it replaces the resource.",
				Validators:    []validator.String{stringvalidator.RegexMatches(organizationPolicyNamePattern, "must look like Policy.<Name>")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"value": schema.BoolAttribute{
				Required:    true,
				Description: "The value of the policy, as the service stores it: for a `Policy.Disallow*` policy `true` means the thing is disallowed.",
			},
			"effective_value": schema.BoolAttribute{
				Computed:    true,
				Description: "The value the service enforces after the policy inherited from the parent scope is applied. The service reports it for a `Policy.Disallow*` policy as the negation of `value`.",
			},
			"description": schema.StringAttribute{
				Computed:      true,
				Description:   "What the policy controls, as the service describes it.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"more_info_link": schema.StringAttribute{
				Computed:      true,
				Description:   "The documentation link of the policy.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *OrganizationPolicyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	r.client = c
}

func (r *OrganizationPolicyResource) convergeConfig() organizationPolicyConverge {
	if r.converge.timeout > 0 {
		return r.converge
	}
	return defaultOrganizationPolicyConverge
}

func (r *OrganizationPolicyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan organizationPolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	pc, err := organizationPolicyClient(r.client)
	if err != nil {
		resp.Diagnostics.AddError("Provider not configured", err.Error())
		return
	}
	state, diags := r.create(ctx, pc, plan, resp.Private)
	resp.Diagnostics.Append(diags...)
	if diags.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// create records the value the policy has now (destroy puts it back), sets the
// planned value and returns the model as the service reports it.
func (r *OrganizationPolicyResource) create(ctx context.Context, pc organizationpolicy.Client, plan organizationPolicyModel, private organizationPolicyPrivate) (organizationPolicyModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	name := plan.PolicyName.ValueString()

	// A policy that cannot be read cannot be read back after the write either,
	// so it is refused before anything is written.
	before, err := pc.GetPolicy(ctx, name)
	if err != nil {
		diags.AddError(fmt.Sprintf("Error reading organization policy %q before changing it", name), err.Error())
		return plan, diags
	}
	priorJSON, err := json.Marshal(organizationPolicyPrior{Value: before.Value})
	if err != nil {
		diags.AddError("Error recording the prior policy value", err.Error())
		return plan, diags
	}

	state, err := r.write(ctx, pc, plan)
	if err != nil {
		// The write may have reached the service although it never read back
		// (a lost answer, a wait that ran out). No state is saved for a failed
		// create, so destroy would never put the value back: do it here.
		diags.AddError(fmt.Sprintf("Error setting organization policy %q", name), r.putBackAfterFailedCreate(ctx, pc, name, before.Value, err))
		return plan, diags
	}
	diags.Append(private.SetKey(ctx, organizationPolicyPriorKey, priorJSON)...)
	return state, diags
}

// organizationPolicyPutBackTimeout bounds the write that undoes a failed create;
// it runs on a context that outlives a cancelled apply.
const organizationPolicyPutBackTimeout = 2 * time.Minute

// putBackAfterFailedCreate writes the prior value back after a create failed
// and returns the error text to report, saying whether the value was put back.
func (r *OrganizationPolicyResource) putBackAfterFailedCreate(ctx context.Context, pc organizationpolicy.Client, name string, prior bool, cause error) string {
	undo, cancel := context.WithTimeout(context.WithoutCancel(ctx), organizationPolicyPutBackTimeout)
	defer cancel()
	if err := pc.SetPolicy(undo, name, prior); err != nil {
		return fmt.Sprintf("%s; the policy could not be put back to its prior value %t (%s): check it by hand", cause, prior, err)
	}
	if err := organizationPolicyAwaitValue(undo, pc, name, prior, r.convergeConfig()); err != nil {
		return fmt.Sprintf("%s; the policy could not be put back to its prior value %t (%s): check it by hand", cause, prior, err)
	}
	return fmt.Sprintf("%s; the policy was put back to its prior value %t", cause, prior)
}

// write sets the planned value, waits until it reads back and returns the model
// as the service now reports it.
func (r *OrganizationPolicyResource) write(ctx context.Context, pc organizationpolicy.Client, plan organizationPolicyModel) (organizationPolicyModel, error) {
	name := plan.PolicyName.ValueString()
	if err := pc.SetPolicy(ctx, name, plan.Value.ValueBool()); err != nil {
		return plan, err
	}
	if err := organizationPolicyAwaitValue(ctx, pc, name, plan.Value.ValueBool(), r.convergeConfig()); err != nil {
		return plan, err
	}
	read, err := organizationPolicyFetch(ctx, pc, name)
	if err != nil {
		return plan, err
	}
	return organizationPolicyModelFrom(name, read), nil
}

func organizationPolicyModelFrom(name string, read *organizationPolicyRead) organizationPolicyModel {
	return organizationPolicyModel{
		ID:             types.StringValue(name),
		PolicyName:     types.StringValue(name),
		Value:          types.BoolValue(read.Policy.Value),
		EffectiveValue: types.BoolValue(read.Policy.EffectiveValue),
		Description:    types.StringValue(read.Description),
		MoreInfoLink:   types.StringValue(read.MoreInfo),
	}
}

func (r *OrganizationPolicyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state organizationPolicyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	pc, err := organizationPolicyClient(r.client)
	if err != nil {
		resp.Diagnostics.AddError("Provider not configured", err.Error())
		return
	}
	name := state.PolicyName.ValueString()
	read, err := organizationPolicyFetch(ctx, pc, name)
	if err != nil {
		// A policy is never deleted: a name the list no longer shows is an
		// error to report, not a resource that is gone.
		resp.Diagnostics.AddError(fmt.Sprintf("Error reading organization policy %q", name), err.Error())
		return
	}
	updated := organizationPolicyModelFrom(name, read)
	resp.Diagnostics.Append(resp.State.Set(ctx, &updated)...)
}

func (r *OrganizationPolicyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan organizationPolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	pc, err := organizationPolicyClient(r.client)
	if err != nil {
		resp.Diagnostics.AddError("Provider not configured", err.Error())
		return
	}
	state, err := r.write(ctx, pc, plan)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Error updating organization policy %q", plan.PolicyName.ValueString()), err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *OrganizationPolicyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state organizationPolicyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	pc, err := organizationPolicyClient(r.client)
	if err != nil {
		resp.Diagnostics.AddError("Provider not configured", err.Error())
		return
	}
	resp.Diagnostics.Append(r.restore(ctx, pc, state.PolicyName.ValueString(), req.Private)...)
}

// restore writes back the value recorded by Create. Without a record (an
// imported policy) there is nothing to restore and the policy is left as it is.
func (r *OrganizationPolicyResource) restore(ctx context.Context, pc organizationpolicy.Client, name string, private organizationPolicyPrivate) diag.Diagnostics {
	var diags diag.Diagnostics
	priorJSON, d := private.GetKey(ctx, organizationPolicyPriorKey)
	diags.Append(d...)
	if diags.HasError() || len(priorJSON) == 0 {
		return diags
	}
	var prior organizationPolicyPrior
	if err := json.Unmarshal(priorJSON, &prior); err != nil {
		diags.AddError("Error reading the recorded prior policy value", err.Error())
		return diags
	}
	if err := pc.SetPolicy(ctx, name, prior.Value); err != nil {
		diags.AddError(fmt.Sprintf("Error restoring organization policy %q", name), err.Error())
		return diags
	}
	if err := organizationPolicyAwaitValue(ctx, pc, name, prior.Value, r.convergeConfig()); err != nil {
		diags.AddError(fmt.Sprintf("Error restoring organization policy %q", name), err.Error())
	}
	return diags
}

func (r *OrganizationPolicyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !organizationPolicyNamePattern.MatchString(req.ID) {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("expected a policy name such as Policy.AllowAnonymousAccess, got %q", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("policy_name"), req.ID)...)
}
