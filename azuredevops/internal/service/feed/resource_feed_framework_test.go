//go:build all || feed

package feed

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var (
	feedTestID      = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	feedTestViewID  = uuid.MustParse("22222222-2222-2222-2222-222222222222")
	feedTestProject = uuid.MustParse("33333333-3333-3333-3333-333333333333")
)

func feedTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewFeedResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "Schema() diagnostics: %v", resp.Diagnostics)
	return resp.Schema
}

func feedTestResource(t *testing.T) (*feedFrameworkResource, *azdosdkmocks.MockFeedClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockFeedClient(ctrl)
	return &feedFrameworkResource{client: &client.AggregatedClient{FeedClient: mock, Ctx: context.Background()}}, mock
}

// feedTestState is a known state: an org-scoped feed with the service defaults.
func feedTestState() feedModel {
	m := feedNullModel()
	m.ID = types.StringValue(feedTestID.String())
	m.Name = types.StringValue("old-name")
	m.BadgesEnabled = types.BoolValue(false)
	m.HideDeletedPackageVersions = types.BoolValue(false)
	m.UpstreamEnabled = types.BoolValue(true)
	m.IsEnabled = types.BoolValue(true)
	m.IsReadOnly = types.BoolValue(false)
	m.DefaultViewID = types.StringValue(feedTestViewID.String())
	m.Capabilities = types.StringValue("defaultCapabilities")
	m.FullyQualifiedID = types.StringValue(feedTestID.String())
	m.FullyQualifiedName = types.StringValue("old-name")
	m.UpstreamSource = types.ListValueMust(types.ObjectType{AttrTypes: feedUpstreamSourceAttrTypes}, []attr.Value{})
	return m
}

func feedTestRaw(t *testing.T, m feedModel) tftypes.Value {
	t.Helper()
	s := feedTestSchema(t)
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan.Raw
}

func feedTestAPIFeed(name string) *feedapi.Feed {
	caps := feedapi.FeedCapabilitiesValues.DefaultCapabilities
	return &feedapi.Feed{
		Id:                 &feedTestID,
		Name:               converter.String(name),
		Capabilities:       &caps,
		FullyQualifiedId:   converter.String(feedTestID.String()),
		FullyQualifiedName: converter.String(name),
		UpstreamEnabled:    converter.Bool(true),
		IsEnabled:          converter.Bool(true),
		DefaultViewId:      &feedTestViewID,
	}
}

func feedTestNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("not found")}
}

func feedTestUpdate(t *testing.T, r *feedFrameworkResource, state, plan feedModel) *resource.UpdateResponse {
	t.Helper()
	s := feedTestSchema(t)
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: feedTestRaw(t, state)}}
	r.Update(context.Background(), resource.UpdateRequest{
		State: tfsdk.State{Schema: s, Raw: feedTestRaw(t, state)},
		Plan:  tfsdk.Plan{Schema: s, Raw: feedTestRaw(t, plan)},
	}, resp)
	return resp
}

func feedTestDecode(t *testing.T, st tfsdk.State) feedModel {
	t.Helper()
	var m feedModel
	require.False(t, st.Get(context.Background(), &m).HasError())
	return m
}

// ── schema ────────────────────────────────────────────────────────────────────

func TestFeedResource_Schema_Attributes(t *testing.T) {
	s := feedTestSchema(t)
	for _, name := range []string{
		"description", "allow_upstream_name_conflict", "badges_enabled", "hide_deleted_package_versions",
		"upstream_enabled", "is_enabled", "default_view_id", "upstream_source",
	} {
		a, ok := s.Attributes[name]
		require.True(t, ok, "missing attribute %s", name)
		assert.True(t, a.IsOptional(), "%s must be Optional", name)
	}
	for _, name := range []string{
		"capabilities", "deleted_date", "fully_qualified_id", "fully_qualified_name", "is_read_only",
		"permanent_deleted_date", "project_name", "project_visibility", "scheduled_permanent_delete_date",
		"upstream_enabled_changed_date", "view", "view_id", "view_name",
	} {
		a, ok := s.Attributes[name]
		require.True(t, ok, "missing attribute %s", name)
		assert.True(t, a.IsComputed() && !a.IsOptional(), "%s must be Computed only", name)
	}
	// Optional+Computed: the service defaults them.
	for _, name := range []string{"badges_enabled", "hide_deleted_package_versions", "upstream_enabled", "is_enabled", "default_view_id", "upstream_source"} {
		assert.True(t, s.Attributes[name].IsComputed(), "%s must be Computed", name)
	}
	assert.False(t, s.Attributes["allow_upstream_name_conflict"].IsComputed(), "write-only, not returned by the service")
}

