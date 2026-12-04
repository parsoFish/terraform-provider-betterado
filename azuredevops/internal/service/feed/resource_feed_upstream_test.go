//go:build all || feed

package feed

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var (
	feedTestUpstreamID         = uuid.MustParse("44444444-4444-4444-4444-444444444444")
	feedTestUpstreamCollection = uuid.MustParse("55555555-5555-5555-5555-555555555555")
	feedTestUpstreamFeed       = uuid.MustParse("66666666-6666-6666-6666-666666666666")
	feedTestUpstreamProject    = uuid.MustParse("77777777-7777-7777-7777-777777777777")
	feedTestUpstreamView       = uuid.MustParse("88888888-8888-8888-8888-888888888888")
	feedTestUpstreamEndpoint   = uuid.MustParse("99999999-9999-9999-9999-999999999999")
	feedTestUpstreamEndpointPr = uuid.MustParse("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa")
)

// feedTestUpstreamPlanObject is one upstream_source element as a plan holds it:
// name, protocol and location configured, everything else unknown unless
// overridden.
func feedTestUpstreamPlanObject(name, protocol, location string, overrides map[string]attr.Value) attr.Value {
	values := map[string]attr.Value{}
	for k, typ := range feedUpstreamSourceAttrTypes {
		switch typ.(type) {
		case types.ListType:
			values[k] = types.ListUnknown(types.ObjectType{AttrTypes: feedUpstreamStatusDetailAttrTypes})
		default:
			values[k] = types.StringUnknown()
		}
	}
	values["name"], values["protocol"], values["location"] = types.StringValue(name), types.StringValue(protocol), types.StringValue(location)
	for k, v := range overrides {
		values[k] = v
	}
	return types.ObjectValueMust(feedUpstreamSourceAttrTypes, values)
}

func feedTestUpstreamList(elems ...attr.Value) types.List {
	return types.ListValueMust(types.ObjectType{AttrTypes: feedUpstreamSourceAttrTypes}, elems)
}

// feedTestInternalAPIUpstream is an internal upstream source as the service returns it.
func feedTestInternalAPIUpstream() feedapi.UpstreamSource {
	internal := feedapi.UpstreamSourceTypeValues.Internal
	ok := feedapi.UpstreamStatusValues.Ok
	return feedapi.UpstreamSource{
		Id:                           &feedTestUpstreamID,
		Name:                         converter.String("other-feed"),
		Protocol:                     converter.String("npm"),
		Location:                     converter.String("azure-feed://org/proj/other@view"),
		DisplayLocation:              converter.String("org/proj/other@view"),
		UpstreamSourceType:           &internal,
		InternalUpstreamCollectionId: &feedTestUpstreamCollection,
		InternalUpstreamFeedId:       &feedTestUpstreamFeed,
		InternalUpstreamProjectId:    &feedTestUpstreamProject,
		InternalUpstreamViewId:       &feedTestUpstreamView,
		ServiceEndpointId:            &feedTestUpstreamEndpoint,
		ServiceEndpointProjectId:     &feedTestUpstreamEndpointPr,
		Status:                       &ok,
		StatusDetails:                &[]feedapi.UpstreamStatusDetail{{Reason: converter.String("all good")}},
	}
}

func feedTestUpstreamElems(t *testing.T, l types.List) []feedUpstreamSourceModel {
	t.Helper()
	var elems []feedUpstreamSourceModel
	require.False(t, l.ElementsAs(context.Background(), &elems, false).HasError())
	return elems
}

