package testplan

import (
	"context"
	"fmt"
	"sort"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TestSuiteEntriesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestSuiteEntriesDataSource)(nil)
)

// Suite entry types, as the service names them.
const (
	testSuiteEntryTypeTestCase = "testCase"
	testSuiteEntryTypeSuite    = "suite"
)

// TestSuiteEntriesDataSource is the terraform-plugin-framework implementation of the
// betterado_test_suite_entries data source.
type TestSuiteEntriesDataSource struct {
	client *client.AggregatedClient
}

// NewTestSuiteEntriesDataSource returns a new datasource.DataSource for betterado_test_suite_entries.
func NewTestSuiteEntriesDataSource() datasource.DataSource {
	return &TestSuiteEntriesDataSource{}
}

func (d *TestSuiteEntriesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_test_suite_entries"
}

func (d *TestSuiteEntriesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the entries of a test suite (its child suites and its test cases) in the order the suite shows them.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project id and the suite id, joined by a slash.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id or name of the project.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"suite_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the parent suite.",
			},
			"entry_type": schema.StringAttribute{
				Optional:    true,
				Description: "Return only entries of this type: testCase or suite. Omit it for both.",
				Validators: []validator.String{
					stringvalidator.OneOf(testSuiteEntryTypeTestCase, testSuiteEntryTypeSuite),
				},
			},
			"entries": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The entries of the suite, ordered by sequence number.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":              schema.StringAttribute{Computed: true, Description: "The id of the test case or of the child suite."},
						"entry_type":      schema.StringAttribute{Computed: true, Description: "testCase or suite."},
						"sequence_number": schema.Int64Attribute{Computed: true, Description: "The position of the entry in the suite."},
						"suite_id":        schema.StringAttribute{Computed: true, Description: "The id of the suite holding the entry."},
					},
				},
			},
		},
	}
}

func (d *TestSuiteEntriesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// testSuiteEntriesItemModel is one entry of the entries attribute.
type testSuiteEntriesItemModel struct {
	ID             types.String `tfsdk:"id"`
	EntryType      types.String `tfsdk:"entry_type"`
	SequenceNumber types.Int64  `tfsdk:"sequence_number"`
	SuiteID        types.String `tfsdk:"suite_id"`
}

// testSuiteEntriesModel is the Terraform state model for betterado_test_suite_entries.
type testSuiteEntriesModel struct {
	ID        types.String                `tfsdk:"id"`
	ProjectID types.String                `tfsdk:"project_id"`
	SuiteID   types.String                `tfsdk:"suite_id"`
	EntryType types.String                `tfsdk:"entry_type"`
	Entries   []testSuiteEntriesItemModel `tfsdk:"entries"`
}

func (d *TestSuiteEntriesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model testSuiteEntriesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	suiteID, err := strconv.Atoi(model.SuiteID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid suite_id", fmt.Sprintf("suite_id must be a numeric string: %s", err.Error()))
		return
	}

	args := testplan.GetSuiteEntriesArgs{Project: &projectID, SuiteId: &suiteID}
	if !model.EntryType.IsNull() && !model.EntryType.IsUnknown() {
		entryType := testplan.SuiteEntryTypes(model.EntryType.ValueString())
		args.SuiteEntryType = &entryType
	}
	entries, err := d.client.TestPlanClient.GetSuiteEntries(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading test suite entries", err.Error())
		return
	}

	model.ID = types.StringValue(projectID + "/" + strconv.Itoa(suiteID))
	model.Entries = flattenTestSuiteEntriesList(entries)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// testSuiteEntriesSorted returns the entries ordered by sequence number (the order the
// suite shows them); entries without a number keep their relative order at the end.
func testSuiteEntriesSorted(entries *[]testplan.SuiteEntry) []testplan.SuiteEntry {
	if entries == nil {
		return nil
	}
	sorted := append([]testplan.SuiteEntry(nil), *entries...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i].SequenceNumber, sorted[j].SequenceNumber
		switch {
		case a == nil:
			return false
		case b == nil:
			return true
		default:
			return *a < *b
		}
	})
	return sorted
}

// flattenTestSuiteEntriesList maps the API response to the state entries.
func flattenTestSuiteEntriesList(entries *[]testplan.SuiteEntry) []testSuiteEntriesItemModel {
	sorted := testSuiteEntriesSorted(entries)
	items := make([]testSuiteEntriesItemModel, 0, len(sorted))
	for _, e := range sorted {
		item := testSuiteEntriesItemModel{
			ID:             types.StringValue(""),
			EntryType:      types.StringValue(""),
			SequenceNumber: types.Int64Value(0),
			SuiteID:        types.StringValue(""),
		}
		if e.Id != nil {
			item.ID = types.StringValue(strconv.Itoa(*e.Id))
		}
		if e.SuiteEntryType != nil {
			item.EntryType = types.StringValue(string(*e.SuiteEntryType))
		}
		if e.SequenceNumber != nil {
			item.SequenceNumber = types.Int64Value(int64(*e.SequenceNumber))
		}
		if e.SuiteId != nil {
			item.SuiteID = types.StringValue(strconv.Itoa(*e.SuiteId))
		}
		items = append(items, item)
	}
	return items
}