func TestFeedResource_Schema_NameRenamesInPlace(t *testing.T) {
	s := feedTestSchema(t)
	name := s.Attributes["name"].(schema.StringAttribute)
	assert.Empty(t, name.PlanModifiers, "name must not force replacement: FeedUpdate.Name renames in place")
	project := s.Attributes["project_id"].(schema.StringAttribute)
	assert.NotEmpty(t, project.PlanModifiers, "project_id still forces replacement")
}

// ── name validator ────────────────────────────────────────────────────────────

func TestFeedNameRules(t *testing.T) {
	accepted := []string{"a", "my-feed", "My.Feed_1", "feed.with.dots", strings.Repeat("a", 64), "a,b"}
	rejected := map[string]string{
		strings.Repeat("a", 65): "64 characters",
		"has space":             "whitespace",
		"tab\tname":             "whitespace",
		"_leading":              "underscore",
		".leading":              "period",
		"trailing.":             "end with a period",
	}
	for _, c := range strings.Split(feedNameIllegalChars, "") {
		rejected["bad"+c+"name"] = "must not contain"
	}

	run := func(v string) validator.StringResponse {
		var resp validator.StringResponse
		feedNameRules().ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(v)}, &resp)
		return resp
	}
	for _, v := range accepted {
		assert.False(t, run(v).Diagnostics.HasError(), "%q must be accepted", v)
	}
	for v, want := range rejected {
		resp := run(v)
		require.True(t, resp.Diagnostics.HasError(), "%q must be rejected", v)
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), want)
	}

	var resp validator.StringResponse
	feedNameRules().ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringUnknown()}, &resp)
	assert.False(t, resp.Diagnostics.HasError(), "unknown is not validated")
	feedNameRules().ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringNull()}, &resp)
	assert.False(t, resp.Diagnostics.HasError(), "null is not validated")
}

// ── create ────────────────────────────────────────────────────────────────────

func TestFeedResource_Create_SendsWritableFieldsAndTrustsTheResponse(t *testing.T) {
	r, mock := feedTestResource(t)

	plan := feedNullModel()
	plan.Name = types.StringValue("new-feed")
	plan.Description = types.StringValue("a description")
	plan.BadgesEnabled = types.BoolValue(true)
	plan.HideDeletedPackageVersions = types.BoolValue(true)
	plan.UpstreamEnabled = types.BoolValue(false)
	plan.UpstreamSource = types.ListValueMust(types.ObjectType{AttrTypes: feedUpstreamSourceAttrTypes}, []attr.Value{
		types.ObjectValueMust(feedUpstreamSourceAttrTypes, map[string]attr.Value{
			"name": types.StringValue("npmjs"), "protocol": types.StringValue("npm"),
			"location":             types.StringValue("https://registry.npmjs.org/"),
			"upstream_source_type": types.StringUnknown(), "deleted_date": types.StringUnknown(),
		}),
	})

	created := feedTestAPIFeed("new-feed")
	created.Description = converter.String("a description")
	created.BadgesEnabled = converter.Bool(true)
	created.HideDeletedPackageVersions = converter.Bool(true)
	created.UpstreamEnabled = converter.Bool(false)
	public := feedapi.UpstreamSourceTypeValues.Public
	created.UpstreamSources = &[]feedapi.UpstreamSource{{
		Name: converter.String("npmjs"), Protocol: converter.String("npm"),
		Location: converter.String("https://registry.npmjs.org/"), UpstreamSourceType: &public,
	}}

	mock.EXPECT().CreateFeed(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args feedapi.CreateFeedArgs) (*feedapi.Feed, error) {
		assert.Equal(t, "new-feed", *args.Feed.Name)
		assert.Equal(t, "a description", *args.Feed.Description)
		assert.True(t, *args.Feed.BadgesEnabled)
		assert.True(t, *args.Feed.HideDeletedPackageVersions)
		assert.False(t, *args.Feed.UpstreamEnabled)
		require.Len(t, *args.Feed.UpstreamSources, 1)
		assert.Equal(t, public, *(*args.Feed.UpstreamSources)[0].UpstreamSourceType, "type defaults to public")
		assert.Nil(t, args.Project)
		return created, nil
	})
	// No GetFeed and no UpdateFeed: state comes from the create response.

	s := feedTestSchema(t)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: feedTestRaw(t, plan)}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	got := feedTestDecode(t, resp.State)
	assert.Equal(t, feedTestID.String(), got.ID.ValueString())
	assert.Equal(t, "a description", got.Description.ValueString())
	assert.True(t, got.BadgesEnabled.ValueBool())
	assert.False(t, got.UpstreamEnabled.ValueBool())
	assert.Equal(t, "defaultCapabilities", got.Capabilities.ValueString())
	assert.False(t, got.UpstreamSource.IsUnknown())
	assert.False(t, got.DeletedDate.IsUnknown(), "every computed attribute is known after apply")
	assert.True(t, got.View.IsNull())
}

