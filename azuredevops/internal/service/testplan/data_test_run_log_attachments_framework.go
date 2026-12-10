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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testresults"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TestRunLogAttachmentsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestRunLogAttachmentsDataSource)(nil)
)

// TestRunLogAttachmentsDataSource is the framework data source for
// betterado_test_run_log_attachments: the log-store attachment metadata of one
// test run (testresults area, vstmr host).
type TestRunLogAttachmentsDataSource struct {
	client *client.AggregatedClient
}

// NewTestRunLogAttachmentsDataSource returns the data source for betterado_test_run_log_attachments.
func NewTestRunLogAttachmentsDataSource() datasource.DataSource {
	return &TestRunLogAttachmentsDataSource{}
}

// testRunLogAttachmentItem is one log-store attachment. The log store keys
// attachments by file name, so there is no numeric id.
type testRunLogAttachmentItem struct {
	FileName       types.String `tfsdk:"file_name"`
	Size           types.Int64  `tfsdk:"size"`
	CreatedDate    types.String `tfsdk:"created_date"`
	Comment        types.String `tfsdk:"comment"`
	AttachmentType types.String `tfsdk:"attachment_type"`
	URL            types.String `tfsdk:"url"`
}

// testRunLogAttachmentsModel is the state model for betterado_test_run_log_attachments.
type testRunLogAttachmentsModel struct {
	ID          types.String               `tfsdk:"id"`
	ProjectID   types.String               `tfsdk:"project_id"`
	RunID       types.String               `tfsdk:"run_id"`
	Attachments []testRunLogAttachmentItem `tfsdk:"attachments"`
}

func (d *TestRunLogAttachmentsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_test_run_log_attachments"
}

func (d *TestRunLogAttachmentsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the log-store attachments (metadata only: file name, size, created date, comment, type) of an Azure DevOps test run.",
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
			"attachments": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The log-store attachments of the test run.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"file_name":       schema.StringAttribute{Computed: true, Description: "The attachment file name."},
						"size":            schema.Int64Attribute{Computed: true, Description: "The attachment size in bytes."},
						"created_date":    schema.StringAttribute{Computed: true, Description: "When the attachment was created, RFC3339 UTC."},
						"comment":         schema.StringAttribute{Computed: true, Description: "The comment stored with the attachment, empty when the service does not return one."},
						"attachment_type": schema.StringAttribute{Computed: true, Description: "The attachment type when the service returns one, otherwise empty."},
						"url":             schema.StringAttribute{Computed: true, Description: "The REST URL the attachment is served from."},
					},
				},
			},
		},
	}
}

func (d *TestRunLogAttachmentsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := testListConfigure(req, resp); agg != nil {
		d.client = agg
	}
}

func (d *TestRunLogAttachmentsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}

	var config testRunLogAttachmentsModel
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

	attachments, err := d.client.TestResultsClient.GetTestRunLogStoreAttachments(ctx, testresults.GetTestRunLogStoreAttachmentsArgs{
		Project: &projectID,
		RunId:   &runID,
	})
	if err != nil {
		if utils.ResponseWasStatusCode(err, http.StatusNotFound) {
			resp.Diagnostics.AddError("Test run not found", fmt.Sprintf("No test run found with id %d in project %s", runID, projectID))
			return
		}
		resp.Diagnostics.AddError("Error listing test run log attachments", fmt.Sprintf("Listing log-store attachments of test run %d in project %s failed: %v", runID, projectID, err))
		return
	}

	state := testRunLogAttachmentsModel{
		ID:          types.StringValue(fmt.Sprintf("%s/%d", projectID, runID)),
		ProjectID:   config.ProjectID,
		RunID:       config.RunID,
		Attachments: flattenTestRunLogAttachmentItems(attachments),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// flattenTestRunLogAttachmentItems maps the API log-store attachment list to
// list items. A nil list is an empty one.
func flattenTestRunLogAttachmentItems(attachments *[]test.TestLogStoreAttachment) []testRunLogAttachmentItem {
	items := make([]testRunLogAttachmentItem, 0)
	if attachments == nil {
		return items
	}
	for i := range *attachments {
		a := &(*attachments)[i]
		item := testRunLogAttachmentItem{
			FileName:       types.StringValue(testListString(a.FileName)),
			Size:           types.Int64Value(0),
			CreatedDate:    types.StringValue(testListTime(a.CreatedDate)),
			Comment:        types.StringValue(testListString(a.Comment)),
			AttachmentType: types.StringValue(testAttachmentTypeString(a.AttachmentType)),
			URL:            types.StringValue(testListString(a.Url)),
		}
		if a.Size != nil {
			item.Size = types.Int64Value(int64(*a.Size))
		}
		items = append(items, item)
	}
	return items
}
