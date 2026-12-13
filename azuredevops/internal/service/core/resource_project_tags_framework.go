package core

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// projectTagsKeyPrefix is the property-name prefix under which the service
// stores a project's tags.
const projectTagsKeyPrefix = "Microsoft.TeamFoundation.Project.Tag."

// Compile-time interface checks.
var (
	_ resource.Resource                = (*ProjectTagsResource)(nil)
	_ resource.ResourceWithConfigure   = (*ProjectTagsResource)(nil)
	_ resource.ResourceWithImportState = (*ProjectTagsResource)(nil)
)

// ProjectTagsResource is the terraform-plugin-framework implementation of
// betterado_project_tags.
type ProjectTagsResource struct {
	client *client.AggregatedClient
}

func NewProjectTagsResource() resource.Resource {
	return &ProjectTagsResource{}
}

// projectTagsModel is the Terraform state model for betterado_project_tags.
type projectTagsModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Tags      types.Set    `tfsdk:"tags"`
}

func (r *ProjectTagsResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_project_tags"
}

func (r *ProjectTagsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the tags of an Azure DevOps project: the whole set. Creating it on a project that already has other tags fails and names them: add them to the configuration, or import the resource first.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the project.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"tags": schema.SetAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "Set of tag names to assign to the project.",
				Validators: []validator.Set{
					// A null element (an unset variable) would otherwise be read as an empty set.
					setvalidator.NoNullValues(),
					setvalidator.ValueStringsAre(
						stringvalidator.LengthAtLeast(1),
					),
				},
			},
		},
	}
}

