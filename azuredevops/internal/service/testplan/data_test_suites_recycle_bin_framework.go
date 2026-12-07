package testplan

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/testrecyclebin"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TestSuitesRecycleBinDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestSuitesRecycleBinDataSource)(nil)
)

// TestSuitesRecycleBinDataSource is the terraform-plugin-framework implementation of
// the betterado_test_suites_recycle_bin data source: the test suites that were
// deleted and are still held in the Test Plans recycle bin.
type TestSuitesRecycleBinDataSource struct {
	client *client.AggregatedClient
}

// NewTestSuitesRecycleBinDataSource returns a new datasource.DataSource for betterado_test_suites_recycle_bin.
func NewTestSuitesRecycleBinDataSource() datasource.DataSource {
	return &TestSuitesRecycleBinDataSource{}
}

type testSuitesRecycleBinDataModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	PlanID    types.Int64  `tfsdk:"plan_id"`
	SuiteID   types.Int64  `tfsdk:"suite_id"`
	Suites    types.List   `tfsdk:"suites"`
}

func (d *TestSuitesRecycleBinDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_test_suites_recycle_bin"
}

func (d *TestSuitesRecycleBinDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the deleted test suites held in the Test Plans recycle bin of a project: all of them, or only those of one deleted test plan (optionally narrowed to one suite).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source: the project id, followed by `/<plan_id>` and `/<suite_id>` when those are set.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the project whose recycle bin is read.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"plan_id": schema.Int64Attribute{
				Optional:    true,
				Description: "Only list the deleted suites of this deleted test plan.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"suite_id": schema.Int64Attribute{
				Optional:    true,
				Description: "Only list this deleted suite of the deleted test plan `plan_id`. Requires `plan_id`.",
				Validators: []validator.Int64{
					int64validator.AtLeast(1),
					int64validator.AlsoRequires(path.MatchRoot("plan_id")),
				},
			},
			"suites": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "The deleted test suites; empty when the recycle bin holds none.",
				NestedObject: schema.NestedAttributeObject{Attributes: testSuiteListNestedAttributes()},
			},
		},
	}
}

func (d *TestSuitesRecycleBinDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *TestSuitesRecycleBinDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model testSuitesRecycleBinDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := testrecyclebin.ListArgs{Project: model.ProjectID.ValueString()}
	id := model.ProjectID.ValueString()
	if !model.PlanID.IsNull() && !model.PlanID.IsUnknown() {
		plan := int(model.PlanID.ValueInt64())
		args.PlanID = &plan
		id += "/" + strconv.Itoa(plan)
	}
	if !model.SuiteID.IsNull() && !model.SuiteID.IsUnknown() {
		suite := int(model.SuiteID.ValueInt64())
		args.SuiteID = &suite
		id += "/" + strconv.Itoa(suite)
	}

	suites, err := d.client.TestRecycleBinClient.ListDeletedTestSuites(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error listing the deleted test suites", err.Error())
		return
	}

	list, diags := flattenTestSuiteList(ctx, suites)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(id)
	model.Suites = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
