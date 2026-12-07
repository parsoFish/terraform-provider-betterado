package testplan

import (
	"context"
	"fmt"
	"strconv"
	"time"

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
	_ datasource.DataSource              = (*TestSubResultAttachmentsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestSubResultAttachmentsDataSource)(nil)
)

// TestSubResultAttachmentsDataSource is the terraform-plugin-framework implementation of
// the betterado_test_sub_result_attachments data source. It reads the attachment
// metadata only: downloading the content is an imperative operation.
type TestSubResultAttachmentsDataSource struct {
	client *client.AggregatedClient
}

// NewTestSubResultAttachmentsDataSource returns a new datasource.DataSource for betterado_test_sub_result_attachments.
func NewTestSubResultAttachmentsDataSource() datasource.DataSource {
	return &TestSubResultAttachmentsDataSource{}
}

func (d *TestSubResultAttachmentsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_test_sub_result_attachments"
}

func (d *TestSubResultAttachmentsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the metadata of the attachments of a test sub result (id, file name, size, created date). The attachment content is not downloaded.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project id, run id, result id and sub result id, joined by slashes.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id or name of the project.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"run_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the test run that holds the result.",
			},
			"result_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the test result that holds the sub result.",
			},
			"sub_result_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the sub result.",
			},
			"attachments": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The attachments of the sub result, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":              schema.StringAttribute{Computed: true, Description: "The attachment id."},
						"file_name":       schema.StringAttribute{Computed: true, Description: "The file name."},
						"size":            schema.Int64Attribute{Computed: true, Description: "The size in bytes."},
						"created_date":    schema.StringAttribute{Computed: true, Description: "When the attachment was created (RFC 3339), empty when the service does not say."},
						"comment":         schema.StringAttribute{Computed: true, Description: "The comment."},
						"attachment_type": schema.StringAttribute{Computed: true, Description: "The attachment type, for example GeneralAttachment or ConsoleLog."},
						"url":             schema.StringAttribute{Computed: true, Description: "The address the service serves the content from."},
					},
				},
			},
		},
	}
}

func (d *TestSubResultAttachmentsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// testSubResultAttachmentsItemModel is one entry of the attachments attribute.
type testSubResultAttachmentsItemModel struct {
	ID             types.String `tfsdk:"id"`
	FileName       types.String `tfsdk:"file_name"`
	Size           types.Int64  `tfsdk:"size"`
	CreatedDate    types.String `tfsdk:"created_date"`
	Comment        types.String `tfsdk:"comment"`
	AttachmentType types.String `tfsdk:"attachment_type"`
	URL            types.String `tfsdk:"url"`
}

// testSubResultAttachmentsModel is the Terraform state model for betterado_test_sub_result_attachments.
type testSubResultAttachmentsModel struct {
	ID          types.String                        `tfsdk:"id"`
	ProjectID   types.String                        `tfsdk:"project_id"`
	RunID       types.String                        `tfsdk:"run_id"`
	ResultID    types.String                        `tfsdk:"result_id"`
	SubResultID types.String                        `tfsdk:"sub_result_id"`
	Attachments []testSubResultAttachmentsItemModel `tfsdk:"attachments"`
}

func (d *TestSubResultAttachmentsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model testSubResultAttachmentsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	runID, err := strconv.Atoi(model.RunID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid run_id", fmt.Sprintf("run_id must be a numeric string: %s", err.Error()))
		return
	}
	resultID, err := strconv.Atoi(model.ResultID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid result_id", fmt.Sprintf("result_id must be a numeric string: %s", err.Error()))
		return
	}
	subResultID, err := strconv.Atoi(model.SubResultID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid sub_result_id", fmt.Sprintf("sub_result_id must be a numeric string: %s", err.Error()))
		return
	}

	attachments, err := d.client.TestClient.GetTestSubResultAttachments(ctx, test.GetTestSubResultAttachmentsArgs{
		Project:          &projectID,
		RunId:            &runID,
		TestCaseResultId: &resultID,
		TestSubResultId:  &subResultID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading test sub result attachments", err.Error())
		return
	}

	model.ID = types.StringValue(fmt.Sprintf("%s/%d/%d/%d", projectID, runID, resultID, subResultID))
	model.Attachments = flattenTestSubResultAttachments(attachments)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// flattenTestSubResultAttachments maps the API response to the state entries.
func flattenTestSubResultAttachments(attachments *[]test.TestAttachment) []testSubResultAttachmentsItemModel {
	if attachments == nil {
		return []testSubResultAttachmentsItemModel{}
	}
	items := make([]testSubResultAttachmentsItemModel, 0, len(*attachments))
	for _, a := range *attachments {
		item := testSubResultAttachmentsItemModel{
			ID:             types.StringValue(""),
			FileName:       types.StringValue(converter.ToString(a.FileName, "")),
			Size:           types.Int64Value(0),
			CreatedDate:    types.StringValue(""),
			Comment:        types.StringValue(converter.ToString(a.Comment, "")),
			AttachmentType: types.StringValue(""),
			URL:            types.StringValue(converter.ToString(a.Url, "")),
		}
		if a.Id != nil {
			item.ID = types.StringValue(strconv.Itoa(*a.Id))
		}
		if a.Size != nil {
			item.Size = types.Int64Value(int64(*a.Size))
		}
		if a.CreatedDate != nil && !a.CreatedDate.Time.IsZero() {
			item.CreatedDate = types.StringValue(a.CreatedDate.Time.UTC().Format(time.RFC3339))
		}
		if a.AttachmentType != nil {
			item.AttachmentType = types.StringValue(string(*a.AttachmentType))
		}
		items = append(items, item)
	}
	return items
}
