package wiki

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                     = (*WikiResource)(nil)
	_ resource.ResourceWithConfigure        = (*WikiResource)(nil)
	_ resource.ResourceWithImportState      = (*WikiResource)(nil)
	_ resource.ResourceWithConfigValidators = (*WikiResource)(nil)
	_ resource.ResourceWithModifyPlan       = (*WikiResource)(nil)
)

// WikiResource is the terraform-plugin-framework implementation of betterado_wiki.
type WikiResource struct {
	client *client.AggregatedClient
}

// NewWikiResource returns a new resource.Resource for betterado_wiki.
func NewWikiResource() resource.Resource {
	return &WikiResource{}
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *WikiResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_wiki"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *WikiResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a project wiki or a code wiki (published from a git repository) in Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The wiki ID (a UUID).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The wiki name. Changing it renames the wiki in place.",
				Validators:  []validator.String{nonBlankValidator()},
			},
			"type": schema.StringAttribute{
				Required:    true,
				Description: "The wiki type: `projectWiki` or `codeWiki`. Changing it forces a new resource.",
				Validators: []validator.String{
					stringvalidator.OneOf(
						string(azwiki.WikiTypeValues.ProjectWiki),
						string(azwiki.WikiTypeValues.CodeWiki),
					),
				},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the project that contains the wiki. Changing it forces a new resource.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplaceIfConfigured(),
				},
			},
			"mapped_path": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The folder of the repository that is shown as the wiki. Required for a `codeWiki`; the API cannot change it, so a change forces a new resource.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplaceIfConfigured(),
				},
			},
			"repository_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the git repository that backs a `codeWiki`. The API cannot change it, so a change forces a new resource.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplaceIfConfigured(),
				},
			},
			"version": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The branch a `codeWiki` is published from (the first entry of `versions`). Conflicts with `versions`; changing it replaces the published branch list in place.",
				Validators:  []validator.String{nonBlankValidator()},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"versions": schema.ListAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Description: "Every branch a `codeWiki` publishes, in order. Conflicts with `version`; the first entry is reported as `version`.",
				Validators: []validator.List{
					listvalidator.SizeAtLeast(1),
					listvalidator.UniqueValues(),
					listvalidator.ValueStringsAre(nonBlankValidator()),
				},
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
			},
			"remote_url": schema.StringAttribute{
				Computed:      true,
				Description:   "The remote web URL of the wiki.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"url": schema.StringAttribute{
				Computed:      true,
				Description:   "The REST URL of the wiki.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"is_disabled": schema.BoolAttribute{
				Computed:      true,
				Description:   "Whether the repository backing the wiki is disabled. A disabled wiki is treated as deleted and removed from state on refresh.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"properties": schema.MapAttribute{
				Computed:      true,
				ElementType:   types.StringType,
				Description:   "Server-provided properties of the wiki. Read-only: the API accepts no properties on create or update.",
				PlanModifiers: []planmodifier.Map{mapplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *WikiResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *WikiResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model wikiModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	wikiType := azwiki.WikiType(model.Type.ValueString())
	wikiArgs := &azwiki.WikiCreateParametersV2{
		Name: converter.String(model.Name.ValueString()),
		Type: &wikiType,
	}

	if stringKnown(model.ProjectID) {
		projectUUID, err := uuid.Parse(model.ProjectID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Invalid project_id", fmt.Sprintf("project_id is not a valid UUID: %s", err.Error()))
			return
		}
		wikiArgs.ProjectId = &projectUUID
	}

	if stringKnown(model.MappedPath) {
		wikiArgs.MappedPath = converter.String(model.MappedPath.ValueString())
	}

	if stringKnown(model.RepositoryID) {
		repoUUID, err := uuid.Parse(model.RepositoryID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Invalid repository_id", fmt.Sprintf("repository_id is not a valid UUID: %s", err.Error()))
			return
		}
		wikiArgs.RepositoryId = &repoUUID
	}

	// Create takes a single version; any further branches are published by the
	// update that follows.
	versions := desiredVersions(&model)
	if len(versions) > 0 {
		wikiArgs.Version = &git.GitVersionDescriptor{Version: converter.String(versions[0])}
	}

	created, err := r.client.WikiClient.CreateWiki(r.client.Ctx, azwiki.CreateWikiArgs{WikiCreateParams: wikiArgs})
	if err != nil {
		if wikiType == azwiki.WikiTypeValues.ProjectWiki && strings.Contains(err.Error(), "already exists") {
			// A project allows one project wiki. Never adopt (and later delete) a
			// wiki this resource did not create: the operator must import it.
			resp.Diagnostics.AddError(
				"Project wiki already exists",
				"The project already has a project wiki, so betterado_wiki will not take it over. "+
					"Import it with `terraform import <address> <project>/<wiki name>` to manage it, "+
					"or use a codeWiki. API error: "+err.Error(),
			)
			return
		}
		resp.Diagnostics.AddError("Error creating wiki", err.Error())
		return
	}

	flattenWiki(created, &model)

	if len(versions) > 1 {
		project := projectArg(created, model.ProjectID)
		_, err := r.client.WikiClient.UpdateWiki(r.client.Ctx, azwiki.UpdateWikiArgs{
			WikiIdentifier:   converter.String(created.Id.String()),
			Project:          project,
			UpdateParameters: &azwiki.WikiUpdateParameters{Versions: ptrTo(versionDescriptors(versions))},
		})
		var updated *azwiki.WikiV2
		if err == nil {
			updated, err = r.awaitWiki(ctx, created.Id.String(), derefString(project), wikiWant{versions: versions})
		}
		if err != nil {
			// The wiki exists: record it (tainted by the error) so it is not leaked.
			resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
			resp.Diagnostics.AddError("Error publishing wiki versions", err.Error())
			return
		}
		flattenWiki(updated, &model)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *WikiResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model wikiModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	wikiResp, err := r.client.WikiClient.GetWiki(ctx, azwiki.GetWikiArgs{WikiIdentifier: converter.String(model.ID.ValueString())})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading wiki", err.Error())
		return
	}

	// Treat a disabled wiki as deleted: ADO marks wikis as disabled when their
	// backing repository is soft-deleted (e.g. after a previous destroy cycle).
	if wikiResp != nil && wikiResp.IsDisabled != nil && *wikiResp.IsDisabled {
		resp.State.RemoveResource(ctx)
		return
	}

	flattenWiki(wikiResp, &model)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *WikiResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan wikiModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state wikiModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Name and versions are the only updatable attributes: every other
	// configurable attribute forces replacement.
	params := &azwiki.WikiUpdateParameters{}
	changed := false
	if !plan.Name.Equal(state.Name) {
		params.Name = converter.String(plan.Name.ValueString())
		changed = true
	}
	if want := desiredVersions(&plan); want != nil && !plan.Versions.Equal(state.Versions) {
		params.Versions = ptrTo(versionDescriptors(want))
		changed = true
	}
	if changed {
		_, err := r.client.WikiClient.UpdateWiki(r.client.Ctx, azwiki.UpdateWikiArgs{
			WikiIdentifier:   converter.String(state.ID.ValueString()),
			Project:          converter.String(state.ProjectID.ValueString()),
			UpdateParameters: params,
		})
		if err != nil {
			resp.Diagnostics.AddError("Error updating wiki", err.Error())
			return
		}
	}

	// Read back the updated state. The API acknowledges an update before every
	// replica serves it, so wait until the read reflects what was sent.
	wikiResp, err := r.awaitWiki(ctx, state.ID.ValueString(), state.ProjectID.ValueString(), wikiWant{
		name: plan.Name.ValueString(), versions: desiredVersions(&plan),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading wiki after update", err.Error())
		return
	}

	plan.ID = state.ID
	flattenWiki(wikiResp, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *WikiResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model wikiModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	wikiType := azwiki.WikiType(model.Type.ValueString())
	if wikiType == azwiki.WikiTypeValues.CodeWiki {
		// Code wikis can be deleted directly via the Wiki API.
		projectID := model.ProjectID.ValueString()
		_, err := r.client.WikiClient.DeleteWiki(ctx, azwiki.DeleteWikiArgs{
			WikiIdentifier: converter.String(model.ID.ValueString()),
			Project:        converter.String(projectID),
		})
		if err != nil {
			if !utils.ResponseWasNotFound(err) {
				resp.Diagnostics.AddError("Error deleting wiki", err.Error())
			}
		}
	} else if wikiType == azwiki.WikiTypeValues.ProjectWiki {
		r.deleteProjectWiki(ctx, resp, model)
	}
}

// deleteProjectWiki attempts all known strategies to delete a project wiki and
// blocks until GetWiki returns 404 (or gives up after 60 s of retries).
//
// ADO project-wiki deletion is subtle:
//   - DeleteWiki via the wiki REST API returns "not supported" for some API
//     versions / org configurations, but succeeds in others — so we try it first.
//   - If that fails, we delete the backing git repository (ADO auto-created
//     ".wiki" repo). Repo deletion is async: GetWiki may still return the wiki
//     for a few seconds afterwards, so we poll until it disappears.
func (r *WikiResource) deleteProjectWiki(ctx context.Context, resp *resource.DeleteResponse, model wikiModel) {
	projectID := model.ProjectID.ValueString()
	wikiID := model.ID.ValueString()

	// ── Strategy 1: try DeleteWiki (works for some ADO API versions) ──────────
	_, err := r.client.WikiClient.DeleteWiki(ctx, azwiki.DeleteWikiArgs{
		WikiIdentifier: converter.String(wikiID),
		Project:        converter.String(projectID),
	})
	if err == nil || utils.ResponseWasNotFound(err) {
		// Either deleted cleanly or was already gone.
		return
	}
	// "not supported" (or any other error) → fall through to Strategy 2.

	// ── Strategy 2: delete the backing git repository ─────────────────────────
	wikiResp, getErr := r.client.WikiClient.GetWiki(ctx, azwiki.GetWikiArgs{
		WikiIdentifier: converter.String(wikiID),
	})
	if getErr != nil {
		if utils.ResponseWasNotFound(getErr) {
			// Already gone (DeleteWiki may have succeeded asynchronously).
			return
		}
		resp.Diagnostics.AddError("Error reading wiki before delete", getErr.Error())
		return
	}

	if wikiResp.RepositoryId != nil {
		repoErr := r.client.GitReposClient.DeleteRepository(ctx, git.DeleteRepositoryArgs{
			RepositoryId: wikiResp.RepositoryId,
			Project:      converter.String(projectID),
		})
		if repoErr != nil && !utils.ResponseWasNotFound(repoErr) {
			resp.Diagnostics.AddError("Error deleting project wiki repository", repoErr.Error())
			return
		}
	}

	// ── Strategy 3: poll until wiki disappears (eventual consistency) ─────────
	// After repository deletion, ADO may take a few seconds to reflect the change
	// in the wiki REST API. Poll for up to 60 s before giving up.
	// A wiki is considered "gone" if GetWiki returns 404, or if IsDisabled=true
	// (ADO marks the wiki disabled when its backing repo is soft-deleted).
	err = retry.UntilGone(ctx, retry.Options{
		What:     fmt.Sprintf("wiki %s to disappear", wikiID),
		Timeout:  time.Minute, // a wiki still served after a minute is reported by the final delete below
		Delay:    wikiDeleteSettleInterval,
		Interval: wikiDeleteSettleInterval,
	}, func(ctx context.Context) (bool, error) {
		w, checkErr := r.client.WikiClient.GetWiki(ctx, azwiki.GetWikiArgs{
			WikiIdentifier: converter.String(wikiID),
		})
		// Any error (especially 404) means the wiki is gone.
		return checkErr == nil && !(w != nil && w.IsDisabled != nil && *w.IsDisabled), nil
	})
	if err == nil {
		return
	}
	if ctx.Err() != nil || retry.ContextEnded(err) || !retry.IsTimeout(err) {
		// The apply is stopping, or the wait failed for another reason: say so. The wiki is
		// already out of state, so the error names what may be left behind.
		resp.Diagnostics.AddError("waiting for the deleted wiki to disappear", err.Error())
		return
	}

	// Final attempt: if still present after polling, try DeleteWiki one more time
	// (in case the previous attempt was asynchronously queued). Best-effort:
	// the wiki is already removed from state; a residual failure here only
	// leaves an orphan the next apply or the API's own GC cleans up.
	if _, err := r.client.WikiClient.DeleteWiki(ctx, azwiki.DeleteWikiArgs{
		WikiIdentifier: converter.String(wikiID),
		Project:        converter.String(projectID),
	}); err != nil {
		resp.Diagnostics.AddWarning(
			"final DeleteWiki attempt failed (best-effort)",
			err.Error(),
		)
	}
}

// wikiDeleteSettleInterval is the pause before and between the reads that wait for a deleted
// wiki to disappear: the wiki REST API reflects the deletion of its repository after a few seconds.
const wikiDeleteSettleInterval = 5 * time.Second

// ── Helpers ───────────────────────────────────────────────────────────────────

// stringKnown reports whether a string holds a concrete, non-empty value.
func stringKnown(s types.String) bool {
	return !s.IsNull() && !s.IsUnknown() && s.ValueString() != ""
}

// projectArg picks the project to address a wiki in: the API response's project
// when present, otherwise the model's.
func projectArg(w *azwiki.WikiV2, fallback types.String) *string {
	if w != nil && w.ProjectId != nil {
		return converter.String(w.ProjectId.String())
	}
	if stringKnown(fallback) {
		return converter.String(fallback.ValueString())
	}
	return nil
}

func ptrTo[T any](v T) *T { return &v }
