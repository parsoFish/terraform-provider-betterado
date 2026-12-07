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
	_ datasource.DataSource              = (*TestFailureTypesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestFailureTypesDataSource)(nil)
)

// TestFailureTypesDataSource is the terraform-plugin-framework implementation of the
// betterado_test_failure_types data source: the failure types a project's test
// results can be tagged with.
type TestFailureTypesDataSource struct {
	client *client.AggregatedClient
}

// NewTestFailureTypesDataSource returns a new datasource.DataSource for betterado_test_failure_types.
func NewTestFailureTypesDataSource() datasource.DataSource {
	return &TestFailureTypesDataSource{}
}

func (d *TestFailureTypesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_test_failure_types"
}

// testFailureTypesAttrTypes is the element type of the failure_types list.
var testFailureTypesAttrTypes = map[string]attr.Type{
	"id":   types.Int64Type,
	"name": types.StringType,
}

func (d *TestFailureTypesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the failure types (None, Regression, New Issue, ...) a project's test results can be tagged with.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project id.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id or name of the project.",
			},
			"failure_types": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The failure types, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.Int64Attribute{
							Computed:    true,
							Description: "The failure type id.",
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The failure type name.",
						},
					},
				},
			},
		},
	}
}

func (d *TestFailureTypesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// testFailureTypesDataModel is the Terraform state model for the data source.
type testFailureTypesDataModel struct {
	ID           types.String `tfsdk:"id"`
	ProjectID    types.String `tfsdk:"project_id"`
	FailureTypes types.List   `tfsdk:"failure_types"`
}

func (d *TestFailureTypesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model testFailureTypesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	found, err := d.client.TestLookupsClient.GetFailureTypes(d.client.Ctx, projectID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading test failure types", err.Error())
		return
	}

	list, diags := flattenTestFailureTypes(found)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(projectID)
	model.FailureTypes = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// flattenTestFailureTypes maps the API failure types to the failure_types list.
func flattenTestFailureTypes(found []test.TestFailureType) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: testFailureTypesAttrTypes}
	elems := make([]attr.Value, 0, len(found))
	for _, item := range found {
		obj, diags := types.ObjectValue(testFailureTypesAttrTypes, map[string]attr.Value{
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
