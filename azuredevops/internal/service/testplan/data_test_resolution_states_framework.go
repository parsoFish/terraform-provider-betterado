package testplan

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TestResolutionStatesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestResolutionStatesDataSource)(nil)
)

// TestResolutionStatesDataSource is the terraform-plugin-framework implementation of the
// betterado_test_resolution_states data source: the resolution states a project's failed
// test results can be tagged with.
type TestResolutionStatesDataSource struct {
	client *client.AggregatedClient
}

// NewTestResolutionStatesDataSource returns a new datasource.DataSource for betterado_test_resolution_states.
func NewTestResolutionStatesDataSource() datasource.DataSource {
	return &TestResolutionStatesDataSource{}
}

func (d *TestResolutionStatesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_test_resolution_states"
}

// testResolutionStatesAttrTypes is the element type of the resolution_states list.
var testResolutionStatesAttrTypes = map[string]attr.Type{
	"id":   types.Int64Type,
	"name": types.StringType,
}

func (d *TestResolutionStatesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the resolution states (Needs investigation, Product issue, ...) a project's failed test results can be tagged with.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project id.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id or name of the project.",
			},
			"resolution_states": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The resolution states, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.Int64Attribute{
							Computed:    true,
							Description: "The resolution state id.",
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The resolution state name.",
						},
					},
				},
			},
		},
	}
}

func (d *TestResolutionStatesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// testResolutionStatesDataModel is the Terraform state model for the data source.
type testResolutionStatesDataModel struct {
	ID               types.String `tfsdk:"id"`
	ProjectID        types.String `tfsdk:"project_id"`
	ResolutionStates types.List   `tfsdk:"resolution_states"`
}

func (d *TestResolutionStatesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model testResolutionStatesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	states, err := d.client.TestLookupsClient.GetResolutionStates(d.client.Ctx, projectID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading test resolution states", err.Error())
		return
	}

	list, diags := flattenTestResolutionStates(states)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(projectID)
	model.ResolutionStates = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// flattenTestResolutionStates maps the API resolution states to the resolution_states list.
func flattenTestResolutionStates(states []test.TestResolutionState) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: testResolutionStatesAttrTypes}
	elems := make([]attr.Value, 0, len(states))
	for _, item := range states {
		obj, diags := types.ObjectValue(testResolutionStatesAttrTypes, map[string]attr.Value{
			"id":   types.Int64Value(int64(converter.ToInt(item.Id, 0))),
			"name": types.StringValue(converter.ToString(item.Name, "")),
		})
		if diags.HasError() {
			return types.ListNull(elemType), diags
		}
		elems = append(elems, obj)
	}
	return types.ListValue(elemType, elems)
}
