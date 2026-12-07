package work

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// boardRowSuggestedValuesOrganizationID is the id of the data source when it reads the
// organization's swimlane names rather than one project's.
const boardRowSuggestedValuesOrganizationID = "organization"

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*BoardRowSuggestedValuesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*BoardRowSuggestedValuesDataSource)(nil)
)

// BoardRowSuggestedValuesDataSource implements the betterado_board_row_suggested_values data
// source: the board row (swimlane) names in use, which the board editor offers when a row is added.
type BoardRowSuggestedValuesDataSource struct {
	client *client.AggregatedClient
}

// NewBoardRowSuggestedValuesDataSource returns a new datasource.DataSource.
func NewBoardRowSuggestedValuesDataSource() datasource.DataSource {
	return &BoardRowSuggestedValuesDataSource{}
}

type boardRowSuggestedValuesModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Values    types.List   `tfsdk:"values"`
}

var boardRowSuggestedValueAttrTypes = map[string]attr.Type{"name": types.StringType}

func (d *BoardRowSuggestedValuesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_board_row_suggested_values"
}

func (d *BoardRowSuggestedValuesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the board row (swimlane) names in use in a project (or, without a project, in the organization): the names the board editor suggests when a row is added.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project id, or `organization` when no project is given.",
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The UUID of the project. Leave it out to read the row names of the whole organization.",
				Validators:  []validator.String{stringvalidator.RegexMatches(boardListsUUIDPattern, "must be a valid UUID")},
			},
			"values": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The suggested row names, in the order the service returns them. Empty when no board of the project has a named row.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "A row name.",
						},
					},
				},
			},
		},
	}
}

func (d *BoardRowSuggestedValuesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	boardListsConfigure(req, resp, &d.client)
}

func (d *BoardRowSuggestedValuesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg boardRowSuggestedValuesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	args := adowork.GetRowSuggestedValuesArgs{}
	id := boardRowSuggestedValuesOrganizationID
	if !cfg.ProjectID.IsNull() && !cfg.ProjectID.IsUnknown() {
		args.Project = converter.String(cfg.ProjectID.ValueString())
		id = cfg.ProjectID.ValueString()
	}
	got, err := d.client.WorkClient.GetRowSuggestedValues(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Reading the suggested row names", err.Error())
		return
	}
	values, diags := boardRowSuggestedValuesList(got)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg.ID = types.StringValue(id)
	cfg.Values = values
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

// boardRowSuggestedValuesList builds the values list of the state.
func boardRowSuggestedValuesList(got *[]adowork.BoardSuggestedValue) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: boardRowSuggestedValueAttrTypes}
	elems := []attr.Value{}
	if got != nil {
		for _, v := range *got {
			obj, diags := types.ObjectValue(boardRowSuggestedValueAttrTypes, map[string]attr.Value{"name": boardListsStringOrNull(v.Name)})
			if diags.HasError() {
				return types.ListNull(elemType), diags
			}
			elems = append(elems, obj)
		}
	}
	return types.ListValue(elemType, elems)
}
