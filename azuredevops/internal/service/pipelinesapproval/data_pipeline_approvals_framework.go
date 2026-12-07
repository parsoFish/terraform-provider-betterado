package pipelinesapproval

import (
	"context"
	"fmt"
	"sort"
	"strconv"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adoApproval "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinesapproval"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// ── Compile-time interface check ───────────────────────────────────────────────

var _ datasource.DataSource = (*PipelineApprovalsDataSource)(nil)

// ── Data source struct ────────────────────────────────────────────────────────

// PipelineApprovalsDataSource is the terraform-plugin-framework data source for
// betterado_pipeline_approvals.
type PipelineApprovalsDataSource struct {
	client *client.AggregatedClient
}

// NewPipelineApprovalsDataSource returns a new datasource.DataSource for
// betterado_pipeline_approvals.
func NewPipelineApprovalsDataSource() datasource.DataSource {
	return &PipelineApprovalsDataSource{}
}

// ── State models ──────────────────────────────────────────────────────────────

// pipelineApprovalsDataModel is the tfsdk state model for betterado_pipeline_approvals.
type pipelineApprovalsDataModel struct {
	ID            types.String        `tfsdk:"id"`
	ProjectID     types.String        `tfsdk:"project_id"`
	PipelineRunID types.String        `tfsdk:"pipeline_run_id"`
	ApprovalIDs   types.Set           `tfsdk:"approval_ids"`
	AssignedTo    types.Set           `tfsdk:"assigned_to"`
	State         types.String        `tfsdk:"state"`
	Top           types.Int64         `tfsdk:"top"`
	Expand        types.String        `tfsdk:"expand"`
	Approvals     []approvalItemModel `tfsdk:"approvals"`
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (d *PipelineApprovalsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_pipeline_approvals"
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (d *PipelineApprovalsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

// ── Read ──────────────────────────────────────────────────────────────────────

// pipelineApprovalsDefaultExpand is what the data source asks the service to include when `expand` is unset.
var pipelineApprovalsDefaultExpand = adoApproval.ApprovalDetailsExpandParameterValues.Steps

// pipelineApprovalsStrings reads a set of strings in a stable order.
func pipelineApprovalsStrings(ctx context.Context, set types.Set) ([]string, error) {
	if set.IsNull() || set.IsUnknown() {
		return nil, nil
	}
	var out []string
	if diags := set.ElementsAs(ctx, &out, false); diags.HasError() {
		return nil, fmt.Errorf("reading set: %v", diags)
	}
	sort.Strings(out)
	return out, nil
}

// pipelineApprovalsQueryArgs builds the service query from the configuration. The run filter is not part
// of it: the service has no such parameter (it ignores an unknown one), so it is applied to the result.
func pipelineApprovalsQueryArgs(ctx context.Context, model pipelineApprovalsDataModel) (adoApproval.QueryApprovalsArgs, error) {
	project := model.ProjectID.ValueString()
	expand := pipelineApprovalsDefaultExpand
	if !model.Expand.IsNull() && !model.Expand.IsUnknown() {
		expand = adoApproval.ApprovalDetailsExpandParameter(model.Expand.ValueString())
	}
	args := adoApproval.QueryApprovalsArgs{Project: &project, Expand: &expand}

	ids, err := pipelineApprovalsStrings(ctx, model.ApprovalIDs)
	if err != nil {
		return args, err
	}
	if len(ids) > 0 {
		parsed := make([]uuid.UUID, 0, len(ids))
		for _, raw := range ids {
			id, err := uuid.Parse(raw)
			if err != nil {
				return args, fmt.Errorf("approval_ids: %q is not a UUID: %w", raw, err)
			}
			parsed = append(parsed, id)
		}
		args.ApprovalIds = &parsed
	}
	assigned, err := pipelineApprovalsStrings(ctx, model.AssignedTo)
	if err != nil {
		return args, err
	}
	if len(assigned) > 0 {
		args.AssignedTo = &assigned
	}
	if !model.State.IsNull() && !model.State.IsUnknown() {
		state := adoApproval.ApprovalStatus(model.State.ValueString())
		args.State = &state
	}
	// With a run filter the cap must apply after the filter, so it is not sent to the service.
	if !model.Top.IsNull() && !model.Top.IsUnknown() && model.PipelineRunID.IsNull() {
		top := int(model.Top.ValueInt64())
		args.Top = &top
	}
	return args, nil
}

func (d *PipelineApprovalsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_pipeline_approvals data source Read: provider client not configured")
		return
	}

	var model pipelineApprovalsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	args, err := pipelineApprovalsQueryArgs(ctx, model)
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}

	runFilter := false
	runID := 0
	if !model.PipelineRunID.IsNull() && !model.PipelineRunID.IsUnknown() {
		runID, err = strconv.Atoi(model.PipelineRunID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Invalid pipeline_run_id", fmt.Sprintf("pipeline_run_id %q is not an integer: %v", model.PipelineRunID.ValueString(), err))
			return
		}
		runFilter = true
	}

	found, err := d.client.PipelinesApprovalClient.QueryApprovals(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error listing pipeline approvals",
			fmt.Sprintf("listing approvals for project %q: %v", project, err),
		)
		return
	}

	approvals := make([]approvalItemModel, 0)
	if found != nil {
		for _, a := range *found {
			if runFilter && !pipelineApprovalsOwnedByRun(a, runID) {
				continue
			}
			if runFilter && !model.Top.IsNull() && int64(len(approvals)) >= model.Top.ValueInt64() {
				break
			}
			approvals = append(approvals, pipelineApprovalsFlatten(a))
		}
	}

	model.ID = types.StringValue(project)
	if runFilter {
		model.ID = types.StringValue(project + "/" + model.PipelineRunID.ValueString())
	}
	model.Approvals = approvals

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
