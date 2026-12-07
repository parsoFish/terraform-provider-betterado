package tenantpolicy

import (
	"context"
	"encoding/json"
	"fmt"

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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/tenantpolicyvalues"
)

// tenantPolicyValuePriorKey is the private-state key under which Create
// records the value the policy had before Terraform set it; Delete restores it.
const tenantPolicyValuePriorKey = "tenant_policy_prior"

// Compile-time interface checks.
var (
	_ resource.Resource                = (*TenantPolicyResource)(nil)
	_ resource.ResourceWithConfigure   = (*TenantPolicyResource)(nil)
	_ resource.ResourceWithImportState = (*TenantPolicyResource)(nil)
)

// NewTenantPolicyResource is the constructor for the framework provider.
func NewTenantPolicyResource() resource.Resource {
	return &TenantPolicyResource{}
}

// TenantPolicyResource is the terraform-plugin-framework implementation of
// betterado_tenant_policy.
type TenantPolicyResource struct {
	client   *client.AggregatedClient
	converge tenantPolicyValueConverge
}

type tenantPolicyValueModel struct {
	ID         types.String `tfsdk:"id"`
	PolicyName types.String `tfsdk:"policy_name"`
	Value      types.Bool   `tfsdk:"value"`
}

// tenantPolicyValuePrior is the state recorded before Terraform's first write.
type tenantPolicyValuePrior struct {
	// Set is false when the tenant had no value for the policy.
	Set   bool `json:"set"`
	Value bool `json:"value"`
}

func (r *TenantPolicyResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_tenant_policy"
}

func (r *TenantPolicyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages one tenant policy of the Microsoft Entra tenant that backs the organization, such as `Policy.AllowOrgAccessOutsideTenant`. " +
			"Tenant policies govern how people get into every organization of the tenant, and setting one needs a tenant administrator and an organization connected to the tenant. " +
			"Creating the resource records the value the policy had and destroying it writes that value back; a policy that had no value cannot be unset through the API and keeps the value Terraform set. " +
			"An imported policy has no recorded value, so destroying it only stops managing it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The policy name.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"policy_name": schema.StringAttribute{
				Required:      true,
				Description:   "The name of the tenant policy, for example `Policy.AllowOrgAccessOutsideTenant`. Changing it replaces the resource.",
				Validators:    []validator.String{stringvalidator.RegexMatches(tenantPolicyValueNamePattern, "must look like Policy.<Name>")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"value": schema.BoolAttribute{
				Required:    true,
				Description: "The value of the policy, as the service stores it.",
			},
		},
	}
}

func (r *TenantPolicyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *TenantPolicyResource) convergeConfig() tenantPolicyValueConverge {
	if r.converge.timeout > 0 {
		return r.converge
	}
	return defaultTenantPolicyValueConverge
}

