package testutils

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	tfprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	internalprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// A standing project keeps the template and source control it was created with:
// the pool serves a plan only when it asks for these (or leaves them unset, which
// the real resource defaults to the same).
const (
	poolDefaultVersionControl   = "Git"
	poolDefaultWorkItemTemplate = "Agile"
)

// poolProvider is the framework provider with the project resource replaced by the
// pooling wrapper. Embedding the concrete provider keeps every other method (and
// every optional interface it implements) exactly as it is.
type poolProvider struct {
	*internalprovider.BetteradoFrameworkProvider
}

var _ tfprovider.Provider = (*poolProvider)(nil)

// Resources serves the real resources, except betterado_project.
func (p *poolProvider) Resources(ctx context.Context) []func() resource.Resource {
	inner := p.BetteradoFrameworkProvider.Resources(ctx)
	out := make([]func() resource.Resource, 0, len(inner))
	replaced := 0
	for _, factory := range inner {
		if poolResourceTypeName(ctx, factory()) != poolProjectTypeName {
			out = append(out, factory)
			continue
		}
		out = append(out, func() resource.Resource { return poolWrapProjectResource(factory()) })
		replaced++
	}
	if replaced != 1 {
		// A test-only wrapper that silently wraps nothing would make the whole
		// acceptance run fail on the cap again with no hint why: fail fast.
		panic(fmt.Sprintf("project pool: expected exactly one %s resource, found %d", poolProjectTypeName, replaced))
	}
	return out
}

func poolResourceTypeName(ctx context.Context, r resource.Resource) string {
	resp := &resource.MetadataResponse{}
	r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "betterado"}, resp)
	return resp.TypeName
}

func poolWrapProjectResource(inner resource.Resource) resource.Resource {
	project, ok := inner.(*core.ProjectResource)
	if !ok {
		panic(fmt.Sprintf("project pool: the %s resource is a %T, not *core.ProjectResource", poolProjectTypeName, inner))
	}
	opts := defaultPoolOptions()
	size, sizeErr := poolSizeFromEnv()
	opts.Size = size
	wrapper := &poolProjectResource{
		ProjectResource: project,
		newAPI:          func(c *client.AggregatedClient) poolAPI { return &sdkPoolAPI{client: c} },
		opts:            opts,
		state:           poolStateFromEnv(),
		sizeErr:         sizeErr,
		createReal:      project.Create,
		deleteReal:      project.Delete,
	}
	wrapper.bring = wrapper.poolBringToPlan
	return wrapper
}

// poolProjectResource is the real project resource with Create replaced.
type poolProjectResource struct {
	*core.ProjectResource
	client *client.AggregatedClient
	newAPI func(*client.AggregatedClient) poolAPI
	opts   poolOptions
	// state is the cross-process memory of the pool; nil when no state directory is set.
	state *poolState
	// lock is the file lock of the standing range, built on first use; sizeErr is the
	// error of the size variable, reported by Create.
	lock    *poolFileLock
	sizeErr error
	// createReal and bring are the real resource's Create and the Read-then-Update
	// that brings a restored project to the plan; fields so unit tests can stand in.
	createReal func(context.Context, resource.CreateRequest, *resource.CreateResponse)
	deleteReal func(context.Context, resource.DeleteRequest, *resource.DeleteResponse)
	bring      func(context.Context, resource.CreateRequest, uuid.UUID) (tfsdk.State, diag.Diagnostics)
}

var (
	_ resource.Resource                = (*poolProjectResource)(nil)
	_ resource.ResourceWithConfigure   = (*poolProjectResource)(nil)
	_ resource.ResourceWithImportState = (*poolProjectResource)(nil)
)

// Configure configures the real resource and keeps the client for the pool.
// errPoolReadFailed marks a real Read that returned error diagnostics, which end the wait.
var errPoolReadFailed = errors.New("the real Read failed")

