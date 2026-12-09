package workitemtracking

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// referenceNameValidChars matches strings that do NOT contain forbidden characters.
// Allowed: any character that is NOT in the forbidden set: ,;~:/\*|?"&%$!+=()[]{}<>-
var referenceNameValidChars = regexp.MustCompile(`^[^,;~:/\\*|?"&%$!+=()[\]{}<>\-]+$`)

// The field service is eventually consistent after a write. Create and Update build state
// from the write's own response and only poll the read (within these bounds) when the
// response leaves a computed value unresolved.
var (
	fieldSettleTimeout  time.Duration // zero: the retry package's default
	fieldSettleInterval time.Duration // zero: the retry package's default
	fieldDeleteTimeout  = 5 * time.Minute
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*FieldResource)(nil)
	_ resource.ResourceWithConfigure   = (*FieldResource)(nil)
	_ resource.ResourceWithImportState = (*FieldResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*FieldResource)(nil)
)

// FieldResource is the terraform-plugin-framework implementation of betterado_workitemtracking_field.
type FieldResource struct {
	client *client.AggregatedClient
}

// NewFieldResource returns a new resource.Resource for betterado_workitemtracking_field.
func NewFieldResource() resource.Resource {
	return &FieldResource{}
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *FieldResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_workitemtracking_field"
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *FieldResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	r.client = agg
}

// ── fieldModel ────────────────────────────────────────────────────────────────

type fieldModel struct {
	ID                  types.String `tfsdk:"id"`
	Name                types.String `tfsdk:"name"`
	ReferenceName       types.String `tfsdk:"reference_name"`
	Type                types.String `tfsdk:"type"`
	Description         types.String `tfsdk:"description"`
	Usage               types.String `tfsdk:"usage"`
	ReadOnly            types.Bool   `tfsdk:"read_only"`
	CanSortBy           types.Bool   `tfsdk:"can_sort_by"`
	IsQueryable         types.Bool   `tfsdk:"is_queryable"`
	IsIdentity          types.Bool   `tfsdk:"is_identity"`
	IsPicklist          types.Bool   `tfsdk:"is_picklist"`
	IsPicklistSuggested types.Bool   `tfsdk:"is_picklist_suggested"`
	PicklistID          types.String `tfsdk:"picklist_id"`
	IsLocked            types.Bool   `tfsdk:"is_locked"`
	IsDeleted           types.Bool   `tfsdk:"is_deleted"`
	ProjectID           types.String `tfsdk:"project_id"`
	URL                 types.String `tfsdk:"url"`
	Restore             types.Bool   `tfsdk:"restore"`
	SupportedOperations types.List   `tfsdk:"supported_operations"`
}

// fieldProjectArg returns the optional project scope for the field APIs, or nil.
func fieldProjectArg(project types.String) *string {
	if project.IsNull() || project.IsUnknown() || project.ValueString() == "" {
		return nil
	}
	return converter.String(project.ValueString())
}

// ── Create ────────────────────────────────────────────────────────────────────

func (r *FieldResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan fieldModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	restore := !plan.Restore.IsNull() && !plan.Restore.IsUnknown() && plan.Restore.ValueBool()

	var written *workitemtracking.WorkItemField2
	if restore {
		// Restore a previously deleted field by setting is_deleted = false.
		referenceName := plan.ReferenceName.ValueString()
		args := workitemtracking.UpdateWorkItemFieldArgs{
			FieldNameOrRefName: &referenceName,
			Payload:            &workitemtracking.FieldUpdate{IsDeleted: converter.Bool(false)},
		}
		restored, err := r.client.WorkItemTrackingClient.UpdateWorkItemField(r.client.Ctx, args)
		if err != nil {
			resp.Diagnostics.AddError("Error restoring field", err.Error())
			return
		}
		if restored == nil || restored.ReferenceName == nil {
			resp.Diagnostics.AddError("Error restoring field", "restored field is nil or has no reference name")
			return
		}
		written = restored
	} else {
		field, d := fieldCreatePayload(&plan)
		resp.Diagnostics.Append(d...)
		if resp.Diagnostics.HasError() {
			return
		}
		created, err := r.client.WorkItemTrackingClient.CreateWorkItemField(r.client.Ctx, workitemtracking.CreateWorkItemFieldArgs{
			WorkItemField: field,
			Project:       fieldProjectArg(plan.ProjectID),
		})
		if err != nil {
			resp.Diagnostics.AddError("Error creating field", err.Error())
			return
		}
		if created == nil || created.ReferenceName == nil {
			resp.Diagnostics.AddError("Error creating field", "created field is nil or has no reference name")
			return
		}
		written = created
	}
	plan.ID = types.StringValue(*written.ReferenceName)

	wantSuggested := plan.IsPicklistSuggested
	d := r.fieldSettle(ctx, &plan, written)
	if !d.HasError() && !restore {
		d.Append(fieldCheckPicklistSuggested(wantSuggested, plan.IsPicklistSuggested)...)
	}
	if d.HasError() {
		// The field exists on the server: record its id so the failed apply leaves a tainted
		// resource Terraform can replace, not an orphan.
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), plan.ID)...)
		resp.Diagnostics.Append(d...)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// fieldCheckPicklistSuggested reports a configured is_picklist_suggested the service did