func TestFeedResource_Create_FollowUpForUpdateOnlyFields(t *testing.T) {
	r, mock := feedTestResource(t)

	plan := feedNullModel()
	plan.Name = types.StringValue("new-feed")
	plan.AllowUpstreamNameConflict = types.BoolValue(true)
	plan.DefaultViewID = types.StringValue(feedTestViewID.String())
	plan.IsEnabled = types.BoolValue(false)

	mock.EXPECT().CreateFeed(gomock.Any(), gomock.Any()).Return(feedTestAPIFeed("new-feed"), nil)
	gomock.InOrder(
		mock.EXPECT().UpdateFeed(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args feedapi.UpdateFeedArgs) (*feedapi.Feed, error) {
			assert.Equal(t, feedTestID.String(), *args.FeedId)
			assert.True(t, *args.Feed.AllowUpstreamNameConflict)
			assert.Equal(t, feedTestViewID, *args.Feed.DefaultViewId)
			assert.Nil(t, args.Feed.IsEnabled, "a disable is never combined with other changes")
			return feedTestAPIFeed("new-feed"), nil
		}),
		mock.EXPECT().UpdateFeed(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args feedapi.UpdateFeedArgs) (*feedapi.Feed, error) {
			assert.False(t, *args.Feed.IsEnabled)
			assert.Nil(t, args.Feed.DefaultViewId)
			f := feedTestAPIFeed("new-feed")
			f.IsEnabled = converter.Bool(false)
			return f, nil
		}),
	)

	s := feedTestSchema(t)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: feedTestRaw(t, plan)}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	got := feedTestDecode(t, resp.State)
	assert.False(t, got.IsEnabled.ValueBool())
	assert.True(t, got.AllowUpstreamNameConflict.ValueBool(), "write-only value stays as planned")
}

func TestFeedResource_Create_RestorePathAppliesPlanAfterWaiting(t *testing.T) {
	r, mock := feedTestResource(t)
	fast, fastTimeout := feedRestorePollInterval, feedRestoreTimeout
	feedRestorePollInterval, feedRestoreTimeout = time.Millisecond, time.Second
	t.Cleanup(func() { feedRestorePollInterval, feedRestoreTimeout = fast, fastTimeout })

	plan := feedNullModel()
	plan.Name = types.StringValue("old-name")
	plan.Description = types.StringValue("restored")
	plan.Features = []feedFeaturesModel{{Restore: types.BoolValue(true), PermanentDelete: types.BoolNull()}}

	del := feedapi.ChangeTypeValues.Delete
	mock.EXPECT().GetFeedChange(gomock.Any(), gomock.Any()).Return(&feedapi.FeedChange{ChangeType: &del}, nil)
	mock.EXPECT().RestoreDeletedFeed(gomock.Any(), gomock.Any()).Return(nil)

	stale := feedTestAPIFeed("old-name")
	stale.DeletedDate = &azuredevops.Time{Time: time.Now()}
	gomock.InOrder(
		mock.EXPECT().GetFeed(gomock.Any(), gomock.Any()).Return(stale, nil),
		mock.EXPECT().GetFeed(gomock.Any(), gomock.Any()).Return(feedTestAPIFeed("old-name"), nil),
	)
	mock.EXPECT().UpdateFeed(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args feedapi.UpdateFeedArgs) (*feedapi.Feed, error) {
		assert.Equal(t, "restored", *args.Feed.Description)
		f := feedTestAPIFeed("old-name")
		f.Description = converter.String("restored")
		return f, nil
	})

	s := feedTestSchema(t)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: feedTestRaw(t, plan)}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := feedTestDecode(t, resp.State)
	assert.Equal(t, "restored", got.Description.ValueString())
	require.Len(t, got.Features, 1)
}

