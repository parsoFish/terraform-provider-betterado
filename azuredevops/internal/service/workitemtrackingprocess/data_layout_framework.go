package workitemtrackingprocess

// data_layout_framework.go — terraform-plugin-framework implementation of the
// betterado_workitemtrackingprocess_layout data source: the complete form layout of a work item
// type (pages, sections, groups, controls, header controls and extensions), so the ids of
// system and inherited layout nodes can be looked up from a configuration.
//
// The layout is read as the layout expansion of the work item type, not from the dedicated
// .../layout route: that route refuses every system work item type with VS403115 ("locked"),
// which are exactly the types whose node ids a configuration needs.

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ datasource.DataSource              = &formLayoutDataSource{}
	_ datasource.DataSourceWithConfigure = &formLayoutDataSource{}
)

type formLayoutDataSource struct {
	client *client.AggregatedClient
}

// NewLayoutDataSource returns the work item type form layout data source.
func NewLayoutDataSource() datasource.DataSource {
	return &formLayoutDataSource{}
}

type formLayoutDataSourceModel struct {
	ID             types.String `tfsdk:"id"`
	ProcessID      types.String `tfsdk:"process_id"`
	WorkItemTypeID types.String `tfsdk:"work_item_type_id"`
	Pages          types.List   `tfsdk:"pages"`
	SystemControls types.List   `tfsdk:"system_controls"`
	Extensions     types.List   `tfsdk:"extensions"`
}

func (d *formLayoutDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtrackingprocess_layout"
}

func (d *formLayoutDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := witDataSourceAttributes([]witField{witPagesField, witSystemControlsField, witExtensionsField})
	attributes["id"] = schema.StringAttribute{
		Computed:    true,
		Description: "Identifier of the data source, `<process_id>/<work_item_type_id>`.",
	}
	attributes["process_id"] = schema.StringAttribute{
		Required:    true,
		Description: "The ID of the process.",
		Validators:  []validator.String{validate.UUIDStringCanonical()},
	}
	attributes["work_item_type_id"] = schema.StringAttribute{
		Required:    true,
		Description: "The reference name of the work item type, for example `Microsoft.VSTS.WorkItemTypes.Bug`.",
		Validators:  []validator.String{processNonWhiteSpaceValidator},
	}
	resp.Schema = schema.Schema{
		Description: "Reads the form layout of a work item type in a process: its pages, sections, groups and " +
			"controls (system and inherited ones included), the header controls and the extensions.",
		Attributes: attributes,
	}
}

func (d *formLayoutDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureDataSourceClient(req, resp)
}

func (d *formLayoutDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_layout data source Read: provider client not configured")
		return
	}

	var model formLayoutDataSourceModel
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

	expand := workitemtrackingprocess.GetWorkItemTypeExpandValues.Layout
	wit, err := d.client.WorkItemTrackingProcessClient.GetProcessWorkItemType(ctx, workitemtrackingprocess.GetProcessWorkItemTypeArgs{
		ProcessId:  &processID,
		WitRefName: &witRefName,
		Expand:     &expand,
	})
	if err != nil {
		if witNotFound(err) {
			resp.Diagnostics.AddError("Not found", fmt.Sprintf("work item type %s not found in process %s", witRefName, processID))
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading the layout of work item type %s in process %s: %s", witRefName, processID, err))
		return
	}
	layout := &workitemtrackingprocess.FormLayout{}
	if wit != nil && wit.Layout != nil {
		layout = wit.Layout
	}

	var b witBuilder
	model.ID = types.StringValue(processID.String() + "/" + witRefName)
	model.Pages = b.pages(layout.Pages)
	model.SystemControls = b.controls(layout.SystemControls)
	model.Extensions = b.extensions(layout.Extensions)
	resp.Diagnostics.Append(b.diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
