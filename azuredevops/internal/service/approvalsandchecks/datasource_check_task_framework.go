package approvalsandchecks

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*TaskCheckDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TaskCheckDataSource)(nil)
)

// TaskCheckDataSource reads one task check: betterado_check_task.
type TaskCheckDataSource struct {
	client *client.AggregatedClient
}

// NewTaskCheckDataSource returns the betterado_check_task data source.
func NewTaskCheckDataSource() datasource.DataSource {
	return &TaskCheckDataSource{}
}

func (d *TaskCheckDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_check_task"
}

func (d *TaskCheckDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = agg
}

func (d *TaskCheckDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads a task check configured on a pipeline resource. A check of a task definition that has its own data source (Invoke Azure Function, Invoke REST API, Query Azure Monitor alerts, Evaluate artifact, branch control, business hours) is refused: read it with that data source.",
		Attributes: map[string]schema.Attribute{
			"id":                    schema.StringAttribute{Required: true, Description: "The id of the check configuration."},
			"project_id":            schema.StringAttribute{Required: true, Description: "The id of the project that holds the resource."},
			"target_resource_id":    schema.StringAttribute{Computed: true, Description: "The id of the resource the check is configured on."},
			"target_resource_type":  schema.StringAttribute{Computed: true, Description: "The type of the resource the check is configured on."},
			"display_name":          schema.StringAttribute{Computed: true, Description: "The name shown for the check."},
			"definition_id":         schema.StringAttribute{Computed: true, Description: "The id of the task definition the check runs."},
			"definition_name":       schema.StringAttribute{Computed: true, Description: "The name of the task definition the check runs."},
			"definition_version":    schema.StringAttribute{Computed: true, Description: "The version of the task definition."},
			"inputs":                schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "The task inputs, keyed by input name."},
			"linked_variable_group": schema.StringAttribute{Computed: true, Description: "The name of the linked variable group, when one is set."},
			"retry_interval":        schema.Int64Attribute{Computed: true, Description: "The minutes between evaluations while the check has not passed."},
			"timeout":               schema.Int64Attribute{Computed: true, Description: "The minutes after which the check fails when it has not passed."},
			"version":               schema.Int64Attribute{Computed: true, Description: "The version of the check configuration."},
		},
	}
}

func (d *TaskCheckDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model taskCheckModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	check, err := taskCheckReadForDataSource(ctx, d.client.PipelinesChecksClientExtras, model.ProjectID.ValueString(), model.ID.ValueString(), "", "a task check")
	if err != nil {
		resp.Diagnostics.AddError("Error reading task check", err.Error())
		return
	}
	resp.Diagnostics.Append(flattenTaskCheck(ctx, &model, check)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
