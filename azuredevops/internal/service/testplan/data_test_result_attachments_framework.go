package testplan

import (
	"context"
	"fmt"
	"net/http"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TestResultAttachmentsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestResultAttachmentsDataSource)(nil)
)

// TestResultAttachmentsDataSource is the framework data source for
// betterado_test_result_attachments: the attachment metadata of one test result.
type TestResultAttachmentsDataSource struct {
	client *client.AggregatedClient
}

// NewTestResultAttachmentsDataSource returns the data source for betterado_test_result_attachments.
func NewTestResultAttachmentsDataSource() datasource.DataSource {
	return &TestResultAttachmentsDataSource{}
}

// testResultAttachmentsModel is the state model for betterado_test_result_attachments.
type testResultAttachmentsModel struct {
	ID          types.String         `tfsdk:"id"`
	ProjectID   types.String         `tfsdk:"project_id"`
	RunID       types.String         `tfsdk:"run_id"`
	ResultID    types.String         `tfsdk:"result_id"`
	Attachments []testAttachmentItem `tfsdk:"attachments"`
}

func (d *TestResultAttachmentsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_test_result_attachments"
}

func (d *TestResultAttachmentsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the attachments (metadata only: id, file name, size, created date, comment, type) of one result of an Azure DevOps test run.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The data source ID, `<project_id>/<run_id>/<result_id>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project that owns the test run.",
			},
			"run_id": schema.StringAttribute{
				Required:    true,
				Description: "The numeric ID of the test run that holds the result.",
			},
			"result_id": schema.StringAttribute{
				Required:    true,
				Description: "The numeric ID of the test result.",
			},
			"attachments": testAttachmentListAttribute("The attachments of the test result."),
		},
	}
}

func (d *TestResultAttachmentsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := testListConfigure(req, resp); agg != nil {
		d.client = agg
	}
}

func (d *TestResultAttachmentsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}

	var config testResultAttachmentsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := config.ProjectID.ValueString()
	runID, err := testListNumericID("run_id", config.RunID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid run_id", err.Error())
		return
	}
	resultID, err := testListNumericID("result_id", config.ResultID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid result_id", err.Error())
		return
	}

	attachments, err := d.client.TestClient.GetTestResultAttachments(ctx, test.GetTestResultAttachmentsArgs{
		Project:          &projectID,
		RunId:            &runID,
		TestCaseResultId: &resultID,
	})
	if err != nil {
		if utils.ResponseWasStatusCode(err, http.StatusNotFound) {
			resp.Diagnostics.AddError("Test result not found", fmt.Sprintf("No test result found with id %d in run %d, project %s", resultID, runID, projectID))
			return
		}
		resp.Diagnostics.AddError("Error listing test result attachments", fmt.Sprintf("Listing attachments of test result %d in run %d, project %s failed: %v", resultID, runID, projectID, err))
		return
	}

	state := testResultAttachmentsModel{
		ID:          types.StringValue(fmt.Sprintf("%s/%d/%d", projectID, runID, resultID)),
		ProjectID:   config.ProjectID,
		RunID:       config.RunID,
		ResultID:    config.ResultID,
		Attachments: flattenTestAttachmentItems(attachments),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
