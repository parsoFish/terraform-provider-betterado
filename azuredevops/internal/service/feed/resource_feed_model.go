package feed

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
)

type feedFeaturesModel struct {
	PermanentDelete types.Bool `tfsdk:"permanent_delete"`
	Restore         types.Bool `tfsdk:"restore"`
}

type feedUpstreamSourceModel struct {
	Name               types.String `tfsdk:"name"`
	Protocol           types.String `tfsdk:"protocol"`
	Location           types.String `tfsdk:"location"`
	UpstreamSourceType types.String `tfsdk:"upstream_source_type"`
	DeletedDate        types.String `tfsdk:"deleted_date"`
}

type feedModel struct {
	ID                         types.String        `tfsdk:"id"`
	Name                       types.String        `tfsdk:"name"`
	ProjectID                  types.String        `tfsdk:"project_id"`
	Description                types.String        `tfsdk:"description"`
	AllowUpstreamNameConflict  types.Bool          `tfsdk:"allow_upstream_name_conflict"`
	BadgesEnabled              types.Bool          `tfsdk:"badges_enabled"`
	HideDeletedPackageVersions types.Bool          `tfsdk:"hide_deleted_package_versions"`
	UpstreamEnabled            types.Bool          `tfsdk:"upstream_enabled"`
	IsEnabled                  types.Bool          `tfsdk:"is_enabled"`
	DefaultViewID              types.String        `tfsdk:"default_view_id"`
	UpstreamSource             types.List          `tfsdk:"upstream_source"`
	Capabilities               types.String        `tfsdk:"capabilities"`
	DeletedDate                types.String        `tfsdk:"deleted_date"`
	FullyQualifiedID           types.String        `tfsdk:"fully_qualified_id"`
	FullyQualifiedName         types.String        `tfsdk:"fully_qualified_name"`
	PermanentDeletedDate       types.String        `tfsdk:"permanent_deleted_date"`
	ProjectName                types.String        `tfsdk:"project_name"`
	ProjectVisibility          types.String        `tfsdk:"project_visibility"`
	ScheduledPermanentDelete   types.String        `tfsdk:"scheduled_permanent_delete_date"`
	UpstreamEnabledChangedDate types.String        `tfsdk:"upstream_enabled_changed_date"`
	ViewID                     types.String        `tfsdk:"view_id"`
	ViewName                   types.String        `tfsdk:"view_name"`
	IsReadOnly                 types.Bool          `tfsdk:"is_read_only"`
	View                       types.Object        `tfsdk:"view"`
	Features                   []feedFeaturesModel `tfsdk:"features"`
}

// feedNullModel returns a model with every attribute null (typed, so it can be
// written to state), used for ImportState.
func feedNullModel() feedModel {
	return feedModel{
		UpstreamSource: types.ListNull(types.ObjectType{AttrTypes: feedUpstreamSourceAttrTypes}),
		View:           types.ObjectNull(feedViewAttrTypes),
	}
}

// ── value helpers ─────────────────────────────────────────────────────────────

func feedStringValue(p *string) types.String {
	if p == nil {
		return types.StringNull()
	}
	return types.StringValue(*p)
}

// feedBoolValue maps a service flag onto a known bool. The service omits a
// flag that is false from its JSON, so a missing value is false, not unknown.
func feedBoolValue(p *bool) types.Bool {
	return types.BoolValue(p != nil && *p)
}

func feedUUIDValue(p *uuid.UUID) types.String {
	if p == nil {
		return types.StringNull()
	}
	return types.StringValue(p.String())
}

func feedTimeValue(p *azuredevops.Time) types.String {
	if p == nil {
		return types.StringNull()
	}
	return types.StringValue(p.Time.UTC().Format(time.RFC3339Nano))
}

// feedDescriptionValue keeps the configured null-versus-empty distinction: the
// service returns a missing description as null or "" interchangeably.
func feedDescriptionValue(api *string, prior types.String) types.String {
	if api != nil && *api != "" {
		return types.StringValue(*api)
	}
	if !prior.IsNull() && !prior.IsUnknown() && prior.ValueString() == "" {
		return prior
	}
	return types.StringNull()
}

// feedProjectField returns the project name or visibility from the API, or the
// prior value when the response carries only part of the project reference.
func feedProjectField(api *string, prior types.String) types.String {
	if api != nil {
		return types.StringValue(*api)
	}
	if feedKnownString(prior) {
		return prior
	}
	return types.StringNull()
}

