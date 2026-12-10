package workitemtracking

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// parentRef returns what the service takes as the parent of the query: the
// root area name or the parent folder id.
func (m workItemQueryModel) parentRef() string {
	if !m.Area.IsNull() && !m.Area.IsUnknown() && m.Area.ValueString() != "" {
		return m.Area.ValueString()
	}
	if !m.ParentID.IsNull() && !m.ParentID.IsUnknown() {
		return m.ParentID.ValueString()
	}
	return ""
}

// workItemQueryKnown reports whether a plan value carries a value to send.
func workItemQueryKnown(v interface {
	IsNull() bool
	IsUnknown() bool
},
) bool {
	return !v.IsNull() && !v.IsUnknown()
}

// workItemQueryBody builds the request body from the plan. The service takes
// only the name and the WIQL: it derives the columns, the sort order and the
// visibility itself and ignores them in a write.
func workItemQueryBody(m workItemQueryModel) *workitemtracking.QueryHierarchyItem {
	return &workitemtracking.QueryHierarchyItem{
		Name:     converter.String(m.Name.ValueString()),
		Wiql:     converter.String(m.Wiql.ValueString()),
		IsFolder: converter.Bool(false),
	}
}

// workItemQueryPublicForArea is the visibility the service gives a query in
// the root area: public under Shared Queries, private under My Queries.
func workItemQueryPublicForArea(area string) (public, known bool) {
	switch area {
	case workItemQuerySharedArea:
		return true, true
	case workItemQueryMyArea:
		return false, true
	}
	return false, false
}

// workItemQueryCheckPublic rejects a configured is_public the service does not
// give the query, with the reason, instead of Terraform's bare inconsistent
// result error.
func workItemQueryCheckPublic(configured types.Bool, q *workitemtracking.QueryHierarchyItem) error {
	if !workItemQueryKnown(configured) || q.IsPublic == nil || *q.IsPublic == configured.ValueBool() {
		return nil
	}
	return fmt.Errorf("is_public = %t was not applied: the service derives it from the area, public under %q and private under %q",
		configured.ValueBool(), workItemQuerySharedArea, workItemQueryMyArea)
}

// workItemQueryWant is what a write asked for, used to tell when a read
// reflects it.
type workItemQueryWant struct {
	name     string
	wiql     string
	prevWiql string // the WIQL before an update; empty on create
	area     string
	parentID string
}

func workItemQueryWantOf(m workItemQueryModel) workItemQueryWant {
	w := workItemQueryWant{name: m.Name.ValueString(), wiql: m.Wiql.ValueString()}
	if workItemQueryKnown(m.Area) {
		w.area = m.Area.ValueString()
	}
	if workItemQueryKnown(m.ParentID) {
		w.parentID = m.ParentID.ValueString()
	}
	return w
}

// mismatch names the first thing the read q does not yet show of what the
// write asked for, or returns "" when q reflects the write.
func (w workItemQueryWant) mismatch(q *workitemtracking.QueryHierarchyItem) string {
	if q.IsDeleted != nil && *q.IsDeleted {
		return "the query is still deleted"
	}
	if q.Name == nil || *q.Name != w.name {
		return fmt.Sprintf("name is %q, want %q", workItemQueryDeref(q.Name), w.name)
	}
	if q.Wiql == nil {
		return "the read carries no wiql"
	}
	// The service rewrites WIQL (keywords, brackets), so a read is not compared
	// with the written text; it is stale when it still shows the previous one.
	if w.prevWiql != "" && !workItemQueryWiqlEqual(w.wiql, w.prevWiql) && workItemQueryWiqlEqual(*q.Wiql, w.prevWiql) {
		return "the read still shows the previous wiql"
	}
	return w.parentMismatch(q)
}

func (w workItemQueryWant) parentMismatch(q *workitemtracking.QueryHierarchyItem) string {
	switch {
	case w.area != "":
		if q.Path == nil || *q.Path != w.area+"/"+w.name {
			return fmt.Sprintf("path is %q, want %q", workItemQueryDeref(q.Path), w.area+"/"+w.name)
		}
	case w.parentID != "":
		if got := workItemQueryParentID(q); got != "" && !strings.EqualFold(got, w.parentID) {
			return fmt.Sprintf("parent is %s, want %s", got, w.parentID)
		}
	}
	return ""
}

// workItemQueryLinkEndBrackets matches the brackets around the Source and
// Target of a link query, which the service strips.
var workItemQueryLinkEndBrackets = regexp.MustCompile(`\[(source|target)\]\.`)