func (r *poolProjectResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.ProjectResource.Configure(ctx, req, resp)
	if c, ok := req.ProviderData.(*client.AggregatedClient); ok {
		r.client = c
	}
}

// poolUnservableReason says why a plan cannot be served from a restored project, or
// "" when it can. Empty arguments are unset or unknown. version_control and
// work_item_template are the only ForceNew attributes of the real resource.
func poolUnservableReason(versionControl, workItemTemplate string) string {
	if versionControl != "" && versionControl != poolDefaultVersionControl {
		return fmt.Sprintf("version_control %q (a restored project has %s)", versionControl, poolDefaultVersionControl)
	}
	if workItemTemplate != "" && workItemTemplate != poolDefaultWorkItemTemplate {
		return fmt.Sprintf("work_item_template %q (a restored project has %s)", workItemTemplate, poolDefaultWorkItemTemplate)
	}
	return ""
}

func poolPlanString(ctx context.Context, plan tfsdk.Plan, name string, diags *diag.Diagnostics) string {
	var value types.String
	diags.Append(plan.GetAttribute(ctx, path.Root(name), &value)...)
	if value.IsNull() || value.IsUnknown() {
		return ""
	}
	return value.ValueString()
}

// Create serves the plan from a leased standing project, or from the real Create (which
// fails on the cap, the honest outcome) when a standing project cannot give what the
// plan asks for.
func (r *poolProjectResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var diags diag.Diagnostics
	name := poolPlanString(ctx, req.Plan, "name", &diags)
	versionControl := poolPlanString(ctx, req.Plan, "version_control", &diags)
	template := poolPlanString(ctx, req.Plan, "work_item_template", &diags)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if reason := poolUnservableReason(versionControl, template); reason != "" {
		r.poolFallThrough(ctx, req, resp, reason)
		return
	}
	if !isPoolFixtureName(name) {
		r.poolFallThrough(ctx, req, resp, fmt.Sprintf("the name %q is not a generated fixture name (a standing project is only ever renamed to one)", name))
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("project pool", "the provider was not configured: no API client to lease a project with")
		return
	}
	if r.sizeErr != nil {
		resp.Diagnostics.AddError("project pool", r.sizeErr.Error())
		return
	}
	lock, err := r.poolFileLockFor()
	if err != nil {
		resp.Diagnostics.AddError("project pool", err.Error())
		return
	}

	api := r.newAPI(r.client)
	lastMismatch := ""
	for attempt := 0; attempt < poolMaxServeAttempts; attempt++ {
		// Read the state files on every attempt: other test processes add to them.
		exclude := poolMergeIDs(poolRejectedSnapshot(), r.state.rejectedIDs())
		opts := r.opts
		opts.Preferred = r.state.servedIDs()
		picked, seeded, err := poolObtain(ctx, api, lock, name, exclude, opts)
		if errors.Is(err, errPoolNoCandidate) {
			r.poolCreateLastResort(ctx, api, req, resp, err)
			return
		}
		if err != nil {
			resp.Diagnostics.AddError("project pool", err.Error())
			return
		}
		id, state, mismatch, ok := r.poolServeOnce(ctx, api, lock, req, resp, picked, seeded)
		if !ok {
			return
		}
		if mismatch == "" {
			r.state.recordServed(id)
			resp.State = state
			return
		}
		// The project is not what a fresh one would be (a fixture made from another
		// template, or one whose default team cannot be renamed): give it back and try
		// another.
		poolReject(id)
		r.state.recordRejected(id)
		lastMismatch = mismatch
		log.Printf("[pool] %s rejected: %s", id, mismatch)
		if err := r.poolGiveBack(api, lock, id, seeded); err != nil {
			resp.Diagnostics.AddError("project pool", err.Error())
			return
		}
	}
	r.poolFallThrough(ctx, req, resp, fmt.Sprintf("no project could be used in %d attempts (last: %s)", poolMaxServeAttempts, lastMismatch))
}

