package testplan

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ resource.Resource                   = (*TestSuiteEntryOrderResource)(nil)
	_ resource.ResourceWithConfigure      = (*TestSuiteEntryOrderResource)(nil)
	_ resource.ResourceWithImportState    = (*TestSuiteEntryOrderResource)(nil)
	_ resource.ResourceWithValidateConfig = (*TestSuiteEntryOrderResource)(nil)
)

// TestSuiteEntryOrderResource is the terraform-plugin-framework implementation of
// betterado_test_suite_entry_order: the order of the child suites and test cases of a
// test suite. There is one per suite; creating it records the order the suite has, and
// destroying it puts that order back.
type TestSuiteEntryOrderResource struct {
	client *client.AggregatedClient
}

// NewTestSuiteEntryOrderResource returns a new resource.Resource for betterado_test_suite_entry_order.
func NewTestSuiteEntryOrderResource() resource.Resource {
	return &TestSuiteEntryOrderResource{}
}

func (r *TestSuiteEntryOrderResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_test_suite_entry_order"
}

// testSuiteEntryOrderEntryAttrTypes is the object type of one entries element.
var testSuiteEntryOrderEntryAttrTypes = map[string]attr.Type{
	"id":         types.StringType,
	"entry_type": types.StringType,
}

func (r *TestSuiteEntryOrderResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the order of the entries (child suites and test cases) of a test suite. " +
			"A suite always has an order, so creating the resource adopts it (it records the current order) and destroying the " +
			"resource restores the recorded order; a resource that was imported has no recorded order and leaves the suite as it is. " +
			"The list must name every entry of the suite.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The project id and the suite id, joined by a slash.",
				PlanModifiers: []planmodifier.String{tpUseStateForUnknown{}},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The id or name of the project. Changing it forces a new resource.",
				PlanModifiers: []planmodifier.String{tpRequiresReplace{}},
			},
			"suite_id": schema.StringAttribute{
				Required:      true,
				Description:   "The id of the suite whose entries are ordered. Changing it forces a new resource.",
				PlanModifiers: []planmodifier.String{tpRequiresReplace{}},
			},
			"entries": schema.ListNestedAttribute{
				Required:    true,
				Description: "Every entry of the suite, in the order the suite shows them.",
				Validators:  []validator.List{listvalidator.SizeAtLeast(1)},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Required:    true,
							Description: "The id of the test case or of the child suite.",
						},
						"entry_type": schema.StringAttribute{
							Required:    true,
							Description: "testCase or suite.",
							Validators: []validator.String{
								stringvalidator.OneOf(testSuiteEntryTypeTestCase, testSuiteEntryTypeSuite),
							},
						},
					},
				},
			},
		},
	}
}

func (r *TestSuiteEntryOrderResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
	r.client = agg
}

// testSuiteEntryOrderEntryModel is one element of the entries attribute.
type testSuiteEntryOrderEntryModel struct {
	ID        types.String `tfsdk:"id"`
	EntryType types.String `tfsdk:"entry_type"`
}

// testSuiteEntryOrderModel is the Terraform state model for betterado_test_suite_entry_order.
type testSuiteEntryOrderModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	SuiteID   types.String `tfsdk:"suite_id"`
	Entries   types.List   `tfsdk:"entries"`
}

// testSuiteEntryOrderWanted reads the entries of a model into the wanted order.
func testSuiteEntryOrderWanted(ctx context.Context, list types.List) ([]testSuiteEntryOrderEntry, error) {
	var models []testSuiteEntryOrderEntryModel
	if diags := list.ElementsAs(ctx, &models, false); diags.HasError() {
		return nil, fmt.Errorf("reading entries: %s", diags.Errors()[0].Detail())
	}
	wanted := make([]testSuiteEntryOrderEntry, 0, len(models))
	seen := make(map[testSuiteEntryOrderEntry]bool, len(models))
	for i, m := range models {
		id, err := testSuiteEntryOrderParseID(m.ID.ValueString(), fmt.Sprintf("entries[%d].id", i))
		if err != nil {
			return nil, err
		}
		entry := testSuiteEntryOrderEntry{ID: id, Type: testplan.SuiteEntryTypes(m.EntryType.ValueString())}
		if seen[entry] {
			return nil, fmt.Errorf("entries[%d] repeats %s", i, entry)
		}
		seen[entry] = true
		wanted = append(wanted, entry)
	}
	return wanted, nil
}