func (r *TenantPolicyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan tenantPolicyValueModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tc, err := tenantPolicyValueClient(r.client)
	if err != nil {
		resp.Diagnostics.AddError("Provider not configured", err.Error())
		return
	}
	state, diags := r.create(ctx, tc, plan, resp.Private)
	resp.Diagnostics.Append(diags...)
	if diags.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// create records the value the policy has now (destroy puts it back), sets the
// planned value and returns the model as the service reports it.
func (r *TenantPolicyResource) create(ctx context.Context, tc tenantpolicyvalues.Client, plan tenantPolicyValueModel, private tenantPolicyValuePrivate) (tenantPolicyValueModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	name := plan.PolicyName.ValueString()

	before, err := tc.GetPolicy(ctx, name)
	if err != nil {
		diags.AddError(fmt.Sprintf("Error reading tenant policy %q before changing it", name), err.Error())
		return plan, diags
	}
	prior := tenantPolicyValuePrior{}
	if before != nil {
		prior = tenantPolicyValuePrior{Set: true, Value: before.Value}
	}
	priorJSON, err := json.Marshal(prior)
	if err != nil {
		diags.AddError("Error recording the prior policy value", err.Error())
		return plan, diags
	}

	state, err := r.write(ctx, tc, plan)
	if err != nil {
		diags.AddError(fmt.Sprintf("Error setting tenant policy %q", name), err.Error())
		return plan, diags
	}
	diags.Append(private.SetKey(ctx, tenantPolicyValuePriorKey, priorJSON)...)
	return state, diags
}

// write sets the planned value, waits until it reads back and returns the model
// as the service now reports it.
func (r *TenantPolicyResource) write(ctx context.Context, tc tenantpolicyvalues.Client, plan tenantPolicyValueModel) (tenantPolicyValueModel, error) {
	name := plan.PolicyName.ValueString()
	if err := tc.SetPolicy(ctx, name, plan.Value.ValueBool()); err != nil {
		return plan, err
	}
	if err := tenantPolicyValueAwait(ctx, tc, name, plan.Value.ValueBool(), r.convergeConfig()); err != nil {
		return plan, err
	}
	policy, err := tc.GetPolicy(ctx, name)
	if err != nil {
		return plan, err
	}
	if policy == nil {
		return plan, fmt.Errorf("tenant policy %q has no value after it was set", name)
	}
	return tenantPolicyValueModelFrom(name, policy.Value), nil
}

func tenantPolicyValueModelFrom(name string, value bool) tenantPolicyValueModel {
	return tenantPolicyValueModel{
		ID:         types.StringValue(name),
		PolicyName: types.StringValue(name),
		Value:      types.BoolValue(value),
	}
}

func (r *TenantPolicyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state tenantPolicyValueModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tc, err := tenantPolicyValueClient(r.client)
	if err != nil {
		resp.Diagnostics.AddError("Provider not configured", err.Error())
		return
	}
	name := state.PolicyName.ValueString()
	policy, err := tc.GetPolicy(ctx, name)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Error reading tenant policy %q", name), err.Error())
		return
	}
	if policy == nil {
		// The tenant no longer has a value for the policy: it was cleared outside Terraform.
		resp.State.RemoveResource(ctx)
		return
	}
	updated := tenantPolicyValueModelFrom(name, policy.Value)
	resp.Diagnostics.Append(resp.State.Set(ctx, &updated)...)
}

func (r *TenantPolicyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan tenantPolicyValueModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tc, err := tenantPolicyValueClient(r.client)
	if err != nil {
		resp.Diagnostics.AddError("Provider not configured", err.Error())
		return
	}
	state, err := r.write(ctx, tc, plan)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Error updating tenant policy %q", plan.PolicyName.ValueString()), err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *TenantPolicyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state tenantPolicyValueModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tc, err := tenantPolicyValueClient(r.client)
	if err != nil {
		resp.Diagnostics.AddError("Provider not configured", err.Error())
		return
	}
	resp.Diagnostics.Append(r.restore(ctx, tc, state.PolicyName.ValueString(), req.Private)...)
}

// restore writes back the value recorded by Create. Without a record (an
// imported policy) there is nothing to restore and the policy is left as it is;
// a policy that had no value cannot be unset, which is reported as a warning.
func (r *TenantPolicyResource) restore(ctx context.Context, tc tenantpolicyvalues.Client, name string, private tenantPolicyValuePrivate) diag.Diagnostics {
	var diags diag.Diagnostics
	priorJSON, d := private.GetKey(ctx, tenantPolicyValuePriorKey)
	diags.Append(d...)
	if diags.HasError() || len(priorJSON) == 0 {
		return diags
	}
	var prior tenantPolicyValuePrior
	if err := json.Unmarshal(priorJSON, &prior); err != nil {
		diags.AddError("Error reading the recorded prior policy value", err.Error())
		return diags
	}
	if !prior.Set {
		diags.AddWarning(fmt.Sprintf("Tenant policy %q keeps its value", name),
			"The policy had no value before Terraform set it and the API has no way to unset a tenant policy, so it keeps the value Terraform set.")
		return diags
	}
	if err := tc.SetPolicy(ctx, name, prior.Value); err != nil {
		diags.AddError(fmt.Sprintf("Error restoring tenant policy %q", name), err.Error())
		return diags
	}
	if err := tenantPolicyValueAwait(ctx, tc, name, prior.Value, r.convergeConfig()); err != nil {
		diags.AddError(fmt.Sprintf("Error restoring tenant policy %q", name), err.Error())
	}
	return diags
}

func (r *TenantPolicyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !tenantPolicyValueNamePattern.MatchString(req.ID) {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("expected a policy name such as Policy.AllowOrgAccessOutsideTenant, got %q", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("policy_name"), req.ID)...)
}
