package workitemtrackingprocess

// data_workitemtype_behaviors_framework.go — terraform-plugin-framework implementation of the
// betterado_workitemtrackingprocess_workitemtype_behaviors data source (the backlog
// behaviors a work item type is associated with).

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
	_ datasource.DataSource              = &workItemTypeBehaviorsDataSource{}
	_ datasource.DataSourceWithConfigure = &workItemTypeBehaviorsDataSource{}
)

type workItemTypeBehaviorsDataSource struct {
	client *client.AggregatedClient
}

// NewWorkItemTypeBehaviorsDataSource returns the work item type behaviors data source.
func NewWorkItemTypeBehaviorsDataSource() datasource.DataSource {
	return &workItemTypeBehaviorsDataSource{}
}

type workItemTypeBehaviorsDataSourceModel struct {
	ID             types.String `tfsdk:"id"`
	ProcessID      types.String `tfsdk:"process_id"`
	WorkItemTypeID types.String `tfsdk:"work_item_type_id"`
	Behaviors      types.List   `tfsdk:"behaviors"`
}

var workItemTypeBehaviorsDSAttrTypes = map[string]attr.Type{
	"behavior_id":       types.StringType,
	"behavior_url":      types.StringType,
	"is_default":        types.BoolType,
	"is_legacy_default": types.BoolType,
	"url":               types.StringType,
}

func (d *workItemTypeBehaviorsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtrackingprocess_workitemtype_behaviors"
}

func (d *workItemTypeBehaviorsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the backlog behaviors a work item type of a process is associated with.",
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
				Description: "The reference name of the work item type, for example `Microsoft.VSTS.WorkItemTypes.UserStory`.",
				Validators:  []validator.String{processNonWhiteSpaceValidator},
			},
			"behaviors": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The behaviors the work item type is associated with.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"behavior_id": schema.StringAttribute{
							Computed:    true,
							Description: "The reference name of the behavior, for example `System.RequirementBacklogBehavior`.",
						},
						"behavior_url": schema.StringAttribute{
							Computed:    true,
							Description: "The URL of the behavior.",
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
							Description: "The URL of the work item type behavior association.",
						},
					},
				},
			},
		},
	}
}

func (d *workItemTypeBehaviorsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureDataSourceClient(req, resp)
}

func (d *workItemTypeBehaviorsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_workitemtype_behaviors data source Read: provider client not configured")
		return
	}

	var model workItemTypeBehaviorsDataSourceModel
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

	behaviors, err := d.client.WorkItemTrackingProcessClient.GetBehaviorsForWorkItemType(ctx, workitemtrackingprocess.GetBehaviorsForWorkItemTypeArgs{
		ProcessId:              &processID,
		WitRefNameForBehaviors: &witRefName,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Not found", fmt.Sprintf("work item type %s not found in process %s", witRefName, processID))
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading behaviors of work item type %s in process %s: %s", witRefName, processID, err))
		return
	}

	list, diags := flattenWorkItemTypeBehaviorsForDataSource(behaviors)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(processID.String() + "/" + witRefName)
	model.Behaviors = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func flattenWorkItemTypeBehaviorsForDataSource(behaviors *[]workitemtrackingprocess.WorkItemTypeBehavior) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	behaviorType := types.ObjectType{AttrTypes: workItemTypeBehaviorsDSAttrTypes}
	objs := []attr.Value{}
	if behaviors != nil {
		for _, b := range *behaviors {
			behaviorID, behaviorURL := types.StringNull(), types.StringNull()
			if b.Behavior != nil {
				behaviorID = optionalString(b.Behavior.Id)
				behaviorURL = optionalString(b.Behavior.Url)
			}
			obj, d := types.ObjectValue(workItemTypeBehaviorsDSAttrTypes, map[string]attr.Value{
				"behavior_id":       behaviorID,
				"behavior_url":      behaviorURL,
				"is_default":        optionalBool(b.IsDefault),
				"is_legacy_default": optionalBool(b.IsLegacyDefault),
				"url":               optionalString(b.Url),
			})
			diags.Append(d...)
			objs = append(objs, obj)
		}
	}
	list, d := types.ListValue(behaviorType, objs)
	diags.Append(d...)
	return list, diags
}
