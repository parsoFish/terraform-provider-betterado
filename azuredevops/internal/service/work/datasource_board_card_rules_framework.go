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
	_ datasource.DataSource              = (*BoardCardRulesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*BoardCardRulesDataSource)(nil)
)

// BoardCardRulesDataSource implements the betterado_board_card_rules data
// source: the card styling rules and tag colour rules of one board of a team.
type BoardCardRulesDataSource struct {
	client *client.AggregatedClient
}

// NewBoardCardRulesDataSource returns a new datasource.DataSource.
func NewBoardCardRulesDataSource() datasource.DataSource {
	return &BoardCardRulesDataSource{}
}

type boardCardRulesDataSourceModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	TeamID    types.String `tfsdk:"team_id"`
	Board     types.String `tfsdk:"board"`
	Rules     types.List   `tfsdk:"rules"`
}

func (d *BoardCardRulesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_board_card_rules"
}

func (d *BoardCardRulesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	uuidValidator := []validator.String{validate.UUIDStringCanonical()}
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the card styling rules and tag colour rules of one Kanban board of an Azure DevOps team.",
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
			"rules": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The rules of the board. Rules of one `kind` are listed together; kinds are in alphabetical order.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"kind":       schema.StringAttribute{Computed: true, Description: "The kind of rule: `fill` for card styling rules or `tagStyle` for tag colour rules."},
						"name":       schema.StringAttribute{Computed: true, Description: "The name of the rule."},
						"is_enabled": schema.BoolAttribute{Computed: true, Description: "Whether the rule is applied."},
						"filter":     schema.StringAttribute{Computed: true, Description: "The WIQL-style filter that selects the work items the rule applies to."},
						"clauses": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The clauses of the filter, in order.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"field_name":       schema.StringAttribute{Computed: true, Description: "The reference name of the work item field the clause tests."},
									"index":            schema.Int64Attribute{Computed: true, Description: "The position of the clause in the filter, starting at 0."},
									"logical_operator": schema.StringAttribute{Computed: true, Description: "How the clause joins the one before it: `And` or `Or`."},
									"operator":         schema.StringAttribute{Computed: true, Description: "The comparison, for example `=` or `Contains`."},
									"value":            schema.StringAttribute{Computed: true, Description: "The value the field is compared with."},
								},
							},
						},
						"settings": schema.MapAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The style the rule applies, as the service names its properties, for example `background-color`.",
						},
					},
				},
			},
		},
	}
}

func (d *BoardCardRulesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *BoardCardRulesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg boardCardRulesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project, team, board := cfg.ProjectID.ValueString(), cfg.TeamID.ValueString(), cfg.Board.ValueString()
	got, err := d.client.WorkClient.GetBoardCardRuleSettings(d.client.Ctx, adowork.GetBoardCardRuleSettingsArgs{
		Project: converter.String(project),
		Team:    converter.String(team),
		Board:   converter.String(board),
	})
	if err != nil {
		resp.Diagnostics.AddError("reading board card rules", fmt.Sprintf("Get card rules of board %q of team %q: %v", board, team, err))
		return
	}

	list, diags := boardCardRulesFlatten(ctx, got, types.ListNull(boardCardRulesRuleObjectType))
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg.ID = types.StringValue(boardCardRulesID(project, team, board))
	cfg.Rules = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
