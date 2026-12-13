package work

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*DeliveryPlanResource)(nil)
	_ resource.ResourceWithConfigure   = (*DeliveryPlanResource)(nil)
	_ resource.ResourceWithImportState = (*DeliveryPlanResource)(nil)
)

// The plan API acknowledges a write before every replica serves it: a read
// straight after can return the previous name or card settings. Create and
// Update build state from the write's own response and poll the read only when
// that response does not yet show what was asked for.
var (
	deliveryPlanPollInterval time.Duration
	deliveryPlanPollTimeout  = 90 * time.Second
)

// DeliveryPlanResource is the terraform-plugin-framework implementation of
// betterado_delivery_plan.
type DeliveryPlanResource struct {
	client *client.AggregatedClient
}

// NewDeliveryPlanResource returns a new resource.Resource for betterado_delivery_plan.
func NewDeliveryPlanResource() resource.Resource {
	return &DeliveryPlanResource{}
}

func (r *DeliveryPlanResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_delivery_plan"
}

func (r *DeliveryPlanResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = deliveryPlanResourceSchema()
}

func (r *DeliveryPlanResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *DeliveryPlanResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model deliveryPlanModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	managed, diags := deliveryPlanExpandManaged(ctx, &model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The API rejects a plan without a properties object, so it is always sent.
	properties, err := deliveryPlanMergeProperties(nil, managed)
	if err != nil {
		resp.Diagnostics.AddError("Error building delivery plan properties", err.Error())
		return
	}

	project := model.ProjectID.ValueString()
	created, err := r.client.WorkClient.CreatePlan(ctx, azwork.CreatePlanArgs{
		Project: &project,
		PostedPlan: &azwork.CreatePlan{
			Name:        converter.String(model.Name.ValueString()),
			Description: deliveryPlanStringPtr(model.Description),
			Type:        deliveryPlanTypeOf(&model),
			Properties:  properties,
		},
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating delivery plan", err.Error())
		return
	}
	if created == nil || created.Id == nil {
		resp.Diagnostics.AddError("Error creating delivery plan", "the API returned no plan ID")
		return
	}

	// The service ignores the card settings and the other view settings on
	// create (it answers with its defaults), so configured ones are written by
	// an update.
	settled := created
	var writeErr error
	if managed.writesViewSettings() {
		var updated *azwork.Plan
		updated, writeErr = r.putPlan(ctx, project, created, &model, managed)
		if writeErr != nil {
			writeErr = fmt.Errorf("applying the view settings: %w", writeErr)
		} else {
			settled = updated
		}
	}
	if writeErr == nil {
		settled, writeErr = r.settle(ctx, project, settled, &model)
	}

	resp.Diagnostics.Append(deliveryPlanFlatten(ctx, settled, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The plan exists: record it before reporting a failure, so it is tainted by
	// the error and not leaked.
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
	if writeErr != nil {
		resp.Diagnostics.AddError("Error finishing delivery plan create", writeErr.Error())
	}
}

func (r *DeliveryPlanResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model deliveryPlanModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	got, err := r.getPlan(ctx, model.ProjectID.ValueString(), model.ID.ValueString())
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading delivery plan", err.Error())
		return
	}
	// A plan deleted in a live project can be answered with an empty body
	// instead of a 404: no ID means there is no plan.
	if got == nil || got.Id == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(deliveryPlanFlatten(ctx, got, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *DeliveryPlanResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state deliveryPlanModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := state.ProjectID.ValueString()
	id := state.ID.ValueString()

	managed, diags := deliveryPlanExpandManaged(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The update must carry the server's current revision (optimistic
	// concurrency) and must not drop properties this resource does not manage,
	// so start from the plan as the server holds it now.
	current, err := r.getPlan(ctx, project, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading delivery plan before update", err.Error())
		return
	}
	if current == nil || current.Id == nil {
		resp.Diagnostics.AddError("Error reading delivery plan before update", fmt.Sprintf("delivery plan %s no longer exists", id))
		return
	}
	updated, err := r.putPlan(ctx, project, current, &plan, managed)
	if err != nil {
		resp.Diagnostics.AddError("Error updating delivery plan", err.Error())
		return
	}

	settled, settleErr := r.settle(ctx, project, updated, &plan)
	plan.ID = state.ID
	resp.Diagnostics.Append(deliveryPlanFlatten(ctx, settled, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if settleErr != nil {
		resp.Diagnostics.AddError("Error reading delivery plan after update", settleErr.Error())
	}
}

func (r *DeliveryPlanResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model deliveryPlanModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := model.ProjectID.ValueString()
	id := model.ID.ValueString()
	err := r.client.WorkClient.DeletePlan(ctx, azwork.DeletePlanArgs{Project: &project, Id: &id})
	if err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Error deleting delivery plan", err.Error())
	}
}

// ImportState accepts "<project>/<plan ID>" where project is the project ID or
// name. Read fills in every other attribute.
func (r *DeliveryPlanResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	project, planID, ok := strings.Cut(strings.TrimSpace(req.ID), "/")
	if !ok || project == "" || planID == "" || strings.Contains(planID, "/") {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected \"<project>/<plan ID>\", got %q.", req.ID))
		return
	}
	if _, err := uuid.Parse(planID); err != nil {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("The plan ID %q is not a UUID.", planID))
		return
	}
	projectID, err := r.resolveProjectID(ctx, project)
	if err != nil {
		resp.Diagnostics.AddError("Error resolving the project for import", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), planID)...)
}

// resolveProjectID returns the project ID for a project given as ID or name.
func (r *DeliveryPlanResource) resolveProjectID(ctx context.Context, project string) (string, error) {
	if _, err := uuid.Parse(project); err == nil {
		return project, nil
	}
	got, err := r.client.CoreClient.GetProject(ctx, core.GetProjectArgs{ProjectId: &project})
	if err != nil {
		return "", fmt.Errorf("looking up project %q: %w", project, err)
	}
	if got == nil || got.Id == nil {
		return "", fmt.Errorf("the API returned no ID for project %q", project)
	}
	return got.Id.String(), nil
}

// settle returns the plan a write produced, ready to become state. The write's
// own response is used when it shows what was asked for; otherwise the plan is
// read until it does. On timeout it returns the last plan seen with an error.
func (r *DeliveryPlanResource) settle(ctx context.Context, project string, written *azwork.Plan, want *deliveryPlanModel) (*azwork.Plan, error) {
	if deliveryPlanSatisfied(ctx, want, written) {
		return written, nil
	}
	id := written.Id.String()
	last := written
	got, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("delivery plan %s to show the written settings", id),
		Timeout:  deliveryPlanPollTimeout,
		Interval: deliveryPlanPollInterval,
	}, func(ctx context.Context) (*azwork.Plan, bool, error) {
		got, err := r.getPlan(ctx, project, id)
		if err != nil {
			return last, false, err
		}
		if got == nil || got.Id == nil {
			return last, false, nil
		}
		last = got
		return got, deliveryPlanSatisfied(ctx, want, got), nil
	})
	if err != nil {
		return last, retry.Describe(err, func(timeout *retry.TimeoutError) string {
			return fmt.Sprintf("delivery plan %s did not show the written settings within %s", id, timeout.Timeout)
		})
	}
	return got, nil
}

// putPlan updates a plan as the server holds it now (current): it carries the
// server's revision (optimistic concurrency) and its properties, with the
// managed ones overlaid, so an update never drops what this resource does not
// manage. The name and the description are only sent when want gives them.
func (r *DeliveryPlanResource) putPlan(ctx context.Context, project string, current *azwork.Plan, want *deliveryPlanModel, managed deliveryPlanManaged) (*azwork.Plan, error) {
	properties, err := deliveryPlanMergeProperties(current.Properties, managed)
	if err != nil {
		return nil, fmt.Errorf("building the plan properties: %w", err)
	}
	planName, description := current.Name, current.Description
	if name := deliveryPlanStringPtr(want.Name); name != nil {
		planName = name
	}
	if desc := deliveryPlanStringPtr(want.Description); desc != nil {
		description = desc
	}
	id := current.Id.String()
	updated, err := r.client.WorkClient.UpdatePlan(ctx, azwork.UpdatePlanArgs{
		Project: &project,
		Id:      &id,
		UpdatedPlan: &azwork.UpdatePlan{
			Name:        planName,
			Description: description,
			Type:        deliveryPlanTypeOf(want),
			Revision:    current.Revision,
			Properties:  properties,
		},
	})
	if err != nil {
		return nil, err
	}
	if updated == nil || updated.Id == nil {
		return nil, fmt.Errorf("the API returned no plan")
	}
	return updated, nil
}

func (r *DeliveryPlanResource) getPlan(ctx context.Context, project, id string) (*azwork.Plan, error) {
	return r.client.WorkClient.GetPlan(ctx, azwork.GetPlanArgs{Project: &project, Id: &id})
}

// deliveryPlanTypeOf is the plan type the model asks for: the delivery timeline
// view, the only type the service knows, unless the plan says otherwise.
func deliveryPlanTypeOf(model *deliveryPlanModel) *azwork.PlanType {
	planType := azwork.PlanTypeValues.DeliveryTimelineView
	if !model.Type.IsNull() && !model.Type.IsUnknown() && model.Type.ValueString() != "" {
		planType = azwork.PlanType(model.Type.ValueString())
	}
	return &planType
}
