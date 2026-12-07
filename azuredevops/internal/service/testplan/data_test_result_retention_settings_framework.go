package testplan

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TestResultRetentionSettingsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestResultRetentionSettingsDataSource)(nil)
)

// TestResultRetentionSettingsDataSource is the terraform-plugin-framework implementation
// of data.betterado_test_result_retention_settings: the retention settings a project
// holds, whoever manages them.
type TestResultRetentionSettingsDataSource struct {
	client *client.AggregatedClient
}

// NewTestResultRetentionSettingsDataSource returns a new datasource.DataSource.
func NewTestResultRetentionSettingsDataSource() datasource.DataSource {
	return &TestResultRetentionSettingsDataSource{}
}

func (d *TestResultRetentionSettingsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_test_result_retention_settings"
}

func (d *TestResultRetentionSettingsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the test result retention settings of an Azure DevOps project.",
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
			"automated_results_retention_duration": schema.Int64Attribute{
				Computed:    true,
				Description: "Days automated test results are kept.",
			},
			"manual_results_retention_duration": schema.Int64Attribute{
				Computed:    true,
				Description: "Days manual test results are kept.",
			},
			"last_updated_by": schema.StringAttribute{
				Computed:    true,
				Description: "Display name of the identity that last changed the settings.",
			},
			"last_updated_date": schema.StringAttribute{
				Computed:    true,
				Description: "When the settings were last changed (RFC 3339).",
			},
		},
	}
}

func (d *TestResultRetentionSettingsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *TestResultRetentionSettingsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model testResultRetentionSettingsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := model.ProjectID.ValueString()

	got, err := d.client.TestClient.GetResultRetentionSettings(ctx, test.GetResultRetentionSettingsArgs{Project: converter.String(projectID)})
	if err != nil {
		resp.Diagnostics.AddError("reading the test result retention settings", err.Error())
		return
	}
	model.ID = types.StringValue(projectID)
	testResultRetentionFlatten(got, &model)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
