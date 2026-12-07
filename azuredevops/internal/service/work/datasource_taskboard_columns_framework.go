package work

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TaskboardColumnsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TaskboardColumnsDataSource)(nil)
)

// TaskboardColumnsDataSource is the terraform-plugin-framework implementation
// of the betterado_taskboard_columns data source.
type TaskboardColumnsDataSource struct {
	client *client.AggregatedClient
}

// NewTaskboardColumnsDataSource returns a new datasource.DataSource.
func NewTaskboardColumnsDataSource() datasource.DataSource {
	return &TaskboardColumnsDataSource{}
}

func (d *TaskboardColumnsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_taskboard_columns"
}

func (d *TaskboardColumnsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = taskboardColumnsDataSourceSchema()
}

func (d *TaskboardColumnsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *TaskboardColumnsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model taskboardColumnsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := d.client.WorkClient.GetColumns(ctx, azwork.GetColumnsArgs{
		Project: model.ProjectID.ValueStringPointer(),
		Team:    model.TeamID.ValueStringPointer(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading taskboard columns", err.Error())
		return
	}
	if got == nil {
		resp.Diagnostics.AddError("Taskboard columns not found",
			fmt.Sprintf("The service returned no taskboard columns for team %s of project %s.",
				model.TeamID.ValueString(), model.ProjectID.ValueString()))
		return
	}
	resp.Diagnostics.Append(taskboardColumnsFlatten(got, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(taskboardColumnsID(model.ProjectID.ValueString(), model.TeamID.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
