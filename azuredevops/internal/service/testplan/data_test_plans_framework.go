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
	_ datasource.DataSource              = (*TestPlansDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestPlansDataSource)(nil)
)

// testPlansMaxPages bounds the continuation loop so a service that keeps answering
// a token cannot hold a read forever.
const testPlansMaxPages = 1000

// TestPlansDataSource is the terraform-plugin-framework implementation of the
// betterado_test_plans data source: the test plans of a project.
type TestPlansDataSource struct {
	client *client.AggregatedClient
}

// NewTestPlansDataSource returns a new datasource.DataSource for betterado_test_plans.
func NewTestPlansDataSource() datasource.DataSource {
	return &TestPlansDataSource{}
}

func (d *TestPlansDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_test_plans"
}

func (d *TestPlansDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the test plans of a project, optionally filtered by owner or to the active plans.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project id.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id or name of the project.",
			},
			"owner": schema.StringAttribute{
				Optional:    true,
				Description: "Only list plans owned by this identity (id or name).",
			},
			"include_plan_details": schema.BoolAttribute{
				Optional:    true,
				Description: "Ask the service for every property of each plan. Without it the service answers a reduced set and the remaining attributes are null.",
			},
			"filter_active_plans": schema.BoolAttribute{
				Optional:    true,
				Description: "Only list the active plans.",
			},
			"plans": testPlansListNestedAttribute("The test plans, in the order the service returns them."),
		},
	}
}

func (d *TestPlansDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// testPlansDataModel is the Terraform state model for the data source.
type testPlansDataModel struct {
	ID                 types.String `tfsdk:"id"`
	ProjectID          types.String `tfsdk:"project_id"`
	Owner              types.String `tfsdk:"owner"`
	IncludePlanDetails types.Bool   `tfsdk:"include_plan_details"`
	FilterActivePlans  types.Bool   `tfsdk:"filter_active_plans"`
	Plans              types.List   `tfsdk:"plans"`
}

func (d *TestPlansDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model testPlansDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	plans, err := d.testPlansListAll(ctx, projectID, &model)
	if err != nil {
		resp.Diagnostics.AddError("Error reading test plans", err.Error())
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

// testPlansListAll pages through the project's plans with the configured filters.
func (d *TestPlansDataSource) testPlansListAll(ctx context.Context, projectID string, model *testPlansDataModel) ([]testplan.TestPlan, error) {
	args := testplan.GetTestPlansArgs{Project: &projectID}
	if !model.Owner.IsNull() && !model.Owner.IsUnknown() {
		owner := model.Owner.ValueString()
		args.Owner = &owner
	}
	if !model.IncludePlanDetails.IsNull() && !model.IncludePlanDetails.IsUnknown() {
		v := model.IncludePlanDetails.ValueBool()
		args.IncludePlanDetails = &v
	}
	if !model.FilterActivePlans.IsNull() && !model.FilterActivePlans.IsUnknown() {
		v := model.FilterActivePlans.ValueBool()
		args.FilterActivePlans = &v
	}

	all := []testplan.TestPlan{}
	for page := 0; page < testPlansMaxPages; page++ {
		got, err := d.client.TestPlanClient.GetTestPlans(ctx, args)
		if err != nil {
			return nil, err
		}
		if got == nil {
			return all, nil
		}
		all = append(all, got.Value...)
		if got.ContinuationToken == "" {
			return all, nil
		}
		next := got.ContinuationToken
		args.ContinuationToken = &next
	}
	return nil, fmt.Errorf("the service kept returning a continuation token after %d pages of test plans", testPlansMaxPages)
}
