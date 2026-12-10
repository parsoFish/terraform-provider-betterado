package memberentitlementmanagement

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensingrule"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// ── Static string default ─────────────────────────────────────────────────────

// geStaticStringDefault is a defaults.String that always returns a fixed value.
type geStaticStringDefault struct{ value string }

func geStringDefault(v string) defaults.String { return geStaticStringDefault{value: v} }

func (s geStaticStringDefault) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", s.value)
}

func (s geStaticStringDefault) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to `%s`", s.value)
}

func (s geStaticStringDefault) DefaultString(_ context.Context, _ defaults.StringRequest, resp *defaults.StringResponse) {
	resp.PlanValue = types.StringValue(s.value)
}

// ── Plan modifier helpers ─────────────────────────────────────────────────────

// gePlanRequiresReplace marks the resource for replacement when the string
// attribute value changes.
type gePlanRequiresReplace struct{}

func geRequiresReplace() planmodifier.String { return gePlanRequiresReplace{} }
func (m gePlanRequiresReplace) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m gePlanRequiresReplace) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m gePlanRequiresReplace) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// geUseStateForUnknown copies the prior state value when the plan value is
// unknown (prevents perpetual diffs for computed-only attributes).
type geUseStateForUnknown struct{}

func geStateForUnknown() planmodifier.String { return geUseStateForUnknown{} }
func (m geUseStateForUnknown) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m geUseStateForUnknown) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m geUseStateForUnknown) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// Compile-time interface checks.
var (
	_ resource.Resource                     = (*GroupEntitlementResource)(nil)
	_ resource.ResourceWithConfigure        = (*GroupEntitlementResource)(nil)
	_ resource.ResourceWithImportState      = (*GroupEntitlementResource)(nil)
	_ resource.ResourceWithConfigValidators = (*GroupEntitlementResource)(nil)
)

// GroupEntitlementResource is the terraform-plugin-framework implementation of
// betterado_group_entitlement.
type GroupEntitlementResource struct {
	client *client.AggregatedClient
}

// NewGroupEntitlementResource returns a new resource.Resource for betterado_group_entitlement.
func NewGroupEntitlementResource() resource.Resource {
	return &GroupEntitlementResource{}
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *GroupEntitlementResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_group_entitlement"
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *GroupEntitlementResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
	r.client = agg
}

// ── CRUD ──────────────────────────────────────────────────────────────────────

// The service is eventually consistent after a write: these bound how long the
// resource polls for the written values to show up. Variables so tests can
// shorten them.
var (
	groupEntitlementPollInterval time.Duration // zero: the retry package's default
	groupEntitlementPollTimeout  = 90 * time.Second
)

