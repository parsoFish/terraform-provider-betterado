package workitemtrackingprocess

// resource_field_framework.go — terraform-plugin-framework implementation of
// betterado_workitemtrackingprocess_field.

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = &fieldResource{}
	_ resource.ResourceWithConfigure   = &fieldResource{}
	_ resource.ResourceWithImportState = &fieldResource{}
)

// ── inline plan modifiers ─────────────────────────────────────────────────────

type fieldUseStateForUnknownString struct{}

func (fieldUseStateForUnknownString) Description(_ context.Context) string { return "use prior state" }

func (fieldUseStateForUnknownString) MarkdownDescription(_ context.Context) string {
	return "use prior state"
}

func (fieldUseStateForUnknownString) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

type fieldRequiresReplaceString struct{}

func (fieldRequiresReplaceString) Description(_ context.Context) string {
	return "requires replacement if changed"
}

func (fieldRequiresReplaceString) MarkdownDescription(_ context.Context) string {
	return "requires replacement if changed"
}

func (fieldRequiresReplaceString) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// ── inline defaults ───────────────────────────────────────────────────────────

type fieldStaticBoolDefault struct{ value bool }

func (s fieldStaticBoolDefault) Description(_ context.Context) string {
	return fmt.Sprintf("default value %v", s.value)
}

func (s fieldStaticBoolDefault) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("default value `%v`", s.value)
}

func (s fieldStaticBoolDefault) DefaultBool(_ context.Context, _ defaults.BoolRequest, resp *defaults.BoolResponse) {
	resp.PlanValue = types.BoolValue(s.value)
}

// ── resource struct ────────────────────────────────────────────────────────────

type fieldResource struct {
	client *client.AggregatedClient
}

// NewFieldResource returns a new resource.Resource for betterado_workitemtrackingprocess_field.
func NewFieldResource() resource.Resource {
	return &fieldResource{}
}

// ── Model ──────────────────────────────────────────────────────────────────────

type fieldResourceModel struct {
	ID             types.String `tfsdk:"id"`
	ProcessID      types.String `tfsdk:"process_id"`
	WorkItemTypeID types.String `tfsdk:"work_item_type_id"`
	FieldID        types.String `tfsdk:"field_id"`
	DefaultValue   types.String `tfsdk:"default_value"`
	ReadOnly       types.Bool   `tfsdk:"read_only"`
	Required       types.Bool   `tfsdk:"required"`
	AllowGroups    types.Bool   `tfsdk:"allow_groups"`
	Name           types.String `tfsdk:"name"`
	Description    types.String `tfsdk:"description"`
	Type           types.String `tfsdk:"type"`
	Customization  types.String `tfsdk:"customization"`
	IsLocked       types.Bool   `tfsdk:"is_locked"`
	URL            types.String `tfsdk:"url"`
}

// ── Metadata ───────────────────────────────────────────────────────────────────

func (r *fieldResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtrackingprocess_field"
}

// ── Schema ─────────────────────────────────────────────────────────────────────

func (r *fieldResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a field on a work item type in an Azure DevOps process.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the field assignment (process_id/work_item_type_id/field_id).",
				PlanModifiers: []planmodifier.String{
					fieldUseStateForUnknownString{},
				},
			},
			"process_id": schema.StringAttribute{
				Required:    true,
				Validators:  []validator.String{validate.UUIDString()},
				Description: "The ID of the process.",
				PlanModifiers: []planmodifier.String{
					fieldRequiresReplaceString{},
				},
			},
			"work_item_type_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID (reference name) of the work item type.",
				PlanModifiers: []planmodifier.String{
					fieldRequiresReplaceString{},
				},
			},
			"field_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID (reference name) of the field.",
				PlanModifiers: []planmodifier.String{
					fieldRequiresReplaceString{},
				},
			},
			"default_value": schema.StringAttribute{
				Optional:    true,
				Description: "The default value of the field.",
			},
			"read_only": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     fieldStaticBoolDefault{value: false},
				Description: "If true, the field cannot be edited.",
			},
			"required": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     fieldStaticBoolDefault{value: false},
				Description: "If true, the field cannot be empty.",
			},
			// The Azure DevOps API accepts allowGroups on a write but never returns it
			// https://developercommunity.visualstudio.com/t/Custom-field-APIs-are-missing-attributes/11032086
			// so it is write-only: sent from the configuration, never stored in state.
			"allow_groups": schema.BoolAttribute{
				Optional:  true,
				WriteOnly: true,
				Description: "Allow setting field value to a group identity. Only applies to identity fields. " +
					"Write-only: the API does not return it, so it is not stored in state, and changing only this " +
					"value does not trigger an update.",
			},
			"name": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the field.",
				PlanModifiers: []planmodifier.String{
					fieldUseStateForUnknownString{},
				},
			},
			"description": schema.StringAttribute{
				Computed:    true,
				Description: "The description of the field.",
				PlanModifiers: []planmodifier.String{
					fieldUseStateForUnknownString{},
				},
			},
			"type": schema.StringAttribute{
				Computed:    true,
				Description: "The data type of the field, for example `string`, `integer` or `dateTime`.",
				PlanModifiers: []planmodifier.String{
					fieldUseStateForUnknownString{},
				},
			},
			"customization": schema.StringAttribute{
				Computed:    true,
				Description: "Indicates the type of customization on this work item. Possible values are `system`, `inherited`, or `custom`.",
				PlanModifiers: []planmodifier.String{
					fieldUseStateForUnknownString{},
				},
			},
			"is_locked": schema.BoolAttribute{
				Computed:    true,
				Description: "Indicates whether the field definition is locked for editing.",
			},
			"url": schema.StringAttribute{
				Computed:    true,
				Description: "The URL of the field resource.",
				PlanModifiers: []planmodifier.String{
					fieldUseStateForUnknownString{},
				},
			},
		},
	}
}

