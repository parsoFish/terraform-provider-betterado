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
	_ datasource.DataSource              = (*TestRunAttachmentsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestRunAttachmentsDataSource)(nil)
)

// TestRunAttachmentsDataSource is the framework data source for
// betterado_test_run_attachments: the attachment metadata of one test run.
type TestRunAttachmentsDataSource struct {
	client *client.AggregatedClient
}

// NewTestRunAttachmentsDataSource returns the data source for betterado_test_run_attachments.
func NewTestRunAttachmentsDataSource() datasource.DataSource {
	return &TestRunAttachmentsDataSource{}
}

// testRunAttachmentsModel is the state model for betterado_test_run_attachments.
type testRunAttachmentsModel struct {
	ID          types.String         `tfsdk:"id"`
	ProjectID   types.String         `tfsdk:"project_id"`
	RunID       types.String         `tfsdk:"run_id"`
	Attachments []testAttachmentItem `tfsdk:"attachments"`
}

func (d *TestRunAttachmentsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_test_run_attachments"
}

func (d *TestRunAttachmentsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the attachments (metadata only: id, file name, size, created date, comment, type) of an Azure DevOps test run.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The data source ID, `<project_id>/<run_id>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project that owns the test run.",
			},
			"run_id": schema.StringAttribute{
				Required:    true,
				Description: "The numeric ID of the test run.",
			},
			"attachments": testAttachmentListAttribute("The attachments of the test run."),
		},
	}
}

func (d *TestRunAttachmentsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := testListConfigure(req, resp); agg != nil {
		d.client = agg
	}
}

func (d *TestRunAttachmentsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}

	var config testRunAttachmentsModel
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

	attachments, err := d.client.TestClient.GetTestRunAttachments(ctx, test.GetTestRunAttachmentsArgs{
		Project: &projectID,
		RunId:   &runID,
	})
	if err != nil {
		if utils.ResponseWasStatusCode(err, http.StatusNotFound) {
			resp.Diagnostics.AddError("Test run not found", fmt.Sprintf("No test run found with id %d in project %s", runID, projectID))
			return
		}
		resp.Diagnostics.AddError("Error listing test run attachments", fmt.Sprintf("Listing attachments of test run %d in project %s failed: %v", runID, projectID, err))
		return
	}

	state := testRunAttachmentsModel{
		ID:          types.StringValue(fmt.Sprintf("%s/%d", projectID, runID)),
		ProjectID:   config.ProjectID,
		RunID:       config.RunID,
		Attachments: flattenTestAttachmentItems(attachments),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
