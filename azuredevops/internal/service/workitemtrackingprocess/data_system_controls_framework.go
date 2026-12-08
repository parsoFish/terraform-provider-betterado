package workitemtrackingprocess

// data_system_controls_framework.go — terraform-plugin-framework implementation of the
// betterado_workitemtrackingprocess_system_controls data source (the edited system
// controls of a work item type; controls left at their default are not listed).

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ datasource.DataSource              = &systemControlsDataSource{}
	_ datasource.DataSourceWithConfigure = &systemControlsDataSource{}
)

type systemControlsDataSource struct {
	client *client.AggregatedClient
}

// NewSystemControlsDataSource returns the work item type system controls data source.
func NewSystemControlsDataSource() datasource.DataSource {
	return &systemControlsDataSource{}
}

type systemControlsDataSourceModel struct {
	ID             types.String `tfsdk:"id"`
	ProcessID      types.String `tfsdk:"process_id"`
	WorkItemTypeID types.String `tfsdk:"work_item_type_id"`
	Controls       types.List   `tfsdk:"controls"`
}

var (
	systemControlsDSContributionAttrTypes = map[string]attr.Type{
		"contribution_id":           types.StringType,
		"height":                    types.Int64Type,
		"inputs":                    types.MapType{ElemType: types.StringType},
		"show_on_deleted_work_item": types.BoolType,
	}
	systemControlsDSAttrTypes = map[string]attr.Type{
		"id":              types.StringType,
		"control_type":    types.StringType,
		"label":           types.StringType,
		"visible":         types.BoolType,
		"read_only":       types.BoolType,
		"order":           types.Int64Type,
		"height":          types.Int64Type,
		"metadata":        types.StringType,
		"watermark":       types.StringType,
		"inherited":       types.BoolType,
		"overridden":      types.BoolType,
		"is_contribution": types.BoolType,
		"contribution":    types.ListType{ElemType: types.ObjectType{AttrTypes: systemControlsDSContributionAttrTypes}},
	}
)

func (d *systemControlsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtrackingprocess_system_controls"
}

func (d *systemControlsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the edited system controls of a work item type in a process. " +
			"Only controls that were customised are returned; a system control left at its default is not listed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source, `<process_id>/<work_item_type_id>`.",
			},
			"process_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the process.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"work_item_type_id": schema.StringAttribute{
				Required:    true,
				Description: "The reference name of the work item type, for example `Custom.MyType`.",
				Validators:  []validator.String{processNonWhiteSpaceValidator},
			},
			"controls": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The edited system controls of the work item type.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":              systemControlsDSString("The ID of the system control, for example `System.AreaPath`."),
						"control_type":    systemControlsDSString("Type of the control."),
						"label":           systemControlsDSString("Label of the control."),
						"visible":         systemControlsDSBool("Whether the control is visible."),
						"read_only":       systemControlsDSBool("Whether the control is read-only."),
						"order":           schema.Int64Attribute{Computed: true, Description: "Order in which the control appears in its group."},
						"height":          schema.Int64Attribute{Computed: true, Description: "Height of the control, for html controls."},
						"metadata":        systemControlsDSString("Inner text of the control."),
						"watermark":       systemControlsDSString("Watermark text of the textbox."),
						"inherited":       systemControlsDSBool("Whether the control is inherited from a parent layout."),
						"overridden":      systemControlsDSBool("Whether the control is overridden by a child layout."),
						"is_contribution": systemControlsDSBool("Whether the control is a contribution."),
						"contribution": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The contribution of the control, empty for a control that is not one.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"contribution_id":           systemControlsDSString("The ID of the contribution."),
									"height":                    schema.Int64Attribute{Computed: true, Description: "Height of the contribution."},
									"inputs":                    schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "Inputs of the contribution; a value that is not a string is its JSON text."},
									"show_on_deleted_work_item": systemControlsDSBool("Whether the contribution shows on deleted work items."),
								},
							},
						},
					},
				},
			},
		},
	}
}