// ── Configure ──────────────────────────────────────────────────────────────────

func (r *fieldResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	r.client = c
}

// ── Create ─────────────────────────────────────────────────────────────────────

func (r *fieldResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_field Create: provider client not configured")
		return
	}

	var model fieldResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	processUUID, processUUIDParsed := validate.ParseUUIDAttributePtr(&resp.Diagnostics, path.Root("process_id"), model.ProcessID.ValueString())
	if !processUUIDParsed {
		return
	}

	processID := model.ProcessID.ValueString()
	witRefName := model.WorkItemTypeID.ValueString()
	referenceName := model.FieldID.ValueString()

	// allow_groups is write-only: it is null in the plan, so it is read from the configuration.
	var allowGroups types.Bool
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("allow_groups"), &allowGroups)...)
	if resp.Diagnostics.HasError() {
		return
	}

	fieldRequest := &workitemtrackingprocess.AddProcessWorkItemTypeFieldRequest{
		ReferenceName: &referenceName,
		ReadOnly:      converter.Bool(model.ReadOnly.ValueBool()),
		Required:      converter.Bool(model.Required.ValueBool()),
	}

	if !model.DefaultValue.IsNull() && !model.DefaultValue.IsUnknown() {
		fieldRequest.DefaultValue = model.DefaultValue.ValueString()
	}
	if !allowGroups.IsNull() && !allowGroups.IsUnknown() {
		fieldRequest.AllowGroups = converter.Bool(allowGroups.ValueBool())
	}

	args := workitemtrackingprocess.AddFieldToWorkItemTypeArgs{
		ProcessId:  processUUID,
		WitRefName: &witRefName,
		Field:      fieldRequest,
	}

	createdField, err := r.client.WorkItemTrackingProcessClient.AddFieldToWorkItemType(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("adding field %s to work item type %s: %s", referenceName, witRefName, err))
		return
	}
	if createdField == nil {
		resp.Diagnostics.AddError("Create error", "created field is nil")
		return
	}
	if createdField.ReferenceName == nil {
		resp.Diagnostics.AddError("Create error", "created field has no reference name")
		return
	}

	settled, err := r.settleField(ctx, createdField, workitemtrackingprocess.GetWorkItemTypeFieldArgs{
		ProcessId:    processUUID,
		WitRefName:   &witRefName,
		FieldRefName: createdField.ReferenceName,
		Expand:       &workitemtrackingprocess.ProcessWorkItemTypeFieldsExpandLevelValues.All,
	}, fieldWrite{readOnly: model.ReadOnly.ValueBool(), required: model.Required.ValueBool()})
	if err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("field %s was added to work item type %s but could not be read back: %s", referenceName, witRefName, err))
		return
	}

	model.ID = types.StringValue(fmt.Sprintf("%s/%s/%s", processID, witRefName, *createdField.ReferenceName))
	r.flattenField(&model, settled)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Read ───────────────────────────────────────────────────────────────────────

func (r *fieldResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_field Read: provider client not configured")
		return
	}

	var model fieldResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	processUUID, processUUIDParsed := validate.ParseUUIDAttributePtr(&resp.Diagnostics, path.Root("process_id"), model.ProcessID.ValueString())
	if !processUUIDParsed {
		return
	}

	witRefName := model.WorkItemTypeID.ValueString()
	fieldRefName := model.FieldID.ValueString()

	args := workitemtrackingprocess.GetWorkItemTypeFieldArgs{
		ProcessId:    processUUID,
		WitRefName:   &witRefName,
		FieldRefName: &fieldRefName,
		Expand:       &workitemtrackingprocess.ProcessWorkItemTypeFieldsExpandLevelValues.All,
	}

	field, err := r.client.WorkItemTrackingProcessClient.GetWorkItemTypeField(ctx, args)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading field %s: %s", fieldRefName, err))
		return
	}
	if field == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	r.flattenField(&model, field)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Update ─────────────────────────────────────────────────────────────────────

