//go:build all || core

package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func projectTagsTestProps(names ...string) *[]adocore.ProjectProperty {
	props := make([]adocore.ProjectProperty, 0, len(names))
	for _, n := range names {
		props = append(props, adocore.ProjectProperty{Name: converter.String(n), Value: "true"})
	}
	return &props
}

func projectTagsTestResource(t *testing.T) (*ProjectTagsResource, *azdosdkmocks.MockCoreClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockCoreClient(gomock.NewController(t))
	return &ProjectTagsResource{client: &client.AggregatedClient{CoreClient: mock}}, mock
}

func projectTagsTestState(t *testing.T, id uuid.UUID, tags ...string) (tfsdk.State, tftypes.Value) {
	t.Helper()
	r := &ProjectTagsResource{}
	schemaResp := &resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, schemaResp)
	elems := make([]attr.Value, 0, len(tags))
	for _, tag := range tags {
		elems = append(elems, types.StringValue(tag))
	}
	model := projectTagsModel{
		ID:        types.StringValue(id.String()),
		ProjectID: types.StringValue(id.String()),
		Tags:      types.SetValueMust(types.StringType, elems),
	}
	state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), &model).HasError())
	return state, state.Raw
}

func TestProjectTagsFromProperties(t *testing.T) {
	t.Parallel()
	got := projectTagsFromProperties(projectTagsTestProps(
		projectTagsKeyPrefix+"alpha",
		"System.ProcessTemplateType",
		projectTagsKeyPrefix+"beta",
		projectTagsKeyPrefix, // no tag name
	))
	assert.ElementsMatch(t, []string{"alpha", "beta"}, got)
	assert.Equal(t, []string{}, projectTagsFromProperties(nil))
}

func TestProjectTagsResource_ReadRemovesADeletedProject(t *testing.T) {
	t.Parallel()
	r, mock := projectTagsTestResource(t)
	mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
	state, raw := projectTagsTestState(t, testProjectID, "a")

	resp := &resource.ReadResponse{State: tfsdk.State{Schema: state.Schema, Raw: raw}}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a 404 means deleted outside Terraform")
}

func TestProjectTagsResource_ReadReturnsOtherErrors(t *testing.T) {
	t.Parallel()
	r, mock := projectTagsTestResource(t)
	mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	state, raw := projectTagsTestState(t, testProjectID, "a")

	resp := &resource.ReadResponse{State: tfsdk.State{Schema: state.Schema, Raw: raw}}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	assert.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "an error other than 404 must not drop the resource")
}

func TestProjectTagsResource_DeleteToleratesADeletedProject(t *testing.T) {
	t.Parallel()
	r, mock := projectTagsTestResource(t)
	mock.EXPECT().SetProjectProperties(gomock.Any(), gomock.Any()).Return(notFoundErr())
	state, raw := projectTagsTestState(t, testProjectID, "a")

	resp := &resource.DeleteResponse{State: tfsdk.State{Schema: state.Schema, Raw: raw}}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

// TestProjectTagsResource_CreateWaitsOutStaleReads covers the service answering
// the first reads after a write with the old, empty tag list.
func TestProjectTagsResource_CreateWaitsOutStaleReads(t *testing.T) {
	previous := defaultProjectTagsConverge
	defaultProjectTagsConverge = teamConvergeConfig{timeout: time.Second, interval: time.Millisecond, stableReads: 2}
	t.Cleanup(func() { defaultProjectTagsConverge = previous })

	r, mock := projectTagsTestResource(t)
	var sent *[]webapi.JsonPatchOperation
	mock.EXPECT().SetProjectProperties(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a adocore.SetProjectPropertiesArgs) error {
		sent = a.PatchDocument
		return nil
	})
	gomock.InOrder(
		mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(projectTagsTestProps(), nil).Times(3), // once before the write
		mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(projectTagsTestProps(projectTagsKeyPrefix+"a"), nil).Times(2),
	)

	state, _ := projectTagsTestState(t, testProjectID, "a")
	plan := tfsdk.Plan{Schema: state.Schema, Raw: state.Raw}
	empty := tfsdk.State{Schema: state.Schema, Raw: tftypes.NewValue(state.Schema.Type().TerraformType(context.Background()), nil)}
	resp := &resource.CreateResponse{State: empty}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent)
	require.Len(t, *sent, 1)
	assert.Equal(t, "/"+projectTagsKeyPrefix+"a", *(*sent)[0].Path)
	var got projectTagsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, 1, len(got.Tags.Elements()))
}

