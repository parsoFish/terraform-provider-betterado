package testplan

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*TestPointTesterResource)(nil)
	_ resource.ResourceWithConfigure   = (*TestPointTesterResource)(nil)
	_ resource.ResourceWithImportState = (*TestPointTesterResource)(nil)
)

const (
	// testPointTesterPriorKey is the private state key recording the tester a point had
	// before Terraform assigned one, so destroy can hand the point back.
	testPointTesterPriorKey = "prior_tester"
)

// The service can answer a read with the previous tester for a moment after a write.
// These are variables so the unit tests can shorten them.
var (
	testPointTesterSettleTimeout  time.Duration // zero: the retry package's default
	testPointTesterSettleInterval time.Duration // zero: the retry package's default
)

var testPointTesterNumericID = regexp.MustCompile(`^[1-9][0-9]*$`)

// TestPointTesterResource is the terraform-plugin-framework implementation of
// betterado_test_point_tester: the tester assigned to one test point. A test point is
// created by the service when a test case joins a suite, so the resource adopts an
// existing point and manages only its tester.
type TestPointTesterResource struct {
	client *client.AggregatedClient
}

// NewTestPointTesterResource returns a new resource.Resource for betterado_test_point_tester.
func NewTestPointTesterResource() resource.Resource {
	return &TestPointTesterResource{}
}

func (r *TestPointTesterResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_test_point_tester"
}

func (r *TestPointTesterResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	numericID := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{
			Required:      true,
			Description:   desc,
			PlanModifiers: []planmodifier.String{tpRequiresReplace{}},
			Validators: []validator.String{
				stringvalidator.RegexMatches(testPointTesterNumericID, "must be a positive number"),
			},
		}
	}
	resp.Schema = schema.Schema{
		Description: "Assigns a tester to an existing test point. The point itself is created by the service when a test case is added to a suite; " +
			"this resource adopts it (it records the tester the point has) and manages only its tester. Destroying the resource restores the recorded tester; " +
			"a resource that was imported has no recorded tester and leaves the point as it is, and the test plan API has no documented way to leave a point " +
			"unassigned, so a point that had no tester keeps the assigned one.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "`<project_id>/<plan_id>/<suite_id>/<point_id>`.",
				PlanModifiers: []planmodifier.String{tpUseStateForUnknown{}},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The id of the project.",
				PlanModifiers: []planmodifier.String{tpRequiresReplace{}},
			},
			"plan_id":  numericID("The id of the test plan."),
			"suite_id": numericID("The id of the test suite the point is listed in."),
			"point_id": numericID("The id of the test point."),
			"tester_id": schema.StringAttribute{
				Required:    true,
				Description: "The id (a GUID) of the identity to assign as the tester.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"tester_display_name": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the assigned tester.",
			},
			"tester_unique_name": schema.StringAttribute{
				Computed:    true,
				Description: "The unique name of the assigned tester.",
			},
		},
	}
}

