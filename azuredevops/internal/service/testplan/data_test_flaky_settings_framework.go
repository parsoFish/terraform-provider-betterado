package testplan

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TestFlakySettingsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestFlakySettingsDataSource)(nil)
)

// TestFlakySettingsDataSource is the terraform-plugin-framework implementation of
// data.betterado_test_flaky_settings: the flaky test settings a project holds, whoever
// manages them.
type TestFlakySettingsDataSource struct {
	client *client.AggregatedClient
}

// NewTestFlakySettingsDataSource returns a new datasource.DataSource.
func NewTestFlakySettingsDataSource() datasource.DataSource {
	return &TestFlakySettingsDataSource{}
}

func (d *TestFlakySettingsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_test_flaky_settings"
}

func (d *TestFlakySettingsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the flaky test settings of an Azure DevOps project. A value the service does not report is null.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project id.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the project.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"flaky_detection_type": schema.StringAttribute{
				Computed:    true,
				Description: "How flaky tests are detected: `system` or `custom`.",
			},
			"all_pipelines_allowed": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether flaky detection covers every pipeline of the project.",
			},
			"allowed_pipeline_ids": schema.SetAttribute{
				Computed:    true,
				ElementType: types.Int64Type,
				Description: "Definition ids of the pipelines flaky detection covers when `all_pipelines_allowed` is false.",
			},
			"flaky_in_summary_report": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the test summary report counts flaky tests separately.",
			},
			"manual_mark_unmark_flaky": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether users may mark and unmark a test as flaky by hand.",
			},
			"is_flaky_bug_created": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether a bug is created for a test marked flaky.",
			},
			"advanced_system_detection_mode": schema.StringAttribute{
				Computed:    true,
				Description: "The advanced system detection mode the service reports, for example `disabled`.",
			},
		},
	}
}

func (d *TestFlakySettingsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *TestFlakySettingsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model testFlakySettingsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := model.ProjectID.ValueString()

	got, err := d.client.TestFlakySettingsClient.GetFlakySettings(ctx, projectID)
	if err != nil {
		resp.Diagnostics.AddError("reading the flaky test settings", err.Error())
		return
	}
	model.ID = types.StringValue(projectID)
	resp.Diagnostics.Append(testFlakySettingsFlatten(ctx, got, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