// ── update ────────────────────────────────────────────────────────────────────

// A rename is one PATCH by ID carrying only the name, and the state is built
// from that response: a read straight after the write can still show the old
// name (the service is eventually consistent) and must not be trusted.
func TestFeedResource_Update_RenameUsesTheResponseNotAStaleRead(t *testing.T) {
	r, mock := feedTestResource(t)
	state := feedTestState()
	plan := feedTestState()
	plan.Name = types.StringValue("new-name")

	mock.EXPECT().UpdateFeed(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args feedapi.UpdateFeedArgs) (*feedapi.Feed, error) {
		assert.Equal(t, feedTestID.String(), *args.FeedId, "address the feed by ID")
		assert.Equal(t, "new-name", *args.Feed.Name)
		assert.Nil(t, args.Feed.Description)
		assert.Nil(t, args.Feed.BadgesEnabled)
		assert.Nil(t, args.Feed.UpstreamSources, "an unchanged list is not resent")
		return feedTestAPIFeed("new-name"), nil
	})
	mock.EXPECT().GetFeed(gomock.Any(), gomock.Any()).Times(0).Return(feedTestAPIFeed("old-name"), nil)

	resp := feedTestUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "new-name", feedTestDecode(t, resp.State).Name.ValueString())
}

// The service answers a PATCH without the project reference; the project is
// known from state and must not turn null.
func TestFeedResource_Update_ResponseWithoutProjectKeepsTheProject(t *testing.T) {
	for name, project := range map[string]*feedapi.ProjectReference{
		"no project":          nil,
		"project id only":     {Id: &feedTestProject},
		"project id and name": {Id: &feedTestProject, Name: converter.String("proj")},
	} {
		t.Run(name, func(t *testing.T) { feedTestUpdateProjectCase(t, project) })
	}
}

func feedTestUpdateProjectCase(t *testing.T, project *feedapi.ProjectReference) {
	r, mock := feedTestResource(t)
	state := feedTestState()
	state.ProjectID = types.StringValue(feedTestProject.String())
	state.ProjectName = types.StringValue("proj")
	state.ProjectVisibility = types.StringValue("Private")
	plan := state
	plan.Description = types.StringValue("changed")

	mock.EXPECT().UpdateFeed(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args feedapi.UpdateFeedArgs) (*feedapi.Feed, error) {
		assert.Equal(t, feedTestProject.String(), *args.Project)
		f := feedTestAPIFeed("old-name")
		f.Description = converter.String("changed")
		f.Project = project
		return f, nil
	})
	resp := feedTestUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := feedTestDecode(t, resp.State)
	assert.Equal(t, feedTestProject.String(), got.ProjectID.ValueString())
	assert.Equal(t, "proj", got.ProjectName.ValueString())
	assert.Equal(t, "Private", got.ProjectVisibility.ValueString())
}

