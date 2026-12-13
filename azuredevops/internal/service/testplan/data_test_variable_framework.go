package testplan

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TestVariableDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestVariableDataSource)(nil)
)

// TestVariableDataSource is the terraform-plugin-framework implementation of the
// betterado_test_variable data source: one test variable of a project, found by
// id or by name (so the "Operating System" and "Browser" variables every project
// ships with can be referenced).
type TestVariableDataSource struct {
	client *client.AggregatedClient
}

// NewTestVariableDataSource returns a new datasource.DataSource for betterado_test_variable.
func NewTestVariableDataSource() datasource.DataSource {
	return &TestVariableDataSource{}
}

func (d *TestVariableDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_test_variable"
}

func (d *TestVariableDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads one test variable of a project, by `variable_id` or by `name`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
			},
			"project_id": schema.StringAttribute{
				Required: true,
			},
			"variable_id": schema.StringAttribute{
				Description: "Numeric id of the variable. Exactly one of `variable_id` and `name` is required.",
				Optional:    true,
				Computed:    true,
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(path.MatchRoot("name")),
				},
			},
			"name": schema.StringAttribute{
				Description: "Name of the variable. Exactly one of `variable_id` and `name` is required.",
				Optional:    true,
				Computed:    true,
			},
			"description": schema.StringAttribute{
				Computed: true,
			},
			"allowed_values": schema.ListAttribute{
				Description: "The values the variable can take, in the order the service returns them (sorted).",
				Computed:    true,
				ElementType: types.StringType,
			},
		},
	}
}

func (d *TestVariableDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// testVariableDataModel is the Terraform state model for the
// betterado_test_variable data source.
type testVariableDataModel struct {
	ID            types.String `tfsdk:"id"`
	ProjectID     types.String `tfsdk:"project_id"`
	VariableID    types.String `tfsdk:"variable_id"`
	Name          types.String `tfsdk:"name"`
	Description   types.String `tfsdk:"description"`
	AllowedValues types.List   `tfsdk:"allowed_values"`
}

func (d *TestVariableDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model testVariableDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	var v *testplan.TestVariable
	var err error
	if !model.VariableID.IsNull() && !model.VariableID.IsUnknown() {
		v, err = d.testVariableByID(ctx, projectID, model.VariableID.ValueString())
	} else {
		v, err = d.testVariableByName(ctx, projectID, model.Name.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading test variable", err.Error())
		return
	}

	resp.Diagnostics.Append(flattenTestVariableData(ctx, &model, v)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (d *TestVariableDataSource) testVariableByID(ctx context.Context, projectID, rawID string) (*testplan.TestVariable, error) {
	varID, err := strconv.Atoi(rawID)
	if err != nil || varID <= 0 {
		return nil, fmt.Errorf("variable_id must be a positive numeric string, got %q", rawID)
	}
	v, err := d.client.TestPlanClient.GetTestVariableById(ctx, testplan.GetTestVariableByIdArgs{
		Project:        &projectID,
		TestVariableId: &varID,
	})
	if err != nil {
		if utils.ResponseWasStatusCode(err, http.StatusNotFound) {
			return nil, fmt.Errorf("no test variable with id %d in project %s", varID, projectID)
		}
		return nil, err
	}
	if v == nil {
		return nil, fmt.Errorf("no test variable with id %d in project %s", varID, projectID)
	}
	return v, nil
}

// testVariableByName pages through the project's variables for an exact
// (case-insensitive) name match; the service keeps names unique.
func (d *TestVariableDataSource) testVariableByName(ctx context.Context, projectID, name string) (*testplan.TestVariable, error) {
	var token *string
	for {
		page, err := d.client.TestPlanClient.GetTestVariables(ctx, testplan.GetTestVariablesArgs{
			Project:           &projectID,
			ContinuationToken: token,
		})
		if err != nil {
			return nil, err
		}
		if page == nil {
			break
		}
		for i := range page.Value {
			if strings.EqualFold(converter.ToString(page.Value[i].Name, ""), name) {
				return &page.Value[i], nil
			}
		}
		if page.ContinuationToken == "" {
			break
		}
		next := page.ContinuationToken
		token = &next
	}
	return nil, fmt.Errorf("no test variable named %q in project %s", name, projectID)
}

// flattenTestVariableData maps an API variable to the data source model.
func flattenTestVariableData(ctx context.Context, model *testVariableDataModel, v *testplan.TestVariable) (diags diag.Diagnostics) {
	if v.Id == nil {
		diags.AddError("Test variable has no id", "The service returned a test variable without an id.")
		return diags
	}
	model.ID = types.StringValue(strconv.Itoa(*v.Id))
	model.VariableID = types.StringValue(strconv.Itoa(*v.Id))
	model.Name = types.StringValue(converter.ToString(v.Name, ""))
	model.Description = types.StringValue(converter.ToString(v.Description, ""))

	values := []string{}
	if v.Values != nil {
		values = *v.Values
	}
	list, d := types.ListValueFrom(ctx, types.StringType, values)
	diags.Append(d...)
	model.AllowedValues = list
	return diags
}
