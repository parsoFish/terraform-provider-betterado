package testplan

import (
	"fmt"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// testListPageSize is the page size the list data sources use when the caller
// does not cap the result count: the service pages every list endpoint here
// with $skip/$top, so the data source walks the pages until a short one.
const testListPageSize = 100

// testListMaxPages bounds the page walk so a service that ignores $skip cannot
// loop the provider forever.
const testListMaxPages = 1000

// testListConfigure extracts the aggregated client from the provider data of a
// data source Configure call. It returns nil, with a diagnostic on resp, when
// the provider data has the wrong type; and nil, with nothing on resp, while
// the provider is not yet configured (Terraform calls Configure early).
func testListConfigure(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) *client.AggregatedClient {
	if req.ProviderData == nil {
		return nil
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return nil
	}
	return agg
}

// testListNumericID parses a numeric-string identifier from configuration and
// returns a readable error naming the attribute when it is not a number.
func testListNumericID(attribute, value string) (int, error) {
	n, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("%s must be a numeric string, got %q: %w", attribute, value, err)
	}
	return n, nil
}

// testListTime renders an API timestamp as RFC3339 UTC, or "" when unset.
func testListTime(t *azuredevops.Time) string {
	if t == nil || t.Time.IsZero() {
		return ""
	}
	return t.Time.UTC().Format(time.RFC3339)
}

// testListString dereferences an optional API string, "" when unset.
func testListString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// testListInt64 widens an optional API int, 0 when unset.
func testListInt64(n *int) int64 {
	if n == nil {
		return 0
	}
	return int64(*n)
}

// ── attachment list items (shared by the run and result attachment lists) ──────

// testAttachmentItem is one attachment in a run or result attachment list. It
// carries metadata only; the file content download stays an imperative action.
type testAttachmentItem struct {
	ID             types.String `tfsdk:"id"`
	FileName       types.String `tfsdk:"file_name"`
	Size           types.Int64  `tfsdk:"size"`
	CreatedDate    types.String `tfsdk:"created_date"`
	Comment        types.String `tfsdk:"comment"`
	AttachmentType types.String `tfsdk:"attachment_type"`
	URL            types.String `tfsdk:"url"`
}

// testAttachmentListAttribute is the schema of the `attachments` list of the
// run and result attachment data sources.
func testAttachmentListAttribute(description string) schema.Attribute {
	return schema.ListNestedAttribute{
		Computed:    true,
		Description: description,
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"id":              schema.StringAttribute{Computed: true, Description: "The attachment ID."},
				"file_name":       schema.StringAttribute{Computed: true, Description: "The attachment file name."},
				"size":            schema.Int64Attribute{Computed: true, Description: "The attachment size in bytes."},
				"created_date":    schema.StringAttribute{Computed: true, Description: "When the attachment was created, RFC3339 UTC."},
				"comment":         schema.StringAttribute{Computed: true, Description: "The comment stored with the attachment, empty when the service does not return one."},
				"attachment_type": schema.StringAttribute{Computed: true, Description: "The attachment type when the service returns one, otherwise empty."},
				"url":             schema.StringAttribute{Computed: true, Description: "The REST URL the attachment is served from."},
			},
		},
	}
}

// flattenTestAttachmentItems maps the API attachment list to list items. A nil
// list is an empty one.
func flattenTestAttachmentItems(attachments *[]test.TestAttachment) []testAttachmentItem {
	items := make([]testAttachmentItem, 0)
	if attachments == nil {
		return items
	}
	for i := range *attachments {
		a := &(*attachments)[i]
		item := testAttachmentItem{
			ID:          types.StringValue(""),
			FileName:    types.StringValue(testListString(a.FileName)),
			Size:        types.Int64Value(0),
			CreatedDate: types.StringValue(testListTime(a.CreatedDate)),
			Comment:     types.StringValue(testListString(a.Comment)),
			URL:         types.StringValue(testListString(a.Url)),
		}
		item.AttachmentType = types.StringValue(testAttachmentTypeString(a.AttachmentType))
		if a.Id != nil {
			item.ID = types.StringValue(strconv.Itoa(*a.Id))
		}
		if a.Size != nil {
			item.Size = types.Int64Value(int64(*a.Size))
		}
		items = append(items, item)
	}
	return items
}

// testAttachmentTypeString renders an optional attachment type, "" when unset.
func testAttachmentTypeString(t *test.AttachmentType) string {
	if t == nil {
		return ""
	}
	return string(*t)
}