func (r *ProjectTagsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *ProjectTagsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model projectTagsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID, err := uuid.Parse(model.ProjectID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("parsing project_id", err.Error())
		return
	}

	model.ID = types.StringValue(projectID.String())
	unmanaged, err := r.unmanagedTags(ctx, model)
	if err != nil {
		resp.Diagnostics.AddError("reading project tags before create", err.Error())
		return
	}
	if len(unmanaged) > 0 {
		resp.Diagnostics.AddError("The project already has other tags", fmt.Sprintf(
			"betterado_project_tags manages every tag of project %[1]s, which also has: %[2]s. Nothing was changed. "+
				"Add them to tags, or run terraform import for this resource with the ID %[1]s so that the plan shows their removal.",
			projectID, strings.Join(unmanaged, ", ")))
		return
	}

	tags := r.expandTags(ctx, model.Tags)
	if err := r.client.CoreClient.SetProjectProperties(ctx, adocore.SetProjectPropertiesArgs{
		PatchDocument: tags,
		ProjectId:     &projectID,
	}); err != nil {
		resp.Diagnostics.AddError("creating project tags", err.Error())
		return
	}

	if err := r.settleTags(ctx, &model, r.flattenTagsFromSet(ctx, model.Tags)); err != nil {
		resp.Diagnostics.AddError("reading project tags after create", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *ProjectTagsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model projectTagsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.readTags(ctx, &model); err != nil {
		// The project was deleted outside Terraform.
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("reading project tags", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *ProjectTagsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan projectTagsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	plan.ID = state.ID
	projectID, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("parsing project id", err.Error())
		return
	}

	// Compute add/remove sets.
	existingTags := r.flattenTagsFromSet(ctx, state.Tags)
	desiredTags := r.flattenTagsFromSet(ctx, plan.Tags)

	tagsToAdd := difference(desiredTags, existingTags)
	tagsToRemove := difference(existingTags, desiredTags)

	ops := make([]webapi.JsonPatchOperation, 0, len(tagsToAdd)+len(tagsToRemove))
	for _, tag := range tagsToRemove {
		ops = append(ops, webapi.JsonPatchOperation{
			From:  converter.String(""),
			Op:    converter.ToPtr(webapi.OperationValues.Remove),
			Path:  converter.String("/" + projectTagsKeyPrefix + tag),
			Value: nil,
		})
	}
	for _, tag := range tagsToAdd {
		ops = append(ops, webapi.JsonPatchOperation{
			From:  converter.String(""),
			Op:    converter.ToPtr(webapi.OperationValues.Add),
			Path:  converter.String("/" + projectTagsKeyPrefix + tag),
			Value: converter.String("true"),
		})
	}

	if len(ops) > 0 {
		if err := r.client.CoreClient.SetProjectProperties(ctx, adocore.SetProjectPropertiesArgs{
			PatchDocument: &ops,
			ProjectId:     &projectID,
		}); err != nil {
			resp.Diagnostics.AddError("updating project tags", err.Error())
			return
		}
	}

	if err := r.settleTags(ctx, &plan, desiredTags); err != nil {
		resp.Diagnostics.AddError("reading project tags after update", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ProjectTagsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model projectTagsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("parsing project id", err.Error())
		return
	}

	tags := r.expandTagsForRemove(ctx, model.Tags)
	// Azure DevOps SetProjectProperties rejects an empty patch document with
	// "At least one operation is required for Apply". Skip the API call when
	// there are no tags to remove — the state is already clean.
	if tags == nil || len(*tags) == 0 {
		return
	}
	if err := r.client.CoreClient.SetProjectProperties(ctx, adocore.SetProjectPropertiesArgs{
		PatchDocument: tags,
		ProjectId:     &projectID,
	}); err != nil {
		// The project is already gone, and its tags with it.
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("deleting project tags", err.Error())
	}
}

func (r *ProjectTagsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	model := projectTagsModel{
		ID:        types.StringValue(req.ID),
		ProjectID: types.StringValue(req.ID),
	}
	if err := r.readTags(ctx, &model); err != nil {
		resp.Diagnostics.AddError("importing project tags", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func (r *ProjectTagsResource) expandTags(ctx context.Context, s types.Set) *[]webapi.JsonPatchOperation {
	var tagNames []string
	s.ElementsAs(ctx, &tagNames, false)
	ops := make([]webapi.JsonPatchOperation, 0, len(tagNames))
	for _, tag := range tagNames {
		ops = append(ops, webapi.JsonPatchOperation{
			From:  converter.String(""),
			Op:    converter.ToPtr(webapi.OperationValues.Add),
			Path:  converter.String("/" + projectTagsKeyPrefix + tag),
			Value: converter.String("true"),
		})
	}
	return &ops
}

func (r *ProjectTagsResource) expandTagsForRemove(ctx context.Context, s types.Set) *[]webapi.JsonPatchOperation {
	var tagNames []string
	s.ElementsAs(ctx, &tagNames, false)
	ops := make([]webapi.JsonPatchOperation, 0, len(tagNames))
	for _, tag := range tagNames {
		ops = append(ops, webapi.JsonPatchOperation{
			From:  converter.String(""),
			Op:    converter.ToPtr(webapi.OperationValues.Remove),
			Path:  converter.String("/" + projectTagsKeyPrefix + tag),
			Value: nil,
		})
	}
	return &ops
}

func (r *ProjectTagsResource) flattenTagsFromSet(ctx context.Context, s types.Set) []string {
	var tagNames []string
	s.ElementsAs(ctx, &tagNames, false)
	return tagNames
}

// projectTagsUnmanagedTimeout bounds how long a create waits for tags it does not name to go
// away: reads can still show the tags of a resource that was destroyed a moment ago. A variable
// so tests can shorten it.
var projectTagsUnmanagedTimeout = 15 * time.Second

// unmanagedTags returns the tags the project holds that the plan does not name. The resource
// manages the whole set, so a create over them could never read back as planned, and removing
// them would be a change the plan did not show.
func (r *ProjectTagsResource) unmanagedTags(ctx context.Context, plan projectTagsModel) ([]string, error) {
	want := r.flattenTagsFromSet(ctx, plan.Tags)
	unmanaged, err := retry.UntilValue(ctx, retry.Options{
		What:     "the project to have no tags besides the planned ones",
		Timeout:  projectTagsUnmanagedTimeout,
		Interval: defaultProjectTagsConverge.interval,
	}, func(ctx context.Context) ([]string, bool, error) {
		current := plan
		if err := r.readTags(ctx, &current); err != nil {
			return nil, false, err
		}
		others := difference(r.flattenTagsFromSet(ctx, current.Tags), want)
		return others, len(others) == 0, nil
	})
	if err != nil && (!retry.IsTimeout(err) || retry.ContextEnded(err)) {
		return nil, err
	}
	sort.Strings(unmanaged)
	return unmanaged, nil
}

func (r *ProjectTagsResource) readTags(ctx context.Context, model *projectTagsModel) error {
	projectID, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		return err
	}

	props, err := r.client.CoreClient.GetProjectProperties(ctx, adocore.GetProjectPropertiesArgs{
		ProjectId: &projectID,
		Keys:      &[]string{projectTagsKeyPrefix + "*"},
	})
	if err != nil {
		return err
	}

	tagsVal, diags := types.SetValueFrom(ctx, types.StringType, projectTagsFromProperties(props))
	if diags.HasError() {
		return fmt.Errorf("building tags set: %v", diags)
	}
	model.Tags = tagsVal
	model.ProjectID = types.StringValue(projectID.String())
	return nil
}

// settleTags reads the project's tags until cfg.stableReads reads in a row
// equal want, so that the service's lagging reads have caught up before the
// apply returns. It fails when the service has not shown the write in time.
func (r *ProjectTagsResource) settleTags(ctx context.Context, model *projectTagsModel, want []string) error {
	return waitForProjectTags(ctx, want, func() ([]string, error) {
		if err := r.readTags(ctx, model); err != nil {
			return nil, err
		}
		return r.flattenTagsFromSet(ctx, model.Tags), nil
	}, defaultProjectTagsConverge)
}

// defaultProjectTagsConverge bounds how long a write waits for reads to show it.
var defaultProjectTagsConverge = teamConvergeConfig{
	timeout:     teamConvergeTimeout,
	interval:    teamConvergeInterval,
	stableReads: 2,
}

// waitForProjectTags calls read until stableReads reads in a row return exactly
// the tags in want, and fails with a clear error on timeout or when ctx ends.
func waitForProjectTags(ctx context.Context, want []string, read func() ([]string, error), cfg teamConvergeConfig) error {
	wantSet := make(map[string]struct{}, len(want))
	for _, tag := range want {
		wantSet[tag] = struct{}{}
	}
	err := retry.Until(ctx, cfg.options("the project tags"), func(context.Context) (bool, error) {
		got, err := read()
		if err != nil {
			return false, err
		}
		return projectTagsEqual(wantSet, got), nil
	})
	return retry.Describe(err, func(*retry.TimeoutError) string {
		return fmt.Sprintf("after waiting %s the service still does not show the written tags; apply again once it has caught up", cfg.timeout)
	})
}

func projectTagsEqual(want map[string]struct{}, got []string) bool {
	gotSet := make(map[string]struct{}, len(got))
	for _, tag := range got {
		gotSet[tag] = struct{}{}
	}
	if len(gotSet) != len(want) {
		return false
	}
	for tag := range want {
		if _, ok := gotSet[tag]; !ok {
			return false
		}
	}
	return true
}

// projectTagsFromProperties returns the tag names among the project's
// properties: the property name without the tag key prefix.
func projectTagsFromProperties(props *[]adocore.ProjectProperty) []string {
	tags := []string{}
	if props == nil {
		return tags
	}
	for _, p := range *props {
		if p.Name != nil && strings.HasPrefix(*p.Name, projectTagsKeyPrefix) && len(*p.Name) > len(projectTagsKeyPrefix) {
			tags = append(tags, strings.TrimPrefix(*p.Name, projectTagsKeyPrefix))
		}
	}
	return tags
}

// difference returns elements in b that are not in a.
func difference(b, a []string) []string {
	aMap := make(map[string]struct{}, len(a))
	for _, v := range a {
		aMap[v] = struct{}{}
	}
	var result []string
	for _, v := range b {
		if _, ok := aMap[v]; !ok {
			result = append(result, v)
		}
	}
	return result
}
