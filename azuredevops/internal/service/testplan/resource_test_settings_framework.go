package testplan

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*TestSettingsResource)(nil)
	_ resource.ResourceWithConfigure   = (*TestSettingsResource)(nil)
	_ resource.ResourceWithImportState = (*TestSettingsResource)(nil)
)

// TestSettingsResource is the terraform-plugin-framework implementation of
// betterado_test_settings: a named test settings definition (the content of a
// .testsettings file) a project's test runs can use. The service has no update, so a
// change to any argument replaces the resource.
type TestSettingsResource struct {
	client *client.AggregatedClient
}

// NewTestSettingsResource returns a new resource.Resource for betterado_test_settings.
func NewTestSettingsResource() resource.Resource {
	return &TestSettingsResource{}
}

func (r *TestSettingsResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_test_settings"
}

// testSettingsModel is the state model of the resource and of the data source.
type testSettingsModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	Name                types.String `tfsdk:"name"`
	Description         types.String `tfsdk:"description"`
	TestSettingsContent types.String `tfsdk:"test_settings_content"`
	IsPublic            types.Bool   `tfsdk:"is_public"`
	MachineRoles        types.String `tfsdk:"machine_roles"`
	AreaPath            types.String `tfsdk:"area_path"`
}

var testSettingsIDPattern = regexp.MustCompile(`^[0-9]+$`)

func (r *TestSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a test settings definition of an Azure DevOps project. The service cannot update test settings: changing any argument replaces the resource.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The id of the test settings.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The id of the project.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Required:      true,
				Description:   "The name of the test settings.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"description": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "A description of the test settings.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplaceIfConfigured(), stringplanmodifier.UseStateForUnknown()},
			},
			"test_settings_content": schema.StringAttribute{
				Required:      true,
				Description:   "The content of the test settings: the XML of a .testsettings file.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"is_public": schema.BoolAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Whether the test settings are public (visible to every user of the project) or private.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplaceIfConfigured(), boolplanmodifier.UseStateForUnknown()},
			},
			"machine_roles": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The machine roles of the test settings, as XML.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplaceIfConfigured(), stringplanmodifier.UseStateForUnknown()},
			},
			"area_path": schema.StringAttribute{
				Optional:      true,
				Description:   "The area path the test settings are created under. The service does not report it back, so it is not read or imported.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
		},
	}
}

func (r *TestSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// The service can answer 404 for test settings it has just created. Create polls the
// read until it answers, for at most the timeout.
var (
	testSettingsVisibleTimeout  = 30 * time.Second
	testSettingsVisibleInterval = time.Second
)

func (r *TestSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan testSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := plan.ProjectID.ValueString()

	id, err := r.client.TestSettingsClient.CreateTestSettings(ctx, projectID, testSettingsExpand(&plan))
	if err != nil {
		resp.Diagnostics.AddError("creating the test settings", err.Error())
		return
	}
	plan.ID = types.StringValue(strconv.Itoa(id))

	got, err := r.waitVisible(ctx, projectID, id)
	if err != nil {
		// The settings exist: track them so that a destroy removes them.
		resp.Diagnostics.AddError("reading the test settings after creating them", err.Error())
		testSettingsFillUnknown(&plan)
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		return
	}
	testSettingsFlatten(got, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *TestSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state testSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid test settings id", err.Error())
		return
	}

	got, err := r.client.TestSettingsClient.GetTestSettingsByID(ctx, state.ProjectID.ValueString(), id)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("reading the test settings", err.Error())
		return
	}
	testSettingsFlatten(got, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update is never called: every argument replaces the resource.
func (r *TestSettingsResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("updating the test settings", "the service cannot update test settings; every argument forces a replacement")
}

func (r *TestSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state testSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid test settings id", err.Error())
		return
	}
	if err := r.client.TestSettingsClient.DeleteTestSettings(ctx, state.ProjectID.ValueString(), id); err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("deleting the test settings", err.Error())
	}
}

// ImportState takes "<project id>/<test settings id>".
func (r *TestSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, idText, found := strings.Cut(req.ID, "/")
	if !found || projectID == "" || !testSettingsIDPattern.MatchString(idText) {
		resp.Diagnostics.AddError("importing the test settings", fmt.Sprintf("the import id %q is not <project id>/<test settings id>", req.ID))
		return
	}
	id, err := strconv.Atoi(idText)
	if err != nil {
		resp.Diagnostics.AddError("importing the test settings", err.Error())
		return
	}
	got, err := r.client.TestSettingsClient.GetTestSettingsByID(ctx, projectID, id)
	if err != nil {
		resp.Diagnostics.AddError("importing the test settings", err.Error())
		return
	}
	model := testSettingsModel{
		ID: types.StringValue(idText), ProjectID: types.StringValue(projectID),
		AreaPath: types.StringNull(),
	}
	testSettingsFlatten(got, &model)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// waitVisible reads the new test settings, retrying while the service answers 404.
func (r *TestSettingsResource) waitVisible(ctx context.Context, projectID string, id int) (*test.TestSettings, error) {
	deadline := time.Now().Add(testSettingsVisibleTimeout)
	for {
		got, err := r.client.TestSettingsClient.GetTestSettingsByID(ctx, projectID, id)
		if err == nil {
			return got, nil
		}
		if !utils.ResponseWasNotFound(err) {
			return nil, err
		}
		if !time.Now().Before(deadline) {
			return nil, fmt.Errorf("test settings %d were still not found %s after they were created: %w", id, testSettingsVisibleTimeout, err)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(testSettingsVisibleInterval):
		}
	}
}

// testSettingsExpand builds the create body; a value the plan leaves open is left out.
func testSettingsExpand(m *testSettingsModel) *test.TestSettings {
	out := &test.TestSettings{
		TestSettingsName:    converter.String(m.Name.ValueString()),
		TestSettingsContent: converter.String(m.TestSettingsContent.ValueString()),
	}
	if testFlakySettingsKnown(m.Description) {
		out.Description = converter.String(m.Description.ValueString())
	}
	if testFlakySettingsKnown(m.IsPublic) {
		out.IsPublic = converter.Bool(m.IsPublic.ValueBool())
	}
	if testFlakySettingsKnown(m.MachineRoles) {
		out.MachineRoles = converter.String(m.MachineRoles.ValueString())
	}
	if testFlakySettingsKnown(m.AreaPath) {
		out.AreaPath = converter.String(m.AreaPath.ValueString())
	}
	return out
}

// testSettingsFlatten maps what the service reports onto the model. The area path is
// not reported and stays as it was.
func testSettingsFlatten(got *test.TestSettings, m *testSettingsModel) {
	if got.TestSettingsId != nil {
		m.ID = types.StringValue(strconv.Itoa(*got.TestSettingsId))
	}
	m.Name = testFlakySettingsString(got.TestSettingsName)
	m.TestSettingsContent = testFlakySettingsString(got.TestSettingsContent)
	m.Description = types.StringValue(converter.ToString(got.Description, ""))
	m.IsPublic = testFlakySettingsBool(got.IsPublic)
	m.MachineRoles = types.StringValue(converter.ToString(got.MachineRoles, ""))
}

// testSettingsFillUnknown turns every value a failed read left unknown into a known one.
func testSettingsFillUnknown(m *testSettingsModel) {
	if m.Description.IsUnknown() {
		m.Description = types.StringValue("")
	}
	if m.IsPublic.IsUnknown() {
		m.IsPublic = types.BoolNull()
	}
	if m.MachineRoles.IsUnknown() {
		m.MachineRoles = types.StringValue("")
	}
}