func (r *GroupEntitlementResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model groupEntitlementModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been properly configured with Azure DevOps credentials.")
		return
	}

	accountLicenseType := model.AccountLicenseType.ValueString()
	if accountLicenseType == "" {
		accountLicenseType = string(licensing.AccountLicenseTypeValues.Express)
	}
	licensingSource := model.LicensingSource.ValueString()
	if licensingSource == "" {
		licensingSource = string(licensing.LicensingSourceValues.Account)
	}

	groupEntitlement, err := expandGroupEntitlementFramework(ctx, &model, accountLicenseType, licensingSource)
	if err != nil {
		resp.Diagnostics.AddError("Error expanding group entitlement", err.Error())
		return
	}

	added, err := addGroupEntitlementWithOption(ctx, r.client, groupEntitlement, groupEntitlementRuleOption(model.RuleOption))
	if err != nil {
		resp.Diagnostics.AddError("Error creating group entitlement", err.Error())
		return
	}
	if added == nil || added.Id == nil {
		resp.Diagnostics.AddError("Error creating group entitlement", "the service did not return the id of the new group entitlement")
		return
	}

	model.ID = types.StringValue(added.Id.String())
	if err := r.settleAfterWrite(ctx, &model, added, &resp.Diagnostics); err != nil {
		resp.Diagnostics.AddError("Error reading group entitlement after create", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *GroupEntitlementResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model groupEntitlementModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been properly configured with Azure DevOps credentials.")
		return
	}

	if err := r.readIntoGroupModel(ctx, &model, &resp.Diagnostics); err != nil {
		resp.Diagnostics.AddError("Error reading group entitlement", err.Error())
		return
	}

	if model.ID.IsNull() || model.ID.ValueString() == "" {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *GroupEntitlementResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan groupEntitlementModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state groupEntitlementModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been properly configured with Azure DevOps credentials.")
		return
	}

	id, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid group entitlement ID", err.Error())
		return
	}

	ops, err := groupEntitlementUpdateOps(ctx, &plan, &state)
	if err != nil {
		resp.Diagnostics.AddError("Error building group entitlement update", err.Error())
		return
	}

	var written *memberentitlementmanagement.GroupEntitlement
	if len(ops) > 0 {
		written, err = updateGroupEntitlementFramework(ctx, r.client, id, ops, groupEntitlementRuleOption(plan.RuleOption))
		if err != nil {
			resp.Diagnostics.AddError("Error updating group entitlement", err.Error())
			return
		}
	}

	// With no operation (rule_option and remove_group_membership only steer
	// later calls) written is nil and the state comes from a read.
	plan.ID = state.ID
	if err := r.settleAfterWrite(ctx, &plan, written, &resp.Diagnostics); err != nil {
		resp.Diagnostics.AddError("Error reading group entitlement after update", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *GroupEntitlementResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model groupEntitlementModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been properly configured with Azure DevOps credentials.")
		return
	}

	if model.ID.IsNull() || model.ID.ValueString() == "" {
		return
	}

	id, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid group entitlement ID", err.Error())
		return
	}

	args := memberentitlementmanagement.DeleteGroupEntitlementArgs{
		GroupId:    &id,
		RuleOption: groupEntitlementRuleOption(model.RuleOption),
	}
	if !model.RemoveGroupMembership.IsNull() && !model.RemoveGroupMembership.IsUnknown() {
		remove := model.RemoveGroupMembership.ValueBool()
		args.RemoveGroupMembership = &remove
	}
	reference, err := r.client.MemberEntitleManagementClient.DeleteGroupEntitlement(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error deleting group entitlement", err.Error())
		return
	}
	if err := groupEntitlementOperationError("deleting group entitlement", reference); err != nil {
		resp.Diagnostics.AddError("Error deleting group entitlement", err.Error())
		return
	}

	// Also delete the org-wide group if it's an Azure DevOps local group (origin == "vsts").
	// Provider 2.0.2 deleted it the same way.
	origin := model.Origin.ValueString()
	if origin == "vsts" {
		descriptor := model.Descriptor.ValueString()
		err = r.client.GraphClient.DeleteGroup(ctx, graph.DeleteGroupArgs{
			GroupDescriptor: &descriptor,
		})
		if err != nil {
			resp.Diagnostics.AddError("Error deleting Azure DevOps local group", err.Error())
		}
	}
}

// ── ImportState ───────────────────────────────────────────────────────────────

func (r *GroupEntitlementResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been properly configured with Azure DevOps credentials.")
		return
	}

	importID := req.ID
	_, err := uuid.Parse(importID)
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid import ID",
			fmt.Sprintf("Only UUID values can be used for import [%s]", importID),
		)
		return
	}

	model := groupEntitlementImportModel(importID)

	readErr := r.readIntoGroupModel(ctx, &model, &resp.Diagnostics)
	if readErr != nil {
		resp.Diagnostics.AddError("Error reading group entitlement on import", readErr.Error())
		return
	}
	if model.ID.IsNull() || model.ID.ValueString() == "" {
		resp.Diagnostics.AddError(
			"Cannot import non-existent remote object",
			fmt.Sprintf("No group entitlement with id %s exists, or its group has been deleted.", importID),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// groupEntitlementImportModel is the starting model of an import: the id and
// null for everything else, with the set attribute typed.
func groupEntitlementImportModel(id string) groupEntitlementModel {
	return groupEntitlementModel{
		ID:                    types.StringValue(id),
		DisplayName:           types.StringNull(),
		OriginID:              types.StringNull(),
		Origin:                types.StringNull(),
		Description:           types.StringNull(),
		AccountLicenseType:    types.StringNull(),
		LicensingSource:       types.StringNull(),
		MsdnLicenseType:       types.StringNull(),
		RuleOption:            types.StringNull(),
		RemoveGroupMembership: types.BoolNull(),
		ProjectEntitlements:   types.SetNull(types.ObjectType{AttrTypes: groupEntitlementProjectAttrTypes()}),
	}
}

// ── Internal read helpers ─────────────────────────────────────────────────────

// fetchGroupEntitlement reads a group entitlement. gone is true when the
// service reports it missing (404, no body, or its group deleted); any other
// failure is an error.
func (r *GroupEntitlementResource) fetchGroupEntitlement(ctx context.Context, id uuid.UUID) (ge *memberentitlementmanagement.GroupEntitlement, gone bool, err error) {
	ge, err = r.client.MemberEntitleManagementClient.GetGroupEntitlement(ctx,
		memberentitlementmanagement.GetGroupEntitlementArgs{GroupId: &id})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil, true, nil
		}
		return nil, false, fmt.Errorf("reading group entitlement: %w", err)
	}
	if ge == nil || ge.Id == nil {
		return nil, true, nil
	}
	if ge.Group != nil && ge.Group.IsDeleted != nil && *ge.Group.IsDeleted {
		return nil, true, nil
	}
	return ge, false, nil
}

