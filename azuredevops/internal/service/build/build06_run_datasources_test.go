//go:build all || build

package build

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestBuildRunTagsDataSource_ReadsTheTagsOfARun(t *testing.T) {
	env := build06NewEnv(t)
	env.mock.EXPECT().GetBuildTags(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetBuildTagsArgs) (*[]string, error) {
			assert.Equal(t, "proj", *args.Project)
			assert.Equal(t, 129, *args.BuildId)
			return &[]string{"release", "alpha"}, nil
		},
	)
	cfg := &buildRunTagsModel{ProjectID: types.StringValue("proj"), BuildID: types.Int64Value(129)}
	resp, _ := build06Read(t, &BuildRunTagsDataSource{client: env.client}, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got buildRunTagsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "proj/129", got.ID.ValueString())
	assert.Equal(t, []string{"alpha", "release"}, got.Tags)
}

func TestBuildRunTagsDataSource_NoTagsIsAnEmptySetAndErrorsAreReturned(t *testing.T) {
	env := build06NewEnv(t)
	cfg := &buildRunTagsModel{ProjectID: types.StringValue("proj"), BuildID: types.Int64Value(129)}

	env.mock.EXPECT().GetBuildTags(gomock.Any(), gomock.Any()).Return(&[]string{}, nil)
	resp, _ := build06Read(t, &BuildRunTagsDataSource{client: env.client}, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got buildRunTagsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.NotNil(t, got.Tags)
	assert.Empty(t, got.Tags)

	env.mock.EXPECT().GetBuildTags(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ = build06Read(t, &BuildRunTagsDataSource{client: env.client}, cfg)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestBuildRunPropertiesDataSource_ReadsTextAndStructuredValues(t *testing.T) {
	env := build06NewEnv(t)
	env.mock.EXPECT().GetBuildProperties(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetBuildPropertiesArgs) (interface{}, error) {
			assert.Equal(t, "proj", *args.Project)
			assert.Equal(t, 129, *args.BuildId)
			require.NotNil(t, args.Filter)
			assert.Equal(t, []string{"team.*"}, *args.Filter)
			return map[string]interface{}{
				"count": float64(4),
				"value": map[string]interface{}{
					"team.owner":  map[string]interface{}{"$type": "System.String", "$value": "ada"},
					"team.score":  map[string]interface{}{"$type": "System.Int32", "$value": float64(7)},
					"team.nested": map[string]interface{}{"$type": "System.Object", "$value": map[string]interface{}{"a": true}},
					"team.bare":   "plain",
				},
			}, nil
		},
	)
	cfg := &buildRunPropertiesModel{ProjectID: types.StringValue("proj"), BuildID: types.Int64Value(129), Filter: []string{"team.*"}}
	resp, _ := build06Read(t, &BuildRunPropertiesDataSource{client: env.client}, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got buildRunPropertiesModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "proj/129", got.ID.ValueString())
	assert.Equal(t, map[string]string{"team.owner": "ada", "team.score": "7", "team.nested": `{"a":true}`, "team.bare": "plain"}, got.Properties)
	assert.Equal(t, []string{"team.*"}, got.Filter)
}

func TestBuildRunPropertiesDataSource_NoFilterSendsNoFilterAndNoPropertiesIsAnEmptyMap(t *testing.T) {
	env := build06NewEnv(t)
	env.mock.EXPECT().GetBuildProperties(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetBuildPropertiesArgs) (interface{}, error) {
			assert.Nil(t, args.Filter)
			return map[string]interface{}{"count": float64(0), "value": map[string]interface{}{}}, nil
		},
	)
	cfg := &buildRunPropertiesModel{ProjectID: types.StringValue("proj"), BuildID: types.Int64Value(129)}
	resp, _ := build06Read(t, &BuildRunPropertiesDataSource{client: env.client}, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got buildRunPropertiesModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.NotNil(t, got.Properties)
	assert.Empty(t, got.Properties)
}

func TestBuildRunPropertiesDataSource_ReturnsAPIErrorsAndRefusesAnUnknownShape(t *testing.T) {
	env := build06NewEnv(t)
	cfg := &buildRunPropertiesModel{ProjectID: types.StringValue("proj"), BuildID: types.Int64Value(129)}

	env.mock.EXPECT().GetBuildProperties(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := build06Read(t, &BuildRunPropertiesDataSource{client: env.client}, cfg)
	assert.True(t, resp.Diagnostics.HasError())

	// A nil body is what the vendored SDK returned for every call before it was fixed: it must not
	// read as "this run has no properties".
	env.mock.EXPECT().GetBuildProperties(gomock.Any(), gomock.Any()).Return(nil, nil)
	resp, _ = build06Read(t, &BuildRunPropertiesDataSource{client: env.client}, cfg)
	assert.True(t, resp.Diagnostics.HasError())

	env.mock.EXPECT().GetBuildProperties(gomock.Any(), gomock.Any()).Return(map[string]interface{}{"value": "text"}, nil)
	resp, _ = build06Read(t, &BuildRunPropertiesDataSource{client: env.client}, cfg)
	assert.True(t, resp.Diagnostics.HasError())
}

// build06PropertiesLocations is the location catalogue the test server answers an OPTIONS call with:
// the build area's properties route.
const build06PropertiesLocations = `{"count":1,"value":[{"id":"0a6312e9-0627-49b7-8083-7d74a64849c9","area":"build","resourceName":"properties","routeTemplate":"{project}/_apis/{area}/builds/{buildId}/{resource}","resourceVersion":1,"minVersion":"5.0","maxVersion":"7.2","releasedVersion":"0.0"}]}`

// TestBuildGetBuildProperties_VendoredSDKReturnsTheCollection holds the fix to the vendored build
// SDK: GetBuildProperties used to unmarshal the response into a value it never returned, so every
// call came back nil and the properties of a run could not be read.
func TestBuildGetBuildProperties_VendoredSDKReturnsTheCollection(t *testing.T) {
	var gotFilter string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodOptions:
			_, _ = w.Write([]byte(build06PropertiesLocations))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/my-project/_apis/build/builds/129/properties"):
			gotFilter = r.URL.Query().Get("filter")
			_, _ = w.Write([]byte(`{"count":1,"value":{"team.owner":{"$type":"System.String","$value":"ada"}}}`))
		default:
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusTeapot)
		}
	}))
	t.Cleanup(srv.Close)

	c := &build.ClientImpl{Client: *azuredevops.NewClient(azuredevops.NewAnonymousConnection(srv.URL), srv.URL)}
	got, err := c.GetBuildProperties(context.Background(), build.GetBuildPropertiesArgs{
		Project: build06StringPtr("my-project"), BuildId: func() *int { i := 129; return &i }(),
		Filter: &[]string{"team.owner", "team.other"},
	})
	require.NoError(t, err)
	assert.Equal(t, "team.owner,team.other", gotFilter)

	properties, err := buildRunPropertiesFlatten(got)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"team.owner": "ada"}, properties)
}
