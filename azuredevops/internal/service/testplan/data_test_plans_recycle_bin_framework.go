package testplan

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TestPlansRecycleBinDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestPlansRecycleBinDataSource)(nil)
)

// TestPlansRecycleBinDataSource is the terraform-plugin-framework implementation of the
// betterado_test_plans_recycle_bin data source: the deleted test plans of a project
// that can still be restored.
type TestPlansRecycleBinDataSource struct {
	client *client.AggregatedClient
}

// NewTestPlansRecycleBinDataSource returns a new datasource.DataSource for betterado_test_plans_recycle_bin.
func NewTestPlansRecycleBinDataSource() datasource.DataSource {
	return &TestPlansRecycleBinDataSource{}
}

func (d *TestPlansRecycleBinDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_test_plans_recycle_bin"
}

func (d *TestPlansRecycleBinDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the deleted test plans of a project that are still in the recycle bin.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project id.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id or name of the project.",
			},
			"plans": testPlansListNestedAttribute("The deleted test plans, in the order the service returns them."),
		},
	}
}

func (d *TestPlansRecycleBinDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// testPlansRecycleBinDataModel is the Terraform state model for the data source.
type testPlansRecycleBinDataModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Plans     types.List   `tfsdk:"plans"`
}

func (d *TestPlansRecycleBinDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model testPlansRecycleBinDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	plans, err := d.testPlansRecycleBinListAll(ctx, projectID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the test plan recycle bin", err.Error())
		return
	}

	list, diags := flattenTestPlansList(plans)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(projectID)
	model.Plans = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// testPlansRecycleBinListAll pages through the deleted plans of the project.
func (d *TestPlansRecycleBinDataSource) testPlansRecycleBinListAll(ctx context.Context, projectID string) ([]testplan.TestPlan, error) {
	all := []testplan.TestPlan{}
	token := ""
	for page := 0; page < testPlansMaxPages; page++ {
		got, err := d.client.TestPlanRecycleBinClient.ListDeletedTestPlans(ctx, projectID, token)
		if err != nil {
			return nil, err
		}
		if got == nil {
			return all, nil
		}
		all = append(all, got.Plans...)
		if got.ContinuationToken == "" {
			return all, nil
		}
		token = got.ContinuationToken
	}
	return nil, fmt.Errorf("the service kept returning a continuation token after %d pages of deleted test plans", testPlansMaxPages)
}
