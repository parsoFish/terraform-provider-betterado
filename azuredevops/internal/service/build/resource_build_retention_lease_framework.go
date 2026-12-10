package build

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// The service acknowledges a lease write before every replica serves it. buildRetentionLeaseAwait
// polls until a read shows the lease the write returned.
var (
	buildRetentionLeasePollInterval time.Duration // zero: the retry package's default
	buildRetentionLeasePollTimeout  time.Duration // zero: the retry package's default
)

// Compile-time interface checks.
var (
	_ resource.Resource                = &BuildRetentionLeaseResource{}
	_ resource.ResourceWithConfigure   = &BuildRetentionLeaseResource{}
	_ resource.ResourceWithImportState = &BuildRetentionLeaseResource{}
)

// BuildRetentionLeaseResource is the framework resource for betterado_build_retention_lease: a
// lease that keeps one pipeline run from being deleted by retention.
type BuildRetentionLeaseResource struct {
	client *client.AggregatedClient
}

// NewBuildRetentionLeaseResource returns a new framework resource.Resource for betterado_build_retention_lease.
func NewBuildRetentionLeaseResource() resource.Resource {
	return &BuildRetentionLeaseResource{}
}

func (r *BuildRetentionLeaseResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_retention_lease"
}

func (r *BuildRetentionLeaseResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a retention lease: a hold that keeps one pipeline run (and, optionally, its pipeline) from being " +
			"deleted by the project's retention policy until the lease expires.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID of the lease.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project the run belongs to. Changing it replaces the lease.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"run_id": schema.Int64Attribute{
				Required:      true,
				Description:   "The ID of the pipeline run to protect. Changing it replaces the lease.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
				Validators:    []validator.Int64{int64validator.AtLeast(1)},
			},
			"definition_id": schema.Int64Attribute{
				Required:      true,
				Description:   "The ID of the pipeline (build definition) the run belongs to. Changing it replaces the lease.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
				Validators:    []validator.Int64{int64validator.AtLeast(1)},
			},
			"owner_id": schema.StringAttribute{
				Required: true,
				Description: "A string that identifies what owns the lease, for example `Terraform:release-1`. It is not unique: " +
					"several leases can share an owner. Changing it replaces the lease.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"days_valid": schema.Int64Attribute{
				Required: true,
				Description: "The number of days the lease is valid, counted from when it was created. A lease valid for more than " +
					"100 years (36500 days) retains the run forever.",
				Validators: []validator.Int64{int64validator.AtLeast(1)},
			},
			"protect_pipeline": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Whether the lease also keeps the pipeline itself from being deleted while the lease is valid. Defaults to `false`.",
			},
			"created_on": schema.StringAttribute{
				Computed:      true,
				Description:   "When the lease was created (RFC 3339).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"valid_until": schema.StringAttribute{
				Computed:    true,
				Description: "The last day the lease is valid (RFC 3339).",
			},
		},
	}
}

