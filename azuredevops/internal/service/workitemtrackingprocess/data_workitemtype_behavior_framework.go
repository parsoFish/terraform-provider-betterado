package workitemtrackingprocess

// data_workitemtype_behavior_framework.go — terraform-plugin-framework
// implementation of the betterado_workitemtrackingprocess_workitemtype_behavior
// data source: one association between a work item type and a behavior.

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ datasource.DataSource              = &workItemTypeBehaviorDataSource{}
	_ datasource.DataSourceWithConfigure = &workItemTypeBehaviorDataSource{}
)

type workItemTypeBehaviorDataSource struct {
	client *client.AggregatedClient
}

// NewWorkItemTypeBehaviorDataSource returns a new datasource.DataSource.
func NewWorkItemTypeBehaviorDataSource() datasource.DataSource {
	return &workItemTypeBehaviorDataSource{}
}

type workItemTypeBehaviorDataSourceModel struct {
	ID              types.String `tfsdk:"id"`
	ProcessID       types.String `tfsdk:"process_id"`
	WorkItemTypeID  types.String `tfsdk:"work_item_type_id"`
	BehaviorRefName types.String `tfsdk:"behavior_ref_name"`
	IsDefault       types.Bool   `tfsdk:"is_default"`
	IsLegacyDefault types.Bool   `tfsdk:"is_legacy_default"`
	URL             types.String `tfsdk:"url"`
}

func (d *workItemTypeBehaviorDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtrackingprocess_workitemtype_behavior"
}

func (d *workItemTypeBehaviorDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		Description: "Reads the association between a work item type of a process and a backlog behavior.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the association: process_id/work_item_type_id/behavior_ref_name.",
			},
			"process_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the process.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"work_item_type_id": schema.StringAttribute{
				Required:    true,
				Description: "The reference name of the work item type.",
				Validators:  nonEmpty,
			},
			"behavior_ref_name": schema.StringAttribute{
				Required:    true,
				Description: "The reference name of the behavior, e.g. System.RequirementBacklogBehavior.",
				Validators:  nonEmpty,
			},
			"is_default": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the work item type is the default work item type of the behavior.",
			},
			"is_legacy_default": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the work item type is the default work item type of the parent behavior.",
			},
			"url": schema.StringAttribute{
				Computed:    true,
				Description: "URL of the association.",
			},
		},
	}
}

func (d *workItemTypeBehaviorDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureDataSourceClient(req, resp)
}

func (d *workItemTypeBehaviorDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_workitemtype_behavior data source Read: provider client not configured")
		return
	}
	var model workItemTypeBehaviorDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	processUUID, processUUIDParsed := validate.ParseUUIDAttributePtr(&resp.Diagnostics, path.Root("process_id"), model.ProcessID.ValueString())
	if !processUUIDParsed {
		return
	}
	key := witTypeBehaviorKey{
		processID:    model.ProcessID.ValueString(),
		process:      processUUID,
		workItemType: model.WorkItemTypeID.ValueString(),
		behavior:     model.BehaviorRefName.ValueString(),
	}
	if _, err := parseDataSourceUUID("process_id", key.processID); err != nil {
		resp.Diagnostics.AddError("Invalid process_id", err.Error())
		return
	}

	got, err := d.client.WorkItemTrackingProcessClient.GetBehaviorForWorkItemType(ctx, key.getArgs())
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Not found", fmt.Sprintf("behavior %s is not associated with work item type %s in process %s", key.behavior, key.workItemType, key.processID))
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading behavior %s of work item type %s in process %s: %s", key.behavior, key.workItemType, key.processID, err))
		return
	}
	if got == nil {
		resp.Diagnostics.AddError("Not found", fmt.Sprintf("behavior %s is not associated with work item type %s in process %s", key.behavior, key.workItemType, key.processID))
		return
	}

	v := flattenWitTypeBehavior(got, key.behavior)
	key.behavior = v.behaviorRefName.ValueString()
	model.ID = types.StringValue(witTypeBehaviorID(key))
	model.BehaviorRefName = v.behaviorRefName
	model.IsDefault = v.isDefault
	model.IsLegacyDefault = v.isLegacyDefault
	model.URL = v.url
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