// workItemQueryWiqlEqual compares two WIQL texts the way the service does: it
// ignores case (the service lowercases keywords) and runs of whitespace.
func workItemQueryWiqlEqual(a, b string) bool {
	norm := func(s string) string {
		s = strings.ToLower(strings.Join(strings.Fields(s), " "))
		return workItemQueryLinkEndBrackets.ReplaceAllString(s, "$1.")
	}
	return norm(a) == norm(b)
}

func workItemQueryDeref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// settle reads the query until the read reflects the write, because the
// service serves the old query for a few seconds after a write. It gives up
// with a clear error after the settle timeout.
func (r *WorkItemQueryResource) settle(ctx context.Context, projectID, id string, want workItemQueryWant) (*workitemtracking.QueryHierarchyItem, error) {
	var last string
	q, err := retry.UntilValue(ctx, retry.Options{
		What:      fmt.Sprintf("query %s to reflect the write", id),
		Timeout:   retry.Or(r.settleTimeout, workItemQueryDefaultSettleTimeout),
		Interval:  r.settleInterval,
		Retryable: utils.ResponseWasNotFound,
	}, func(ctx context.Context) (*workitemtracking.QueryHierarchyItem, bool, error) {
		q, err := r.getQuery(ctx, projectID, id)
		switch {
		case err != nil && utils.ResponseWasNotFound(err):
			last = "the query is not visible yet"
			return nil, false, err
		case err != nil:
			return nil, false, fmt.Errorf("reading query %s: %w", id, err)
		case q == nil:
			last = "the read returned no query"
			return nil, false, nil
		}
		last = want.mismatch(q)
		return q, last == "", nil
	})
	if err != nil {
		if retry.IsTimeout(err) {
			return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
				return fmt.Sprintf("query %s did not reflect the write within %s: %s", id, t.Timeout, last)
			})
		}
		return nil, err
	}
	return q, nil
}

// getQuery reads a query with its WIQL, clauses and columns, including a
// soft-deleted one.
func (r *WorkItemQueryResource) getQuery(ctx context.Context, projectID, id string) (*workitemtracking.QueryHierarchyItem, error) {
	return r.client.WorkItemTrackingClient.GetQuery(ctx, workitemtracking.GetQueryArgs{
		Project:        &projectID,
		Query:          &id,
		Expand:         converter.ToPtr(workitemtracking.QueryExpandValues.All),
		IncludeDeleted: converter.Bool(true),
	})
}

// applyQuery copies an API query into the model. parent_id and area keep the
// form the configuration uses (a direct child of a root area is `area`,
// unless the model addresses its parent by id).
func (m *workItemQueryModel) applyQuery(q *workitemtracking.QueryHierarchyItem) error {
	v, err := workItemQueryViewOf(q)
	if err != nil {
		return err
	}
	if !v.ID.IsNull() {
		m.ID = v.ID
	}
	if !v.Name.IsNull() {
		m.Name = v.Name
	}
	// The service lowercases WIQL keywords: keep the configured text when the
	// read differs from it only in case and whitespace.
	if !v.Wiql.IsNull() && !(workItemQueryKnown(m.Wiql) && workItemQueryWiqlEqual(v.Wiql.ValueString(), m.Wiql.ValueString())) {
		m.Wiql = v.Wiql
	}
	switch {
	case !v.IsPublic.IsNull():
		m.IsPublic = v.IsPublic
	case m.IsPublic.IsNull() || m.IsPublic.IsUnknown():
		m.IsPublic = types.BoolValue(false)
	}
	m.IsDeleted = v.IsDeleted
	m.Path = v.Path
	m.Columns = v.Columns
	m.SortColumns = v.SortColumns
	m.QueryType = v.QueryType
	m.RecursionOption = v.RecursionOption
	m.FilterOptions = v.FilterOptions
	m.Clauses = v.Clauses
	m.LinkClauses = v.LinkClauses
	m.SourceClauses = v.SourceClauses
	m.TargetClauses = v.TargetClauses
	m.IsInvalidSyntax = v.IsInvalidSyntax
	m.CreatedBy = v.CreatedBy
	m.CreatedDate = v.CreatedDate
	m.LastModifiedBy = v.LastModifiedBy
	m.LastModifiedDate = v.LastModifiedDate
	m.LastExecutedBy = v.LastExecutedBy
	m.LastExecutedDate = v.LastExecutedDate
	m.applyParent(q)
	return nil
}