// readIntoGroupModel fetches the group entitlement by ID and populates model.
// Clears model.ID (to types.StringNull) when the resource is gone.
func (r *GroupEntitlementResource) readIntoGroupModel(ctx context.Context, model *groupEntitlementModel, diags *diag.Diagnostics) error {
	id, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		return fmt.Errorf("parsing GroupEntitlementID: %s. %w", model.ID.ValueString(), err)
	}

	ge, gone, err := r.fetchGroupEntitlement(ctx, id)
	if err != nil {
		return err
	}
	if gone {
		model.ID = types.StringNull()
		return nil
	}

	diags.Append(flattenGroupEntitlementFramework(model, ge)...)
	return r.readGroupEntitlementRule(ctx, model, diags)
}

// settleAfterWrite builds model from what a write returned. The service is
// eventually consistent, so a read straight after a write can still show the
// old values: the write's own response is used when it already reflects the
// model, otherwise the read is polled (bounded, context-aware) until it does.
func (r *GroupEntitlementResource) settleAfterWrite(ctx context.Context, model *groupEntitlementModel, written *memberentitlementmanagement.GroupEntitlement, diags *diag.Diagnostics) error {
	if written != nil && groupEntitlementReflects(ctx, written, model) {
		diags.Append(flattenGroupEntitlementFramework(model, written)...)
		return r.readGroupEntitlementRule(ctx, model, diags)
	}

	id, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		return fmt.Errorf("parsing GroupEntitlementID: %s. %w", model.ID.ValueString(), err)
	}

	ge, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("group entitlement %s to reflect the written values", id),
		Timeout:  groupEntitlementPollTimeout,
		Interval: groupEntitlementPollInterval,
	}, func(ctx context.Context) (*memberentitlementmanagement.GroupEntitlement, bool, error) {
		ge, gone, err := r.fetchGroupEntitlement(ctx, id)
		if err != nil {
			return nil, false, err
		}
		return ge, !gone && groupEntitlementReflects(ctx, ge, model), nil
	})
	if err != nil {
		return retry.Describe(err, func(t *retry.TimeoutError) string {
			return fmt.Sprintf("group entitlement %s did not reflect the written values within %s", id, t.Timeout)
		})
	}
	diags.Append(flattenGroupEntitlementFramework(model, ge)...)
	return r.readGroupEntitlementRule(ctx, model, diags)
}

// groupEntitlementReflects is true when ge carries what was written: the
// identity the resource needs later (descriptor), and every configured
// licence and project value.
func groupEntitlementReflects(ctx context.Context, ge *memberentitlementmanagement.GroupEntitlement, want *groupEntitlementModel) bool {
	if ge == nil || ge.Id == nil || ge.Group == nil || ge.Group.Descriptor == nil || ge.LicenseRule == nil {
		return false
	}
	lr := ge.LicenseRule
	if lr.AccountLicenseType == nil || lr.LicensingSource == nil {
		return false
	}
	if v := groupEntitlementKnownString(want.AccountLicenseType); v != "" && !groupEntitlementSameLicenseType(v, string(*lr.AccountLicenseType)) {
		return false
	}
	if v := groupEntitlementKnownString(want.LicensingSource); v != "" && !strings.EqualFold(v, string(*lr.LicensingSource)) {
		return false
	}
	if v := groupEntitlementKnownString(want.MsdnLicenseType); v != "" && (lr.MsdnLicenseType == nil || !strings.EqualFold(v, string(*lr.MsdnLicenseType))) {
		return false
	}
	return groupEntitlementProjectsReflect(ctx, ge.ProjectEntitlements, want.ProjectEntitlements)
}