func systemControlsDSString(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: description}
}

func systemControlsDSBool(description string) schema.BoolAttribute {
	return schema.BoolAttribute{Computed: true, Description: description}
}

func (d *systemControlsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureDataSourceClient(req, resp)
}

func (d *systemControlsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_system_controls data source Read: provider client not configured")
		return
	}

	var model systemControlsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	processID, err := parseDataSourceUUID("process_id", model.ProcessID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid process id", err.Error())
		return
	}
	witRefName := model.WorkItemTypeID.ValueString()

	controls, err := d.client.WorkItemTrackingProcessClient.GetSystemControls(ctx, workitemtrackingprocess.GetSystemControlsArgs{
		ProcessId:  &processID,
		WitRefName: &witRefName,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Not found", fmt.Sprintf("work item type %s not found in process %s", witRefName, processID))
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading system controls of work item type %s in process %s: %s", witRefName, processID, err))
		return
	}

	list, diags := flattenSystemControlsForDataSource(controls)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(processID.String() + "/" + witRefName)
	model.Controls = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func systemControlsDSOptionalInt64(i *int) types.Int64 {
	if i == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*i))
}

func flattenSystemControlsForDataSource(controls *[]workitemtrackingprocess.Control) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	controlType := types.ObjectType{AttrTypes: systemControlsDSAttrTypes}
	objs := []attr.Value{}
	if controls != nil {
		for _, c := range *controls {
			contribution, d := flattenSystemControlContributionForDataSource(c.Contribution)
			diags.Append(d...)
			obj, d := types.ObjectValue(systemControlsDSAttrTypes, map[string]attr.Value{
				"id":              optionalString(c.Id),
				"control_type":    optionalString(c.ControlType),
				"label":           optionalString(c.Label),
				"visible":         optionalBool(c.Visible),
				"read_only":       optionalBool(c.ReadOnly),
				"order":           systemControlsDSOptionalInt64(c.Order),
				"height":          systemControlsDSOptionalInt64(c.Height),
				"metadata":        optionalString(c.Metadata),
				"watermark":       optionalString(c.Watermark),
				"inherited":       optionalBool(c.Inherited),
				"overridden":      optionalBool(c.Overridden),
				"is_contribution": optionalBool(c.IsContribution),
				"contribution":    contribution,
			})
			diags.Append(d...)
			objs = append(objs, obj)
		}
	}
	list, d := types.ListValue(controlType, objs)
	diags.Append(d...)
	return list, diags
}

func flattenSystemControlContributionForDataSource(c *workitemtrackingprocess.WitContribution) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	objType := types.ObjectType{AttrTypes: systemControlsDSContributionAttrTypes}
	if c == nil {
		list, d := types.ListValue(objType, []attr.Value{})
		return list, d
	}

	inputs := map[string]attr.Value{}
	if c.Inputs != nil {
		for k, v := range *c.Inputs {
			if s, ok := v.(string); ok {
				inputs[k] = types.StringValue(s)
				continue
			}
			text, err := json.Marshal(v)
			if err != nil {
				diags.AddError("Read error", fmt.Sprintf("encoding input %q of contribution %s: %s", k, converter.ToString(c.ContributionId, ""), err))
				continue
			}
			inputs[k] = types.StringValue(string(text))
		}
	}
	inputsMap, d := types.MapValue(types.StringType, inputs)
	diags.Append(d...)

	obj, d := types.ObjectValue(systemControlsDSContributionAttrTypes, map[string]attr.Value{
		"contribution_id":           optionalString(c.ContributionId),
		"height":                    systemControlsDSOptionalInt64(c.Height),
		"inputs":                    inputsMap,
		"show_on_deleted_work_item": optionalBool(c.ShowOnDeletedWorkItem),
	})
	diags.Append(d...)
	list, d := types.ListValue(objType, []attr.Value{obj})
	diags.Append(d...)
	return list, diags
}