// feedKnown reports whether a value was set by the practitioner or carried
// from state, so it can be sent to the service.
func feedKnownString(v types.String) bool { return !v.IsNull() && !v.IsUnknown() }
func feedKnownBool(v types.Bool) bool     { return !v.IsNull() && !v.IsUnknown() }

func feedBoolPtr(v types.Bool) *bool {
	if !feedKnownBool(v) {
		return nil
	}
	b := v.ValueBool()
	return &b
}

// ── flatten ───────────────────────────────────────────────────────────────────

// feedFlatten builds the resource model from an API feed. `prior` supplies the
// values the service does not return (features, allow_upstream_name_conflict),
// the configured shape of description and the order and spelling of the
// upstream sources. The input is not modified.
func feedFlatten(ctx context.Context, prior feedModel, f *feedapi.Feed) (feedModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	m := prior
	m.ID = feedUUIDValue(f.Id)
	m.Name = feedStringValue(f.Name)
	switch {
	case f.Project != nil && f.Project.Id != nil:
		m.ProjectID = types.StringValue(f.Project.Id.String())
		m.ProjectName = feedProjectField(f.Project.Name, prior.ProjectName)
		m.ProjectVisibility = feedProjectField(f.Project.Visibility, prior.ProjectVisibility)
	case feedKnownString(prior.ProjectID) && prior.ProjectID.ValueString() != "":
		// A PATCH response can omit the project. A feed cannot move between
		// projects (project_id forces replacement), so keep what is known.
		m.ProjectID = prior.ProjectID
		m.ProjectName = feedProjectField(nil, prior.ProjectName)
		m.ProjectVisibility = feedProjectField(nil, prior.ProjectVisibility)
	default:
		// Org-scoped feed: ADO returns no project. Preserve null so that a
		// config with no project_id attribute sees no diff. Writing "" would
		// differ from null and force a replacement through requiresReplace.
		m.ProjectID = types.StringNull()
		m.ProjectName = types.StringNull()
		m.ProjectVisibility = types.StringNull()
	}
	m.Description = feedDescriptionValue(f.Description, prior.Description)
	m.BadgesEnabled = feedBoolValue(f.BadgesEnabled)
	m.HideDeletedPackageVersions = feedBoolValue(f.HideDeletedPackageVersions)
	m.UpstreamEnabled = feedBoolValue(f.UpstreamEnabled)
	m.IsEnabled = feedBoolValue(f.IsEnabled)
	m.IsReadOnly = feedBoolValue(f.IsReadOnly)
	m.DefaultViewID = feedUUIDValue(f.DefaultViewId)
	m.Capabilities = types.StringNull()
	if f.Capabilities != nil {
		m.Capabilities = types.StringValue(string(*f.Capabilities))
	}
	m.DeletedDate = feedTimeValue(f.DeletedDate)
	m.PermanentDeletedDate = feedTimeValue(f.PermanentDeletedDate)
	m.ScheduledPermanentDelete = feedTimeValue(f.ScheduledPermanentDeleteDate)
	m.UpstreamEnabledChangedDate = feedTimeValue(f.UpstreamEnabledChangedDate)
	m.FullyQualifiedID = feedStringValue(f.FullyQualifiedId)
	m.FullyQualifiedName = feedStringValue(f.FullyQualifiedName)
	m.ViewID = feedUUIDValue(f.ViewId)
	m.ViewName = feedStringValue(f.ViewName)

	view, d := feedViewValue(ctx, f.View)
	diags.Append(d...)
	m.View = view

	sources, d := feedUpstreamSourcesValue(ctx, prior.UpstreamSource, f.UpstreamSources)
	diags.Append(d...)
	m.UpstreamSource = sources
	return m, diags
}

func feedViewValue(ctx context.Context, v *feedapi.FeedView) (types.Object, diag.Diagnostics) {
	if v == nil {
		return types.ObjectNull(feedViewAttrTypes), nil
	}
	typ, vis := types.StringNull(), types.StringNull()
	if v.Type != nil {
		typ = types.StringValue(string(*v.Type))
	}
	if v.Visibility != nil {
		vis = types.StringValue(string(*v.Visibility))
	}
	return types.ObjectValue(feedViewAttrTypes, map[string]attr.Value{
		"id":         feedUUIDValue(v.Id),
		"name":       feedStringValue(v.Name),
		"type":       typ,
		"visibility": vis,
	})
}

