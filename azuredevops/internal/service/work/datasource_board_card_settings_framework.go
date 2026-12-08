package work

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*BoardCardSettingsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*BoardCardSettingsDataSource)(nil)
)

// BoardCardSettingsDataSource implements the betterado_board_card_settings
// data source: the fields shown on the cards of one board of a team.
type BoardCardSettingsDataSource struct {
	client *client.AggregatedClient
}

// NewBoardCardSettingsDataSource returns a new datasource.DataSource.
func NewBoardCardSettingsDataSource() datasource.DataSource {
	return &BoardCardSettingsDataSource{}
}

type boardCardSettingsDataSourceModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	TeamID    types.String `tfsdk:"team_id"`
	Board     types.String `tfsdk:"board"`
	Cards     types.List   `tfsdk:"cards"`
}

func (d *BoardCardSettingsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_board_card_settings"
}

func (d *BoardCardSettingsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	uuidValidator := []validator.String{validate.UUIDStringCanonical()}
	resp.Schema = schema.Schema{
		Description: "Use this data source to read which fields are shown on the cards of one Kanban board of an Azure DevOps team.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of this data source, `project_id/team_id/board`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the project.",
				Validators:  uuidValidator,
			},
			"team_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID (GUID) of the team that owns the board.",
				Validators:  uuidValidator,
			},
			"board": schema.StringAttribute{
				Required:    true,
				Description: "The board, by its backlog level name (for example `Stories`, `Features` or `Epics`) or its ID (GUID).",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"cards": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The fields shown on the cards. The fields of one work item type are listed together, work item types in alphabetical order, fields in the order they appear on the card.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"work_item_type":   schema.StringAttribute{Computed: true, Description: "The name of the work item type whose cards show the field."},
						"field_identifier": schema.StringAttribute{Computed: true, Description: "The reference name of the work item field shown on the card."},
						"display_format":   schema.StringAttribute{Computed: true, Description: "How an identity field is shown, for example `AvatarAndFullName`. Null for other fields."},
					},
				},
			},
		},
	}
}

func (d *BoardCardSettingsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *BoardCardSettingsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg boardCardSettingsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project, team, board := cfg.ProjectID.ValueString(), cfg.TeamID.ValueString(), cfg.Board.ValueString()
	got, err := d.client.WorkClient.GetBoardCardSettings(d.client.Ctx, adowork.GetBoardCardSettingsArgs{
		Project: converter.String(project),
		Team:    converter.String(team),
		Board:   converter.String(board),
	})
	if err != nil {
		resp.Diagnostics.AddError("reading board card settings", fmt.Sprintf("Get card settings of board %q of team %q: %v", board, team, err))
		return
	}

	list, diags := boardCardSettingsFlatten(ctx, got, types.ListNull(boardCardSettingsFieldObjectType))
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg.ID = types.StringValue(boardCardSettingsID(project, team, board))
	cfg.Cards = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
