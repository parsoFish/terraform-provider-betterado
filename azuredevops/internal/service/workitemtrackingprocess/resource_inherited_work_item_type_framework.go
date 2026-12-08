package workitemtrackingprocess

// resource_inherited_work_item_type_framework.go — terraform-plugin-framework implementation of
// betterado_workitemtrackingprocess_inherited_workitemtype: the customization (colour,
// description, icon, enabled flag) of a system or inherited work item type of a derived process.
//
// The service refuses to write to a system type of a derived process (VS402805 "Cannot find work
// item type"). A system type is customized by creating, in the process, an inherited type of the
// same name that inherits from it; the inherited type has a process-specific reference name and,
// once deleted, the system type is back as it was. Create does exactly that, carrying over every
// value the configuration leaves unset, and Delete removes the inherited type again. A type that
// is already an inherited type is patched, and Delete puts the recorded values back.
// State is built from the write's own response, never from a read issued straight after it.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ resource.Resource                = &inheritedWorkItemTypeResource{}
	_ resource.ResourceWithConfigure   = &inheritedWorkItemTypeResource{}
	_ resource.ResourceWithImportState = &inheritedWorkItemTypeResource{}
)

// inheritedWitPrivateKey is the private state key holding what Delete needs to undo Create.
const inheritedWitPrivateKey = "customization"

type inheritedWorkItemTypeResource struct {
	client *client.AggregatedClient
}

// NewInheritedWorkItemTypeResource returns the inherited work item type resource.
func NewInheritedWorkItemTypeResource() resource.Resource {
	return &inheritedWorkItemTypeResource{}
}

type inheritedWorkItemTypeModel struct {
	ID            types.String `tfsdk:"id"`
	ProcessID     types.String `tfsdk:"process_id"`
	ReferenceName types.String `tfsdk:"reference_name"`
	Name          types.String `tfsdk:"name"`
	Color         types.String `tfsdk:"color"`
	Description   types.String `tfsdk:"description"`
	Icon          types.String `tfsdk:"icon"`
	IsEnabled     types.Bool   `tfsdk:"is_enabled"`
	Customization types.String `tfsdk:"customization"`
	URL           types.String `tfsdk:"url"`
}

// inheritedWitPrivate is what Delete needs to undo Create: whether Create adopted a system type
// (Delete then removes the inherited type), or customized an inherited type (Delete then patches
// the recorded values back).
type inheritedWitPrivate struct {
	Adopted  bool                 `json:"adopted"`
	Original inheritedWitOriginal `json:"original"`
}