// poolObtain leases a standing project for name, or seeds the range by restoring a
// soft-deleted fixture straight into the lease when no standing project is free and
// the range is below its size (seeded is then true).
func poolObtain(ctx context.Context, api poolAPI, lock *poolFileLock, name string, exclude map[uuid.UUID]struct{}, opts poolOptions) (poolProject, bool, error) {
	picked, err := poolLeaseStanding(ctx, api, lock, name, exclude, opts)
	if err == nil {
		return picked, false, nil
	}
	if !errors.Is(err, errPoolSeed) {
		return poolProject{}, false, err
	}
	picked, err = poolAcquire(ctx, api, name, exclude, opts)
	if err != nil {
		return poolProject{}, false, err
	}
	return picked, true, nil
}

// poolFallThrough runs the real Create and adds a warning that the pool could not
// serve the configuration.
func (r *poolProjectResource) poolFallThrough(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse, reason string) {
	resp.Diagnostics.AddWarning(
		"project pool could not serve this configuration",
		fmt.Sprintf("%s=1 is set but the pool cannot serve this plan: %s. The real Create ran and fails on the organisation's project cap if it has no free slot.", ProjectPoolEnvVar, reason),
	)
	r.createReal(ctx, req, resp)
	if !resp.Diagnostics.HasError() {
		var id types.String
		if diags := resp.State.GetAttribute(ctx, path.Root("id"), &id); !diags.HasError() {
			poolMarkRealCreated(id.ValueString())
		}
	}
}

// poolCreateLastResort seeds the range by a real create when no standing project is
// free, the range is below its size and nothing soft-deleted can be restored. It never
// creates at or above the organisation's limit, and a failure says it was the last
// resort. The project it makes is released to the range on Delete like any other.
func (r *poolProjectResource) poolCreateLastResort(ctx context.Context, api poolAPI, req resource.CreateRequest, resp *resource.CreateResponse, cause error) {
	live, err := api.ListLive(ctx)
	if err != nil {
		resp.Diagnostics.AddError("project pool", fmt.Sprintf("%v; listing live projects to check the organisation's limit failed: %v", cause, err))
		return
	}
	deleted, err := api.ListDeleted(ctx)
	if err != nil {
		resp.Diagnostics.AddError("project pool", fmt.Sprintf("%v; listing deleted projects to check the organisation's limit failed: %v", cause, err))
		return
	}
	if total := live.Total + len(deleted); total >= poolOrgProjectLimit {
		resp.Diagnostics.AddError("project pool", fmt.Sprintf("no standing project is free, the range is below its size and nothing soft-deleted can be restored (%v), "+
			"and the organisation holds %d of %d projects, so none is created", cause, total, poolOrgProjectLimit))
		return
	}
	resp.Diagnostics.AddWarning("project pool seeds the range by a real create",
		fmt.Sprintf("no standing project is free, the range is below its size and nothing soft-deleted can be restored (%v)", cause))
	r.createReal(ctx, req, resp)
	if resp.Diagnostics.HasError() {
		resp.Diagnostics.AddError("project pool", fmt.Sprintf("the real create was the last resort to seed the standing range (no standing project free, none restorable: %v) and it failed", cause))
	}
}

// poolGiveBack returns a project this Create obtained and cannot use: a standing one is
// released to the range; one that was restored for this lease is soft-deleted again
// (the one soft-delete the pool keeps).
func (r *poolProjectResource) poolGiveBack(api poolAPI, lock *poolFileLock, id uuid.UUID, seeded bool) error {
	timeout := r.opts.DeleteWait + r.opts.RenameWait + r.opts.ClaimWait + r.opts.TeamWait + 2*r.opts.PollInterval
	// No request: the project pool serves a test fixture outside any Terraform operation.
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if seeded {
		return poolSoftDeleteRestored(ctx, api, id, r.opts)
	}
	_, err := poolReleaseStanding(ctx, api, lock, id, r.opts)
	return err
}