// not honour. The service derives it from the picklist's is_suggested flag and ignores
// the value sent on create, so a mismatch is explained instead of surfacing as Terraform's
// generic "inconsistent result after apply".
func fieldCheckPicklistSuggested(want, got types.Bool) diag.Diagnostics {
	var d diag.Diagnostics
	if want.IsNull() || want.IsUnknown() || want.Equal(got) {
		return d
	}
	d.AddAttributeError(path.Root("is_picklist_suggested"),
		"is_picklist_suggested is set by the picklist",
		fmt.Sprintf("is_picklist_suggested = %t was configured but Azure DevOps derived %t for the field: the service takes "+
			"it from the `is_suggested` flag of the picklist in `picklist_id` and ignores the value sent. "+
			"Set `is_suggested` on the picklist, or remove is_picklist_suggested from the field.",
			want.ValueBool(), got.ValueBool()))
	return d
}

// ModifyPlan rejects a configuration the service cannot honour: it derives
// is_picklist_suggested from the picklist, so `true` without a picklist can never apply.
func (r *FieldResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var picklistID types.String
	var suggestedBool types.Bool
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("is_picklist_suggested"), &suggestedBool)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("picklist_id"), &picklistID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !suggestedBool.IsNull() && !suggestedBool.IsUnknown() && suggestedBool.ValueBool() && picklistID.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("is_picklist_suggested"),
			"is_picklist_suggested requires a picklist",
			"is_picklist_suggested = true needs `picklist_id`: Azure DevOps derives the value from the picklist's `is_suggested` flag.")
	}
}

// fieldCreatePayload builds the create request body from the plan.
func fieldCreatePayload(plan *fieldModel) (*workitemtracking.WorkItemField2, diag.Diagnostics) {
	var d diag.Diagnostics
	field := &workitemtracking.WorkItemField2{
		Name:                converter.String(plan.Name.ValueString()),
		ReferenceName:       converter.String(plan.ReferenceName.ValueString()),
		Type:                converter.ToPtr(workitemtracking.FieldType(plan.Type.ValueString())),
		ReadOnly:            converter.Bool(fieldBoolOrFalse(plan.ReadOnly)),
		IsPicklistSuggested: converter.Bool(fieldBoolOrFalse(plan.IsPicklistSuggested)),
		IsLocked:            converter.Bool(fieldBoolOrFalse(plan.IsLocked)),
	}
	if !plan.Usage.IsNull() && !plan.Usage.IsUnknown() && plan.Usage.ValueString() != "" {
		fieldUsage := workitemtracking.FieldUsage(plan.Usage.ValueString())
		field.Usage = &fieldUsage
	}
	if !plan.Description.IsNull() && !plan.Description.IsUnknown() && plan.Description.ValueString() != "" {
		field.Description = converter.String(plan.Description.ValueString())
	}
	if !plan.PicklistID.IsNull() && !plan.PicklistID.IsUnknown() && plan.PicklistID.ValueString() != "" {
		picklistID, err := uuid.Parse(plan.PicklistID.ValueString())
		if err != nil {
			d.AddError("Invalid picklist_id", fmt.Sprintf("parsing picklist_id %s: %+v", plan.PicklistID.ValueString(), err))
			return nil, d
		}
		field.PicklistId = &picklistID
	}
	return field, d
}

func fieldBoolOrFalse(v types.Bool) bool {
	return !v.IsNull() && !v.IsUnknown() && v.ValueBool()
}

// ── Read ──────────────────────────────────────────────────────────────────────