type inheritedWitOriginal struct {
	Color       string `json:"color"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
	IsDisabled  bool   `json:"isDisabled"`
}

func (r *inheritedWorkItemTypeResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtrackingprocess_inherited_workitemtype"
}

func (r *inheritedWorkItemTypeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Customizes a system or inherited work item type of a derived process: its colour, description, icon " +
			"and whether it is enabled. A type that is already inherited is adopted on create (its current customization is " +
			"recorded) and destroying the resource puts the recorded values back; a system type is customized by creating an " +
			"inherited type of the same name, which destroying the resource removes again. An imported resource has no " +
			"record, so destroying it leaves the type as it is. Use " +
			"`betterado_workitemtrackingprocess_workitemtype` for custom work item types.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				Description: "The reference name of the customized work item type in the process. For a customized system type " +
					"it is process-specific (it differs from `reference_name`): use it as the `work_item_type_id` of the state, " +
					"page, group and control resources.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"process_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the derived process the work item type belongs to.",
				Validators:    []validator.String{validate.UUIDStringCanonical()},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"reference_name": schema.StringAttribute{
				Required:      true,
				Description:   "The reference name of the system work item type to customize, for example `Microsoft.VSTS.WorkItemTypes.Epic`.",
				Validators:    []validator.String{processNonWhiteSpaceValidator},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Computed:      true,
				Description:   "Name of the work item type.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"color": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Color hexadecimal code to represent the work item type (e.g. #009ccc). Not changed when unset.",
				Validators:    []validator.String{witHexColorValidator{}},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"description": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Description of the work item type. Not changed when unset.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"icon": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Icon to represent the work item type, for example `icon_clipboard`. Not changed when unset.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"is_enabled": schema.BoolAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Whether the work item type is enabled; `false` disables it in the process. Not changed when unset.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"customization": schema.StringAttribute{
				Computed:    true,
				Description: "The customization type of the work item type: `inherited` once customized.",
			},
			"url": schema.StringAttribute{
				Computed:      true,
				Description:   "URL of the work item type.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *inheritedWorkItemTypeResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// get reads the work item type without expansions.
func (r *inheritedWorkItemTypeResource) get(ctx context.Context, processID, referenceName string) (*workitemtrackingprocess.ProcessWorkItemType, error) {
	processUUID, uuidErr := validate.ParseUUIDPtr("process_id", processID)
	if uuidErr != nil {
		return nil, uuidErr
	}
	expand := workitemtrackingprocess.GetWorkItemTypeExpandValues.None
	wit, err := r.client.WorkItemTrackingProcessClient.GetProcessWorkItemType(ctx, workitemtrackingprocess.GetProcessWorkItemTypeArgs{
		ProcessId:  processUUID,
		WitRefName: &referenceName,
		Expand:     &expand,
	})
	if err != nil {
		return nil, err
	}
	if wit == nil {
		return nil, fmt.Errorf("empty response for work item type %s", referenceName)
	}
	return wit, nil
}

func (r *inheritedWorkItemTypeResource) adopt(ctx context.Context, processID string, system *workitemtrackingprocess.ProcessWorkItemType, model inheritedWorkItemTypeModel) (*workitemtrackingprocess.ProcessWorkItemType, error) {
	processUUID, uuidErr := validate.ParseUUIDPtr("process_id", processID)
	if uuidErr != nil {
		return nil, uuidErr
	}
	if system.Name == nil || system.ReferenceName == nil {
		return nil, fmt.Errorf("work item type %s has no name", model.ReferenceName.ValueString())
	}
	original := inheritedWitOriginalOf(system)
	request := &workitemtrackingprocess.CreateProcessWorkItemTypeRequest{
		Name:         system.Name,
		InheritsFrom: system.ReferenceName,
		Color:        &original.Color,
		Description:  &original.Description,
		Icon:         &original.Icon,
		IsDisabled:   &original.IsDisabled,
	}
	if update := inheritedWitUpdateFromPlan(model, nil); update != nil {
		if update.Color != nil {
			request.Color = update.Color
		}
		if update.Description != nil {
			request.Description = update.Description
		}
		if update.Icon != nil {
			request.Icon = update.Icon
		}
		if update.IsDisabled != nil {
			request.IsDisabled = update.IsDisabled
		}
	}
	wit, err := r.client.WorkItemTrackingProcessClient.CreateProcessWorkItemType(ctx, workitemtrackingprocess.CreateProcessWorkItemTypeArgs{
		ProcessId:    processUUID,
		WorkItemType: request,
	})
	if err != nil {
		return nil, err
	}
	if wit == nil || wit.ReferenceName == nil {
		return nil, fmt.Errorf("the service returned no reference name for the inherited work item type")
	}
	return wit, nil
}

func (r *inheritedWorkItemTypeResource) patch(ctx context.Context, processID, referenceName string, update *workitemtrackingprocess.UpdateProcessWorkItemTypeRequest) (*workitemtrackingprocess.ProcessWorkItemType, error) {
	processUUID, uuidErr := validate.ParseUUIDPtr("process_id", processID)
	if uuidErr != nil {
		return nil, uuidErr
	}
	wit, err := r.client.WorkItemTrackingProcessClient.UpdateProcessWorkItemType(ctx, workitemtrackingprocess.UpdateProcessWorkItemTypeArgs{
		ProcessId:          processUUID,
		WitRefName:         &referenceName,
		WorkItemTypeUpdate: update,
	})
	if err != nil {
		return nil, err
	}
	if wit == nil {
		return nil, fmt.Errorf("empty response updating work item type %s", referenceName)
	}
	return wit, nil
}

func (r *inheritedWorkItemTypeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_inherited_workitemtype Create: provider client not configured")
		return
	}
	var model inheritedWorkItemTypeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, parsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("process_id"), model.ProcessID.ValueString()); !parsed {
		return
	}
	processID, referenceName := model.ProcessID.ValueString(), model.ReferenceName.ValueString()

	current, err := r.get(ctx, processID, referenceName)
	if err != nil {
		if witNotFound(err) {
			resp.Diagnostics.AddError("Create error", fmt.Sprintf("work item type %s not found in process %s", referenceName, processID))
			return
		}
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("reading work item type %s in process %s: %s", referenceName, processID, err))
		return
	}
	if current.Customization != nil && *current.Customization == workitemtrackingprocess.CustomizationTypeValues.Custom {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf(
			"work item type %s is a custom work item type; use betterado_workitemtrackingprocess_workitemtype to manage it", referenceName,
		))
		return
	}

	private := inheritedWitPrivate{Original: inheritedWitOriginalOf(current)}
	result := current
	switch {
	case current.Customization == nil || *current.Customization == workitemtrackingprocess.CustomizationTypeValues.System:
		private.Adopted = true
		result, err = r.adopt(ctx, processID, current, model)
		if err != nil {
			resp.Diagnostics.AddError("Create error", fmt.Sprintf("customizing system work item type %s: %s", referenceName, err))
			return
		}
	default:
		if update := inheritedWitUpdateFromPlan(model, nil); update != nil {
			result, err = r.patch(ctx, processID, witStrVal(current.ReferenceName), update)
			if err != nil {
				resp.Diagnostics.AddError("Create error", fmt.Sprintf("customizing work item type %s: %s", referenceName, err))
				return
			}
		}
	}

	recorded, err := json.Marshal(private)
	if err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("recording the customization of work item type %s: %s", referenceName, err))
		return
	}
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, inheritedWitPrivateKey, recorded)...)

	inheritedWitFlatten(&model, result)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *inheritedWorkItemTypeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_inherited_workitemtype Read: provider client not configured")
		return
	}
	var model inheritedWorkItemTypeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, parsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("process_id"), model.ProcessID.ValueString()); !parsed {
		return
	}

	wit, err := r.get(ctx, model.ProcessID.ValueString(), model.ID.ValueString())
	if err != nil {
		if witNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading work item type %s in process %s: %s",
			model.ID.ValueString(), model.ProcessID.ValueString(), err))
		return
	}

	inheritedWitFlatten(&model, wit)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *inheritedWorkItemTypeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_inherited_workitemtype Update: provider client not configured")
		return
	}
	var plan, prior inheritedWorkItemTypeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, parsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("process_id"), plan.ProcessID.ValueString()); !parsed {
		return
	}
	processID, referenceName := prior.ProcessID.ValueString(), prior.ID.ValueString()

	// Nothing the service can change differs: keep the state the plan and the prior state agree on.
	update := inheritedWitUpdateFromPlan(plan, &prior)
	if update == nil {
		plan.Customization = prior.Customization
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		return
	}

	updated, err := r.patch(ctx, processID, referenceName, update)
	if err != nil {
		resp.Diagnostics.AddError("Update error", fmt.Sprintf("updating work item type %s: %s", referenceName, err))
		return
	}
	inheritedWitFlatten(&plan, updated)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete undoes Create: it removes the inherited type Create made from a system type, which brings
// the system type back as it was, or patches the recorded values back onto a type that was already
// inherited. A resource that was imported has no record, so the type is left as it is and the
// diagnostic says so.
func (r *inheritedWorkItemTypeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_inherited_workitemtype Delete: provider client not configured")
		return
	}
	var model inheritedWorkItemTypeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	processUUID, processUUIDParsed := validate.ParseUUIDAttributePtr(&resp.Diagnostics, path.Root("process_id"), model.ProcessID.ValueString())
	if !processUUIDParsed {
		return
	}
	processID, referenceName := model.ProcessID.ValueString(), model.ID.ValueString()

	raw, diags := req.Private.GetKey(ctx, inheritedWitPrivateKey)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if len(raw) == 0 {
		resp.Diagnostics.AddWarning("Work item type left as it is", fmt.Sprintf(
			"work item type %s was imported, so what it was before customization is not known; "+
				"it keeps its current color, description, icon and enabled flag", referenceName,
		))
		return
	}
	var private inheritedWitPrivate
	if err := json.Unmarshal(raw, &private); err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("decoding the recorded customization of work item type %s: %s", referenceName, err))
		return
	}

	var err error
	if private.Adopted {
		err = r.client.WorkItemTrackingProcessClient.DeleteProcessWorkItemType(ctx, workitemtrackingprocess.DeleteProcessWorkItemTypeArgs{
			ProcessId:  processUUID,
			WitRefName: &referenceName,
		})
	} else {
		original := private.Original
		var restored *workitemtrackingprocess.ProcessWorkItemType
		restored, err = r.patch(ctx, processID, referenceName, &workitemtrackingprocess.UpdateProcessWorkItemTypeRequest{
			Color:       &original.Color,
			Description: &original.Description,
			Icon:        &original.Icon,
			IsDisabled:  &original.IsDisabled,
		})
		// The service's own answer to the write confirms the restore.
		if err == nil {
			if shown := inheritedWitOriginalOf(restored); !inheritedWitSameOriginal(original, shown) {
				resp.Diagnostics.AddError("Delete error", fmt.Sprintf(
					"restoring work item type %s: the recorded customization %+v could not be put back, the service shows %+v", referenceName, original, shown,
				))
			}
		}
	}
	if err != nil && !witNotFound(err) {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("restoring work item type %s: %s", referenceName, err))
	}
}

// inheritedWitSameOriginal reports whether two customizations hold the same values (a colour
// is the same in either case).
func inheritedWitSameOriginal(a, b inheritedWitOriginal) bool {
	return strings.EqualFold(a.Color, b.Color) && a.Description == b.Description && a.Icon == b.Icon && a.IsDisabled == b.IsDisabled
}

// ImportState imports by "process_id/reference_name", the reference name being the one of the customized
// type in the process (the resource's `id`).
func (r *inheritedWorkItemTypeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.SplitN(req.ID, "/", 2)
	if len(parts) != 2 || strings.TrimSpace(parts[1]) == "" {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected <process_id>/<reference_name>, got %q", req.ID))
		return
	}
	if _, err := uuid.Parse(parts[0]); err != nil {
		resp.Diagnostics.AddError("Invalid process_id", fmt.Sprintf("process_id must be a UUID: %s", err))
		return
	}
	// reference_name is derived by the Read that follows: the system type the imported one inherits from.
	model := inheritedWorkItemTypeModel{
		ProcessID: types.StringValue(parts[0]),
		ID:        types.StringValue(parts[1]),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── helpers ───────────────────────────────────────────────────────────────────

func inheritedWitOriginalOf(wit *workitemtrackingprocess.ProcessWorkItemType) inheritedWitOriginal {
	return inheritedWitOriginal{
		Color:       witColorToAPI(witStrVal(wit.Color)),
		Description: witStrVal(wit.Description),
		Icon:        witStrVal(wit.Icon),
		IsDisabled:  wit.IsDisabled != nil && *wit.IsDisabled,
	}
}

func inheritedWitKnown(v interface {
	IsNull() bool
	IsUnknown() bool
},
) bool {
	return !v.IsNull() && !v.IsUnknown()
}

// inheritedWitUpdateFromPlan builds the PATCH body from the planned values that are set and, when
// a prior state is given, differ from it. It returns nil when there is nothing to send.
func inheritedWitUpdateFromPlan(plan inheritedWorkItemTypeModel, prior *inheritedWorkItemTypeModel) *workitemtrackingprocess.UpdateProcessWorkItemTypeRequest {
	update := &workitemtrackingprocess.UpdateProcessWorkItemTypeRequest{}
	changed := false
	if inheritedWitKnown(plan.Color) && (prior == nil || !plan.Color.Equal(prior.Color)) {
		update.Color = converter.String(witColorToAPI(plan.Color.ValueString()))
		changed = true
	}
	if inheritedWitKnown(plan.Description) && (prior == nil || !plan.Description.Equal(prior.Description)) {
		update.Description = converter.String(plan.Description.ValueString())
		changed = true
	}
	if inheritedWitKnown(plan.Icon) && (prior == nil || !plan.Icon.Equal(prior.Icon)) {
		update.Icon = converter.String(plan.Icon.ValueString())
		changed = true
	}
	if inheritedWitKnown(plan.IsEnabled) && (prior == nil || !plan.IsEnabled.Equal(prior.IsEnabled)) {
		update.IsDisabled = converter.Bool(!plan.IsEnabled.ValueBool())
		changed = true
	}
	if !changed {
		return nil
	}
	return update
}

// inheritedWitFlatten writes the service's view of the type into the model. The service omits
// isDisabled for an enabled type and the description of an empty one.
func inheritedWitFlatten(model *inheritedWorkItemTypeModel, wit *workitemtrackingprocess.ProcessWorkItemType) {
	if wit.ReferenceName != nil {
		model.ID = types.StringValue(*wit.ReferenceName)
	}
	// reference_name is what the configuration names: the system type being customized. It is only
	// derived (from what the type inherits) when there is no configured value yet, as after an import.
	if !inheritedWitKnown(model.ReferenceName) {
		switch {
		case wit.Inherits != nil:
			model.ReferenceName = types.StringValue(*wit.Inherits)
		case wit.ReferenceName != nil:
			model.ReferenceName = types.StringValue(*wit.ReferenceName)
		}
	}
	if wit.Name != nil {
		model.Name = types.StringValue(*wit.Name)
	}
	if wit.Color != nil {
		// The service reports the colors of system types in upper case: a hex code that differs
		// from the one in the model only by case is the same color, and keeps the model's spelling.
		color := witColorToResource(*wit.Color)
		if !inheritedWitKnown(model.Color) || !strings.EqualFold(model.Color.ValueString(), color) {
			model.Color = types.StringValue(color)
		}
	}
	model.Description = types.StringValue(witStrVal(wit.Description))
	if wit.Icon != nil {
		model.Icon = types.StringValue(*wit.Icon)
	}
	model.IsEnabled = types.BoolValue(wit.IsDisabled == nil || !*wit.IsDisabled)
	model.Customization = witCustomization(wit.Customization)
	if wit.Url != nil {
		model.URL = types.StringValue(*wit.Url)
	}
	// A response that omits a property must not leave its attribute unknown after apply.
	for _, v := range []*types.String{&model.ID, &model.Name, &model.Color, &model.Icon, &model.URL, &model.Customization} {
		if v.IsUnknown() {
			*v = types.StringNull()
		}
	}
}