func TestFeedFlatten_UpstreamSourceReadOnlyAndReferenceFields(t *testing.T) {
	api := feedTestAPIFeed("old-name")
	api.UpstreamSources = &[]feedapi.UpstreamSource{feedTestInternalAPIUpstream()}
	got, diags := feedFlatten(context.Background(), feedTestState(), api)
	require.False(t, diags.HasError(), "%v", diags)

	elems := feedTestUpstreamElems(t, got.UpstreamSource)
	require.Len(t, elems, 1)
	e := elems[0]
	assert.Equal(t, feedTestUpstreamID.String(), e.ID.ValueString())
	assert.Equal(t, "org/proj/other@view", e.DisplayLocation.ValueString())
	assert.Equal(t, "internal", e.UpstreamSourceType.ValueString())
	assert.Equal(t, feedTestUpstreamCollection.String(), e.InternalUpstreamCollectionID.ValueString())
	assert.Equal(t, feedTestUpstreamFeed.String(), e.InternalUpstreamFeedID.ValueString())
	assert.Equal(t, feedTestUpstreamProject.String(), e.InternalUpstreamProjectID.ValueString())
	assert.Equal(t, feedTestUpstreamView.String(), e.InternalUpstreamViewID.ValueString())
	assert.Equal(t, feedTestUpstreamEndpoint.String(), e.ServiceEndpointID.ValueString())
	assert.Equal(t, feedTestUpstreamEndpointPr.String(), e.ServiceEndpointProjectID.ValueString())
	assert.Equal(t, "ok", e.Status.ValueString())

	var details []struct {
		Reason types.String `tfsdk:"reason"`
	}
	require.False(t, e.StatusDetails.ElementsAs(context.Background(), &details, false).HasError())
	require.Len(t, details, 1)
	assert.Equal(t, "all good", details[0].Reason.ValueString())
}

func TestFeedFlatten_PublicUpstreamSourceHasNullReferences(t *testing.T) {
	public := feedapi.UpstreamSourceTypeValues.Public
	api := feedTestAPIFeed("old-name")
	api.UpstreamSources = &[]feedapi.UpstreamSource{{
		Id: &feedTestUpstreamID, Name: converter.String("npmjs"), Protocol: converter.String("npm"),
		Location: converter.String("https://registry.npmjs.org/"), UpstreamSourceType: &public,
	}}
	got, diags := feedFlatten(context.Background(), feedTestState(), api)
	require.False(t, diags.HasError(), "%v", diags)

	e := feedTestUpstreamElems(t, got.UpstreamSource)[0]
	assert.True(t, e.InternalUpstreamFeedID.IsNull())
	assert.True(t, e.ServiceEndpointID.IsNull())
	assert.True(t, e.Status.IsNull())
	assert.False(t, e.StatusDetails.IsNull(), "an empty list, never null: the attribute is always known")
	assert.Empty(t, e.StatusDetails.Elements())
}

func TestFeedUpstreamSourcesFromPlan_SendsConfiguredReferences(t *testing.T) {
	plan := feedTestUpstreamList(feedTestUpstreamPlanObject("other-feed", "npm", "azure-feed://org/proj/other@view", map[string]attr.Value{
		"upstream_source_type":            types.StringValue("internal"),
		"internal_upstream_collection_id": types.StringValue(feedTestUpstreamCollection.String()),
		"internal_upstream_feed_id":       types.StringValue(feedTestUpstreamFeed.String()),
		"internal_upstream_project_id":    types.StringValue(feedTestUpstreamProject.String()),
		"internal_upstream_view_id":       types.StringValue(feedTestUpstreamView.String()),
		"service_endpoint_id":             types.StringValue(feedTestUpstreamEndpoint.String()),
		"service_endpoint_project_id":     types.StringValue(feedTestUpstreamEndpointPr.String()),
	}))
	got, diags := feedUpstreamSourcesFromPlan(context.Background(), plan, types.ListNull(types.ObjectType{AttrTypes: feedUpstreamSourceAttrTypes}))
	require.False(t, diags.HasError(), "%v", diags)
	require.Len(t, *got, 1)
	u := (*got)[0]
	assert.Equal(t, feedapi.UpstreamSourceTypeValues.Internal, *u.UpstreamSourceType)
	assert.Equal(t, feedTestUpstreamCollection, *u.InternalUpstreamCollectionId)
	assert.Equal(t, feedTestUpstreamFeed, *u.InternalUpstreamFeedId)
	assert.Equal(t, feedTestUpstreamProject, *u.InternalUpstreamProjectId)
	assert.Equal(t, feedTestUpstreamView, *u.InternalUpstreamViewId)
	assert.Equal(t, feedTestUpstreamEndpoint, *u.ServiceEndpointId)
	assert.Equal(t, feedTestUpstreamEndpointPr, *u.ServiceEndpointProjectId)
}