// testSuiteEntryOrderList turns observed entries into the entries attribute.
func testSuiteEntryOrderList(entries []testSuiteEntryOrderEntry) types.List {
	elemType := types.ObjectType{AttrTypes: testSuiteEntryOrderEntryAttrTypes}
	elems := make([]attr.Value, 0, len(entries))
	for _, e := range entries {
		elems = append(elems, types.ObjectValueMust(testSuiteEntryOrderEntryAttrTypes, map[string]attr.Value{
			"id":         types.StringValue(fmt.Sprint(e.ID)),
			"entry_type": types.StringValue(string(e.Type)),
		}))
	}
	return types.ListValueMust(elemType, elems)
}

func (r *TestSuiteEntryOrderResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var model testSuiteEntryOrderModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !model.SuiteID.IsNull() && !model.SuiteID.IsUnknown() {
		if _, err := testSuiteEntryOrderParseID(model.SuiteID.ValueString(), "suite_id"); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("suite_id"), "Invalid suite_id", err.Error())
		}
	}
	// Entries are checked only once every id is known: a reference to a suite or test case
	// created in the same apply is unknown at plan time.
	if model.Entries.IsNull() || model.Entries.IsUnknown() {
		return
	}
	var models []testSuiteEntryOrderEntryModel
	if diags := model.Entries.ElementsAs(ctx, &models, false); diags.HasError() {
		return
	}
	for _, m := range models {
		if m.ID.IsUnknown() || m.EntryType.IsUnknown() {
			return
		}
	}
	if _, err := testSuiteEntryOrderWanted(ctx, model.Entries); err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("entries"), "Invalid entries", err.Error())
	}
}

// apply puts the suite's entries in the wanted order and returns the order the service
// reports afterwards.
func (r *TestSuiteEntryOrderResource) apply(ctx context.Context, model *testSuiteEntryOrderModel, hooks testSuiteEntryOrderHooks) ([]testSuiteEntryOrderEntry, error) {
	projectID := model.ProjectID.ValueString()
	suiteID, err := testSuiteEntryOrderParseID(model.SuiteID.ValueString(), "suite_id")
	if err != nil {
		return nil, err
	}
	wanted, err := testSuiteEntryOrderWanted(ctx, model.Entries)
	if err != nil {
		return nil, err
	}
	return testSuiteEntryOrderApplyHooked(ctx, r.client.TestPlanClient, projectID, suiteID, wanted, hooks)
}

func (r *TestSuiteEntryOrderResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model testSuiteEntryOrderModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(model.ProjectID.ValueString() + "/" + model.SuiteID.ValueString())
	observed, err := r.apply(ctx, &model, r.adoptionHooks(ctx, resp.Private, &resp.State, model, &resp.Diagnostics))
	if err != nil {
		resp.Diagnostics.AddError("Error ordering the test suite entries", err.Error())
		return
	}
	model.Entries = testSuiteEntryOrderList(observed)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *TestSuiteEntryOrderResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model testSuiteEntryOrderModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := model.ProjectID.ValueString()
	suiteID, err := testSuiteEntryOrderParseID(model.SuiteID.ValueString(), "suite_id")
	if err != nil {
		resp.Diagnostics.AddError("Invalid suite_id", err.Error())
		return
	}
	entries, err := r.client.TestPlanClient.GetSuiteEntries(ctx, testplan.GetSuiteEntriesArgs{Project: &projectID, SuiteId: &suiteID})
	if err != nil {
		if utils.ResponseWasStatusCode(err, http.StatusNotFound) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading the test suite entries", err.Error())
		return
	}
	model.Entries = testSuiteEntryOrderList(testSuiteEntryOrderFromAPI(entries))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *TestSuiteEntryOrderResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var model testSuiteEntryOrderModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	observed, err := r.apply(ctx, &model, testSuiteEntryOrderHooks{})
	if err != nil {
		resp.Diagnostics.AddError("Error ordering the test suite entries", err.Error())
		return
	}
	model.ID = types.StringValue(model.ProjectID.ValueString() + "/" + model.SuiteID.ValueString())
	model.Entries = testSuiteEntryOrderList(observed)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// Delete puts the entries back in the order the suite had when the resource adopted it, and
// reads the order back. A resource that was imported has no record and leaves the order as it is.
func (r *TestSuiteEntryOrderResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model testSuiteEntryOrderModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.restoreOrder(ctx, req.Private, &model)...)
}

func (r *TestSuiteEntryOrderResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	if len(parts) != 2 || parts[0] == "" {
		resp.Diagnostics.AddError("Invalid import id", fmt.Sprintf("expected <project_id>/<suite_id>, got %q", req.ID))
		return
	}
	if _, err := testSuiteEntryOrderParseID(parts[1], "suite id"); err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("suite_id"), parts[1])...)
}