func (r *TestPointTesterResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// testPointTesterModel is the Terraform state model for betterado_test_point_tester.
type testPointTesterModel struct {
	ID                types.String `tfsdk:"id"`
	ProjectID         types.String `tfsdk:"project_id"`
	PlanID            types.String `tfsdk:"plan_id"`
	SuiteID           types.String `tfsdk:"suite_id"`
	PointID           types.String `tfsdk:"point_id"`
	TesterID          types.String `tfsdk:"tester_id"`
	TesterDisplayName types.String `tfsdk:"tester_display_name"`
	TesterUniqueName  types.String `tfsdk:"tester_unique_name"`
}

// testPointTesterPrior is the record kept in private state: the tester the point had
// before Terraform assigned one. An empty ID means the point had none.
type testPointTesterPrior struct {
	ID string `json:"id"`
}

// testPointTesterKey is the parsed identity of the point a model addresses.
type testPointTesterKey struct {
	project string
	plan    int
	suite   int
	point   int
}

func testPointTesterKeyOf(model *testPointTesterModel) (testPointTesterKey, error) {
	var key testPointTesterKey
	var err error
	key.project = model.ProjectID.ValueString()
	if key.plan, err = testPointsParseID("plan_id", model.PlanID.ValueString()); err != nil {
		return key, err
	}
	if key.suite, err = testPointsParseID("suite_id", model.SuiteID.ValueString()); err != nil {
		return key, err
	}
	if key.point, err = testPointsParseID("point_id", model.PointID.ValueString()); err != nil {
		return key, err
	}
	return key, nil
}

func (k testPointTesterKey) id() string {
	return fmt.Sprintf("%s/%d/%d/%d", k.project, k.plan, k.suite, k.point)
}

// ── CRUD ──────────────────────────────────────────────────────────────────────

func (r *TestPointTesterResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan testPointTesterModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	state, _, err := r.testPointTesterAdoptThen(ctx, plan, testPointTesterAdoptHooks{
		// The tester the point has now is recorded before the write, and the resource is
		// kept in state (with the record) as soon as the service accepted the write, so a
		// failed settle cannot lose the record.
		record: func(prior testPointTesterPrior) diag.Diagnostics {
			return adoption.Record(ctx, resp.Private, testPointTesterPriorKey, prior)
		},
		accepted: func(key testPointTesterKey) {
			kept := plan
			kept.ID = types.StringValue(key.id())
			resp.Diagnostics.Append(adoption.Keep(ctx, &resp.State, &kept)...)
		},
	})
	if err != nil {
		resp.Diagnostics.AddError("Error assigning the tester", err.Error())
		return
	}
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// testPointTesterAdoptHooks are the points of an adoption where Create saves what would be
// lost if a later step failed. Both are optional.
type testPointTesterAdoptHooks struct {
	// record runs with the tester the point has before the write; an error stops the write.
	record func(prior testPointTesterPrior) diag.Diagnostics
	// accepted runs as soon as the service accepted the write, before the wait that can fail.
	accepted func(key testPointTesterKey)
}

// testPointTesterAdoptThen is testPointTesterAdopt with hooks.
func (r *TestPointTesterResource) testPointTesterAdoptThen(ctx context.Context, plan testPointTesterModel, hooks testPointTesterAdoptHooks) (testPointTesterModel, testPointTesterPrior, error) {
	key, err := testPointTesterKeyOf(&plan)
	if err != nil {
		return plan, testPointTesterPrior{}, err
	}
	before, err := r.testPointTesterGet(ctx, key)
	if err != nil {
		return plan, testPointTesterPrior{}, fmt.Errorf("reading the test point: %w", err)
	}
	if before == nil {
		return plan, testPointTesterPrior{}, fmt.Errorf("test point %d is not in suite %d of plan %d in project %s", key.point, key.suite, key.plan, key.project)
	}
	prior := testPointTesterPrior{}
	if before.Tester != nil && before.Tester.Id != nil {
		prior.ID = *before.Tester.Id
	}
	if hooks.record != nil {
		if d := hooks.record(prior); d.HasError() {
			return plan, prior, fmt.Errorf("recording the tester the point has now: %s", d.Errors()[0].Detail())
		}
	}

	var accepted func()
	if hooks.accepted != nil {
		accepted = func() { hooks.accepted(key) }
	}
	point, err := r.testPointTesterAssignThen(ctx, key, plan.TesterID.ValueString(), accepted)
	if err != nil {
		return plan, prior, err
	}
	state := plan
	state.ID = types.StringValue(key.id())
	testPointTesterFlatten(&state, point)
	return state, prior, nil
}

func (r *TestPointTesterResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model testPointTesterModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key, err := testPointTesterKeyOf(&model)
	if err != nil {
		resp.Diagnostics.AddError("Invalid test point", err.Error())
		return
	}

	point, err := r.testPointTesterGet(ctx, key)
	if err != nil {
		if utils.ResponseWasStatusCode(err, http.StatusNotFound) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading the test point", err.Error())
		return
	}
	if point == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	model.ID = types.StringValue(key.id())
	testPointTesterFlatten(&model, point)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *TestPointTesterResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan testPointTesterModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key, err := testPointTesterKeyOf(&plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid test point", err.Error())
		return
	}

	point, err := r.testPointTesterAssign(ctx, key, plan.TesterID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error assigning the tester", err.Error())
		return
	}

	plan.ID = types.StringValue(key.id())
	testPointTesterFlatten(&plan, point)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *TestPointTesterResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model testPointTesterModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	priorJSON, diags := req.Private.GetKey(ctx, testPointTesterPriorKey)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	var prior testPointTesterPrior
	if len(priorJSON) > 0 {
		if err := json.Unmarshal(priorJSON, &prior); err != nil {
			resp.Diagnostics.AddError("Error reading the recorded prior tester", err.Error())
			return
		}
	}

	warning, err := r.testPointTesterRelease(ctx, model, prior)
	if err != nil {
		resp.Diagnostics.AddError("Error restoring the previous tester", err.Error())
		return
	}
	if warning != "" {
		resp.Diagnostics.AddWarning("Tester left on the test point", warning)
	}
}

// testPointTesterRelease hands the point back to the tester it had before Terraform assigned
// one. When there is none to hand back (the point had no tester, or the resource was
// imported) the assignment stays and the returned warning says so.
func (r *TestPointTesterResource) testPointTesterRelease(ctx context.Context, model testPointTesterModel, prior testPointTesterPrior) (string, error) {
	key, err := testPointTesterKeyOf(&model)
	if err != nil {
		return "", err
	}
	if prior.ID == "" {
		return fmt.Sprintf("Test point %d had no tester recorded before Terraform assigned one (or the resource was imported), and the test plan API has no documented way to unassign. "+
			"The point keeps its tester %s; it is no longer managed.", key.point, model.TesterID.ValueString()), nil
	}
	if strings.EqualFold(prior.ID, model.TesterID.ValueString()) {
		return "", nil
	}
	if _, err := r.testPointTesterAssign(ctx, key, prior.ID); err != nil && !utils.ResponseWasStatusCode(err, http.StatusNotFound) {
		return "", err
	}
	return "", nil
}

// ── ImportState ───────────────────────────────────────────────────────────────

// ImportState supports import by "<project_id>/<plan_id>/<suite_id>/<point_id>".
func (r *TestPointTesterResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	if len(parts) != 4 || strings.TrimSpace(parts[0]) == "" || !testPointTesterNumericID.MatchString(parts[1]) ||
		!testPointTesterNumericID.MatchString(parts[2]) || !testPointTesterNumericID.MatchString(parts[3]) {
		resp.Diagnostics.AddError(
			"Invalid import ID",
			fmt.Sprintf(`Expected format "<project_id>/<plan_id>/<suite_id>/<point_id>" with numeric plan, suite and point ids, got: %q`, req.ID),
		)
		return
	}
	for name, value := range map[string]string{"project_id": parts[0], "plan_id": parts[1], "suite_id": parts[2], "point_id": parts[3], "id": req.ID} {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), value)...)
	}
}