func (r *FieldResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state fieldModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	field, err := r.fieldFetch(state.ID.ValueString())
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading field", fmt.Sprintf("reading field %s: %+v", state.ID.ValueString(), err))
		return
	}

	resp.Diagnostics.Append(fieldApply(&state, field, true)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ── Update ────────────────────────────────────────────────────────────────────

func (r *FieldResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan fieldModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state fieldModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	referenceName := state.ID.ValueString()

	// Only is_locked and a restore of a soft-deleted field change in place; everything
	// else is replaced via Create.
	payload := &workitemtracking.FieldUpdate{}
	changed := false
	if !plan.IsLocked.IsUnknown() && !plan.IsLocked.Equal(state.IsLocked) {
		payload.IsLocked = converter.Bool(plan.IsLocked.ValueBool())
		changed = true
	}
	if fieldBoolOrFalse(state.IsDeleted) && !fieldBoolOrFalse(plan.IsDeleted) {
		payload.IsDeleted = converter.Bool(false)
		changed = true
	}

	var written *workitemtracking.WorkItemField2
	if changed {
		updated, err := r.client.WorkItemTrackingClient.UpdateWorkItemField(r.client.Ctx, workitemtracking.UpdateWorkItemFieldArgs{
			FieldNameOrRefName: &referenceName,
			Payload:            payload,
		})
		if err != nil {
			resp.Diagnostics.AddError("Error updating field", fmt.Sprintf("updating field %s: %+v", referenceName, err))
			return
		}
		written = updated
	}

	plan.ID = state.ID
	if d := r.fieldSettle(ctx, &plan, written); d.HasError() {
		resp.Diagnostics.Append(d...)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// ── Delete ────────────────────────────────────────────────────────────────────

func (r *FieldResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state fieldModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	referenceName := state.ID.ValueString()
	args := workitemtracking.DeleteWorkItemFieldArgs{
		FieldNameOrRefName: &referenceName,
	}

	err := utils.RetryOnCondition(ctx, fieldDeleteTimeout, func() error {
		delErr := r.client.WorkItemTrackingClient.DeleteWorkItemField(r.client.Ctx, args)
		if !fieldDeleteRetryable(delErr) && utils.ResponseWasStatusCode(delErr, http.StatusNotFound) {
			return nil // already gone
		}
		return delErr
	}, fieldDeleteRetryable)
	if err != nil {
		resp.Diagnostics.AddError("Error deleting field", fmt.Sprintf("deleting field %s: %+v", referenceName, err))
	}
}

// fieldDeleteRetryable reports a delete the service refuses only until a process has
// released the field. VS402806 ("work item type does not contain field") and VS402805
// ("cannot find work item type in process") are how it says a work item type, or one
// already deleted with its process, still references the field. Neither is "field not
// found": treating them so left the field behind after the apply reported success.
func fieldDeleteRetryable(err error) bool {
	return utils.ResponseWasTypeKey(err, "UnexpectedException") || utils.ResponseContainsStatusMessage(err, "VS402806", "VS402805")
}

// ── ImportState ───────────────────────────────────────────────────────────────

// ImportState accepts `<reference_name>` or `<project_id>/<reference_name>`. A reference
// name cannot contain a slash, so the two forms never collide.
func (r *FieldResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	referenceName := req.ID
	project := types.StringNull()
	if projectPart, refPart, found := strings.Cut(req.ID, "/"); found {
		if !uuidRegexp.MatchString(projectPart) || refPart == "" {
			resp.Diagnostics.AddError("Invalid import ID",
				fmt.Sprintf("expected `<reference_name>` or `<project_id>/<reference_name>` with a project UUID, got %q", req.ID))
			return
		}
		project = types.StringValue(projectPart)
		referenceName = refPart
	}

	model := fieldModel{
		ID:                  types.StringValue(referenceName),
		ProjectID:           project,
		SupportedOperations: types.ListValueMust(types.ObjectType{AttrTypes: operationAttrTypes}, []attr.Value{}),
	}

	field, err := r.fieldFetch(referenceName)
	if err != nil {
		resp.Diagnostics.AddError("Error reading field", fmt.Sprintf("reading field %s: %+v", referenceName, err))
		return
	}
	resp.Diagnostics.Append(fieldApply(&model, field, true)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Remote read and state mapping ─────────────────────────────────────────────

// fieldFetch reads one field by reference name at organization scope. A project-scoped
// lookup answers TF51535 (not found) for a field no process of the project uses yet, so
// it cannot be the resource's read path.
func (r *FieldResource) fieldFetch(referenceName string) (*workitemtracking.WorkItemField2, error) {
	field, err := r.client.WorkItemTrackingClient.GetWorkItemField(r.client.Ctx, workitemtracking.GetWorkItemFieldArgs{
		FieldNameOrRefName: &referenceName,
	})
	if err != nil {
		return nil, err
	}
	if field == nil {
		return nil, fmt.Errorf("read field %s is nil", referenceName)
	}
	return field, nil
}

// fieldSettle sets the computed state from the write's own response. Only when that
// leaves a value unresolved (or no response exists) does it poll the read, bounded and
// context-aware, until the model is fully known.
func (r *FieldResource) fieldSettle(ctx context.Context, m *fieldModel, written *workitemtracking.WorkItemField2) diag.Diagnostics {
	var d diag.Diagnostics
	if written != nil {
		d.Append(fieldApply(m, written, false)...)
		if d.HasError() || !fieldHasUnknown(m) {
			return d
		}
	}

	referenceName := m.ID.ValueString()
	err := retry.Until(ctx, retry.Options{
		What:      fmt.Sprintf("field %s to become readable after the write", referenceName),
		Timeout:   fieldSettleTimeout,
		Interval:  fieldSettleInterval,
		Retryable: utils.ResponseWasNotFound,
	}, func(context.Context) (bool, error) {
		field, err := r.fieldFetch(referenceName)
		if err != nil {
			return false, err
		}
		d.Append(fieldApply(m, field, true)...)
		return d.HasError() || !fieldHasUnknown(m), nil
	})
	var timeout *retry.TimeoutError
	switch {
	case err == nil:
	case errors.As(err, &timeout) && !errors.Is(err, context.DeadlineExceeded):
		d.AddError("Error reading field", fmt.Sprintf("field %s did not become readable within %s after the write", referenceName, timeout.Timeout))
	case ctx.Err() != nil:
		d.AddError("Error reading field", fmt.Sprintf("waiting for field %s: %v", referenceName, err))
	default:
		d.AddError("Error reading field", fmt.Sprintf("reading field %s: %+v", referenceName, err))
	}
	return d
}

// fieldHasUnknown reports whether any computed attribute is still unresolved.
func fieldHasUnknown(m *fieldModel) bool {
	for _, v := range []attr.Value{
		m.ID, m.Name, m.ReferenceName, m.Type, m.Description, m.Usage, m.ReadOnly, m.CanSortBy,
		m.IsQueryable, m.IsIdentity, m.IsPicklist, m.IsPicklistSuggested, m.IsLocked, m.IsDeleted,
		m.URL, m.SupportedOperations,
	} {
		if v.IsUnknown() {
			return true
		}
	}
	return false
}

// fieldApply maps an API field onto m. authoritative is true for a read (an absent
// supported_operations is then an empty list) and false for a write response (an
// absent one is left for a follow-up read to resolve).
func fieldApply(m *fieldModel, field *workitemtracking.WorkItemField2, authoritative bool) diag.Diagnostics {
	var d diag.Diagnostics

	if field.Name != nil {
		m.Name = types.StringValue(*field.Name)
	}
	if field.ReferenceName != nil {
		m.ReferenceName = types.StringValue(*field.ReferenceName)
		m.ID = types.StringValue(*field.ReferenceName)
	}
	if field.Type != nil {
		m.Type = types.StringValue(string(*field.Type))
	}
	if field.Description != nil {
		m.Description = types.StringValue(*field.Description)
	} else {
		m.Description = types.StringValue("")
	}
	if field.Usage != nil {
		m.Usage = types.StringValue(string(*field.Usage))
	}
	if field.ReadOnly != nil {
		m.ReadOnly = types.BoolValue(*field.ReadOnly)
	}
	if field.CanSortBy != nil {
		m.CanSortBy = types.BoolValue(*field.CanSortBy)
	}
	if field.IsQueryable != nil {
		m.IsQueryable = types.BoolValue(*field.IsQueryable)
	}
	if field.IsIdentity != nil {
		m.IsIdentity = types.BoolValue(*field.IsIdentity)
		// NOTE! Azure DevOps API incorrectly returns type=string for identity fields.
		if *field.IsIdentity {
			m.Type = types.StringValue(string(workitemtracking.FieldTypeValues.Identity))
		}
	}
	if field.IsPicklist != nil {
		m.IsPicklist = types.BoolValue(*field.IsPicklist)
	}
	if field.IsPicklistSuggested != nil {
		m.IsPicklistSuggested = types.BoolValue(*field.IsPicklistSuggested)
	}
	if field.PicklistId != nil {
		m.PicklistID = types.StringValue(field.PicklistId.String())
	}
	if field.IsLocked != nil {
		m.IsLocked = types.BoolValue(*field.IsLocked)
	}
	// The service omits isDeleted for a live field.
	m.IsDeleted = types.BoolValue(field.IsDeleted != nil && *field.IsDeleted)
	if field.Url != nil {
		m.URL = types.StringValue(*field.Url)
	}

	opType := types.ObjectType{AttrTypes: operationAttrTypes}
	switch {
	case field.SupportedOperations != nil:
		operationVals := make([]attr.Value, len(*field.SupportedOperations))
		for i, op := range *field.SupportedOperations {
			obj, objDiags := types.ObjectValue(operationAttrTypes, map[string]attr.Value{
				"name":           types.StringValue(converter.ToString(op.Name, "")),
				"reference_name": types.StringValue(converter.ToString(op.ReferenceName, "")),
			})
			d.Append(objDiags...)
			operationVals[i] = obj
		}
		if d.HasError() {
			return d
		}
		list, listDiags := types.ListValue(opType, operationVals)
		d.Append(listDiags...)
		m.SupportedOperations = list
	case authoritative:
		m.SupportedOperations = types.ListValueMust(opType, []attr.Value{})
	}

	return d
}
