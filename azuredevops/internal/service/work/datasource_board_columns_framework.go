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
	_ datasource.DataSource              = (*BoardColumnsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*BoardColumnsDataSource)(nil)
)

// BoardColumnsDataSource is the terraform-plugin-framework implementation of
// the betterado_board_columns data source.
type BoardColumnsDataSource struct {
	client *client.AggregatedClient
}

// NewBoardColumnsDataSource returns a new datasource.DataSource.
func NewBoardColumnsDataSource() datasource.DataSource {
	return &BoardColumnsDataSource{}
}

func (d *BoardColumnsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_board_columns"
}

func (d *BoardColumnsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = boardColumnsDataSourceSchema()
}

func (d *BoardColumnsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *BoardColumnsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model boardColumnsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := d.client.WorkClient.GetBoardColumns(ctx, azwork.GetBoardColumnsArgs{
		Project: model.ProjectID.ValueStringPointer(),
		Team:    model.TeamID.ValueStringPointer(),
		Board:   model.Board.ValueStringPointer(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading board columns", err.Error())
		return
	}
	if got == nil {
		resp.Diagnostics.AddError("Board columns not found",
			fmt.Sprintf("The service returned no columns for board %q of team %s in project %s.",
				model.Board.ValueString(), model.TeamID.ValueString(), model.ProjectID.ValueString()))
		return
	}
	resp.Diagnostics.Append(boardColumnsFlatten(ctx, *got, types.ListNull(types.ObjectType{AttrTypes: boardColumnAttrTypes}), &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(boardColumnsID(model.ProjectID.ValueString(), model.TeamID.ValueString(), model.Board.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
