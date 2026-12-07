package testplan

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TestVariablesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestVariablesDataSource)(nil)
)

// testVariablesMaxPages bounds the continuation-token loop so a service that keeps
// answering a token cannot hold a plan forever.
const testVariablesMaxPages = 1000

// TestVariablesDataSource is the terraform-plugin-framework implementation of the
// betterado_test_variables data source.
type TestVariablesDataSource struct {
	client *client.AggregatedClient
}

// NewTestVariablesDataSource returns a new datasource.DataSource for betterado_test_variables.
func NewTestVariablesDataSource() datasource.DataSource {
	return &TestVariablesDataSource{}
}

func (d *TestVariablesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_test_variables"
}

func (d *TestVariablesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the test variables of a project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project id.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id or name of the project.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"variables": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The test variables of the project, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":             schema.StringAttribute{Computed: true, Description: "The test variable id."},
						"name":           schema.StringAttribute{Computed: true, Description: "The test variable name."},
						"description":    schema.StringAttribute{Computed: true, Description: "The description."},
						"allowed_values": schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The values the variable can take."},
					},
				},
			},
		},
	}
}

func (d *TestVariablesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// testVariablesItemModel is one entry of the variables attribute.
type testVariablesItemModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	Description   types.String `tfsdk:"description"`
	AllowedValues types.List   `tfsdk:"allowed_values"`
}

// testVariablesModel is the Terraform state model for betterado_test_variables.
type testVariablesModel struct {
	ID        types.String             `tfsdk:"id"`
	ProjectID types.String             `tfsdk:"project_id"`
	Variables []testVariablesItemModel `tfsdk:"variables"`
}

func (d *TestVariablesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model testVariablesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	variables, err := listTestVariablesAllPages(ctx, d.client.TestPlanClient, projectID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading test variables", err.Error())
		return
	}

	items, diags := flattenTestVariablesList(ctx, variables)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(projectID)
	model.Variables = items
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// listTestVariablesAllPages follows the continuation token until the service has
// returned every variable.
func listTestVariablesAllPages(ctx context.Context, c testplan.Client, projectID string) ([]testplan.TestVariable, error) {
	var all []testplan.TestVariable
	var token *string
	for page := 0; page < testVariablesMaxPages; page++ {
		res, err := c.GetTestVariables(ctx, testplan.GetTestVariablesArgs{
			Project:           &projectID,
			ContinuationToken: token,
		})
		if err != nil {
			return nil, err
		}
		if res == nil {
			return all, nil
		}
		all = append(all, res.Value...)
		if res.ContinuationToken == "" {
			return all, nil
		}
		next := res.ContinuationToken
		token = &next
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	return nil, fmt.Errorf("the service kept returning a continuation token after %d pages", testVariablesMaxPages)
}

// flattenTestVariablesList maps the API response to the state entries.
func flattenTestVariablesList(ctx context.Context, variables []testplan.TestVariable) ([]testVariablesItemModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	items := make([]testVariablesItemModel, 0, len(variables))
	for _, v := range variables {
		values := []string{}
		if v.Values != nil {
			values = *v.Values
		}
		list, d := types.ListValueFrom(ctx, types.StringType, values)
		diags.Append(d...)
		id := ""
		if v.Id != nil {
			id = strconv.Itoa(*v.Id)
		}
		items = append(items, testVariablesItemModel{
			ID:            types.StringValue(id),
			Name:          types.StringValue(converter.ToString(v.Name, "")),
			Description:   types.StringValue(converter.ToString(v.Description, "")),
			AllowedValues: list,
		})
	}
	return items, diags
}
