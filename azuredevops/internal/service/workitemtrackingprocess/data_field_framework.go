package workitemtrackingprocess

// data_field_framework.go — terraform-plugin-framework implementation of the
// betterado_workitemtrackingprocess_field data source (one field as assigned to
// a work item type of a process).

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ datasource.DataSource              = &fieldDataSource{}
	_ datasource.DataSourceWithConfigure = &fieldDataSource{}
)

type fieldDataSource struct {
	client *client.AggregatedClient
}

// NewFieldDataSource returns the data source for a field assigned to a work item type.
func NewFieldDataSource() datasource.DataSource {
	return &fieldDataSource{}
}

type fieldDataSourceModel struct {
	ID             types.String `tfsdk:"id"`
	ProcessID      types.String `tfsdk:"process_id"`
	WorkItemTypeID types.String `tfsdk:"work_item_type_id"`
	FieldID        types.String `tfsdk:"field_id"`
	Name           types.String `tfsdk:"name"`
	Description    types.String `tfsdk:"description"`
	Type           types.String `tfsdk:"type"`
	DefaultValue   types.String `tfsdk:"default_value"`
	ReadOnly       types.Bool   `tfsdk:"read_only"`
	Required       types.Bool   `tfsdk:"required"`
	AllowedValues  types.Set    `tfsdk:"allowed_values"`
	Customization  types.String `tfsdk:"customization"`
	IsLocked       types.Bool   `tfsdk:"is_locked"`
	URL            types.String `tfsdk:"url"`
}

func (d *fieldDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtrackingprocess_field"
}

func (d *fieldDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads one field as assigned to a work item type of a process, including the " +
			"per-work-item-type settings (required, read-only, default value and allowed values).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source, `<process_id>/<work_item_type_id>/<field_id>`.",
			},
			"process_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the process.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"work_item_type_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID (reference name) of the work item type.",
				Validators:  []validator.String{processNonWhiteSpaceValidator},
			},
			"field_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID (reference name) of the field, for example `System.Title`.",
				Validators:  []validator.String{processNonWhiteSpaceValidator},
			},
			"name": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the field.",
			},
			"description": schema.StringAttribute{
				Computed:    true,
				Description: "The description of the field.",
			},
			"type": schema.StringAttribute{
				Computed:    true,
				Description: "The data type of the field, for example `string`, `integer` or `dateTime`.",
			},
			"default_value": schema.StringAttribute{
				Computed:    true,
				Description: "The default value of the field on this work item type.",
			},
			"read_only": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the field cannot be edited on this work item type.",
			},
			"required": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the field cannot be empty on this work item type.",
			},
			"allowed_values": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The values this work item type allows for the field; empty when it is unrestricted.",
			},
			"customization": schema.StringAttribute{
				Computed:    true,
				Description: "The type of customization on the field: `system`, `inherited` or `custom`.",
			},
			"is_locked": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the field definition is locked for editing.",
			},
			"url": schema.StringAttribute{
				Computed:    true,
				Description: "The URL of the field resource.",
			},
		},
	}
}

func (d *fieldDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureDataSourceClient(req, resp)
}

func (d *fieldDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.WorkItemTrackingProcessClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_field data source Read: provider client not configured")
		return
	}

	var model fieldDataSourceModel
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
	fieldRefName := model.FieldID.ValueString()

	field, err := d.client.WorkItemTrackingProcessClient.GetWorkItemTypeField(ctx, workitemtrackingprocess.GetWorkItemTypeFieldArgs{
		ProcessId:    &processID,
		WitRefName:   &witRefName,
		FieldRefName: &fieldRefName,
		Expand:       &workitemtrackingprocess.ProcessWorkItemTypeFieldsExpandLevelValues.All,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Not found", fmt.Sprintf("field %s is not assigned to work item type %s of process %s", fieldRefName, witRefName, processID))
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading field %s of work item type %s: %s", fieldRefName, witRefName, err))
		return
	}
	if field == nil {
		resp.Diagnostics.AddError("Not found", fmt.Sprintf("field %s is not assigned to work item type %s of process %s", fieldRefName, witRefName, processID))
		return
	}

	// The three identifiers stay as configured: the match is case-insensitive
	// and a data source must not change a value it was given.
	model.ID = types.StringValue(processID.String() + "/" + witRefName + "/" + fieldRefName)
	model.Name = optionalString(field.Name)
	model.Description = optionalString(field.Description)
	model.Type = types.StringNull()
	if field.Type != nil {
		model.Type = types.StringValue(string(*field.Type))
	}
	model.DefaultValue = types.StringNull()
	if field.DefaultValue != nil {
		model.DefaultValue = types.StringValue(fieldAllowedValueString(field.DefaultValue))
	}
	// The service omits false booleans.
	model.ReadOnly = types.BoolValue(field.ReadOnly != nil && *field.ReadOnly)
	model.Required = types.BoolValue(field.Required != nil && *field.Required)
	allowed, diags := fieldAllowedValuesSet(field)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.AllowedValues = allowed
	model.Customization = types.StringNull()
	if field.Customization != nil {
		model.Customization = types.StringValue(string(*field.Customization))
	}
	model.IsLocked = types.BoolValue(field.IsLocked != nil && *field.IsLocked)
	model.URL = optionalString(field.Url)

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