// poolServeOnce renames the obtained project's default team and brings it to the plan
// through the real Read and Update. ok=false means resp already carries the error (and
// the project was given back). A non-empty mismatch means the project has another
// template or source control than a fresh one.
func (r *poolProjectResource) poolServeOnce(ctx context.Context, api poolAPI, lock *poolFileLock, req resource.CreateRequest, resp *resource.CreateResponse, picked poolProject, seeded bool) (uuid.UUID, tfsdk.State, string, bool) {
	fail := func(summary string, detail string) (uuid.UUID, tfsdk.State, string, bool) {
		resp.Diagnostics.AddError(summary, detail)
		if relErr := r.poolGiveBack(api, lock, picked.ID, seeded); relErr != nil {
			resp.Diagnostics.AddError("project pool", relErr.Error())
		}
		return picked.ID, tfsdk.State{}, "", false
	}

	info, err := poolGetEventually(ctx, api, picked.ID, r.opts)
	if err != nil {
		return fail("project pool", err.Error())
	}
	if err := poolRenameDefaultTeam(ctx, api, picked, info, r.opts); err != nil {
		if errors.Is(err, errPoolTeamUnusable) {
			return picked.ID, tfsdk.State{}, err.Error(), true
		}
		return fail("project pool", err.Error())
	}

	// A renamed project's identity groups follow its name after a while. A group that is
	// not renamed in time is the test's problem to see: warn and go on.
	if err := poolWaitGroupsRenamed(ctx, api, picked.ID, picked.Name, picked.Was, r.opts); err != nil {
		if ctx.Err() != nil {
			return fail("project pool", err.Error())
		}
		resp.Diagnostics.AddWarning("project pool: identity groups not renamed", err.Error())
	}

	state, diags := r.bring(ctx, req, picked.ID)
	resp.Diagnostics.Append(diags...)
	if diags.HasError() {
		if relErr := r.poolGiveBack(api, lock, picked.ID, seeded); relErr != nil {
			resp.Diagnostics.AddError("project pool", relErr.Error())
		}
		return picked.ID, tfsdk.State{}, "", false
	}
	mismatch := poolFreshnessMismatch(ctx, state)
	return picked.ID, state, mismatch, true
}

// poolFreshnessMismatch compares the state the real resource produced with what a
// fresh create of an unset version_control and work_item_template gives.
func poolFreshnessMismatch(ctx context.Context, state tfsdk.State) string {
	var diags diag.Diagnostics
	var versionControl, template types.String
	diags.Append(state.GetAttribute(ctx, path.Root("version_control"), &versionControl)...)
	diags.Append(state.GetAttribute(ctx, path.Root("work_item_template"), &template)...)
	if diags.HasError() {
		return fmt.Sprintf("its state could not be read: %v", diags)
	}
	if versionControl.ValueString() != poolDefaultVersionControl {
		return fmt.Sprintf("version_control is %q", versionControl.ValueString())
	}
	if template.ValueString() != poolDefaultWorkItemTemplate {
		return fmt.Sprintf("work_item_template is %q", template.ValueString())
	}
	return ""
}

