package workitemtracking

// data_workitem_type_states_framework.go — terraform-plugin-framework
// implementation of the betterado_workitem_type_states data source (the state
// names, colours and categories of a work item type).

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*WorkItemTypeStatesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*WorkItemTypeStatesDataSource)(nil)
)

// WorkItemTypeStatesDataSource is the data source for betterado_workitem_type_states.
type WorkItemTypeStatesDataSource struct {
	client *client.AggregatedClient
}

// NewWorkItemTypeStatesDataSource returns the work item type states data source.
func NewWorkItemTypeStatesDataSource() datasource.DataSource {
	return &WorkItemTypeStatesDataSource{}
}

type workItemTypeStatesDSModel struct {
	ID           types.String `tfsdk:"id"`
	ProjectID    types.String `tfsdk:"project_id"`
	WorkItemType types.String `tfsdk:"work_item_type"`
	States       types.List   `tfsdk:"states"`
}

type workItemTypeStateDSItem struct {
	Name     types.String `tfsdk:"name"`
	Color    types.String `tfsdk:"color"`
	Category types.String `tfsdk:"category"`
}

var workItemTypeStateDSItemTypes = map[string]attr.Type{
	"name":     types.StringType,
	"color":    types.StringType,
	"category": types.StringType,
}

func (d *WorkItemTypeStatesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitem_type_states"
}

func (d *WorkItemTypeStatesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the states of a work item type in a project: name, colour and category of each.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source, `<project_id>/<work_item_type>` as configured.",
			},
			"project_id":     witTypeDSProjectAttribute(),
			"work_item_type": witTypeDSRequiredText("The name of the work item type, for example `Bug`."),
			"states": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The states of the work item type, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":     schema.StringAttribute{Computed: true, Description: "The name of the state."},
						"color":    schema.StringAttribute{Computed: true, Description: "The colour of the state as a hexadecimal code."},
						"category": schema.StringAttribute{Computed: true, Description: "The category of the state (Proposed, InProgress, Resolved, Completed or Removed)."},
					},
				},
			},
		},
	}
}

func (d *WorkItemTypeStatesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = witTypeDSConfigure(req, resp)
}

func (d *WorkItemTypeStatesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitem_type_states data source Read: provider client not configured")
		return
	}

	var model workItemTypeStatesDSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	witName := model.WorkItemType.ValueString()
	found, err := d.client.WorkItemTrackingClient.GetWorkItemTypeStates(ctx, workitemtracking.GetWorkItemTypeStatesArgs{
		Project: &project,
		Type:    &witName,
	})
	if err != nil {
		witTypeDSReadError(&resp.Diagnostics, "betterado_workitem_type_states", fmt.Sprintf("states of work item type %q in project %s", witName, project), err)
		return
	}
	// The service answers an unknown type with HTTP 200 and an empty list.
	if found == nil || len(*found) == 0 {
		resp.Diagnostics.AddError("Not found", fmt.Sprintf("betterado_workitem_type_states: the service returned no states for work item type %q in project %s; the type does not exist", witName, project))
		return
	}

	items := make([]workItemTypeStateDSItem, 0, len(*found))
	for _, s := range *found {
		items = append(items, workItemTypeStateDSItem{
			Name:     witTypeDSString(s.Name),
			Color:    witTypeDSString(s.Color),
			Category: witTypeDSString(s.Category),
		})
	}

	list, diags := witTypeDSObjectList(ctx, workItemTypeStateDSItemTypes, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(project + "/" + witName)
	model.States = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