// ── API helpers ───────────────────────────────────────────────────────────────

// testPointTesterGet reads one point; nil when the suite does not list it.
func (r *TestPointTesterResource) testPointTesterGet(ctx context.Context, key testPointTesterKey) (*testplan.TestPoint, error) {
	project := key.project
	ids := strconv.Itoa(key.point)
	identityRef := true
	got, err := r.client.TestPlanClient.GetPointsList(ctx, testplan.GetPointsListArgs{
		Project:           &project,
		PlanId:            &key.plan,
		SuiteId:           &key.suite,
		TestPointIds:      &ids,
		ReturnIdentityRef: &identityRef,
	})
	if err != nil {
		return nil, err
	}
	if got == nil {
		return nil, nil
	}
	return testPointTesterFind(got.Value, key.point), nil
}

// testPointTesterFind returns the point with the given id, nil when absent.
func testPointTesterFind(points []testplan.TestPoint, id int) *testplan.TestPoint {
	for i := range points {
		if points[i].Id != nil && *points[i].Id == id {
			return &points[i]
		}
	}
	return nil
}

// testPointTesterAssign sets the tester of the point and returns the point as it reads
// back with that tester. The PATCH answers with the updated point, which is trusted when
// it names the tester; otherwise the read is polled until it does, with a clear error on
// timeout, because the service can serve the previous tester for a moment after a write.
func (r *TestPointTesterResource) testPointTesterAssign(ctx context.Context, key testPointTesterKey, testerID string) (*testplan.TestPoint, error) {
	return r.testPointTesterAssignThen(ctx, key, testerID, nil)
}

// testPointTesterAssignThen is testPointTesterAssign with a hook that runs once the service
// has accepted the write, before the wait that can still fail.
func (r *TestPointTesterResource) testPointTesterAssignThen(ctx context.Context, key testPointTesterKey, testerID string, accepted func()) (*testplan.TestPoint, error) {
	project := key.project
	identityRef := true
	updated, err := r.client.TestPlanClient.UpdateTestPoints(ctx, testplan.UpdateTestPointsArgs{
		TestPointUpdateParams: &[]testplan.TestPointUpdateParams{{
			Id:     &key.point,
			Tester: &webapi.IdentityRef{Id: &testerID},
		}},
		Project:           &project,
		PlanId:            &key.plan,
		SuiteId:           &key.suite,
		ReturnIdentityRef: &identityRef,
	})
	if err != nil {
		return nil, err
	}
	if accepted != nil {
		accepted()
	}
	if updated != nil {
		if point := testPointTesterFind(*updated, key.point); testPointTesterHas(point, testerID) {
			return point, nil
		}
	}

	point, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("test point %d to report tester %s", key.point, testerID),
		Timeout:  testPointTesterSettleTimeout,
		Interval: testPointTesterSettleInterval,
	}, func(context.Context) (*testplan.TestPoint, bool, error) {
		point, err := r.testPointTesterGet(ctx, key)
		if err != nil {
			return nil, false, err
		}
		return point, testPointTesterHas(point, testerID), nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
			return fmt.Sprintf("test point %d did not report tester %s within %s of the update", key.point, testerID, t.Timeout)
		})
	}
	return point, nil
}

// testPointTesterHas reports whether the point names the tester.
func testPointTesterHas(point *testplan.TestPoint, testerID string) bool {
	return point != nil && point.Tester != nil && point.Tester.Id != nil && strings.EqualFold(*point.Tester.Id, testerID)
}

// testPointTesterFlatten maps the tester of an API point onto the model; a point without
// a tester leaves tester_id null so the configuration shows as drift.
func testPointTesterFlatten(model *testPointTesterModel, point *testplan.TestPoint) {
	testerID, displayName := testPlansListIdentity(point.Tester)
	// GUIDs are case-insensitive: keep the configured spelling when it names the same identity.
	if !testerID.IsNull() && !model.TesterID.IsNull() && !model.TesterID.IsUnknown() && strings.EqualFold(model.TesterID.ValueString(), testerID.ValueString()) {
		testerID = model.TesterID
	}
	model.TesterID = testerID
	model.TesterDisplayName = displayName
	model.TesterUniqueName = types.StringNull()
	if point.Tester != nil {
		model.TesterUniqueName = types.StringPointerValue(point.Tester.UniqueName)
	}
}