// poolBringToPlan runs the real Read for the restored project and then the real
// Update with the plan against that state, and returns Update's resulting state.
func (r *poolProjectResource) poolBringToPlan(ctx context.Context, req resource.CreateRequest, id uuid.UUID) (tfsdk.State, diag.Diagnostics) {
	var diags diag.Diagnostics
	schemaResp := &resource.SchemaResponse{}
	r.ProjectResource.Schema(ctx, resource.SchemaRequest{}, schemaResp)

	seed, err := poolSeedState(req.Plan.Raw, id)
	if err != nil {
		diags.AddError("project pool", err.Error())
		return tfsdk.State{}, diags
	}
	readReq := resource.ReadRequest{State: tfsdk.State{Schema: schemaResp.Schema, Raw: seed}}
	var readResp *resource.ReadResponse
	err = retry.Until(ctx, retry.Options{
		What:     fmt.Sprintf("the real Read to find the restored project %s", id),
		Timeout:  retry.Bound(r.opts.RestoreWait), // a zero wait is one real try, not the default
		Interval: r.opts.PollInterval,
	}, func(ctx context.Context) (bool, error) {
		readResp = &resource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: seed.Copy()}}
		r.ProjectResource.Read(ctx, readReq, readResp)
		diags.Append(readResp.Diagnostics...)
		if diags.HasError() {
			return false, errPoolReadFailed
		}
		// A project that was just restored can answer "does not exist" again for a
		// moment, and the real Read then removes it from state: read again.
		return !readResp.State.Raw.IsNull(), nil
	})
	switch {
	case err == nil:
	case errors.Is(err, errPoolReadFailed):
		return tfsdk.State{}, diags
	case retry.IsTimeout(err) && !retry.ContextEnded(err):
		diags.AddError("project pool", fmt.Sprintf("the real Read reports the restored project %s as gone", id))
		return tfsdk.State{}, diags
	default:
		diags.AddError("project pool", err.Error())
		return tfsdk.State{}, diags
	}

	planRaw, err := poolResolveUnknowns(req.Plan.Raw, readResp.State.Raw)
	if err != nil {
		diags.AddError("project pool", err.Error())
		return tfsdk.State{}, diags
	}
	updReq := resource.UpdateRequest{
		Config:       req.Config,
		Plan:         tfsdk.Plan{Schema: schemaResp.Schema, Raw: planRaw},
		State:        readResp.State,
		ProviderMeta: req.ProviderMeta,
	}
	updResp := &resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: readResp.State.Raw.Copy()}}
	r.ProjectResource.Update(ctx, updReq, updResp)
	diags.Append(updResp.Diagnostics...)
	if diags.HasError() {
		return tfsdk.State{}, diags
	}
	return updResp.State, diags
}

// poolSeedState is the state handed to the real Read: every attribute null except
// the id of the restored project and the plan's timeouts (so Read and Update keep
// honouring them).
func poolSeedState(plan tftypes.Value, id uuid.UUID) (tftypes.Value, error) {
	objectType, ok := plan.Type().(tftypes.Object)
	if !ok {
		return tftypes.Value{}, fmt.Errorf("project pool: the plan is a %s, not an object", plan.Type())
	}
	planValues := map[string]tftypes.Value{}
	if err := plan.As(&planValues); err != nil {
		return tftypes.Value{}, fmt.Errorf("project pool: reading the plan: %w", err)
	}
	seed := make(map[string]tftypes.Value, len(objectType.AttributeTypes))
	for attr, typ := range objectType.AttributeTypes {
		seed[attr] = tftypes.NewValue(typ, nil)
	}
	seed["id"] = tftypes.NewValue(tftypes.String, id.String())
	if timeouts, ok := planValues["timeouts"]; ok && timeouts.IsFullyKnown() {
		seed["timeouts"] = timeouts
	}
	return tftypes.NewValue(objectType, seed), nil
}

// poolResolveUnknowns replaces every unknown value of the create plan by the value
// the state has at the same path: what an update plan of the same project would
// carry for attributes the user did not set.
func poolResolveUnknowns(plan, state tftypes.Value) (tftypes.Value, error) {
	return tftypes.Transform(plan, func(p *tftypes.AttributePath, v tftypes.Value) (tftypes.Value, error) {
		if v.IsKnown() {
			return v, nil
		}
		found, remaining, err := tftypes.WalkAttributePath(state, p)
		if err != nil || len(remaining.Steps()) != 0 {
			return v, nil //nolint:nilerr // no value in the state: the real Update reports what stays unknown
		}
		value, ok := found.(tftypes.Value)
		if !ok {
			return v, nil
		}
		return value, nil
	})
}
