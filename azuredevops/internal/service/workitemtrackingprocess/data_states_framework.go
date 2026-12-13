package workitemtrackingprocess

// data_states_framework.go — terraform-plugin-framework implementation of the
// betterado_workitemtrackingprocess_states data source (all states of a work
// item type, system states included).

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
	_ datasource.DataSource              = &statesDataSource{}
	_ datasource.DataSourceWithConfigure = &statesDataSource{}
)

type statesDataSource struct {
	client *client.AggregatedClient
}

// NewStatesDataSource returns the work item type states data source.
func NewStatesDataSource() datasource.DataSource {
	return &statesDataSource{}
}

type statesDataSourceModel struct {
	ID             types.String `tfsdk:"id"`
	ProcessID      types.String `tfsdk:"process_id"`
	WorkItemTypeID types.String `tfsdk:"work_item_type_id"`
	States         types.List   `tfsdk:"states"`
}

var stateDSAttrTypes = map[string]attr.Type{
	"id":                 types.StringType,
	"name":               types.StringType,
	"color":              types.StringType,
	"state_category":     types.StringType,
	"order":              types.Int64Type,
	"hidden":             types.BoolType,
	"customization_type": types.StringType,
	"url":                types.StringType,
}

func (d *statesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtrackingprocess_states"
}

func (d *statesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the states of a work item type in a process, including the system states.",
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
			"states": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The states of the work item type, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "The ID of the state.",
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "Name of the state.",
						},
						"color": schema.StringAttribute{
							Computed:    true,
							Description: "Color of the state as a hexadecimal code with a leading `#`.",
						},
						"state_category": schema.StringAttribute{
							Computed:    true,
							Description: "Category of the state (Proposed, InProgress, Resolved, Completed or Removed).",
						},
						"order": schema.Int64Attribute{
							Computed:    true,
							Description: "Order of the state within the work item type.",
						},
						"hidden": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the state is hidden.",
						},
						"customization_type": schema.StringAttribute{
							Computed:    true,
							Description: "Whether the state is a `system`, `inherited` or `custom` state.",
						},
						"url": schema.StringAttribute{
							Computed:    true,
							Description: "URL of the state.",
						},
					},
				},
			},
		},
	}
}

func (d *statesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureDataSourceClient(req, resp)
}

func (d *statesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_states data source Read: provider client not configured")
		return
	}

	var model statesDataSourceModel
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

	states, err := d.client.WorkItemTrackingProcessClient.GetStateDefinitions(ctx, workitemtrackingprocess.GetStateDefinitionsArgs{
		ProcessId:  &processID,
		WitRefName: &witRefName,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Not found", fmt.Sprintf("work item type %s not found in process %s", witRefName, processID))
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading states of work item type %s in process %s: %s", witRefName, processID, err))
		return
	}

	list, diags := flattenStatesForDataSource(states)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(processID.String() + "/" + witRefName)
	model.States = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func flattenStatesForDataSource(states *[]workitemtrackingprocess.WorkItemStateResultModel) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	objs := []attr.Value{}
	if states != nil {
		for _, s := range *states {
			id := types.StringNull()
			if s.Id != nil {
				id = types.StringValue(s.Id.String())
			}
			color := types.StringNull()
			if s.Color != nil {
				color = types.StringValue(stateColorFromAPI(*s.Color))
			}
			order := types.Int64Null()
			if s.Order != nil {
				order = types.Int64Value(int64(*s.Order))
			}
			customization := types.StringNull()
			if s.CustomizationType != nil {
				customization = types.StringValue(string(*s.CustomizationType))
			}
			// The API omits hidden for a visible state.
			hidden := types.BoolValue(s.Hidden != nil && *s.Hidden)

			obj, d := types.ObjectValue(stateDSAttrTypes, map[string]attr.Value{
				"id":                 id,
				"name":               optionalString(s.Name),
				"color":              color,
				"state_category":     optionalString(s.StateCategory),
				"order":              order,
				"hidden":             hidden,
				"customization_type": customization,
				"url":                optionalString(s.Url),
			})
			diags.Append(d...)
			objs = append(objs, obj)
		}
	}
	list, d := types.ListValue(types.ObjectType{AttrTypes: stateDSAttrTypes}, objs)
	diags.Append(d...)
	return list, diags
}
