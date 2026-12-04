package testplan

import (
	"context"
	"fmt"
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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testresults"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*TestFailureTypeResource)(nil)
	_ resource.ResourceWithConfigure   = (*TestFailureTypeResource)(nil)
	_ resource.ResourceWithImportState = (*TestFailureTypeResource)(nil)
)

const (
	// testFailureTypeSettleTimeout bounds how long Create waits for the new failure
	// type to show in the project's list; the service lags a write for a few seconds.
	testFailureTypeSettleTimeout  = 45 * time.Second
	testFailureTypeSettleInterval = 2 * time.Second
)

// TestFailureTypeResource is the terraform-plugin-framework implementation of
// betterado_test_failure_type: a project-level failure type for test results.
// The service has no update route, so every argument forces a new resource.
type TestFailureTypeResource struct {
	client *client.AggregatedClient
	// settleTimeout and settleInterval override the defaults; zero means default.
	settleTimeout  time.Duration
	settleInterval time.Duration
}

// NewTestFailureTypeResource returns a new resource.Resource for betterado_test_failure_type.
func NewTestFailureTypeResource() resource.Resource {
	return &TestFailureTypeResource{}
}

// testFailureTypeModel is the Terraform state model for betterado_test_failure_type.
type testFailureTypeModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Name      types.String `tfsdk:"name"`
}

func (r *TestFailureTypeResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_test_failure_type"
}

func (r *TestFailureTypeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a test failure type of a project. Failure types classify failed test results; the service can create and delete them but not rename them, so changing any argument replaces the resource.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The numeric id of the failure type.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The id of the project the failure type belongs to.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"name": schema.StringAttribute{
				Required:      true,
				Description:   "The name of the failure type.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
			},
		},
	}
}

func (r *TestFailureTypeResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *TestFailureTypeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model testFailureTypeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	name := model.Name.ValueString()
	created, err := r.client.TestResultsClient.CreateFailureType(ctx, testresults.CreateFailureTypeArgs{
		TestResultFailureType: &test.TestFailureType{Name: &name},
		Project:               &projectID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating test failure type", err.Error())
		return
	}
	if created == nil || created.Id == nil {
		resp.Diagnostics.AddError("Error creating test failure type", "the service accepted the request but returned no failure type id")
		return
	}

	// State comes from the write's own response. The project's list can lag the
	// write, so wait (bounded) for it to show the new type before the next refresh.
	model.ID = types.StringValue(strconv.Itoa(*created.Id))
	if created.Name != nil {
		model.Name = types.StringValue(*created.Name)
	}
	if err := r.waitForFailureType(ctx, projectID, *created.Id); err != nil {
		resp.Diagnostics.AddError("Error confirming the new test failure type", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *TestFailureTypeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model testFailureTypeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid test failure type ID", err.Error())
		return
	}
	found, err := r.findFailureType(ctx, model.ProjectID.ValueString(), id)
	if err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading test failure type", err.Error())
		return
	}
	if found == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	if found.Name != nil {
		model.Name = types.StringValue(*found.Name)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// Update is never reached: every argument forces replacement.
func (r *TestFailureTypeResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Test failure types cannot be updated", "every argument of betterado_test_failure_type forces a new resource")
}

func (r *TestFailureTypeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model testFailureTypeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid test failure type ID", err.Error())
		return
	}
	projectID := model.ProjectID.ValueString()
	err = r.client.TestResultsClient.DeleteFailureType(ctx, testresults.DeleteFailureTypeArgs{
		Project:       &projectID,
		FailureTypeId: &id,
	})
	if err != nil && !isNotFound(err) {
		resp.Diagnostics.AddError("Error deleting test failure type", err.Error())
	}
}

// ImportState imports a failure type by "<project_id>/<failure_type_id>".
func (r *TestFailureTypeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, id, ok := strings.Cut(req.ID, "/")
	if !ok || projectID == "" || id == "" {
		resp.Diagnostics.AddError("invalid import id", fmt.Sprintf("expected <project_id>/<failure_type_id>, got %q", req.ID))
		return
	}
	if _, err := strconv.Atoi(id); err != nil {
		resp.Diagnostics.AddError("invalid import id", fmt.Sprintf("the failure type id %q is not a number", id))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

// findFailureType returns the project's failure type with the id, or nil when the list does not hold it.
func (r *TestFailureTypeResource) findFailureType(ctx context.Context, projectID string, id int) (*test.TestFailureType, error) {
	list, err := r.client.TestResultsClient.GetFailureTypes(ctx, testresults.GetFailureTypesArgs{Project: &projectID})
	if err != nil {
		return nil, err
	}
	if list == nil {
		return nil, nil
	}
	for i := range *list {
		if (*list)[i].Id != nil && *(*list)[i].Id == id {
			return &(*list)[i], nil
		}
	}
	return nil, nil
}

// waitForFailureType polls the project's list until it shows the failure type.
func (r *TestFailureTypeResource) waitForFailureType(ctx context.Context, projectID string, id int) error {
	timeout, interval := r.settleTimeout, r.settleInterval
	if timeout == 0 {
		timeout = testFailureTypeSettleTimeout
	}
	if interval == 0 {
		interval = testFailureTypeSettleInterval
	}
	deadline := time.Now().Add(timeout)
	for {
		found, err := r.findFailureType(ctx, projectID, id)
		if err != nil {
			return err
		}
		if found != nil {
			return nil
		}
		if !time.Now().Add(interval).Before(deadline) {
			return fmt.Errorf("failure type %d was created but is not listed for the project after %s", id, timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}