func feedUpstreamKey(protocol, location string) string {
	return strings.ToLower(protocol) + "|" + strings.ToLower(location)
}

// feedUpstreamSourcesValue maps the API list onto the attribute. Entries that
// match a prior element (same protocol and location) keep the prior order and
// the prior spelling of the protocol, since the service canonicalises it
// ("Maven"); the rest follow in API order.
func feedUpstreamSourcesValue(ctx context.Context, prior types.List, api *[]feedapi.UpstreamSource) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: feedUpstreamSourceAttrTypes}
	if api == nil {
		return types.ListValueMust(elemType, []attr.Value{}), nil
	}
	var priorElems []feedUpstreamSourceModel
	if !prior.IsNull() && !prior.IsUnknown() {
		if d := prior.ElementsAs(ctx, &priorElems, false); d.HasError() {
			return types.ListNull(elemType), d
		}
	}
	converted := make([]feedUpstreamSourceModel, len(*api))
	for i, u := range *api {
		src := feedUpstreamSourceModel{
			Name:               feedStringValue(u.Name),
			Protocol:           feedStringValue(u.Protocol),
			Location:           feedStringValue(u.Location),
			UpstreamSourceType: types.StringNull(),
			DeletedDate:        feedTimeValue(u.DeletedDate),
		}
		if u.UpstreamSourceType != nil {
			src.UpstreamSourceType = types.StringValue(string(*u.UpstreamSourceType))
		}
		converted[i] = src
	}

	used := make([]bool, len(converted))
	ordered := make([]feedUpstreamSourceModel, 0, len(converted))
	for _, p := range priorElems {
		key := feedUpstreamKey(p.Protocol.ValueString(), p.Location.ValueString())
		for i, c := range converted {
			if used[i] || feedUpstreamKey(c.Protocol.ValueString(), c.Location.ValueString()) != key {
				continue
			}
			used[i] = true
			c.Protocol = p.Protocol
			ordered = append(ordered, c)
			break
		}
	}
	for i, c := range converted {
		if !used[i] {
			ordered = append(ordered, c)
		}
	}
	return types.ListValueFrom(ctx, elemType, ordered)
}

// ── expand ────────────────────────────────────────────────────────────────────

func feedUpstreamSourcesFromPlan(ctx context.Context, list types.List) (*[]feedapi.UpstreamSource, diag.Diagnostics) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}
	var elems []feedUpstreamSourceModel
	if d := list.ElementsAs(ctx, &elems, false); d.HasError() {
		return nil, d
	}
	out := make([]feedapi.UpstreamSource, 0, len(elems))
	for _, e := range elems {
		name, protocol, location := e.Name.ValueString(), e.Protocol.ValueString(), e.Location.ValueString()
		kind := feedapi.UpstreamSourceTypeValues.Public
		if feedKnownString(e.UpstreamSourceType) {
			kind = feedapi.UpstreamSourceType(e.UpstreamSourceType.ValueString())
		}
		out = append(out, feedapi.UpstreamSource{
			Name:               &name,
			Protocol:           &protocol,
			Location:           &location,
			UpstreamSourceType: &kind,
		})
	}
	return &out, nil
}

// feedCreateBody is the POST body: only fields the practitioner configured.
func feedCreateBody(ctx context.Context, plan feedModel) (*feedapi.Feed, diag.Diagnostics) {
	name := plan.Name.ValueString()
	body := &feedapi.Feed{
		Name:                       &name,
		BadgesEnabled:              feedBoolPtr(plan.BadgesEnabled),
		HideDeletedPackageVersions: feedBoolPtr(plan.HideDeletedPackageVersions),
		UpstreamEnabled:            feedBoolPtr(plan.UpstreamEnabled),
	}
	if feedKnownString(plan.Description) {
		d := plan.Description.ValueString()
		body.Description = &d
	}
	sources, diags := feedUpstreamSourcesFromPlan(ctx, plan.UpstreamSource)
	body.UpstreamSources = sources
	return body, diags
}