// applyParent refreshes parent_id and area from the query path, so a query
// moved in the portal shows as a change.
func (m *workItemQueryModel) applyParent(q *workitemtracking.QueryHierarchyItem) {
	if q.Path == nil {
		return
	}
	parentPath, depth := workItemQueryParentPath(*q.Path)
	if depth < 1 {
		return
	}
	parentID := workItemQueryParentID(q)
	addressedByID := workItemQueryKnown(m.ParentID)
	if depth == 1 && !addressedByID {
		m.Area = types.StringValue(parentPath)
		m.ParentID = types.StringNull()
		return
	}
	m.Area = types.StringNull()
	switch {
	case parentID == "":
		// The response carries no parent link: keep what is known.
	case addressedByID && strings.EqualFold(m.ParentID.ValueString(), parentID):
		// Same folder, keep the configured spelling.
	default:
		m.ParentID = types.StringValue(parentID)
	}
}

// nullUnknowns turns every unknown attribute into null so the model can be
// saved as state after a partial failure.
func (m *workItemQueryModel) nullUnknowns(ctx context.Context) {
	for _, s := range []*types.String{
		&m.ID, &m.Path, &m.QueryType, &m.RecursionOption, &m.FilterOptions,
		&m.Clauses, &m.LinkClauses, &m.SourceClauses, &m.TargetClauses, &m.CreatedBy, &m.CreatedDate,
		&m.LastModifiedBy, &m.LastModifiedDate, &m.LastExecutedBy, &m.LastExecutedDate,
	} {
		if s.IsUnknown() {
			*s = types.StringNull()
		}
	}
	for _, b := range []*types.Bool{&m.IsPublic, &m.IsDeleted, &m.IsInvalidSyntax} {
		if b.IsUnknown() {
			*b = types.BoolNull()
		}
	}
	if m.Columns.IsUnknown() {
		m.Columns = types.ListNull(types.StringType)
	}
	if m.SortColumns.IsUnknown() {
		m.SortColumns = types.ListNull(m.SortColumns.ElementType(ctx))
	}
}

// ── CRUD ──────────────────────────────────────────────────────────────────────

func (r *WorkItemQueryResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan workItemQueryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := plan.ProjectID.ValueString()
	parent := plan.parentRef()
	body := workItemQueryBody(plan)
	want := workItemQueryWantOf(plan)
	var configuredPublic types.Bool
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("is_public"), &configuredPublic)...)
	if resp.Diagnostics.HasError() {
		return
	}

	q, err := r.client.WorkItemTrackingClient.CreateQuery(ctx, workitemtracking.CreateQueryArgs{
		Project:     &projectID,
		Query:       &parent,
		PostedQuery: body,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating work item query", err.Error())
		return
	}
	if q == nil || q.Id == nil {
		resp.Diagnostics.AddError("Error creating work item query", "API returned nil response or nil ID")
		return
	}

	plan.ID = types.StringValue(q.Id.String())
	settled, err := r.settle(ctx, projectID, plan.ID.ValueString(), want)
	if err != nil {
		// The query exists: keep it in state so it is tracked and tainted.
		plan.nullUnknowns(ctx)
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		resp.Diagnostics.AddError("Error confirming created work item query", err.Error())
		return
	}
	if err := plan.applyQuery(settled); err != nil {
		resp.Diagnostics.AddError("Error reading created work item query", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if err := workItemQueryCheckPublic(configuredPublic, settled); err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("is_public"), "is_public not applied", err.Error())
	}
}

