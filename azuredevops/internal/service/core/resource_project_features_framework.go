package core

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/featuremanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*ProjectFeaturesResource)(nil)
	_ resource.ResourceWithConfigure   = (*ProjectFeaturesResource)(nil)
	_ resource.ResourceWithImportState = (*ProjectFeaturesResource)(nil)
)

// ProjectFeaturesResource is the terraform-plugin-framework implementation of
// betterado_project_features.
type ProjectFeaturesResource struct {
	client *client.AggregatedClient
}

// NewProjectFeaturesResource returns a new resource.Resource for
// betterado_project_features.
func NewProjectFeaturesResource() resource.Resource {
	return &ProjectFeaturesResource{}
}

// projectFeaturesModel is the Terraform state model for betterado_project_features.
type projectFeaturesModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Features  types.Map    `tfsdk:"features"`
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *ProjectFeaturesResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_project_features"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *ProjectFeaturesResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages which Azure DevOps services (boards, repositories, pipelines, test plans, artifacts) are enabled in a project. " +
			"Every project has these feature states, so creating the resource adopts them (it records the current state of each " +
			"feature it manages) and destroying it restores the recorded states; a resource that was imported has no recorded " +
			"states and leaves the features as they are.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					projectStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required: true,
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
				PlanModifiers: []planmodifier.String{
					projectForceReplace(),
				},
			},
			"features": schema.MapAttribute{
				Required:    true,
				ElementType: types.StringType,
				Validators: []validator.Map{
					mapvalidator.KeysAre(stringvalidator.OneOf(
						"boards", "repositories", "pipelines", "testplans", "artifacts",
					)),
					mapvalidator.ValueStringsAre(stringvalidator.OneOf(
						"enabled", "disabled",
					)),
				},
			},
		},
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *ProjectFeaturesResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ── CRUD ──────────────────────────────────────────────────────────────────────