// feedUpdateOnlyBody holds the fields POST cannot carry (they exist only on
// FeedUpdate); it returns nil when none is configured.
func feedUpdateOnlyBody(plan feedModel) (*feedapi.FeedUpdate, error) {
	body := &feedapi.FeedUpdate{}
	changed := false
	if feedKnownBool(plan.AllowUpstreamNameConflict) {
		body.AllowUpstreamNameConflict = feedBoolPtr(plan.AllowUpstreamNameConflict)
		changed = true
	}
	if feedKnownString(plan.DefaultViewID) {
		id, err := uuid.Parse(plan.DefaultViewID.ValueString())
		if err != nil {
			return nil, fmt.Errorf("default_view_id %q is not a UUID: %w", plan.DefaultViewID.ValueString(), err)
		}
		body.DefaultViewId = &id
		changed = true
	}
	if !changed {
		return nil, nil
	}
	return body, nil
}

// feedUpstreamSourcesEqual compares two upstream_source lists on what the
// practitioner controls (name, protocol, location and, when known, type);
// computed fields such as deleted_date differ between plan and state without
// meaning a change.
func feedUpstreamSourcesEqual(ctx context.Context, a, b types.List) bool {
	if a.IsNull() != b.IsNull() || a.IsUnknown() != b.IsUnknown() {
		return false
	}
	var ea, eb []feedUpstreamSourceModel
	if a.ElementsAs(ctx, &ea, false).HasError() || b.ElementsAs(ctx, &eb, false).HasError() {
		return false
	}
	if len(ea) != len(eb) {
		return false
	}
	for i := range ea {
		x, y := ea[i], eb[i]
		if !x.Name.Equal(y.Name) || !x.Location.Equal(y.Location) ||
			!strings.EqualFold(x.Protocol.ValueString(), y.Protocol.ValueString()) {
			return false
		}
		if feedKnownString(x.UpstreamSourceType) && feedKnownString(y.UpstreamSourceType) &&
			!x.UpstreamSourceType.Equal(y.UpstreamSourceType) {
			return false
		}
	}
	return true
}

// feedUpdateBody is the PATCH body for the changes between state and plan,
// excluding is_enabled (sent on its own). It returns nil when nothing but
// is_enabled or the features block changed.
func feedUpdateBody(ctx context.Context, plan, state feedModel) (*feedapi.FeedUpdate, diag.Diagnostics) {
	var diags diag.Diagnostics
	body := &feedapi.FeedUpdate{}
	changed := false

	if !plan.Name.Equal(state.Name) {
		name := plan.Name.ValueString()
		body.Name = &name
		changed = true
	}
	if !plan.Description.Equal(state.Description) {
		// A null description clears it: the service only clears on "".
		d := plan.Description.ValueString()
		body.Description = &d
		changed = true
	}
	for _, f := range []struct {
		plan, state types.Bool
		dst         **bool
	}{
		{plan.BadgesEnabled, state.BadgesEnabled, &body.BadgesEnabled},
		{plan.HideDeletedPackageVersions, state.HideDeletedPackageVersions, &body.HideDeletedPackageVersions},
		{plan.UpstreamEnabled, state.UpstreamEnabled, &body.UpstreamEnabled},
	} {
		if feedKnownBool(f.plan) && !f.plan.Equal(f.state) {
			*f.dst = feedBoolPtr(f.plan)
			changed = true
		}
	}
	if !plan.AllowUpstreamNameConflict.Equal(state.AllowUpstreamNameConflict) {
		v := plan.AllowUpstreamNameConflict.ValueBool() // null: reset to false
		body.AllowUpstreamNameConflict = &v
		changed = true
	}
	if feedKnownString(plan.DefaultViewID) && !plan.DefaultViewID.Equal(state.DefaultViewID) {
		id, err := uuid.Parse(plan.DefaultViewID.ValueString())
		if err != nil {
			diags.AddError("Invalid default_view_id", err.Error())
			return nil, diags
		}
		body.DefaultViewId = &id
		changed = true
	}
	if !plan.UpstreamSource.IsUnknown() && !plan.UpstreamSource.IsNull() && !feedUpstreamSourcesEqual(ctx, plan.UpstreamSource, state.UpstreamSource) {
		sources, d := feedUpstreamSourcesFromPlan(ctx, plan.UpstreamSource)
		diags.Append(d...)
		body.UpstreamSources = sources
		changed = true
	}
	if !changed {
		return nil, diags
	}
	return body, diags
}
