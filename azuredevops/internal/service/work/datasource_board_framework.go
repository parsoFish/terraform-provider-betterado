package work

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = (*BoardDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*BoardDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*BoardDataSource)(nil)
)

var boardDSUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// BoardDataSource implements the betterado_board data source: one Kanban board
// of a team (the board of a backlog level such as Stories, Features or Epics).
// Read-only: the platform creates a board per backlog level and the API has no
// route to create or delete one.
type BoardDataSource struct {
	client *client.AggregatedClient
}

// NewBoardDataSource returns a new datasource.DataSource.
func NewBoardDataSource() datasource.DataSource {
	return &BoardDataSource{}
}

type boardDSModel struct {
	ProjectID types.String `tfsdk:"project_id"`
	TeamID    types.String `tfsdk:"team_id"`
	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`

	Revision        types.Int64  `tfsdk:"revision"`
	CanEdit         types.Bool   `tfsdk:"can_edit"`
	IsValid         types.Bool   `tfsdk:"is_valid"`
	AllowedMappings types.Map    `tfsdk:"allowed_mappings"`
	Fields          types.Object `tfsdk:"fields"`
	Columns         types.List   `tfsdk:"columns"`
	Rows            types.List   `tfsdk:"rows"`
}

type boardDSFieldsModel struct {
	ColumnFieldReferenceName types.String `tfsdk:"column_field_reference_name"`
	RowFieldReferenceName    types.String `tfsdk:"row_field_reference_name"`
	DoneFieldReferenceName   types.String `tfsdk:"done_field_reference_name"`
}

type boardDSColumnModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	ColumnType    types.String `tfsdk:"column_type"`
	ItemLimit     types.Int64  `tfsdk:"item_limit"`
	IsSplit       types.Bool   `tfsdk:"is_split"`
	Description   types.String `tfsdk:"description"`
	StateMappings types.Map    `tfsdk:"state_mappings"`
}

type boardDSRowModel struct {
	ID    types.String `tfsdk:"id"`
	Name  types.String `tfsdk:"name"`
	Color types.String `tfsdk:"color"`
}

var (
	boardDSFieldsAttrTypes = map[string]attr.Type{
		"column_field_reference_name": types.StringType,
		"row_field_reference_name":    types.StringType,
		"done_field_reference_name":   types.StringType,
	}
	boardDSColumnAttrTypes = map[string]attr.Type{
		"id":             types.StringType,
		"name":           types.StringType,
		"column_type":    types.StringType,
		"item_limit":     types.Int64Type,
		"is_split":       types.BoolType,
		"description":    types.StringType,
		"state_mappings": types.MapType{ElemType: types.StringType},
	}
	boardDSRowAttrTypes = map[string]attr.Type{
		"id":    types.StringType,
		"name":  types.StringType,
		"color": types.StringType,
	}
	boardDSAllowedMappingsElemType = types.MapType{ElemType: types.ListType{ElemType: types.StringType}}
)

func (d *BoardDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_board"
}

func (d *BoardDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *BoardDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	uuidValidator := []validator.String{stringvalidator.RegexMatches(boardDSUUIDPattern, "must be a valid UUID")}
	resp.Schema = schema.Schema{
		Description: "Use this data source to read one Kanban board of an Azure DevOps team: the board of a backlog level such as Stories, Features or Epics. Boards are created by the platform, one per backlog level, and cannot be created or deleted through the API.",
		Attributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the project.",
				Validators:  uuidValidator,
			},
			"team_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID (GUID) of the team.",
				Validators:  uuidValidator,
			},
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID (GUID) of the board. Exactly one of `id` and `name` must be set.",
				Validators:  uuidValidator,
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the board, which is the name of its backlog level (for example `Stories`, `Features` or `Epics`). Exactly one of `id` and `name` must be set.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"revision": schema.Int64Attribute{
				Computed:    true,
				Description: "The revision counter of the board, as the server keeps it.",
			},
			"can_edit": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the caller may edit the board.",
			},
			"is_valid": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the mapping of columns to work item states is valid.",
			},
			"allowed_mappings": schema.MapAttribute{
				Computed:    true,
				ElementType: boardDSAllowedMappingsElemType,
				Description: "The work item states a column may map, keyed by column type (`Incoming`, `InProgress`, `Outgoing`) and then by work item type.",
			},
			"fields": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The work item fields the board keeps its state in.",
				Attributes: map[string]schema.Attribute{
					"column_field_reference_name": schema.StringAttribute{Computed: true, Description: "The reference name of the generated `WEF_*_Kanban.Column` field."},
					"row_field_reference_name":    schema.StringAttribute{Computed: true, Description: "The reference name of the swimlane field."},
					"done_field_reference_name":   schema.StringAttribute{Computed: true, Description: "The reference name of the split-column done field."},
				},
			},
			"columns": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The columns of the board, in board order.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":          schema.StringAttribute{Computed: true, Description: "The ID of the column."},
						"name":        schema.StringAttribute{Computed: true, Description: "The name of the column."},
						"column_type": schema.StringAttribute{Computed: true, Description: "The type of the column: `incoming`, `inProgress` or `outgoing`."},
						"item_limit":  schema.Int64Attribute{Computed: true, Description: "The work in progress limit of the column; 0 means no limit."},
						"is_split":    schema.BoolAttribute{Computed: true, Description: "Whether the column is split into doing and done."},
						"description": schema.StringAttribute{Computed: true, Description: "The definition of done of the column."},
						"state_mappings": schema.MapAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The work item state each work item type takes in this column, keyed by work item type.",
						},
					},
				},
			},
			"rows": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The swimlanes of the board, in board order. The default swimlane has no name.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":    schema.StringAttribute{Computed: true, Description: "The ID of the swimlane."},
						"name":  schema.StringAttribute{Computed: true, Description: "The name of the swimlane."},
						"color": schema.StringAttribute{Computed: true, Description: "The colour of the swimlane."},
					},
				},
			},
		},
	}
}

func (d *BoardDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *BoardDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg boardDSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The service takes the board's id or its backlog level name in the same
	// route position.
	key := cfg.ID.ValueString()
	if key == "" {
		key = cfg.Name.ValueString()
	}
	if key == "" {
		resp.Diagnostics.AddError("reading board", "one of id and name must be set")
		return
	}

	board, err := d.client.WorkClient.GetBoard(d.client.Ctx, adowork.GetBoardArgs{
		Project: converter.String(cfg.ProjectID.ValueString()),
		Team:    converter.String(cfg.TeamID.ValueString()),
		Id:      converter.String(key),
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"reading board",
			fmt.Sprintf("Get board %q of team %q: %v", key, cfg.TeamID.ValueString(), err),
		)
		return
	}
	if board == nil || board.Id == nil {
		resp.Diagnostics.AddError(
			"reading board",
			fmt.Sprintf("board %q of team %q: the service returned no id", key, cfg.TeamID.ValueString()),
		)
		return
	}

	state, diags := flattenBoardDS(ctx, cfg, board)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// flattenBoardDS builds the data source state from the configured lookup keys
// and the board the service returned. A configured id or name is kept as the
// user wrote it (Terraform requires a configured value to survive) once it is
// confirmed to be the same board the service returned, ignoring case.
func flattenBoardDS(ctx context.Context, cfg boardDSModel, board *adowork.Board) (boardDSModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	boardID := board.Id.String()
	out := boardDSModel{
		ProjectID: cfg.ProjectID,
		TeamID:    cfg.TeamID,
		ID:        types.StringValue(boardID),
		Name:      types.StringPointerValue(board.Name),
		Revision:  types.Int64Null(),
		CanEdit:   types.BoolPointerValue(board.CanEdit),
		IsValid:   types.BoolPointerValue(board.IsValid),
	}
	if board.Revision != nil {
		out.Revision = types.Int64Value(int64(*board.Revision))
	}

	if !cfg.ID.IsNull() && !cfg.ID.IsUnknown() {
		if !strings.EqualFold(cfg.ID.ValueString(), boardID) {
			diags.AddError("reading board", fmt.Sprintf("asked for board id %q, the service returned board %q", cfg.ID.ValueString(), boardID))
			return out, diags
		}
		out.ID = cfg.ID
	}
	if !cfg.Name.IsNull() && !cfg.Name.IsUnknown() {
		if board.Name == nil || !strings.EqualFold(cfg.Name.ValueString(), *board.Name) {
			diags.AddError("reading board", fmt.Sprintf("asked for board named %q, the service returned board %q", cfg.Name.ValueString(), converter.ToString(board.Name, "")))
			return out, diags
		}
		out.Name = cfg.Name
	}

	var d diag.Diagnostics
	allowed := map[string]map[string][]string{}
	if board.AllowedMappings != nil {
		allowed = *board.AllowedMappings
	}
	out.AllowedMappings, d = types.MapValueFrom(ctx, boardDSAllowedMappingsElemType, allowed)
	diags.Append(d...)

	out.Fields = types.ObjectNull(boardDSFieldsAttrTypes)
	if board.Fields != nil {
		out.Fields, d = types.ObjectValueFrom(ctx, boardDSFieldsAttrTypes, boardDSFieldsModel{
			ColumnFieldReferenceName: boardDSFieldRef(board.Fields.ColumnField),
			RowFieldReferenceName:    boardDSFieldRef(board.Fields.RowField),
			DoneFieldReferenceName:   boardDSFieldRef(board.Fields.DoneField),
		})
		diags.Append(d...)
	}

	cols := []boardDSColumnModel{}
	if board.Columns != nil {
		for _, c := range *board.Columns {
			col, cd := boardDSColumn(ctx, c)
			diags.Append(cd...)
			cols = append(cols, col)
		}
	}
	out.Columns, d = types.ListValueFrom(ctx, types.ObjectType{AttrTypes: boardDSColumnAttrTypes}, cols)
	diags.Append(d...)

	rows := []boardDSRowModel{}
	if board.Rows != nil {
		for _, r := range *board.Rows {
			row := boardDSRowModel{
				ID:    types.StringNull(),
				Name:  types.StringPointerValue(r.Name),
				Color: types.StringPointerValue(r.Color),
			}
			if r.Id != nil {
				row.ID = types.StringValue(r.Id.String())
			}
			rows = append(rows, row)
		}
	}
	out.Rows, d = types.ListValueFrom(ctx, types.ObjectType{AttrTypes: boardDSRowAttrTypes}, rows)
	diags.Append(d...)

	return out, diags
}

func boardDSColumn(ctx context.Context, c adowork.BoardColumn) (boardDSColumnModel, diag.Diagnostics) {
	col := boardDSColumnModel{
		ID:          types.StringNull(),
		Name:        types.StringPointerValue(c.Name),
		ColumnType:  types.StringNull(),
		ItemLimit:   types.Int64Null(),
		IsSplit:     types.BoolPointerValue(c.IsSplit),
		Description: types.StringPointerValue(c.Description),
	}
	if c.Id != nil {
		col.ID = types.StringValue(c.Id.String())
	}
	if c.ColumnType != nil {
		col.ColumnType = types.StringValue(string(*c.ColumnType))
	}
	if c.ItemLimit != nil {
		col.ItemLimit = types.Int64Value(int64(*c.ItemLimit))
	}
	mappings := map[string]string{}
	if c.StateMappings != nil {
		mappings = *c.StateMappings
	}
	var diags diag.Diagnostics
	col.StateMappings, diags = types.MapValueFrom(ctx, types.StringType, mappings)
	return col, diags
}

func boardDSFieldRef(f *adowork.FieldReference) types.String {
	if f == nil {
		return types.StringNull()
	}
	return types.StringPointerValue(f.ReferenceName)
}