func TestFeedResource_Update_WritableFields(t *testing.T) {
	r, mock := feedTestResource(t)
	state := feedTestState()
	state.Description = types.StringValue("before")
	state.AllowUpstreamNameConflict = types.BoolValue(true)

	plan := feedTestState()
	plan.Description = types.StringNull() // description removed from the config
	plan.AllowUpstreamNameConflict = types.BoolNull()
	plan.BadgesEnabled = types.BoolValue(true)
	plan.HideDeletedPackageVersions = types.BoolValue(true)
	plan.UpstreamEnabled = types.BoolValue(false)
	plan.UpstreamEnabledChangedDate = types.StringUnknown()

	mock.EXPECT().UpdateFeed(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args feedapi.UpdateFeedArgs) (*feedapi.Feed, error) {
		assert.Nil(t, args.Feed.Name)
		require.NotNil(t, args.Feed.Description)
		assert.Equal(t, "", *args.Feed.Description, "a removed description is cleared with an empty string")
		assert.False(t, *args.Feed.AllowUpstreamNameConflict)
		assert.True(t, *args.Feed.BadgesEnabled)
		assert.True(t, *args.Feed.HideDeletedPackageVersions)
		assert.False(t, *args.Feed.UpstreamEnabled)
		f := feedTestAPIFeed("old-name")
		f.Description = converter.String("")
		f.BadgesEnabled = converter.Bool(true)
		f.HideDeletedPackageVersions = converter.Bool(true)
		f.UpstreamEnabled = converter.Bool(false)
		f.UpstreamEnabledChangedDate = &azuredevops.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
		return f, nil
	})

	resp := feedTestUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := feedTestDecode(t, resp.State)
	assert.True(t, got.Description.IsNull())
	assert.True(t, got.BadgesEnabled.ValueBool())
	assert.Equal(t, "2026-01-02T03:04:05Z", got.UpstreamEnabledChangedDate.ValueString())
}

func TestFeedResource_Update_DisableIsSentAloneAfterOtherChanges(t *testing.T) {
	r, mock := feedTestResource(t)
	state := feedTestState()
	plan := feedTestState()
	plan.IsEnabled = types.BoolValue(false)
	plan.Description = types.StringValue("changed")

	gomock.InOrder(
		mock.EXPECT().UpdateFeed(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args feedapi.UpdateFeedArgs) (*feedapi.Feed, error) {
			assert.Equal(t, "changed", *args.Feed.Description)
			assert.Nil(t, args.Feed.IsEnabled)
			f := feedTestAPIFeed("old-name")
			f.Description = converter.String("changed")
			return f, nil
		}),
		mock.EXPECT().UpdateFeed(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args feedapi.UpdateFeedArgs) (*feedapi.Feed, error) {
			assert.False(t, *args.Feed.IsEnabled)
			assert.Nil(t, args.Feed.Description)
			f := feedTestAPIFeed("old-name")
			f.Description = converter.String("changed")
			f.IsEnabled = converter.Bool(false)
			return f, nil
		}),
	)
	resp := feedTestUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, feedTestDecode(t, resp.State).IsEnabled.ValueBool())
}

func TestFeedResource_Update_EnableIsSentFirstAndAlone(t *testing.T) {
	r, mock := feedTestResource(t)
	state := feedTestState()
	state.IsEnabled = types.BoolValue(false)
	plan := feedTestState()
	plan.IsEnabled = types.BoolValue(true)
	plan.Description = types.StringValue("back")

	gomock.InOrder(
		mock.EXPECT().UpdateFeed(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args feedapi.UpdateFeedArgs) (*feedapi.Feed, error) {
			assert.True(t, *args.Feed.IsEnabled)
			assert.Nil(t, args.Feed.Description)
			return feedTestAPIFeed("old-name"), nil
		}),
		mock.EXPECT().UpdateFeed(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args feedapi.UpdateFeedArgs) (*feedapi.Feed, error) {
			assert.Equal(t, "back", *args.Feed.Description)
			assert.Nil(t, args.Feed.IsEnabled)
			f := feedTestAPIFeed("old-name")
			f.Description = converter.String("back")
			return f, nil
		}),
	)
	resp := feedTestUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestFeedResource_Update_UpstreamSourcesReplaceTheWholeList(t *testing.T) {
	r, mock := feedTestResource(t)
	obj := func(name, protocol, loc string) attr.Value {
		return types.ObjectValueMust(feedUpstreamSourceAttrTypes, map[string]attr.Value{
			"name": types.StringValue(name), "protocol": types.StringValue(protocol), "location": types.StringValue(loc),
			"upstream_source_type": types.StringUnknown(), "deleted_date": types.StringUnknown(),
		})
	}
	state := feedTestState()
	plan := feedTestState()
	plan.UpstreamSource = types.ListValueMust(types.ObjectType{AttrTypes: feedUpstreamSourceAttrTypes}, []attr.Value{
		obj("mvn", "maven", "https://repo.maven.apache.org/maven2/"),
		obj("npmjs", "npm", "https://registry.npmjs.org/"),
	})

	public := feedapi.UpstreamSourceTypeValues.Public
	mock.EXPECT().UpdateFeed(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args feedapi.UpdateFeedArgs) (*feedapi.Feed, error) {
		require.Len(t, *args.Feed.UpstreamSources, 2)
		f := feedTestAPIFeed("old-name")
		// The service reorders and canonicalises the protocol ("Maven").
		f.UpstreamSources = &[]feedapi.UpstreamSource{
			{Name: converter.String("npmjs"), Protocol: converter.String("npm"), Location: converter.String("https://registry.npmjs.org/"), UpstreamSourceType: &public},
			{Name: converter.String("mvn"), Protocol: converter.String("Maven"), Location: converter.String("https://repo.maven.apache.org/maven2/"), UpstreamSourceType: &public},
		}
		return f, nil
	})

	resp := feedTestUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := feedTestDecode(t, resp.State)
	var elems []feedUpstreamSourceModel
	require.False(t, got.UpstreamSource.ElementsAs(context.Background(), &elems, false).HasError())
	require.Len(t, elems, 2)
	assert.Equal(t, "mvn", elems[0].Name.ValueString(), "plan order is kept")
	assert.Equal(t, "maven", elems[0].Protocol.ValueString(), "the configured spelling is kept")
	assert.Equal(t, "public", elems[1].UpstreamSourceType.ValueString())
	assert.True(t, elems[1].DeletedDate.IsNull())
}

