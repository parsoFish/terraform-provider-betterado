package workitemtrackingprocess

// data_fields_framework.go — terraform-plugin-framework implementation of the
// betterado_workitemtrackingprocess_fields data source: every field of a work item type in a
// process, system fields included.

import (
	"context"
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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ datasource.DataSource              = &workItemTypeFieldsDataSource{}
	_ datasource.DataSourceWithConfigure = &workItemTypeFieldsDataSource{}
)

type workItemTypeFieldsDataSource struct {
	client *client.AggregatedClient
}

// NewFieldsDataSource returns the work item type fields data source.
func NewFieldsDataSource() datasource.DataSource {
	return &workItemTypeFieldsDataSource{}
}

type workItemTypeFieldsDataSourceModel struct {
	ID             types.String `tfsdk:"id"`
	ProcessID      types.String `tfsdk:"process_id"`
	WorkItemTypeID types.String `tfsdk:"work_item_type_id"`
	Fields         types.List   `tfsdk:"fields"`
}

var workItemTypeFieldsElemAttrTypes = map[string]attr.Type{
	"reference_name": types.StringType,
	"name":           types.StringType,
	"type":           types.StringType,
	"description":    types.StringType,
	"customization":  types.StringType,
	"is_locked":      types.BoolType,
	"read_only":      types.BoolType,
	"required":       types.BoolType,
	"allow_groups":   types.BoolType,
	"default_value":  types.StringType,
	"allowed_values": types.ListType{ElemType: types.StringType},
	"url":            types.StringType,
}

func (d *workItemTypeFieldsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtrackingprocess_fields"
}

func (d *workItemTypeFieldsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the fields of a work item type in a process, the system fields included.",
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
				Description: "The reference name of the work item type, for example `Microsoft.VSTS.WorkItemTypes.Bug`.",
				Validators:  []validator.String{processNonWhiteSpaceValidator},
			},
			"fields": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The fields of the work item type, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"reference_name": schema.StringAttribute{Computed: true, Description: "Reference name of the field, for example `System.Title`."},
						"name":           schema.StringAttribute{Computed: true, Description: "Display name of the field."},
						"type":           schema.StringAttribute{Computed: true, Description: "Type of the field."},
						"description":    schema.StringAttribute{Computed: true, Description: "Description of the field."},
						"customization":  schema.StringAttribute{Computed: true, Description: "Whether the field is a `system`, `inherited` or `custom` field of the work item type."},
						"is_locked":      schema.BoolAttribute{Computed: true, Description: "Whether the field definition is locked for editing."},
						"read_only":      schema.BoolAttribute{Computed: true, Description: "Whether the field cannot be edited."},
						"required":       schema.BoolAttribute{Computed: true, Description: "Whether the field cannot be empty."},
						"allow_groups":   schema.BoolAttribute{Computed: true, Description: "Whether a group identity may be set as the value of an identity field."},
						"default_value":  schema.StringAttribute{Computed: true, Description: "The default value of the field, rendered as a string."},
						"allowed_values": schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The allowed values of the field, each rendered as a string."},
						"url":            schema.StringAttribute{Computed: true, Description: "URL of the field."},
					},
				},
			},
		},
	}
}

func (d *workItemTypeFieldsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureDataSourceClient(req, resp)
}

func (d *workItemTypeFieldsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_fields data source Read: provider client not configured")
		return
	}

	var model workItemTypeFieldsDataSourceModel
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

	fields, err := d.client.WorkItemTrackingProcessClient.GetAllWorkItemTypeFields(ctx, workitemtrackingprocess.GetAllWorkItemTypeFieldsArgs{
		ProcessId:  &processID,
		WitRefName: &witRefName,
	})
	if err != nil {
		if witNotFound(err) || utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Not found", fmt.Sprintf("work item type %s not found in process %s", witRefName, processID))
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading the fields of work item type %s in process %s: %s", witRefName, processID, err))
		return
	}

	list, diags := flattenWorkItemTypeFields(fields)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(processID.String() + "/" + witRefName)
	model.Fields = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func flattenWorkItemTypeFields(fields *[]workitemtrackingprocess.ProcessWorkItemTypeField) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	elems := []attr.Value{}
	if fields != nil {
		for _, f := range *fields {
			fieldType := types.StringNull()
			if f.Type != nil {
				fieldType = types.StringValue(string(*f.Type))
			}
			customization := types.StringNull()
			if f.Customization != nil {
				customization = types.StringValue(string(*f.Customization))
			}
			defaultValue := types.StringNull()
			if f.DefaultValue != nil {
				defaultValue = types.StringValue(fmt.Sprintf("%v", f.DefaultValue))
			}
			allowed := []attr.Value{}
			if f.AllowedValues != nil {
				for _, v := range *f.AllowedValues {
					allowed = append(allowed, types.StringValue(fmt.Sprintf("%v", v)))
				}
			}
			allowedList, d := types.ListValue(types.StringType, allowed)
			diags.Append(d...)

			obj, d := types.ObjectValue(workItemTypeFieldsElemAttrTypes, map[string]attr.Value{
				"reference_name": optionalString(f.ReferenceName),
				"name":           optionalString(f.Name),
				"type":           fieldType,
				"description":    optionalString(f.Description),
				"customization":  customization,
				"is_locked":      optionalBool(f.IsLocked),
				"read_only":      optionalBool(f.ReadOnly),
				"required":       optionalBool(f.Required),
				"allow_groups":   optionalBool(f.AllowGroups),
				"default_value":  defaultValue,
				"allowed_values": allowedList,
				"url":            optionalString(f.Url),
			})
			diags.Append(d...)
			elems = append(elems, obj)
		}
	}
	list, d := types.ListValue(types.ObjectType{AttrTypes: workItemTypeFieldsElemAttrTypes}, elems)
	diags.Append(d...)
	return list, diags
}
