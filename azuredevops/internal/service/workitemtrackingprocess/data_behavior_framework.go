package workitemtrackingprocess

// data_behavior_framework.go — terraform-plugin-framework implementation of
// the betterado_workitemtrackingprocess_behavior data source.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ datasource.DataSource              = &behaviorDataSource{}
	_ datasource.DataSourceWithConfigure = &behaviorDataSource{}
)

type behaviorDataSource struct {
	client *client.AggregatedClient
}

// NewBehaviorDataSource returns a new datasource.DataSource for
// betterado_workitemtrackingprocess_behavior.
func NewBehaviorDataSource() datasource.DataSource {
	return &behaviorDataSource{}
}

type behaviorDataSourceModel struct {
	ID                      types.String `tfsdk:"id"`
	ProcessID               types.String `tfsdk:"process_id"`
	ReferenceName           types.String `tfsdk:"reference_name"`
	Expand                  types.String `tfsdk:"expand"`
	Name                    types.String `tfsdk:"name"`
	Color                   types.String `tfsdk:"color"`
	InheritsBehaviorRefName types.String `tfsdk:"inherits_behavior_ref_name"`
	Customization           types.String `tfsdk:"customization"`
	Description             types.String `tfsdk:"description"`
	Rank                    types.Int64  `tfsdk:"rank"`
	Fields                  types.List   `tfsdk:"fields"`
}

func (d *behaviorDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtrackingprocess_behavior"
}

func (d *behaviorDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads a backlog-level behavior of an Azure DevOps process, system or custom.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the behavior: `<process_id>/<reference_name>`.",
			},
			"process_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the process.",
				Validators:  []validator.String{validate.UUIDString()},
			},
			"reference_name": schema.StringAttribute{
				Required:    true,
				Description: "The reference name of the behavior, e.g. `System.RequirementBacklogBehavior`.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"expand": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Valid values: `none`, `fields` (the behavior's own fields) and `combinedFields` (its own and those of every behavior it inherits from). Defaults to `combinedFields`, which is what the resource reports.",
				Validators: []validator.String{
					stringvalidator.OneOf(
						string(workitemtrackingprocess.GetBehaviorsExpandValues.None),
						string(workitemtrackingprocess.GetBehaviorsExpandValues.Fields),
						string(workitemtrackingprocess.GetBehaviorsExpandValues.CombinedFields),
					),
				},
			},
			"name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the behavior.",
			},
			"color": schema.StringAttribute{
				Computed:    true,
				Description: "The colour of the behavior.",
			},
			"inherits_behavior_ref_name": schema.StringAttribute{
				Computed:    true,
				Description: "The reference name of the parent behavior.",
			},
			"customization": schema.StringAttribute{
				Computed:    true,
				Description: "The type of customization of the behavior: `system`, `inherited` or `custom`.",
			},
			"description": schema.StringAttribute{
				Computed:    true,
				Description: "The description of the behavior.",
			},
			"rank": schema.Int64Attribute{
				Computed:    true,
				Description: "The rank of the behavior.",
			},
			"fields": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The fields associated with the behavior, as selected by `expand`.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the field.",
						},
						"reference_name": schema.StringAttribute{
							Computed:    true,
							Description: "The reference name of the field.",
						},
					},
				},
			},
		},
	}
}

func (d *behaviorDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureDataSourceClient(req, resp)
}

// behaviorNotFoundGrace and behaviorNotFoundInterval bound how long the data
// source keeps looking for a behavior the service answers 404 for. A behavior
// created in the same configuration can be invisible for a few seconds after
// the create returned; a behavior that really does not exist costs this wait
// once before the "not found" error.
var (
	behaviorNotFoundGrace    = 15 * time.Second
	behaviorNotFoundInterval = time.Second
)

// behaviorGetWithGrace reads a behavior, retrying only a 404 within the grace
// period. Any other error, and the context ending, return at once.
func behaviorGetWithGrace(ctx context.Context, c workitemtrackingprocess.Client, args workitemtrackingprocess.GetProcessBehaviorArgs) (*workitemtrackingprocess.ProcessBehavior, error) {
	behavior, err := retry.UntilValue(ctx, retry.Options{
		What:      "the behavior to be served",
		Timeout:   max(behaviorNotFoundGrace, time.Nanosecond), // a zero grace is one read, not the default
		Interval:  behaviorNotFoundInterval,
		Retryable: utils.ResponseWasNotFound,
	}, func(ctx context.Context) (*workitemtrackingprocess.ProcessBehavior, bool, error) {
		behavior, err := c.GetProcessBehavior(ctx, args)
		return behavior, err == nil, err
	})
	if retry.IsTimeout(err) {
		// The grace ran out: the service's own 404 is the answer.
		var timeout *retry.TimeoutError
		if errors.As(err, &timeout) && timeout.LastError != nil {
			return nil, timeout.LastError
		}
	}
	return behavior, err
}

func (d *behaviorDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_behavior data source Read: provider client not configured")
		return
	}
	var model behaviorDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	processID, err := parseDataSourceUUID("process_id", model.ProcessID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid process id", err.Error())
		return
	}
	expand := workitemtrackingprocess.GetBehaviorsExpandValues.CombinedFields
	if behaviorKnown(model.Expand) {
		expand = workitemtrackingprocess.GetBehaviorsExpand(model.Expand.ValueString())
	}
	refName := model.ReferenceName.ValueString()

	behavior, err := behaviorGetWithGrace(ctx, d.client.WorkItemTrackingProcessClient, workitemtrackingprocess.GetProcessBehaviorArgs{
		ProcessId:       &processID,
		BehaviorRefName: converter.String(refName),
		Expand:          &expand,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Not found", fmt.Sprintf("behavior %s not found in process %s", refName, processID))
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading behavior %s in process %s: %s", refName, processID, err))
		return
	}
	values, err := behaviorFlatten(behavior, types.StringNull())
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading behavior %s in process %s: %s", refName, processID, err))
		return
	}

	model.ID = types.StringValue(behaviorResourceID(processID.String(), values.ReferenceName.ValueString()))
	model.Expand = types.StringValue(string(expand))
	model.ReferenceName = values.ReferenceName
	model.Name = values.Name
	model.Color = values.Color
	model.InheritsBehaviorRefName = values.Inherits
	model.Customization = values.Customization
	model.Description = values.Description
	model.Rank = values.Rank
	model.Fields = values.Fields

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