func groupEntitlementProjectsReflect(ctx context.Context, got *[]memberentitlementmanagement.ProjectEntitlement, want types.Set) bool {
	wanted, err := groupEntitlementProjectModels(ctx, want)
	if err != nil || len(wanted) == 0 {
		return err == nil
	}
	have := map[string]string{}
	if got != nil {
		for _, pe := range *got {
			if pe.ProjectRef == nil || pe.ProjectRef.Id == nil || pe.Group == nil || pe.Group.GroupType == nil {
				continue
			}
			have[strings.ToLower(pe.ProjectRef.Id.String())] = string(*pe.Group.GroupType)
		}
	}
	for _, w := range wanted {
		if have[strings.ToLower(w.ProjectID.ValueString())] != w.GroupType.ValueString() {
			return false
		}
	}
	return true
}

// groupEntitlementRuleOption maps the rule_option attribute to the SDK enum
// (nil when unset, so the service default applies).
func groupEntitlementRuleOption(v types.String) *licensingrule.RuleOption {
	s := groupEntitlementKnownString(v)
	if s == "" {
		return nil
	}
	ro := licensingrule.RuleOption(s)
	return &ro
}

// groupEntitlementOperationError turns a failed operation reference into an
// error. A nil reference means the service reported nothing to inspect.
func groupEntitlementOperationError(action string, ref *memberentitlementmanagement.GroupEntitlementOperationReference) error {
	if ref == nil {
		return nil
	}
	failed := ref.HaveResultsSucceeded != nil && !*ref.HaveResultsSucceeded
	var failures []memberentitlementmanagement.GroupOperationResult
	if ref.Results != nil {
		for _, res := range *ref.Results {
			if res.IsSuccess != nil && !*res.IsSuccess {
				failures = append(failures, res)
			}
		}
	}
	if !failed && len(failures) == 0 {
		return nil
	}
	return fmt.Errorf("%s: %s", action, getGroupEntitlementAPIErrorMessage(&failures))
}

// groupEntitlementFirstResult returns the single operation result of a
// response, or an error when the service returned none.
func groupEntitlementFirstResult(action string, ref *memberentitlementmanagement.GroupEntitlementOperationReference) (*memberentitlementmanagement.GroupOperationResult, error) {
	if ref == nil || ref.Results == nil || len(*ref.Results) == 0 {
		return nil, fmt.Errorf("%s: the service returned no operation result", action)
	}
	first := (*ref.Results)[0]
	if first.IsSuccess == nil || !*first.IsSuccess {
		failures := []memberentitlementmanagement.GroupOperationResult{first}
		return nil, fmt.Errorf("%s: %s", action, getGroupEntitlementAPIErrorMessage(&failures))
	}
	return &first, nil
}

func addGroupEntitlementWithOption(ctx context.Context, clients *client.AggregatedClient, groupEntitlement *memberentitlementmanagement.GroupEntitlement, ruleOption *licensingrule.RuleOption) (*memberentitlementmanagement.GroupEntitlement, error) {
	response, err := clients.MemberEntitleManagementClient.AddGroupEntitlement(ctx,
		memberentitlementmanagement.AddGroupEntitlementArgs{
			GroupEntitlement: groupEntitlement,
			RuleOption:       ruleOption,
		})
	if err != nil {
		return nil, err
	}

	result, err := groupEntitlementFirstResult("adding group entitlement", response)
	if err != nil {
		return nil, err
	}
	return result.Result, nil
}

// updateGroupEntitlementFramework patches a group entitlement and returns the
// entitlement the service reports (nil when its response omits it).
func updateGroupEntitlementFramework(ctx context.Context, clients *client.AggregatedClient, id uuid.UUID, ops []webapi.JsonPatchOperation, ruleOption *licensingrule.RuleOption) (*memberentitlementmanagement.GroupEntitlement, error) {
	response, err := clients.MemberEntitleManagementClient.UpdateGroupEntitlement(ctx,
		memberentitlementmanagement.UpdateGroupEntitlementArgs{
			GroupId:    &id,
			Document:   &ops,
			RuleOption: ruleOption,
		})
	if err != nil {
		return nil, err
	}

	result, err := groupEntitlementFirstResult("updating group entitlement", response)
	if err != nil {
		return nil, err
	}
	return result.Result, nil
}