func TestFeedResource_Update_OnlyFeaturesChangedReadsTheFeed(t *testing.T) {
	r, mock := feedTestResource(t)
	state := feedTestState()
	plan := feedTestState()
	plan.Features = []feedFeaturesModel{{PermanentDelete: types.BoolValue(true), Restore: types.BoolNull()}}

	mock.EXPECT().GetFeed(gomock.Any(), gomock.Any()).Return(feedTestAPIFeed("old-name"), nil)
	resp := feedTestUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := feedTestDecode(t, resp.State)
	require.Len(t, got.Features, 1)
	assert.True(t, got.Features[0].PermanentDelete.ValueBool())
}

func TestFeedResource_Update_ErrorIsReported(t *testing.T) {
	r, mock := feedTestResource(t)
	plan := feedTestState()
	plan.Name = types.StringValue("new-name")
	mock.EXPECT().UpdateFeed(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := feedTestUpdate(t, r, feedTestState(), plan)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

// ── read ──────────────────────────────────────────────────────────────────────

func TestFeedResource_Read(t *testing.T) {
	read := func(t *testing.T, api *feedapi.Feed, apiErr error) (*resource.ReadResponse, feedModel) {
		r, mock := feedTestResource(t)
		mock.EXPECT().GetFeed(gomock.Any(), gomock.Any()).Return(api, apiErr)
		s := feedTestSchema(t)
		state := feedTestState()
		resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: feedTestRaw(t, state)}}
		r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: feedTestRaw(t, state)}}, resp)
		return resp, state
	}

	t.Run("flattens computed fields", func(t *testing.T) {
		api := feedTestAPIFeed("old-name")
		api.Project = &feedapi.ProjectReference{Id: &feedTestProject, Name: converter.String("proj"), Visibility: converter.String("private")}
		api.ScheduledPermanentDeleteDate = &azuredevops.Time{Time: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
		viewType := feedapi.FeedViewTypeValues.Release
		vis := feedapi.FeedVisibilityValues.Private
		api.View = &feedapi.FeedView{Id: &feedTestViewID, Name: converter.String("Local"), Type: &viewType, Visibility: &vis}
		api.ViewId = &feedTestViewID
		api.ViewName = converter.String("Local")
		resp, _ := read(t, api, nil)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		got := feedTestDecode(t, resp.State)
		assert.Equal(t, feedTestProject.String(), got.ProjectID.ValueString())
		assert.Equal(t, "proj", got.ProjectName.ValueString())
		assert.Equal(t, "private", got.ProjectVisibility.ValueString())
		assert.Equal(t, "2027-01-01T00:00:00Z", got.ScheduledPermanentDelete.ValueString())
		assert.Equal(t, "Local", got.ViewName.ValueString())
		assert.Equal(t, feedTestViewID.String(), got.ViewID.ValueString())
		assert.Equal(t, "release", got.View.Attributes()["type"].(types.String).ValueString())
		assert.False(t, got.IsReadOnly.ValueBool())
	})

	t.Run("org-scoped feed has no project", func(t *testing.T) {
		resp, _ := read(t, feedTestAPIFeed("old-name"), nil)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		got := feedTestDecode(t, resp.State)
		assert.True(t, got.ProjectID.IsNull())
		assert.True(t, got.ProjectName.IsNull())
		assert.True(t, got.View.IsNull())
		assert.True(t, got.ViewID.IsNull())
	})

	t.Run("404 removes the resource", func(t *testing.T) {
		resp, _ := read(t, nil, feedTestNotFound())
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("soft-deleted removes the resource", func(t *testing.T) {
		api := feedTestAPIFeed("old-name")
		api.DeletedDate = &azuredevops.Time{Time: time.Now()}
		resp, _ := read(t, api, nil)
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("other errors are returned, not treated as gone", func(t *testing.T) {
		resp, _ := read(t, nil, errors.New("503 unavailable"))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "503 unavailable")
	})
}

func TestFeedFlatten_UpstreamSourceDeletedDate(t *testing.T) {
	api := feedTestAPIFeed("old-name")
	public := feedapi.UpstreamSourceTypeValues.Public
	api.UpstreamSources = &[]feedapi.UpstreamSource{{
		Name: converter.String("gone"), Protocol: converter.String("npm"), Location: converter.String("https://registry.npmjs.org/"),
		UpstreamSourceType: &public, DeletedDate: &azuredevops.Time{Time: time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)},
	}}
	got, diags := feedFlatten(context.Background(), feedTestState(), api)
	require.False(t, diags.HasError(), "%v", diags)
	var elems []feedUpstreamSourceModel
	require.False(t, got.UpstreamSource.ElementsAs(context.Background(), &elems, false).HasError())
	require.Len(t, elems, 1)
	assert.Equal(t, "2026-05-06T07:08:09Z", elems[0].DeletedDate.ValueString())
}

// ── delete / import ───────────────────────────────────────────────────────────

func TestFeedResource_Delete_AddressesTheFeedByID(t *testing.T) {
	r, mock := feedTestResource(t)
	state := feedTestState()
	state.Features = []feedFeaturesModel{{PermanentDelete: types.BoolValue(true), Restore: types.BoolNull()}}
	mock.EXPECT().DeleteFeed(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args feedapi.DeleteFeedArgs) error {
		assert.Equal(t, feedTestID.String(), *args.FeedId)
		return nil
	})
	mock.EXPECT().PermanentDeleteFeed(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args feedapi.PermanentDeleteFeedArgs) error {
		assert.Equal(t, feedTestID.String(), *args.FeedId)
		return nil
	})
	s := feedTestSchema(t)
	resp := &resource.DeleteResponse{State: tfsdk.State{Schema: s, Raw: feedTestRaw(t, state)}}
	r.Delete(context.Background(), resource.DeleteRequest{State: tfsdk.State{Schema: s, Raw: feedTestRaw(t, state)}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestFeedResource_ImportState(t *testing.T) {
	importOf := func(t *testing.T, id string) (*resource.ImportStateResponse, feedModel) {
		s := feedTestSchema(t)
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
		(&feedFrameworkResource{}).ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		if resp.Diagnostics.HasError() {
			return resp, feedModel{}
		}
		return resp, feedTestDecode(t, resp.State)
	}

	_, org := importOf(t, feedTestID.String())
	assert.Equal(t, feedTestID.String(), org.ID.ValueString())
	assert.True(t, org.ProjectID.IsNull(), "an org-scoped feed has a null project_id, never an empty string")

	_, proj := importOf(t, feedTestProject.String()+"/"+feedTestID.String())
	assert.Equal(t, feedTestProject.String(), proj.ProjectID.ValueString())
	assert.Equal(t, feedTestID.String(), proj.ID.ValueString())

	for _, bad := range []string{"/" + feedTestID.String(), feedTestProject.String() + "/"} {
		resp, _ := importOf(t, bad)
		assert.True(t, resp.Diagnostics.HasError(), "%q must be rejected", bad)
	}
}