func (r *fieldResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_field Update: provider client not configured")
		return
	}

	var plan, state fieldResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	processUUID, processUUIDParsed := validate.ParseUUIDAttributePtr(&resp.Diagnostics, path.Root("process_id"), plan.ProcessID.ValueString())
	if !processUUIDParsed {
		return
	}

	witRefName := plan.WorkItemTypeID.ValueString()
	fieldRefName := plan.FieldID.ValueString()

	var allowGroups types.Bool
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("allow_groups"), &allowGroups)...)
	if resp.Diagnostics.HasError() {
		return
	}

	fieldUpdate := &workitemtrackingprocess.UpdateProcessWorkItemTypeFieldRequest{
		ReadOnly: converter.Bool(plan.ReadOnly.ValueBool()),
		Required: converter.Bool(plan.Required.ValueBool()),
	}

	if !plan.DefaultValue.IsNull() && !plan.DefaultValue.IsUnknown() {
		fieldUpdate.DefaultValue = plan.DefaultValue.ValueString()
	}
	if !allowGroups.IsNull() && !allowGroups.IsUnknown() {
		fieldUpdate.AllowGroups = converter.Bool(allowGroups.ValueBool())
	}

	args := workitemtrackingprocess.UpdateWorkItemTypeFieldArgs{
		ProcessId:    processUUID,
		WitRefName:   &witRefName,
		FieldRefName: &fieldRefName,
		Field:        fieldUpdate,
	}

	updatedField, err := r.client.WorkItemTrackingProcessClient.UpdateWorkItemTypeField(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Update error", fmt.Sprintf("updating field %s: %s", fieldRefName, err))
		return
	}

	settled, err := r.settleField(ctx, updatedField, workitemtrackingprocess.GetWorkItemTypeFieldArgs{
		ProcessId:    processUUID,
		WitRefName:   &witRefName,
		FieldRefName: &fieldRefName,
		Expand:       &workitemtrackingprocess.ProcessWorkItemTypeFieldsExpandLevelValues.All,
	}, fieldWrite{readOnly: plan.ReadOnly.ValueBool(), required: plan.Required.ValueBool()})
	if err != nil {
		resp.Diagnostics.AddError("Update error", fmt.Sprintf("field %s was updated but could not be read back: %s", fieldRefName, err))
		return
	}

	plan.ID = state.ID
	r.flattenField(&plan, settled)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// ── Delete ─────────────────────────────────────────────────────────────────────

func (r *fieldResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_field Delete: provider client not configured")
		return
	}

	var model fieldResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	processUUID, processUUIDParsed := validate.ParseUUIDAttributePtr(&resp.Diagnostics, path.Root("process_id"), model.ProcessID.ValueString())
	if !processUUIDParsed {
		return
	}

	witRefName := model.WorkItemTypeID.ValueString()
	fieldRefName := model.FieldID.ValueString()

	args := workitemtrackingprocess.RemoveWorkItemTypeFieldArgs{
		ProcessId:    processUUID,
		WitRefName:   &witRefName,
		FieldRefName: &fieldRefName,
	}

	err := r.client.WorkItemTrackingProcessClient.RemoveWorkItemTypeField(ctx, args)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("removing field %s: %s", fieldRefName, err))
	}
}

// ── ImportState ────────────────────────────────────────────────────────────────

// ImportState imports an existing field by "process_id/work_item_type_id/field_id".
func (r *fieldResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.SplitN(req.ID, "/", 3)
	if len(parts) != 3 {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected process_id/work_item_type_id/field_id, got %q", req.ID))
		return
	}
	if _, parsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("process_id"), parts[0]); !parsed {
		return
	}

	var model fieldResourceModel
	model.ID = types.StringValue(req.ID)
	model.ProcessID = types.StringValue(parts[0])
	model.WorkItemTypeID = types.StringValue(parts[1])
	model.FieldID = types.StringValue(parts[2])

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Helpers ────────────────────────────────────────────────────────────────────

func (r *fieldResource) flattenField(model *fieldResourceModel, field *workitemtrackingprocess.ProcessWorkItemTypeField) {
	if field == nil {
		return
	}
	if field.ReferenceName != nil {
		model.FieldID = types.StringValue(*field.ReferenceName)
	}
	if field.DefaultValue != nil {
		model.DefaultValue = types.StringValue(fmt.Sprintf("%v", field.DefaultValue))
	}
	if field.ReadOnly != nil {
		model.ReadOnly = types.BoolValue(*field.ReadOnly)
	} else {
		model.ReadOnly = types.BoolValue(false)
	}
	if field.Required != nil {
		model.Required = types.BoolValue(*field.Required)
	} else {
		model.Required = types.BoolValue(false)
	}
	if field.Customization != nil {
		model.Customization = types.StringValue(string(*field.Customization))
	}
	if field.IsLocked != nil {
		model.IsLocked = types.BoolValue(*field.IsLocked)
	}
	if field.Url != nil {
		model.URL = types.StringValue(*field.Url)
	}
	model.Name = optionalString(field.Name)
	model.Description = optionalString(field.Description)
	model.Type = types.StringNull()
	if field.Type != nil {
		model.Type = types.StringValue(string(*field.Type))
	}
	// allow_groups is write-only: never stored in state.
	model.AllowGroups = types.BoolNull()
}
