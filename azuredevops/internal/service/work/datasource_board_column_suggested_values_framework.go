package work

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// boardColumnSuggestedValuesOrganizationID is the id of the data source when it reads the
// organization's column names rather than one project's.
const boardColumnSuggestedValuesOrganizationID = "organization"

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*BoardColumnSuggestedValuesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*BoardColumnSuggestedValuesDataSource)(nil)
)

// BoardColumnSuggestedValuesDataSource implements the betterado_board_column_suggested_values
// data source: the board column names in use, which the board editor offers when a column is added.
type BoardColumnSuggestedValuesDataSource struct {
	client *client.AggregatedClient
}

// NewBoardColumnSuggestedValuesDataSource returns a new datasource.DataSource.
func NewBoardColumnSuggestedValuesDataSource() datasource.DataSource {
	return &BoardColumnSuggestedValuesDataSource{}
}

type boardColumnSuggestedValuesModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Values    types.List   `tfsdk:"values"`
}

var boardColumnSuggestedValueAttrTypes = map[string]attr.Type{"name": types.StringType}

func (d *BoardColumnSuggestedValuesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_board_column_suggested_values"
}

func (d *BoardColumnSuggestedValuesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the board column names in use in a project (or, without a project, in the organization): the names the board editor suggests when a column is added.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project id, or `organization` when no project is given.",
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The UUID of the project. Leave it out to read the column names of the whole organization.",
				Validators:  []validator.String{stringvalidator.RegexMatches(boardChartUUIDPattern, "must be a valid UUID")},
			},
			"values": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The suggested column names, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "A column name.",
						},
					},
				},
			},
		},
	}
}

func (d *BoardColumnSuggestedValuesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = agg
}

func (d *BoardColumnSuggestedValuesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg boardColumnSuggestedValuesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	args := work.GetColumnSuggestedValuesArgs{}
	id := boardColumnSuggestedValuesOrganizationID
	if !cfg.ProjectID.IsNull() && !cfg.ProjectID.IsUnknown() {
		args.Project = converter.String(cfg.ProjectID.ValueString())
		id = cfg.ProjectID.ValueString()
	}
	got, err := d.client.WorkClient.GetColumnSuggestedValues(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Reading the suggested column names", err.Error())
		return
	}
	values, diags := boardColumnSuggestedValuesList(got)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg.ID = types.StringValue(id)
	cfg.Values = values
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

// boardColumnSuggestedValuesList builds the values list of the state.
func boardColumnSuggestedValuesList(got *[]work.BoardSuggestedValue) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: boardColumnSuggestedValueAttrTypes}
	elems := []attr.Value{}
	if got != nil {
		for _, v := range *got {
			name := types.StringNull()
			if v.Name != nil {
				name = types.StringValue(*v.Name)
			}
			obj, diags := types.ObjectValue(boardColumnSuggestedValueAttrTypes, map[string]attr.Value{"name": name})
			if diags.HasError() {
				return types.ListNull(elemType), diags
			}
			elems = append(elems, obj)
		}
	}
	return types.ListValue(elemType, elems)
}