// A create only adds tags, so over tags it does not name it could never read back as planned:
// it must say so at once and write nothing.
func TestProjectTagsResource_CreateRefusesOtherTags(t *testing.T) {
	converge, unmanaged := defaultProjectTagsConverge, projectTagsUnmanagedTimeout
	defaultProjectTagsConverge = teamConvergeConfig{timeout: time.Second, interval: time.Millisecond, stableReads: 2}
	projectTagsUnmanagedTimeout = 50 * time.Millisecond
	t.Cleanup(func() { defaultProjectTagsConverge, projectTagsUnmanagedTimeout = converge, unmanaged })

	create := func(r *ProjectTagsResource) *resource.CreateResponse {
		state, _ := projectTagsTestState(t, testProjectID, "a")
		resp := &resource.CreateResponse{State: tfsdk.State{Schema: state.Schema, Raw: tftypes.NewValue(state.Schema.Type().TerraformType(context.Background()), nil)}}
		r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: state.Schema, Raw: state.Raw}}, resp)
		return resp
	}
	other, planned := projectTagsTestProps(projectTagsKeyPrefix+"a", projectTagsKeyPrefix+"other"), projectTagsTestProps(projectTagsKeyPrefix+"a")

	t.Run("a tag that stays is an error and nothing is written", func(t *testing.T) {
		r, mock := projectTagsTestResource(t)
		mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(other, nil).MinTimes(1)
		resp := create(r)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "also has: other.")
	})
	t.Run("a tag just removed is waited out", func(t *testing.T) {
		r, mock := projectTagsTestResource(t)
		gomock.InOrder(
			mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(other, nil),
			mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(planned, nil).MinTimes(1),
		)
		mock.EXPECT().SetProjectProperties(gomock.Any(), gomock.Any()).Return(nil)
		resp := create(r)
		assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})
}

func TestWaitForProjectTags_TimesOutWithAClearError(t *testing.T) {
	t.Parallel()
	cfg := teamConvergeConfig{timeout: 20 * time.Millisecond, interval: time.Millisecond, stableReads: 2}
	err := waitForProjectTags(context.Background(), []string{"a"}, func() ([]string, error) { return []string{}, nil }, cfg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not show the written tags")

	boom := errors.New("boom")
	err = waitForProjectTags(context.Background(), []string{"a"}, func() ([]string, error) { return nil, boom }, cfg)
	assert.ErrorIs(t, err, boom)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = waitForProjectTags(ctx, []string{"a"}, func() ([]string, error) { return []string{}, nil },
		teamConvergeConfig{timeout: time.Minute, interval: 10 * time.Millisecond, stableReads: 1})
	assert.ErrorIs(t, err, context.Canceled)
}

func TestProjectTagsDataSource_Read(t *testing.T) {
	t.Parallel()
	ds := &ProjectTagsDataSource{}
	schemaResp := &datasource.SchemaResponse{}
	ds.Schema(context.Background(), datasource.SchemaRequest{}, schemaResp)
	rawType := schemaResp.Schema.Type().TerraformType(context.Background())

	config := func(projectID string) tfsdk.Config {
		cfg := tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(rawType, nil)}
		model := projectTagsDataSourceModel{
			ID: types.StringNull(), ProjectID: types.StringValue(projectID), Tags: types.SetNull(types.StringType),
		}
		st := tfsdk.State{Schema: schemaResp.Schema, Raw: cfg.Raw}
		require.False(t, st.Set(context.Background(), &model).HasError())
		return tfsdk.Config{Schema: schemaResp.Schema, Raw: st.Raw}
	}

	t.Run("returns the tags", func(t *testing.T) {
		mock := azdosdkmocks.NewMockCoreClient(gomock.NewController(t))
		ds := &ProjectTagsDataSource{client: &client.AggregatedClient{CoreClient: mock}}
		mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a adocore.GetProjectPropertiesArgs) (*[]adocore.ProjectProperty, error) {
			assert.Equal(t, []string{projectTagsKeyPrefix + "*"}, *a.Keys)
			return projectTagsTestProps(projectTagsKeyPrefix+"x", projectTagsKeyPrefix+"y"), nil
		})
		resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(rawType, nil)}}
		ds.Read(context.Background(), datasource.ReadRequest{Config: config(testProjectID.String())}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

		var got projectTagsDataSourceModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, testProjectID.String(), got.ID.ValueString())
		var tags []string
		require.False(t, got.Tags.ElementsAs(context.Background(), &tags, false).HasError())
		assert.ElementsMatch(t, []string{"x", "y"}, tags)
	})

	t.Run("a missing project is an error", func(t *testing.T) {
		mock := azdosdkmocks.NewMockCoreClient(gomock.NewController(t))
		ds := &ProjectTagsDataSource{client: &client.AggregatedClient{CoreClient: mock}}
		mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
		resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(rawType, nil)}}
		ds.Read(context.Background(), datasource.ReadRequest{Config: config(testProjectID.String())}, resp)
		assert.True(t, resp.Diagnostics.HasError())
	})
}