func (r *WorkItemQueryResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state workItemQueryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueString()
	projectID := state.ProjectID.ValueString()

	q, err := r.getQuery(ctx, projectID, id)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Error reading work item query",
			fmt.Sprintf("GetQuery(%s): %v", id, err),
		)
		return
	}
	if q == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	// Validate that the returned item is not a folder.
	if q.IsFolder != nil && *q.IsFolder {
		resp.Diagnostics.AddError(
			"Unexpected query type",
			fmt.Sprintf("query %s is a folder, expected a query", id),
		)
		return
	}

	if err := state.applyQuery(q); err != nil {
		resp.Diagnostics.AddError("Error reading work item query", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *WorkItemQueryResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state workItemQueryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueString()
	projectID := plan.ProjectID.ValueString()
	body := workItemQueryBody(plan)
	want := workItemQueryWantOf(plan)
	var configuredPublic types.Bool
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("is_public"), &configuredPublic)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if state.IsDeleted.ValueBool() {
		body.IsDeleted = converter.Bool(false) // restores a query deleted outside Terraform
	}

	_, err := r.client.WorkItemTrackingClient.UpdateQuery(ctx, workitemtracking.UpdateQueryArgs{
		Project:     &projectID,
		Query:       &id,
		QueryUpdate: body,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating work item query", err.Error())
		return
	}

	plan.ID = state.ID
	if plan.parentRef() != state.parentRef() {
		if err := r.move(ctx, projectID, id, plan.parentRef()); err != nil {
			resp.Diagnostics.AddError("Error moving work item query", err.Error())
			return
		}
	}

	want.prevWiql = state.Wiql.ValueString()
	settled, err := r.settle(ctx, projectID, id, want)
	if err != nil {
		resp.Diagnostics.AddError("Error confirming updated work item query", err.Error())
		return
	}
	if err := plan.applyQuery(settled); err != nil {
		resp.Diagnostics.AddError("Error reading updated work item query", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if err := workItemQueryCheckPublic(configuredPublic, settled); err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("is_public"), "is_public not applied", err.Error())
	}
}

// move re-parents an existing query: the service moves a query when its id is
// posted under the new parent.
func (r *WorkItemQueryResource) move(ctx context.Context, projectID, id, parent string) error {
	queryID, err := uuid.Parse(id)
	if err != nil {
		return fmt.Errorf("query id %q is not a UUID: %w", id, err)
	}
	_, err = r.client.WorkItemTrackingClient.CreateQuery(ctx, workitemtracking.CreateQueryArgs{
		Project:     &projectID,
		Query:       &parent,
		PostedQuery: &workitemtracking.QueryHierarchyItem{Id: &queryID},
	})
	return err
}

func (r *WorkItemQueryResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state workItemQueryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueString()
	projectID := state.ProjectID.ValueString()

	err := r.client.WorkItemTrackingClient.DeleteQuery(ctx, workitemtracking.DeleteQueryArgs{
		Project: &projectID,
		Query:   &id,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return // already gone
		}
		resp.Diagnostics.AddError("Error deleting work item query", err.Error())
	}
}

// ImportState takes `<project_id>/<query_id>`: reading a query needs the
// project as well as the query id.
func (r *WorkItemQueryResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	if len(parts) != 2 || !uuidRegexp.MatchString(parts[0]) || !uuidRegexp.MatchString(parts[1]) {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected `<project_id>/<query_id>` with both parts UUIDs, got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}

// ModifyPlan checks the WIQL against the service when it is new or changed,
// so a bad query fails at plan time instead of at apply.
func (r *WorkItemQueryResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || r.client == nil {
		return // destroy, or the provider is not configured yet
	}
	var plan workItemQueryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var configuredPublic types.Bool
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("is_public"), &configuredPublic)...)
	if workItemQueryKnown(configuredPublic) && workItemQueryKnown(plan.Area) {
		if want, ok := workItemQueryPublicForArea(plan.Area.ValueString()); ok && want != configuredPublic.ValueBool() {
			resp.Diagnostics.AddAttributeError(path.Root("is_public"), "Invalid is_public",
				fmt.Sprintf("The service derives is_public from the area: public under %q, private under %q. Remove is_public or set it to %t.",
					workItemQuerySharedArea, workItemQueryMyArea, want))
		}
	}
	parent := plan.parentRef()
	if !workItemQueryKnown(plan.Wiql) || !workItemQueryKnown(plan.ProjectID) || !workItemQueryKnown(plan.Name) || parent == "" {
		return // not known until apply
	}
	if !req.State.Raw.IsNull() {
		var state workItemQueryModel
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if state.Wiql.Equal(plan.Wiql) {
			return
		}
	}

	projectID := plan.ProjectID.ValueString()
	_, err := r.client.WorkItemTrackingClient.CreateQuery(ctx, workitemtracking.CreateQueryArgs{
		Project: &projectID,
		Query:   &parent,
		PostedQuery: &workitemtracking.QueryHierarchyItem{
			Name:     converter.String(plan.Name.ValueString()),
			Wiql:     converter.String(plan.Wiql.ValueString()),
			IsFolder: converter.Bool(false),
		},
		ValidateWiqlOnly: converter.Bool(true),
	})
	switch {
	case err == nil:
	case utils.ResponseWasStatusCode(err, 400):
		resp.Diagnostics.AddAttributeError(path.Root("wiql"), "Invalid WIQL", err.Error())
	default:
		// The service could not be asked (it is not a verdict on the WIQL):
		// say so, and let apply decide.
		resp.Diagnostics.AddAttributeWarning(path.Root("wiql"), "WIQL not validated at plan time", err.Error())
	}
}

// workItemQueryDefaultSettleTimeout bounds how long a write waits for the query to show.
const workItemQueryDefaultSettleTimeout = 90 * time.Second