func (r *BuildRetentionLeaseResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("betterado_build_retention_lease: expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	r.client = c
}

// errBuildRetentionLeaseGone marks a lease that no longer exists.
var errBuildRetentionLeaseGone = errors.New("the retention lease does not exist")

// lookup reads one lease. The service does not answer a missing lease with 404: it fails with a
// 500 NullReferenceException. That answer alone proves nothing, so the lease is looked for among
// the leases of its run (runID, when known) and only a list that omits it counts as gone.
func (r *BuildRetentionLeaseResource) lookup(ctx context.Context, project string, leaseID, runID int) (*build.RetentionLease, error) {
	got, err := r.client.BuildClient.GetRetentionLease(ctx, build.GetRetentionLeaseArgs{
		Project: converter.String(project),
		LeaseId: converter.Int(leaseID),
	})
	switch {
	case err == nil && got != nil:
		return got, nil
	case err == nil:
		return nil, fmt.Errorf("the API returned no lease %d", leaseID)
	case utils.ResponseWasNotFound(err):
		return nil, errBuildRetentionLeaseGone
	case !buildRetentionLeaseServiceMissing(err):
		return nil, err
	case runID <= 0:
		return nil, errBuildRetentionLeaseGone
	}

	list, listErr := r.client.BuildClient.GetRetentionLeasesForBuild(ctx, build.GetRetentionLeasesForBuildArgs{
		Project: converter.String(project),
		BuildId: converter.Int(runID),
	})
	if listErr != nil {
		return nil, fmt.Errorf("reading lease %d failed (%s) and so did listing the leases of run %d: %w", leaseID, err, runID, listErr)
	}
	if list != nil {
		for i := range *list {
			if l := (*list)[i]; l.LeaseId != nil && *l.LeaseId == leaseID {
				return &l, nil
			}
		}
	}
	return nil, errBuildRetentionLeaseGone
}

// buildRetentionLeaseAwait polls read until the lease shows what the write returned. A missing
// lease while polling is the lease not being served yet, not a deletion.
func buildRetentionLeaseAwait(ctx context.Context, written *build.RetentionLease, read func() (*build.RetentionLease, error)) error {
	err := retry.Until(ctx, retry.Options{
		What:      "the retention lease to show the written values",
		Timeout:   buildRetentionLeasePollTimeout,
		Interval:  buildRetentionLeasePollInterval,
		Retryable: func(err error) bool { return errors.Is(err, errBuildRetentionLeaseGone) },
	}, func(context.Context) (bool, error) {
		got, err := read()
		if err != nil {
			return false, err
		}
		return buildRetentionLeaseVisible(written, got), nil
	})
	return retry.Describe(err, func(t *retry.TimeoutError) string {
		return fmt.Sprintf("the retention lease did not show the written values within %s", t.Timeout)
	})
}

// buildRetentionLeaseVisible reports whether a read shows the end date and pipeline protection of the written lease.
func buildRetentionLeaseVisible(written, got *build.RetentionLease) bool {
	if written == nil || got == nil {
		return false
	}
	if (written.ProtectPipeline != nil && *written.ProtectPipeline) != (got.ProtectPipeline != nil && *got.ProtectPipeline) {
		return false
	}
	if written.ValidUntil == nil || got.ValidUntil == nil {
		return written.ValidUntil == got.ValidUntil
	}
	return written.ValidUntil.Time.Equal(got.ValidUntil.Time)
}

func (r *BuildRetentionLeaseResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_retention_lease Create: provider client not configured")
		return
	}
	var plan buildRetentionLeaseModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := plan.ProjectID.ValueString()

	created, err := r.client.BuildClient.AddRetentionLeases(ctx, build.AddRetentionLeasesArgs{
		Project: converter.String(project),
		NewLeases: &[]build.NewRetentionLease{{
			DaysValid:       converter.Int(int(plan.DaysValid.ValueInt64())),
			DefinitionId:    converter.Int(int(plan.DefinitionID.ValueInt64())),
			OwnerId:         converter.String(plan.OwnerID.ValueString()),
			ProtectPipeline: converter.Bool(plan.ProtectPipeline.ValueBool()),
			RunId:           converter.Int(int(plan.RunID.ValueInt64())),
		}},
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating build retention lease", err.Error())
		return
	}
	if created == nil || len(*created) != 1 || (*created)[0].LeaseId == nil {
		resp.Diagnostics.AddError("Error creating build retention lease",
			"the API did not return exactly one lease for the one that was requested")
		return
	}
	lease := (*created)[0]

	leaseID := *lease.LeaseId
	if err := buildRetentionLeaseAwait(ctx, &lease, func() (*build.RetentionLease, error) {
		return r.lookup(ctx, project, leaseID, int(plan.RunID.ValueInt64()))
	}); err != nil {
		resp.Diagnostics.AddError("Error reading build retention lease after create", err.Error())
		return
	}

	buildRetentionLeaseFlatten(&lease, project, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *BuildRetentionLeaseResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_retention_lease Read: provider client not configured")
		return
	}
	var state buildRetentionLeaseModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	leaseID, err := buildRetentionLeaseIDFromState(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid build retention lease state", err.Error())
		return
	}
	got, err := r.lookup(ctx, state.ProjectID.ValueString(), leaseID, int(state.RunID.ValueInt64()))
	if err != nil {
		if errors.Is(err, errBuildRetentionLeaseGone) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading build retention lease", err.Error())
		return
	}
	buildRetentionLeaseFlatten(got, state.ProjectID.ValueString(), &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *BuildRetentionLeaseResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_retention_lease Update: provider client not configured")
		return
	}
	var plan, state buildRetentionLeaseModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := plan.ProjectID.ValueString()
	leaseID, err := buildRetentionLeaseIDFromState(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid build retention lease state", err.Error())
		return
	}

	updated, err := r.client.BuildClient.UpdateRetentionLease(ctx, build.UpdateRetentionLeaseArgs{
		Project: converter.String(project),
		LeaseId: converter.Int(leaseID),
		LeaseUpdate: &build.RetentionLeaseUpdate{
			DaysValid:       converter.Int(int(plan.DaysValid.ValueInt64())),
			ProtectPipeline: converter.Bool(plan.ProtectPipeline.ValueBool()),
		},
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating build retention lease", err.Error())
		return
	}
	if updated == nil {
		resp.Diagnostics.AddError("Error updating build retention lease", "the API returned no lease")
		return
	}
	if err := buildRetentionLeaseAwait(ctx, updated, func() (*build.RetentionLease, error) {
		return r.lookup(ctx, project, leaseID, int(plan.RunID.ValueInt64()))
	}); err != nil {
		resp.Diagnostics.AddError("Error reading build retention lease after update", err.Error())
		return
	}

	plan.ID = state.ID
	buildRetentionLeaseFlatten(updated, project, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *BuildRetentionLeaseResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_retention_lease Delete: provider client not configured")
		return
	}
	var state buildRetentionLeaseModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	leaseID, err := buildRetentionLeaseIDFromState(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid build retention lease state", err.Error())
		return
	}
	err = r.client.BuildClient.DeleteRetentionLeasesById(ctx, build.DeleteRetentionLeasesByIdArgs{
		Project: converter.String(state.ProjectID.ValueString()),
		Ids:     &[]int{leaseID},
	})
	if err != nil && !utils.ResponseWasNotFound(err) && !buildRetentionLeaseServiceMissing(err) {
		resp.Diagnostics.AddError("Error deleting build retention lease", err.Error())
	}
}

// ImportState imports a lease by "<project ID or name>/<lease ID>". days_valid is derived from the
// lease's dates.
func (r *BuildRetentionLeaseResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	project, leaseID, err := buildRetentionLeaseParseID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), fmt.Sprint(leaseID))...)
}