func (r *ProjectFeaturesResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model projectFeaturesModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()

	features, d := featuresFromMap(ctx, model.Features)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(r.adopt(ctx, resp.Private, projectID, features)...)
	if resp.Diagnostics.HasError() {
		return
	}
	kept := projectFeaturesModel{ID: types.StringValue(projectID), ProjectID: model.ProjectID, Features: model.Features}

	// Once a write is accepted the features are changed: keep the resource in state (tainted if the
	// confirming reads fail) so that destroying it restores the record.
	confirmed, err := r.applyFeatureStates(ctx, projectID, features, func() {
		resp.Diagnostics.Append(adoption.Keep(ctx, &resp.State, &kept)...)
	})
	if err != nil {
		resp.Diagnostics.AddError("setting project features", err.Error())
		return
	}

	// The state is built from what the write itself returned, never from a read
	// issued straight after it: the service can still serve the old states then.
	model.ID = types.StringValue(projectID)
	model.Features, d = types.MapValueFrom(ctx, types.StringType, confirmed)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *ProjectFeaturesResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model projectFeaturesModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	found, d := r.readFeaturesIntoModel(ctx, &model)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !found {
		// The project was deleted outside Terraform.
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *ProjectFeaturesResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state projectFeaturesModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Carry the ID from state to plan model.
	plan.ID = state.ID

	projectID := plan.ProjectID.ValueString()

	features, d := featuresFromMap(ctx, plan.Features)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(r.extendRecord(ctx, req.Private, resp.Private, projectID, features)...)
	if resp.Diagnostics.HasError() {
		return
	}

	confirmed, err := r.applyFeatureStates(ctx, projectID, features, nil)
	if err != nil {
		resp.Diagnostics.AddError("updating project features", err.Error())
		return
	}

	plan.Features, d = types.MapValueFrom(ctx, types.StringType, confirmed)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete puts every feature the resource changed back to the state recorded when it adopted the
// project's features, and reads the states back. A resource that was imported has no record and
// leaves the features as they are.
func (r *ProjectFeaturesResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model projectFeaturesModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.restore(ctx, req.Private, model.ProjectID.ValueString())...)
}

// ── ImportState ───────────────────────────────────────────────────────────────

// ImportState supports import by project UUID. All known feature types are
// imported and their current state is read from ADO.
func (r *ProjectFeaturesResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID := req.ID

	// Seed all known features so readFeaturesIntoModel can filter them.
	allFeatures := make(map[string]string, len(projectFeatureNameMapReverse))
	for k := range projectFeatureNameMapReverse {
		allFeatures[string(k)] = string(featuremanagement.ContributedFeatureEnabledValueValues.Enabled)
	}
	featuresVal, d := types.MapValueFrom(ctx, types.StringType, allFeatures)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	model := projectFeaturesModel{
		ID:        types.StringValue(projectID),
		ProjectID: types.StringValue(projectID),
		Features:  featuresVal,
	}

	found, diags := r.readFeaturesIntoModel(ctx, &model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !found {
		resp.Diagnostics.AddError("project not found",
			fmt.Sprintf("Project %q does not exist, so it has no features to import", projectID))
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Helpers ───────────────────────────────────────────────────────────────────

// featuresFromMap converts a types.Map of string elements to map[string]string.
func featuresFromMap(ctx context.Context, m types.Map) (map[string]string, diag.Diagnostics) {
	elems := make(map[string]types.String, len(m.Elements()))
	d := m.ElementsAs(ctx, &elems, false)
	if d.HasError() {
		return nil, d
	}
	result := make(map[string]string, len(elems))
	for k, v := range elems {
		result[k] = v.ValueString()
	}
	return result, d
}

// readFeaturesIntoModel fetches the current feature states from ADO and updates
// model.Features with only the keys already present in model.Features (as
// provider 2.0.2 did: we only track what the config declares). found is
// false, with no error, when the project no longer exists.
func (r *ProjectFeaturesResource) readFeaturesIntoModel(ctx context.Context, model *projectFeaturesModel) (found bool, diags diag.Diagnostics) {
	projectID := model.ProjectID.ValueString()
	if projectID == "" {
		projectID = model.ID.ValueString()
	}

	// Keys tracked by this resource (from the current state/plan Features map).
	tracked, d := featuresFromMap(ctx, model.Features)
	diags.Append(d...)
	if diags.HasError() {
		return false, diags
	}

	// Fetch all feature states from ADO.
	allStates, err := getProjectFeatureStates(ctx, r.client.FeatureManagementClient, projectID)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return false, diags
		}
		diags.AddError("reading project feature states", err.Error())
		return false, diags
	}

	// Build the new features map containing only the keys the config manages.
	updated := make(map[string]string, len(tracked))
	for k := range tracked {
		if state, ok := (*allStates)[ProjectFeatureType(k)]; ok {
			updated[k] = string(state)
		}
	}

	featuresVal, d2 := types.MapValueFrom(ctx, types.StringType, updated)
	diags.Append(d2...)
	if diags.HasError() {
		return false, diags
	}
	model.Features = featuresVal
	return true, diags
}

// GetProjectFeatureStatesForEvidence is an exported helper for acceptance tests
// that need to capture live API evidence of project feature states.
// Returns the raw feature-state map from ADO (keyed by feature short-name,
// e.g. "testplans", "boards").
func GetProjectFeatureStatesForEvidence(ctx context.Context, clients *client.AggregatedClient, projectID string) (map[ProjectFeatureType]featuremanagement.ContributedFeatureEnabledValue, error) {
	states, err := getProjectFeatureStates(ctx, clients.FeatureManagementClient, projectID)
	if err != nil {
		return nil, err
	}
	return *states, nil
}

// projectFeaturesPollTimeout and projectFeaturesPollInterval bound the wait for
// a read to reflect a write.
// The zero values are the retry package's defaults; vars so tests run fast.
var (
	projectFeaturesPollTimeout  time.Duration
	projectFeaturesPollInterval time.Duration
	// projectFeaturesStableReads is how many reads in a row must show the write:
	// reads served by different replicas flip between the old and the new state
	// for a short while, so one matching read does not settle it.
	projectFeaturesStableReads = 2
)

// applyFeatureStates calls the ADO featuremanagement API to set the given
// feature → state mapping for a project and returns the state of each feature
// as confirmed by the service. It verifies the returned state from
// SetFeatureStateForScope matches the intended state — if the API accepts the
// request but silently ignores it (e.g. license restrictions on TestPlans), a
// clear error is returned rather than letting Terraform emit a misleading
// "inconsistent result after apply" panic. The service is eventually consistent,
// so once every write is done the read is polled (bounded) until it reflects what
// was written: the refresh Terraform runs straight after an apply must not see
// the old states. accepted, when not nil, is called after each write the service
// accepted, before the reads that confirm them.
func (r *ProjectFeaturesResource) applyFeatureStates(ctx context.Context, projectID string, features map[string]string, accepted func()) (map[string]string, error) {
	confirmed := make(map[string]string, len(features))
	for k, v := range features {
		enabledValue := featuremanagement.ContributedFeatureEnabledValue(v)
		featureAPIID, ok := projectFeatureNameMapReverse[ProjectFeatureType(k)]
		if !ok {
			return nil, fmt.Errorf("unknown feature: %s, available: boards, repositories, pipelines, testplans, artifacts", k)
		}
		result, err := r.client.FeatureManagementClient.SetFeatureStateForScope(ctx, featuremanagement.SetFeatureStateForScopeArgs{
			Feature: &featuremanagement.ContributedFeatureState{
				FeatureId: converter.String(featureAPIID),
				State:     &enabledValue,
				Scope: &featuremanagement.ContributedFeatureSettingScope{
					SettingScope: converter.String("project"),
					UserScoped:   converter.Bool(false),
				},
			},
			FeatureId:  converter.String(featureAPIID),
			UserScope:  converter.String("host"),
			ScopeName:  converter.String("project"),
			ScopeValue: &projectID,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to update feature %s: %w", k, err)
		}
		if accepted != nil {
			accepted()
		}
		if result == nil || result.State == nil {
			// The write returned no state; the poll below confirms it.
			confirmed[k] = v
			continue
		}
		// Verify the API actually applied the requested state. Some features
		// (e.g. ms.vss-test-web.test / testplans) require specific licensing;
		// the API returns HTTP 200 but leaves the state unchanged. Surface this
		// as an explicit error so callers see a meaningful message instead of a
		// Terraform "inconsistent result after apply" panic.
		if string(*result.State) != v {
			return nil, fmt.Errorf(
				"feature %q: requested state %q but ADO returned %q — "+
					"the feature may not be available in this project or organization "+
					"(check licensing; TestPlans requires a Basic+TestPlans or Visual Studio subscription)",
				k, v, string(*result.State),
			)
		}
		confirmed[k] = string(*result.State)
	}

	if err := r.awaitFeatureStates(ctx, projectID, confirmed); err != nil {
		return nil, err
	}
	return confirmed, nil
}

// awaitFeatureStates polls the project's feature states until every entry of
// want is read back, the context ends, or projectFeaturesPollTimeout passes.
func (r *ProjectFeaturesResource) awaitFeatureStates(ctx context.Context, projectID string, want map[string]string) error {
	err := retry.UntilDiff(ctx, retry.Options{
		What:     fmt.Sprintf("project %s to report the requested states of features", projectID),
		Timeout:  projectFeaturesPollTimeout,
		Interval: projectFeaturesPollInterval,
		Stable:   projectFeaturesStableReads,
	}, func(ctx context.Context) (string, error) {
		states, err := getProjectFeatureStates(ctx, r.client.FeatureManagementClient, projectID)
		if err != nil {
			return "", err
		}
		var pending []string
		for k, v := range want {
			if got, ok := (*states)[ProjectFeatureType(k)]; !ok || string(got) != v {
				pending = append(pending, k)
			}
		}
		if len(pending) == 0 {
			return "", nil
		}
		sort.Strings(pending)
		return fmt.Sprint(pending), nil
	})
	return retry.Describe(err, func(timeout *retry.TimeoutError) string {
		pending := timeout.LastState
		if pending == "" {
			pending = "(reads kept flipping between the old and the new state)"
		}
		return fmt.Sprintf("timed out after %s waiting for project %s to report the requested states of features %v",
			timeout.Timeout, projectID, pending)
	})
}
