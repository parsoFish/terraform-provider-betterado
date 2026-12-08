package workitemtrackingprocess

// data_process_fields_framework.go — terraform-plugin-framework implementation
// of the betterado_workitemtrackingprocess_process_fields data source (the whole
// field catalogue of a process).

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/witprocessfield"
)

var (
	_ datasource.DataSource              = &processFieldsDataSource{}
	_ datasource.DataSourceWithConfigure = &processFieldsDataSource{}
)

type processFieldsDataSource struct {
	client *client.AggregatedClient
}

// NewProcessFieldsDataSource returns the process fields data source.
func NewProcessFieldsDataSource() datasource.DataSource {
	return &processFieldsDataSource{}
}

type processFieldsDataSourceModel struct {
	ID        types.String `tfsdk:"id"`
	ProcessID types.String `tfsdk:"process_id"`
	Fields    types.List   `tfsdk:"fields"`
}

var processFieldsAttrTypes = map[string]attr.Type{
	"reference_name": types.StringType,
	"name":           types.StringType,
	"type":           types.StringType,
	"description":    types.StringType,
	"is_identity":    types.BoolType,
	"is_locked":      types.BoolType,
	"url":            types.StringType,
}

func (d *processFieldsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtrackingprocess_process_fields"
}

func (d *processFieldsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists every field of a process's field catalogue (system and custom), for looking up reference names before adding a field to a work item type.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source, the process ID.",
			},
			"process_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the process.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"fields": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The fields of the process.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"reference_name": schema.StringAttribute{
							Computed:    true,
							Description: "The reference name of the field, for example `System.Title`.",
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "Display name of the field.",
						},
						"type": schema.StringAttribute{
							Computed:    true,
							Description: "Type of the field (string, integer, dateTime, plainText, html, treePath, history, double, guid, boolean, identity, picklistString, picklistInteger, picklistDouble).",
						},
						"description": schema.StringAttribute{
							Computed:    true,
							Description: "Description of the field.",
						},
						"is_identity": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the field holds an identity.",
						},
						"is_locked": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the field is locked (cannot be changed).",
						},
						"url": schema.StringAttribute{
							Computed:    true,
							Description: "URL of the field.",
						},
					},
				},
			},
		},
	}
}

func (d *processFieldsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureDataSourceClient(req, resp)
}

func (d *processFieldsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.WitProcessFieldClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_process_fields data source Read: provider client not configured")
		return
	}

	var model processFieldsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	processID, err := parseDataSourceUUID("process_id", model.ProcessID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid process id", err.Error())
		return
	}

	fields, err := d.client.WitProcessFieldClient.ListProcessFields(ctx, &witprocessfield.ListProcessFieldsArgs{ProcessId: &processID})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Not found", fmt.Sprintf("process %s not found", processID))
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("listing fields of process %s: %s", processID, err))
		return
	}

	objs := []attr.Value{}
	if fields != nil {
		for _, f := range *fields {
			fieldType := types.StringNull()
			if f.Type != nil {
				fieldType = types.StringValue(string(*f.Type))
			}
			obj, diags := types.ObjectValue(processFieldsAttrTypes, map[string]attr.Value{
				"reference_name": optionalString(f.Id),
				"name":           optionalString(f.Name),
				"type":           fieldType,
				"description":    optionalString(f.Description),
				"is_identity":    optionalBool(f.IsIdentity),
				"is_locked":      optionalBool(f.IsLocked),
				"url":            optionalString(f.Url),
			})
			resp.Diagnostics.Append(diags...)
			objs = append(objs, obj)
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: processFieldsAttrTypes}, objs)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(processID.String())
	model.Fields = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
