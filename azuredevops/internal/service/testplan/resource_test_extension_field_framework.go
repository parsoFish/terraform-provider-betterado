package testplan

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*TestExtensionFieldResource)(nil)
	_ resource.ResourceWithConfigure   = (*TestExtensionFieldResource)(nil)
	_ resource.ResourceWithImportState = (*TestExtensionFieldResource)(nil)
)

const (
	// testExtensionFieldSettleTimeout bounds how long Create waits for the new field
	// definition to show in the project's list; the service lags a write for a few seconds.
	testExtensionFieldSettleTimeout  = 45 * time.Second
	testExtensionFieldSettleInterval = 2 * time.Second
)

// testExtensionFieldNamePattern is what the service accepts as a field name ("CustomFieldName is not
// valid, please remove characters other than alphabets").
var testExtensionFieldNamePattern = regexp.MustCompile(`^[A-Za-z]+$`)

// testExtensionFieldTypes and testExtensionFieldScopes are the values the service accepts
// for a custom field definition a user can create.
var (
	testExtensionFieldTypes = []string{
		string(test.CustomTestFieldTypeValues.Bit),
		string(test.CustomTestFieldTypeValues.DateTime),
		string(test.CustomTestFieldTypeValues.Int),
		string(test.CustomTestFieldTypeValues.Float),
		string(test.CustomTestFieldTypeValues.String),
		string(test.CustomTestFieldTypeValues.Guid),
	}
	testExtensionFieldScopes = []string{
		string(test.CustomTestFieldScopeValues.TestRun),
		string(test.CustomTestFieldScopeValues.TestResult),
		string(test.CustomTestFieldScopeValues.All),
	}
)

// TestExtensionFieldResource is the terraform-plugin-framework implementation of
// betterado_test_extension_field: a custom field definition that test runs and test
// results of a project can carry. The service has no update route, so every argument
// forces a new resource.
type TestExtensionFieldResource struct {
	client *client.AggregatedClient
	// settleTimeout and settleInterval override the defaults; zero means default.
	settleTimeout  time.Duration
	settleInterval time.Duration
}

// NewTestExtensionFieldResource returns a new resource.Resource for betterado_test_extension_field.
func NewTestExtensionFieldResource() resource.Resource {
	return &TestExtensionFieldResource{}
}

// testExtensionFieldModel is the Terraform state model for betterado_test_extension_field.
type testExtensionFieldModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Name      types.String `tfsdk:"name"`
	Type      types.String `tfsdk:"type"`
	Scope     types.String `tfsdk:"scope"`
}

func (r *TestExtensionFieldResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_test_extension_field"
}

func (r *TestExtensionFieldResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a custom test field definition (a test extension field) of a project. Test runs and test results can carry values for the field. The service can create and delete a definition but not change it, so changing any argument replaces the resource.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The numeric id of the field definition.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The id of the project the field belongs to.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"name": schema.StringAttribute{
				Required:      true,
				Description:   "The name of the field. The service accepts letters only (no digits, spaces, hyphens or underscores).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.RegexMatches(testExtensionFieldNamePattern, "must contain letters only")},
			},
			"type": schema.StringAttribute{
				Required:      true,
				Description:   "The data type of the field: one of `" + strings.Join(testExtensionFieldTypes, "`, `") + "`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.OneOf(testExtensionFieldTypes...)},
			},
			"scope": schema.StringAttribute{
				Required:      true,
				Description:   "What the field applies to: one of `" + strings.Join(testExtensionFieldScopes, "`, `") + "`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.OneOf(testExtensionFieldScopes...)},
			},
		},
	}
}