func TestFeedUpstreamSourcesFromPlan_UnsetReferencesAreOmitted(t *testing.T) {
	plan := feedTestUpstreamList(feedTestUpstreamPlanObject("npmjs", "npm", "https://registry.npmjs.org/", nil))
	got, diags := feedUpstreamSourcesFromPlan(context.Background(), plan, types.ListNull(types.ObjectType{AttrTypes: feedUpstreamSourceAttrTypes}))
	require.False(t, diags.HasError(), "%v", diags)
	u := (*got)[0]
	assert.Nil(t, u.InternalUpstreamFeedId)
	assert.Nil(t, u.ServiceEndpointId)
	assert.Equal(t, feedapi.UpstreamSourceTypeValues.Public, *u.UpstreamSourceType)
}

// A plan leaves a writable reference unknown when the practitioner did not
// configure it; replacing the list must not drop what the service holds.
func TestFeedUpstreamSourcesFromPlan_UnknownReferencesCarryOverFromState(t *testing.T) {
	flat, diags := feedUpstreamSourceFlatten(feedTestInternalAPIUpstream())
	require.False(t, diags.HasError())
	state, d := types.ListValueFrom(context.Background(), types.ObjectType{AttrTypes: feedUpstreamSourceAttrTypes}, []feedUpstreamSourceModel{flat})
	require.False(t, d.HasError())

	// Same upstream, renamed; the references are not configured.
	plan := feedTestUpstreamList(feedTestUpstreamPlanObject("renamed", "NPM", "azure-feed://org/proj/other@view", nil))
	got, diags := feedUpstreamSourcesFromPlan(context.Background(), plan, state)
	require.False(t, diags.HasError(), "%v", diags)
	u := (*got)[0]
	assert.Equal(t, feedapi.UpstreamSourceTypeValues.Internal, *u.UpstreamSourceType)
	assert.Equal(t, feedTestUpstreamFeed, *u.InternalUpstreamFeedId)
	assert.Equal(t, feedTestUpstreamEndpoint, *u.ServiceEndpointId)
}

func TestFeedUpstreamSourcesFromPlan_InvalidUUIDIsAnError(t *testing.T) {
	plan := feedTestUpstreamList(feedTestUpstreamPlanObject("x", "npm", "https://x/", map[string]attr.Value{
		"service_endpoint_id": types.StringValue("not-a-uuid"),
	}))
	_, diags := feedUpstreamSourcesFromPlan(context.Background(), plan, types.ListNull(types.ObjectType{AttrTypes: feedUpstreamSourceAttrTypes}))
	require.True(t, diags.HasError())
	assert.Contains(t, diags.Errors()[0].Detail(), "service_endpoint_id")
}

func TestFeedUpstreamSourcesEqual_ComparesConfiguredReferences(t *testing.T) {
	obj := func(feed attr.Value) types.List {
		return feedTestUpstreamList(feedTestUpstreamPlanObject("a", "npm", "https://x/", map[string]attr.Value{"internal_upstream_feed_id": feed}))
	}
	known := types.StringValue(feedTestUpstreamFeed.String())
	other := types.StringValue(feedTestUpstreamView.String())
	ctx := context.Background()
	assert.True(t, feedUpstreamSourcesEqual(ctx, obj(known), obj(known)))
	assert.True(t, feedUpstreamSourcesEqual(ctx, obj(types.StringUnknown()), obj(known)), "an unconfigured reference is not a change")
	assert.False(t, feedUpstreamSourcesEqual(ctx, obj(other), obj(known)), "a changed reference is a change")
}

