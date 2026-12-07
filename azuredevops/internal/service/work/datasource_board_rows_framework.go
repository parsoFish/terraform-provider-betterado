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
	_ datasource.DataSource              = (*BoardRowsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*BoardRowsDataSource)(nil)
)

// BoardRowsDataSource is the terraform-plugin-framework implementation of the
// betterado_board_rows data source.
type BoardRowsDataSource struct {
	client *client.AggregatedClient
}

// NewBoardRowsDataSource returns a new datasource.DataSource.
func NewBoardRowsDataSource() datasource.DataSource {
	return &BoardRowsDataSource{}
}

func (d *BoardRowsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_board_rows"
}

func (d *BoardRowsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = boardRowsDataSourceSchema()
}

func (d *BoardRowsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *BoardRowsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model boardRowsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := d.client.WorkClient.GetBoardRows(ctx, azwork.GetBoardRowsArgs{
		Project: model.ProjectID.ValueStringPointer(),
		Team:    model.TeamID.ValueStringPointer(),
		Board:   model.Board.ValueStringPointer(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading board rows", err.Error())
		return
	}
	if got == nil {
		resp.Diagnostics.AddError("Board rows not found",
			fmt.Sprintf("The service returned no rows for board %q of team %s in project %s.",
				model.Board.ValueString(), model.TeamID.ValueString(), model.ProjectID.ValueString()))
		return
	}
	resp.Diagnostics.Append(boardRowsFlatten(ctx, *got, boardRowsNullList(), &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(boardRowsID(model.ProjectID.ValueString(), model.TeamID.ValueString(), model.Board.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