func (r *TestExtensionFieldResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *TestExtensionFieldResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model testExtensionFieldModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	name := model.Name.ValueString()
	fieldType := test.CustomTestFieldType(model.Type.ValueString())
	scope := test.CustomTestFieldScope(model.Scope.ValueString())
	created, err := r.client.TestExtensionFieldsClient.Create(ctx, projectID, test.CustomTestFieldDefinition{
		FieldName: &name,
		FieldType: &fieldType,
		Scope:     &scope,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating test extension field", err.Error())
		return
	}
	if created == nil || created.FieldId == nil {
		resp.Diagnostics.AddError("Error creating test extension field", "the service accepted the request but returned no field id")
		return
	}

	// State comes from the write's own response; then wait (bounded) for the list to show
	// the definition so the refresh that follows the apply does not see it missing.
	id := *created.FieldId
	model.ID = types.StringValue(strconv.Itoa(id))
	applyTestExtensionFieldDefinition(&model, created)
	if err := r.waitForExtensionField(ctx, projectID, id); err != nil {
		resp.Diagnostics.AddError("Error confirming the new test extension field", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *TestExtensionFieldResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model testExtensionFieldModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid test extension field ID", err.Error())
		return
	}
	found, err := r.findExtensionField(ctx, model.ProjectID.ValueString(), id)
	if err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading test extension field", err.Error())
		return
	}
	if found == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	applyTestExtensionFieldDefinition(&model, found)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// Update is never reached: every argument forces replacement.
func (r *TestExtensionFieldResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Test extension fields cannot be updated", "every argument of betterado_test_extension_field forces a new resource")
}

func (r *TestExtensionFieldResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model testExtensionFieldModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid test extension field ID", err.Error())
		return
	}
	if err := r.client.TestExtensionFieldsClient.Delete(ctx, model.ProjectID.ValueString(), id); err != nil && !isNotFound(err) {
		resp.Diagnostics.AddError("Error deleting test extension field", err.Error())
	}
}

// ImportState imports a field definition by "<project_id>/<field_id>".
func (r *TestExtensionFieldResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, id, ok := strings.Cut(req.ID, "/")
	if !ok || projectID == "" || id == "" {
		resp.Diagnostics.AddError("invalid import id", fmt.Sprintf("expected <project_id>/<field_id>, got %q", req.ID))
		return
	}
	if _, err := strconv.Atoi(id); err != nil {
		resp.Diagnostics.AddError("invalid import id", fmt.Sprintf("the field id %q is not a number", id))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

// applyTestExtensionFieldDefinition copies what the service reports about a definition into the model.
func applyTestExtensionFieldDefinition(model *testExtensionFieldModel, def *test.CustomTestFieldDefinition) {
	if def.FieldName != nil {
		model.Name = types.StringValue(*def.FieldName)
	}
	if def.FieldType != nil {
		model.Type = types.StringValue(string(*def.FieldType))
	}
	if def.Scope != nil {
		model.Scope = types.StringValue(string(*def.Scope))
	}
}

// findExtensionField returns the project's field definition with the id, or nil when the list does not hold it.
func (r *TestExtensionFieldResource) findExtensionField(ctx context.Context, projectID string, id int) (*test.CustomTestFieldDefinition, error) {
	list, err := r.client.TestExtensionFieldsClient.List(ctx, projectID, test.CustomTestFieldScopeValues.All)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].FieldId != nil && *list[i].FieldId == id {
			return &list[i], nil
		}
	}
	return nil, nil
}

// waitForExtensionField polls the project's list until it shows the field definition.
func (r *TestExtensionFieldResource) waitForExtensionField(ctx context.Context, projectID string, id int) error {
	timeout, interval := r.settleTimeout, r.settleInterval
	if timeout == 0 {
		timeout = testExtensionFieldSettleTimeout
	}
	if interval == 0 {
		interval = testExtensionFieldSettleInterval
	}
	deadline := time.Now().Add(timeout)
	for {
		found, err := r.findExtensionField(ctx, projectID, id)
		if err != nil {
			return err
		}
		if found != nil {
			return nil
		}
		if !time.Now().Add(interval).Before(deadline) {
			return fmt.Errorf("test extension field %d was created but is not listed for the project after %s", id, timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}