func TestFeedResource_Update_ChangedReferenceIsSent(t *testing.T) {
	r, mock := feedTestResource(t)
	internal := feedapi.UpstreamSourceTypeValues.Internal
	withFeed := func(feedID uuid.UUID) types.List {
		return feedTestUpstreamList(feedTestUpstreamPlanObject("other", "npm", "azure-feed://org/proj/other@view", map[string]attr.Value{
			"upstream_source_type":      types.StringValue("internal"),
			"internal_upstream_feed_id": types.StringValue(feedID.String()),
		}))
	}
	state := feedTestState()
	state.UpstreamSource = withFeed(feedTestUpstreamFeed)
	plan := feedTestState()
	plan.UpstreamSource = withFeed(feedTestUpstreamView)

	mock.EXPECT().UpdateFeed(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args feedapi.UpdateFeedArgs) (*feedapi.Feed, error) {
		require.Len(t, *args.Feed.UpstreamSources, 1)
		assert.Equal(t, feedTestUpstreamView, *(*args.Feed.UpstreamSources)[0].InternalUpstreamFeedId)
		f := feedTestAPIFeed("old-name")
		f.UpstreamSources = &[]feedapi.UpstreamSource{{
			Id: &feedTestUpstreamID, Name: converter.String("other"), Protocol: converter.String("npm"),
			Location: converter.String("azure-feed://org/proj/other@view"), UpstreamSourceType: &internal,
			InternalUpstreamFeedId: &feedTestUpstreamView,
		}}
		return f, nil
	})

	resp := feedTestUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	e := feedTestUpstreamElems(t, feedTestDecode(t, resp.State).UpstreamSource)[0]
	assert.Equal(t, feedTestUpstreamView.String(), e.InternalUpstreamFeedID.ValueString())
	assert.Equal(t, feedTestUpstreamID.String(), e.ID.ValueString())
}

func TestFeedResource_Update_ReferenceUnchangedSendsNothing(t *testing.T) {
	r, mock := feedTestResource(t)
	state := feedTestState()
	state.UpstreamSource = feedTestUpstreamList(feedTestUpstreamPlanObject("other", "npm", "https://x/", map[string]attr.Value{
		"internal_upstream_feed_id": types.StringValue(feedTestUpstreamFeed.String()),
	}))
	plan := feedTestState()
	plan.Description = types.StringValue("only this changed")
	plan.UpstreamSource = feedTestUpstreamList(feedTestUpstreamPlanObject("other", "npm", "https://x/", nil))

	mock.EXPECT().UpdateFeed(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args feedapi.UpdateFeedArgs) (*feedapi.Feed, error) {
		assert.Nil(t, args.Feed.UpstreamSources, "the upstream list is not resent when it did not change")
		return feedTestAPIFeed("old-name"), nil
	})
	resp := feedTestUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestFeedResource_Schema_UpstreamSourceNewAttributes(t *testing.T) {
	nested, ok := feedTestSchema(t).Attributes["upstream_source"].(schema.ListNestedAttribute)
	require.True(t, ok)
	attrs := nested.NestedObject.Attributes
	for _, name := range feedUpstreamUUIDFields {
		a, found := attrs[name]
		require.True(t, found, name)
		assert.True(t, a.IsOptional() && a.IsComputed(), "%s is writable and server-filled", name)
	}
	for _, name := range []string{"id", "display_location", "status", "status_details", "deleted_date"} {
		a, found := attrs[name]
		require.True(t, found, name)
		assert.True(t, a.IsComputed() && !a.IsOptional(), "%s is read-only", name)
	}
	assert.Len(t, attrs, len(feedUpstreamSourceAttrTypes), "the schema and the object type agree")
}

func TestFeedUpstreamReferences_RejectNonUUIDs(t *testing.T) {
	nested := feedTestSchema(t).Attributes["upstream_source"].(schema.ListNestedAttribute).NestedObject.Attributes
	for _, name := range feedUpstreamUUIDFields {
		sa := nested[name].(schema.StringAttribute)
		for value, wantErr := range map[string]bool{feedTestUpstreamFeed.String(): false, "not-a-uuid": true} {
			resp := &validator.StringResponse{}
			for _, v := range sa.Validators {
				v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root(name), ConfigValue: types.StringValue(value)}, resp)
			}
			assert.Equal(t, wantErr, resp.Diagnostics.HasError(), "%s %q", name, value)
		}
	}
}
