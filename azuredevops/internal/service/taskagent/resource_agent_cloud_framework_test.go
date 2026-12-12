//go:build all || resource_agent_cloud

package taskagent

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var agentCloudTestUUID = uuid.MustParse("6f1c2c2e-4b2a-4d3a-9d0a-2f6c8e1b7a10")

// agentCloudNotFoundError is the answer the service gives for a missing cloud.
func agentCloudNotFoundError() error {
	return azuredevops.WrappedError{
		StatusCode: converter.Int(http.StatusInternalServerError),
		TypeKey:    converter.String(agentCloudNotFoundTypeKey),
	}
}

type agentCloudHarness struct {
	r      *AgentCloudResource
	mock   *azdosdkmocks.MockTaskagentClient
	schema resource.SchemaResponse
}

func newAgentCloudHarness(t *testing.T) agentCloudHarness {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	sch := resource.SchemaResponse{}
	NewAgentCloudResource().Schema(context.Background(), resource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError(), "%v", sch.Diagnostics)
	return agentCloudHarness{
		r: &AgentCloudResource{
			client:         &client.AggregatedClient{TaskAgentClient: mock},
			deleteInterval: time.Millisecond,
			deleteTimeout:  50 * time.Millisecond,
		},
		mock:   mock,
		schema: sch,
	}
}

// agentCloudPlanModel is a plan as the framework hands it over: the attributes
// the service decides are unknown.
func agentCloudPlanModel() agentCloudModel {
	return agentCloudModel{
		ID:                            types.StringUnknown(),
		AgentCloudID:                  types.Int64Unknown(),
		Name:                          types.StringValue("contoso-cloud"),
		Type:                          types.StringValue("Contoso Cloud"),
		AcquireAgentEndpoint:          types.StringValue("https://cloud.example.invalid/acquire"),
		ReleaseAgentEndpoint:          types.StringValue("https://cloud.example.invalid/release"),
		GetAgentDefinitionEndpoint:    types.StringValue("https://cloud.example.invalid/definitions"),
		GetAgentRequestStatusEndpoint: types.StringValue("https://cloud.example.invalid/status"),
		GetAccountParallelismEndpoint: types.StringValue("https://cloud.example.invalid/parallelism"),
		AcquisitionTimeout:            types.Int64Value(15),
		MaxParallelism:                types.Int64Unknown(),
		SharedSecret:                  types.StringValue("s3cret"),
		Internal:                      types.BoolUnknown(),
	}
}

func agentCloudAPI(id int) *taskagent.TaskAgentCloud {
	return &taskagent.TaskAgentCloud{
		Id:                            &agentCloudTestUUID,
		AgentCloudId:                  &id,
		Name:                          converter.String("contoso-cloud"),
		Type:                          converter.String("Contoso Cloud"),
		Internal:                      converter.Bool(false),
		AcquireAgentEndpoint:          converter.String("https://cloud.example.invalid/acquire"),
		ReleaseAgentEndpoint:          converter.String("https://cloud.example.invalid/release"),
		GetAgentDefinitionEndpoint:    converter.String("https://cloud.example.invalid/definitions"),
		GetAgentRequestStatusEndpoint: converter.String("https://cloud.example.invalid/status"),
		GetAccountParallelismEndpoint: converter.String("https://cloud.example.invalid/parallelism"),
		AcquisitionTimeout:            converter.Int(15),
		MaxParallelism:                converter.Int(4),
	}
}

// agentCloudAPIShowing is the cloud as a read answers once the update shows:
// agentCloudAPI with every value the plan knows.
func agentCloudAPIShowing(id int, plan agentCloudModel) *taskagent.TaskAgentCloud {
	c := agentCloudAPI(id)
	c.Name = agentCloudSetString(plan.Name)
	for dst, src := range map[**string]types.String{
		&c.AcquireAgentEndpoint: plan.AcquireAgentEndpoint, &c.ReleaseAgentEndpoint: plan.ReleaseAgentEndpoint,
		&c.GetAgentDefinitionEndpoint: plan.GetAgentDefinitionEndpoint, &c.GetAgentRequestStatusEndpoint: plan.GetAgentRequestStatusEndpoint,
		&c.GetAccountParallelismEndpoint: plan.GetAccountParallelismEndpoint,
	} {
		if v := agentCloudSetString(src); v != nil {
			*dst = v
		}
	}
	if v := agentCloudSetInt(plan.AcquisitionTimeout); v != nil {
		c.AcquisitionTimeout = v
	}
	if v := agentCloudSetInt(plan.MaxParallelism); v != nil {
		c.MaxParallelism = v
	}
	return c
}

// readShows makes every read answer with the cloud as the plan wants it.
func (h agentCloudHarness) readShows(plan agentCloudModel) {
	h.mock.EXPECT().GetAgentCloud(gomock.Any(), gomock.Any()).
		Return(agentCloudAPIShowing(7, plan), nil).AnyTimes()
}

func (h agentCloudHarness) state(t *testing.T, m agentCloudModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

func (h agentCloudHarness) create(t *testing.T, m agentCloudModel) (*resource.CreateResponse, agentCloudModel) {
	t.Helper()
	plan := tfsdk.Plan{Schema: h.schema.Schema, Raw: h.state(t, m).Raw}
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	var out agentCloudModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func (h agentCloudHarness) update(t *testing.T, plan, prior agentCloudModel) (*resource.UpdateResponse, agentCloudModel) {
	t.Helper()
	resp := &resource.UpdateResponse{State: h.state(t, prior)}
	h.r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: h.schema.Schema, Raw: h.state(t, plan).Raw},
		State: h.state(t, prior),
	}, resp)
	var out agentCloudModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

// agentCloudStored is a model as a prior apply left it in the state.
func agentCloudStored() agentCloudModel {
	m := agentCloudPlanModel()
	m.ID = types.StringValue(agentCloudTestUUID.String())
	m.AgentCloudID = types.Int64Value(7)
	m.MaxParallelism = types.Int64Value(4)
	m.Internal = types.BoolValue(false)
	return m
}

func TestUnitAgentCloud_SchemaValid(t *testing.T) {
	h := newAgentCloudHarness(t)
	diags := h.schema.Schema.ValidateImplementation(context.Background())
	require.False(t, diags.HasError(), "%v", diags)
	for _, name := range []string{"id", "agent_cloud_id", "internal"} {
		assert.True(t, h.schema.Schema.Attributes[name].IsComputed(), name)
		assert.False(t, h.schema.Schema.Attributes[name].IsOptional(), name)
	}
	assert.True(t, h.schema.Schema.Attributes["shared_secret"].IsSensitive())
}

func TestUnitAgentCloud_Create_SendsEveryFieldAndBuildsStateFromTheResponse(t *testing.T) {
	h := newAgentCloudHarness(t)
	var sent *taskagent.TaskAgentCloud
	// No GetAgentCloud expectation: a read after the write would fail the test.
	h.mock.EXPECT().AddAgentCloud(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.AddAgentCloudArgs) (*taskagent.TaskAgentCloud, error) {
			sent = a.AgentCloud
			return agentCloudAPI(7), nil
		},
	)

	resp, got := h.create(t, agentCloudPlanModel())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "contoso-cloud", *sent.Name)
	assert.Equal(t, "Contoso Cloud", *sent.Type)
	assert.Equal(t, "https://cloud.example.invalid/acquire", *sent.AcquireAgentEndpoint)
	assert.Equal(t, "https://cloud.example.invalid/release", *sent.ReleaseAgentEndpoint)
	assert.Equal(t, "https://cloud.example.invalid/definitions", *sent.GetAgentDefinitionEndpoint)
	assert.Equal(t, "https://cloud.example.invalid/status", *sent.GetAgentRequestStatusEndpoint)
	assert.Equal(t, "https://cloud.example.invalid/parallelism", *sent.GetAccountParallelismEndpoint)
	assert.Equal(t, 15, *sent.AcquisitionTimeout)
	assert.Nil(t, sent.MaxParallelism, "an unknown optional+computed value is not sent")
	assert.Equal(t, "s3cret", *sent.SharedSecret)

	assert.Equal(t, agentCloudTestUUID.String(), got.ID.ValueString())
	assert.Equal(t, int64(7), got.AgentCloudID.ValueInt64())
	assert.Equal(t, int64(4), got.MaxParallelism.ValueInt64(), "the service-chosen value comes from the response")
	assert.Equal(t, int64(15), got.AcquisitionTimeout.ValueInt64())
	assert.False(t, got.Internal.ValueBool())
	assert.Equal(t, "s3cret", got.SharedSecret.ValueString())
}

// A write response that omits what was written, or reports it differently, must
// not leak into the state: the state is the plan plus what the service decided.
func TestUnitAgentCloud_Create_StateIsThePlanWhenTheResponseIsStale(t *testing.T) {
	h := newAgentCloudHarness(t)
	stale := &taskagent.TaskAgentCloud{Id: &agentCloudTestUUID, AgentCloudId: converter.Int(7), Name: converter.String("old-name")}
	h.mock.EXPECT().AddAgentCloud(gomock.Any(), gomock.Any()).Return(stale, nil)

	resp, got := h.create(t, agentCloudPlanModel())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "contoso-cloud", got.Name.ValueString())
	assert.Equal(t, "https://cloud.example.invalid/acquire", got.AcquireAgentEndpoint.ValueString())
	assert.Equal(t, int64(15), got.AcquisitionTimeout.ValueInt64())
	assert.True(t, got.MaxParallelism.IsNull(), "an unknown value the response lacks becomes null, never stays unknown")
}

func TestUnitAgentCloud_Create_UnsetOptionalsAreNotSent(t *testing.T) {
	h := newAgentCloudHarness(t)
	plan := agentCloudPlanModel()
	plan.AcquireAgentEndpoint = types.StringUnknown()
	plan.ReleaseAgentEndpoint = types.StringUnknown()
	plan.GetAgentDefinitionEndpoint = types.StringUnknown()
	plan.GetAgentRequestStatusEndpoint = types.StringUnknown()
	plan.GetAccountParallelismEndpoint = types.StringUnknown()
	plan.AcquisitionTimeout = types.Int64Unknown()

	var sent *taskagent.TaskAgentCloud
	h.mock.EXPECT().AddAgentCloud(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.AddAgentCloudArgs) (*taskagent.TaskAgentCloud, error) {
			sent = a.AgentCloud
			return &taskagent.TaskAgentCloud{Id: &agentCloudTestUUID, AgentCloudId: converter.Int(9), Internal: converter.Bool(false)}, nil
		},
	)

	resp, got := h.create(t, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Nil(t, sent.AcquireAgentEndpoint)
	assert.Nil(t, sent.ReleaseAgentEndpoint)
	assert.Nil(t, sent.GetAgentDefinitionEndpoint)
	assert.Nil(t, sent.GetAgentRequestStatusEndpoint)
	assert.Nil(t, sent.GetAccountParallelismEndpoint)
	assert.Nil(t, sent.AcquisitionTimeout)
	assert.Equal(t, "s3cret", *sent.SharedSecret)
	assert.True(t, got.AcquireAgentEndpoint.IsNull())
	assert.Equal(t, "s3cret", got.SharedSecret.ValueString())
}

func TestUnitAgentCloud_Create_Errors(t *testing.T) {
	t.Run("the service refuses", func(t *testing.T) {
		h := newAgentCloudHarness(t)
		h.mock.EXPECT().AddAgentCloud(gomock.Any(), gomock.Any()).Return(nil, errors.New("type not offered"))
		resp, _ := h.create(t, agentCloudPlanModel())
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "type not offered")
	})
	t.Run("the response carries no id", func(t *testing.T) {
		h := newAgentCloudHarness(t)
		h.mock.EXPECT().AddAgentCloud(gomock.Any(), gomock.Any()).Return(&taskagent.TaskAgentCloud{}, nil)
		resp, _ := h.create(t, agentCloudPlanModel())
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not return the id")
	})
}

func TestUnitAgentCloud_Read(t *testing.T) {
	cases := map[string]struct {
		getErr      error
		got         *taskagent.TaskAgentCloud
		wantRemoved bool
		wantError   bool
	}{
		"found":                {got: agentCloudAPI(7)},
		"gone as 404":          {getErr: azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}, wantRemoved: true},
		"gone as type key":     {getErr: agentCloudNotFoundError(), wantRemoved: true},
		"empty body is gone":   {got: &taskagent.TaskAgentCloud{}, wantRemoved: true},
		"other error surfaces": {getErr: azuredevops.WrappedError{StatusCode: converter.Int(http.StatusForbidden)}, wantError: true},
		"plain error":          {getErr: errors.New("boom"), wantError: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h := newAgentCloudHarness(t)
			h.mock.EXPECT().GetAgentCloud(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, a taskagent.GetAgentCloudArgs) (*taskagent.TaskAgentCloud, error) {
					assert.Equal(t, 7, *a.AgentCloudId)
					return tc.got, tc.getErr
				},
			)
			resp := &resource.ReadResponse{State: h.state(t, agentCloudStored())}
			h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, agentCloudStored())}, resp)

			assert.Equal(t, tc.wantError, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			if tc.wantRemoved {
				assert.True(t, resp.State.Raw.IsNull(), "the resource is removed from state")
			}
			if tc.wantError {
				assert.False(t, resp.State.Raw.IsNull(), "an error is never treated as gone")
			}
		})
	}
}

func TestUnitAgentCloud_Read_OverlaysTheServiceAndKeepsTheSecret(t *testing.T) {
	h := newAgentCloudHarness(t)
	drifted := agentCloudAPI(7)
	drifted.Name = converter.String("renamed-outside")
	drifted.ReleaseAgentEndpoint = nil
	drifted.MaxParallelism = converter.Int(9)
	h.mock.EXPECT().GetAgentCloud(gomock.Any(), gomock.Any()).Return(drifted, nil)

	resp := &resource.ReadResponse{State: h.state(t, agentCloudStored())}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, agentCloudStored())}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got agentCloudModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "renamed-outside", got.Name.ValueString())
	assert.True(t, got.ReleaseAgentEndpoint.IsNull())
	assert.Equal(t, int64(9), got.MaxParallelism.ValueInt64())
	assert.Equal(t, "s3cret", got.SharedSecret.ValueString(), "the service never returns the secret")
}

func TestUnitAgentCloud_Update_SendsChangedFieldsAndNoSecret(t *testing.T) {
	h := newAgentCloudHarness(t)
	plan := agentCloudStored()
	plan.Name = types.StringValue("renamed")
	plan.AcquireAgentEndpoint = types.StringValue("https://other.example.invalid/acquire")
	plan.MaxParallelism = types.Int64Value(8)

	// the response still shows the old name and endpoint: a stale answer
	h.mock.EXPECT().UpdateAgentCloud(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.UpdateAgentCloudArgs) (*taskagent.TaskAgentCloud, error) {
			assert.Equal(t, 7, *a.AgentCloudId)
			assert.Equal(t, "renamed", *a.UpdatedCloud.Name)
			assert.Equal(t, "https://other.example.invalid/acquire", *a.UpdatedCloud.AcquireAgentEndpoint)
			assert.Equal(t, 8, *a.UpdatedCloud.MaxParallelism)
			assert.Nil(t, a.UpdatedCloud.SharedSecret, "the service refuses a secret sent with other fields")
			return agentCloudAPI(7), nil
		},
	)
	h.readShows(plan)

	resp, got := h.update(t, plan, agentCloudStored())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "renamed", got.Name.ValueString())
	assert.Equal(t, "https://other.example.invalid/acquire", got.AcquireAgentEndpoint.ValueString())
	assert.Equal(t, int64(8), got.MaxParallelism.ValueInt64())
	assert.Equal(t, int64(7), got.AgentCloudID.ValueInt64())
	assert.Equal(t, "s3cret", got.SharedSecret.ValueString())
}

// An endpoint removed from the configuration is planned unknown-or-prior
// (it is Optional+Computed): it is neither sent nor cleared.
func TestUnitAgentCloud_Update_AnUnknownEndpointIsNotSent(t *testing.T) {
	h := newAgentCloudHarness(t)
	prior := agentCloudStored()
	prior.GetAgentDefinitionEndpoint = types.StringNull()
	plan := prior
	plan.Name = types.StringValue("renamed")
	plan.GetAgentDefinitionEndpoint = types.StringUnknown()
	h.mock.EXPECT().UpdateAgentCloud(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.UpdateAgentCloudArgs) (*taskagent.TaskAgentCloud, error) {
			assert.Nil(t, a.UpdatedCloud.GetAgentDefinitionEndpoint)
			return agentCloudAPI(7), nil
		},
	)
	h.readShows(plan)
	resp, got := h.update(t, plan, prior)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "https://cloud.example.invalid/definitions", got.GetAgentDefinitionEndpoint.ValueString(),
		"a value the plan left open comes from the service's answer")
}

func TestUnitAgentCloud_Update_Error(t *testing.T) {
	h := newAgentCloudHarness(t)
	h.mock.EXPECT().UpdateAgentCloud(gomock.Any(), gomock.Any()).Return(nil, errors.New("nope"))
	plan := agentCloudStored()
	plan.Name = types.StringValue("renamed")
	resp, _ := h.update(t, plan, agentCloudStored())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "nope")
}

func TestUnitAgentCloud_Delete(t *testing.T) {
	del := func(h agentCloudHarness, m agentCloudModel) *resource.DeleteResponse {
		resp := &resource.DeleteResponse{}
		h.r.Delete(context.Background(), resource.DeleteRequest{State: h.state(t, m)}, resp)
		return resp
	}
	t.Run("waits until the service stops serving the cloud", func(t *testing.T) {
		h := newAgentCloudHarness(t)
		h.mock.EXPECT().DeleteAgentCloud(gomock.Any(), gomock.Any()).Return(agentCloudAPI(7), nil)
		gomock.InOrder(
			h.mock.EXPECT().GetAgentCloud(gomock.Any(), gomock.Any()).Return(agentCloudAPI(7), nil).Times(2),
			h.mock.EXPECT().GetAgentCloud(gomock.Any(), gomock.Any()).Return(nil, agentCloudNotFoundError()),
		)
		resp := del(h, agentCloudStored())
		assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})
	t.Run("times out when the cloud never goes", func(t *testing.T) {
		h := newAgentCloudHarness(t)
		h.mock.EXPECT().DeleteAgentCloud(gomock.Any(), gomock.Any()).Return(agentCloudAPI(7), nil)
		h.mock.EXPECT().GetAgentCloud(gomock.Any(), gomock.Any()).Return(agentCloudAPI(7), nil).AnyTimes()
		resp := del(h, agentCloudStored())
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "still served")
	})
	t.Run("already deleted is not an error", func(t *testing.T) {
		h := newAgentCloudHarness(t)
		h.mock.EXPECT().DeleteAgentCloud(gomock.Any(), gomock.Any()).Return(nil, agentCloudNotFoundError())
		assert.False(t, del(h, agentCloudStored()).Diagnostics.HasError())
	})
	t.Run("a delete error surfaces", func(t *testing.T) {
		h := newAgentCloudHarness(t)
		h.mock.EXPECT().DeleteAgentCloud(gomock.Any(), gomock.Any()).Return(nil, errors.New("in use by a pool"))
		resp := del(h, agentCloudStored())
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "in use by a pool")
	})
	t.Run("an internal cloud is refused without a call", func(t *testing.T) {
		h := newAgentCloudHarness(t)
		m := agentCloudStored()
		m.Internal = types.BoolValue(true)
		resp := del(h, m)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "internal")
	})
	t.Run("a read error while waiting surfaces", func(t *testing.T) {
		h := newAgentCloudHarness(t)
		h.mock.EXPECT().DeleteAgentCloud(gomock.Any(), gomock.Any()).Return(agentCloudAPI(7), nil)
		h.mock.EXPECT().GetAgentCloud(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		assert.True(t, del(h, agentCloudStored()).Diagnostics.HasError())
	})
}

func TestUnitAgentCloud_Import(t *testing.T) {
	imp := func(h agentCloudHarness, id string) (*resource.ImportStateResponse, agentCloudModel) {
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: h.schema.Schema, Raw: h.state(t, agentCloudModel{
			ID: types.StringNull(), AgentCloudID: types.Int64Null(), Name: types.StringNull(), Type: types.StringNull(),
			AcquireAgentEndpoint: types.StringNull(), ReleaseAgentEndpoint: types.StringNull(),
			GetAgentDefinitionEndpoint: types.StringNull(), GetAgentRequestStatusEndpoint: types.StringNull(),
			GetAccountParallelismEndpoint: types.StringNull(), AcquisitionTimeout: types.Int64Null(),
			MaxParallelism: types.Int64Null(), SharedSecret: types.StringNull(), Internal: types.BoolNull(),
		}).Raw}}
		h.r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		var out agentCloudModel
		if !resp.Diagnostics.HasError() {
			require.False(t, resp.State.Get(context.Background(), &out).HasError())
		}
		return resp, out
	}
	t.Run("by integer id", func(t *testing.T) {
		h := newAgentCloudHarness(t)
		h.mock.EXPECT().GetAgentCloud(gomock.Any(), gomock.Any()).Return(agentCloudAPI(7), nil)
		resp, got := imp(h, " 7 ")
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, int64(7), got.AgentCloudID.ValueInt64())
		assert.Equal(t, agentCloudTestUUID.String(), got.ID.ValueString())
		assert.Equal(t, "contoso-cloud", got.Name.ValueString())
		assert.True(t, got.SharedSecret.IsNull())
	})
	t.Run("by uuid", func(t *testing.T) {
		h := newAgentCloudHarness(t)
		other := uuid.MustParse("11111111-2222-3333-4444-555555555555")
		first := agentCloudAPI(1)
		first.Id = &other
		list := []taskagent.TaskAgentCloud{*first, *agentCloudAPI(7)}
		h.mock.EXPECT().GetAgentClouds(gomock.Any(), gomock.Any()).Return(&list, nil)
		resp, got := imp(h, agentCloudTestUUID.String())
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, int64(7), got.AgentCloudID.ValueInt64())
	})
	t.Run("invalid id", func(t *testing.T) {
		h := newAgentCloudHarness(t)
		resp, _ := imp(h, "not-an-id")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "agent_cloud_id")
	})
	t.Run("unknown cloud", func(t *testing.T) {
		h := newAgentCloudHarness(t)
		h.mock.EXPECT().GetAgentCloud(gomock.Any(), gomock.Any()).Return(nil, agentCloudNotFoundError())
		resp, _ := imp(h, "99")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
	})
	t.Run("read error", func(t *testing.T) {
		h := newAgentCloudHarness(t)
		h.mock.EXPECT().GetAgentCloud(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		resp, _ := imp(h, "7")
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestUnitAgentCloud_TypeForcesReplacement(t *testing.T) {
	h := newAgentCloudHarness(t)
	attr, ok := h.schema.Schema.Attributes["type"].(schema.StringAttribute)
	require.True(t, ok)
	prior, changed := agentCloudStored(), agentCloudStored()
	changed.Type = types.StringValue("Fabrikam Cloud")
	for name, tc := range map[string]struct {
		plan        agentCloudModel
		wantReplace bool
	}{"type changed": {changed, true}, "type unchanged": {prior, false}} {
		t.Run(name, func(t *testing.T) {
			replace := false
			for _, mod := range attr.PlanModifiers {
				resp := &planmodifier.StringResponse{PlanValue: tc.plan.Type}
				mod.PlanModifyString(context.Background(), planmodifier.StringRequest{
					State:       h.state(t, prior),
					Plan:        tfsdk.Plan{Schema: h.schema.Schema, Raw: h.state(t, tc.plan).Raw},
					StateValue:  prior.Type,
					PlanValue:   tc.plan.Type,
					ConfigValue: tc.plan.Type,
				}, resp)
				replace = replace || resp.RequiresReplace
			}
			assert.Equal(t, tc.wantReplace, replace)
		})
	}
}

func TestUnitAgentCloud_SharedSecretIsRequiredAndAtLeast16Characters(t *testing.T) {
	h := newAgentCloudHarness(t)
	attr, ok := h.schema.Schema.Attributes["shared_secret"].(schema.StringAttribute)
	require.True(t, ok)
	assert.True(t, attr.Required, "the service refuses a cloud without a shared secret")
	for value, wantOK := range map[string]bool{
		"":                      false,
		"short-secret":          false,
		"fourteen-chars":        false,
		"exactly-16-chars":      true,
		"a-much-longer-secret!": true,
	} {
		var failed bool
		for _, v := range attr.Validators {
			resp := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		assert.Equal(t, wantOK, !failed, "secret %q", value)
	}
}

func TestUnitAgentCloud_Update_SecretIsSentAloneAfterTheFields(t *testing.T) {
	t.Run("secret and fields change", func(t *testing.T) {
		h := newAgentCloudHarness(t)
		plan := agentCloudStored()
		plan.Name = types.StringValue("renamed")
		plan.SharedSecret = types.StringValue("a-new-secret-0123456789")
		gomock.InOrder(
			h.mock.EXPECT().UpdateAgentCloud(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, a taskagent.UpdateAgentCloudArgs) (*taskagent.TaskAgentCloud, error) {
					assert.Equal(t, "renamed", *a.UpdatedCloud.Name)
					assert.Nil(t, a.UpdatedCloud.SharedSecret)
					return agentCloudAPI(7), nil
				},
			),
			h.mock.EXPECT().UpdateAgentCloud(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, a taskagent.UpdateAgentCloudArgs) (*taskagent.TaskAgentCloud, error) {
					assert.Equal(t, 7, *a.AgentCloudId)
					assert.Equal(t, "a-new-secret-0123456789", *a.UpdatedCloud.SharedSecret)
					assert.Nil(t, a.UpdatedCloud.Name, "the secret request carries nothing else")
					assert.Nil(t, a.UpdatedCloud.Type)
					assert.Nil(t, a.UpdatedCloud.AcquireAgentEndpoint)
					return &taskagent.TaskAgentCloud{}, nil // the answer carries no cloud: state does not depend on it
				},
			),
		)
		h.readShows(plan)
		resp, got := h.update(t, plan, agentCloudStored())
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, "a-new-secret-0123456789", got.SharedSecret.ValueString())
		assert.Equal(t, "renamed", got.Name.ValueString())
	})
	t.Run("only the secret changes", func(t *testing.T) {
		h := newAgentCloudHarness(t)
		plan := agentCloudStored()
		plan.SharedSecret = types.StringValue("a-new-secret-0123456789")
		h.mock.EXPECT().UpdateAgentCloud(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a taskagent.UpdateAgentCloudArgs) (*taskagent.TaskAgentCloud, error) {
				assert.Nil(t, a.UpdatedCloud.Name)
				assert.Equal(t, "a-new-secret-0123456789", *a.UpdatedCloud.SharedSecret)
				return &taskagent.TaskAgentCloud{}, nil
			},
		).Times(1)
		resp, got := h.update(t, plan, agentCloudStored())
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, "a-new-secret-0123456789", got.SharedSecret.ValueString())
		assert.Equal(t, int64(7), got.AgentCloudID.ValueInt64())
	})
	t.Run("the secret is set after an import left it unset", func(t *testing.T) {
		h := newAgentCloudHarness(t)
		prior := agentCloudStored()
		prior.SharedSecret = types.StringNull()
		h.mock.EXPECT().UpdateAgentCloud(gomock.Any(), gomock.Any()).Return(&taskagent.TaskAgentCloud{}, nil).Times(1)
		resp, got := h.update(t, agentCloudStored(), prior)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, "s3cret", got.SharedSecret.ValueString())
	})
	t.Run("a failed secret update surfaces", func(t *testing.T) {
		h := newAgentCloudHarness(t)
		plan := agentCloudStored()
		plan.SharedSecret = types.StringValue("a-new-secret-0123456789")
		h.mock.EXPECT().UpdateAgentCloud(gomock.Any(), gomock.Any()).Return(nil, errors.New("too short"))
		resp, _ := h.update(t, plan, agentCloudStored())
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "too short")
	})
	t.Run("nothing changed sends nothing", func(t *testing.T) {
		h := newAgentCloudHarness(t)
		resp, _ := h.update(t, agentCloudStored(), agentCloudStored())
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})
}

func TestUnitAgentCloud_Update_AValueTheServiceNeverReportedBecomesNull(t *testing.T) {
	h := newAgentCloudHarness(t)
	prior := agentCloudStored()
	prior.MaxParallelism = types.Int64Null()
	plan := prior
	plan.Name = types.StringValue("renamed")
	plan.MaxParallelism = types.Int64Unknown() // UseStateForUnknown does not copy a null
	noParallelism := agentCloudAPI(7)
	noParallelism.MaxParallelism = nil
	h.mock.EXPECT().UpdateAgentCloud(gomock.Any(), gomock.Any()).Return(noParallelism, nil)
	h.mock.EXPECT().GetAgentCloud(gomock.Any(), gomock.Any()).Return(noParallelismShowing(plan), nil).AnyTimes()
	resp, got := h.update(t, plan, prior)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, got.MaxParallelism.IsNull())
}

func noParallelismShowing(plan agentCloudModel) *taskagent.TaskAgentCloud {
	c := agentCloudAPIShowing(7, plan)
	c.MaxParallelism = nil
	return c
}

// The refresh after an update must not see the old values: the update returns
// only once reads show what it wrote, and it waits through stale reads.
func TestUnitAgentCloud_Update_WaitsThroughStaleReads(t *testing.T) {
	h := newAgentCloudHarness(t)
	h.r.settleInterval = time.Millisecond
	h.r.settleTimeout = 2 * time.Second
	plan := agentCloudStored()
	plan.Name = types.StringValue("renamed")
	plan.AcquireAgentEndpoint = types.StringValue("https://other.example.invalid/acquire")
	h.mock.EXPECT().UpdateAgentCloud(gomock.Any(), gomock.Any()).Return(agentCloudAPIShowing(7, plan), nil)
	stale := 3
	reads := 0
	h.mock.EXPECT().GetAgentCloud(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, taskagent.GetAgentCloudArgs) (*taskagent.TaskAgentCloud, error) {
			reads++
			if reads <= stale {
				return agentCloudAPI(7), nil // the old name and endpoint
			}
			return agentCloudAPIShowing(7, plan), nil
		},
	).AnyTimes()

	resp, got := h.update(t, plan, agentCloudStored())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "renamed", got.Name.ValueString())
	assert.Greater(t, reads, stale, "the update did not return before a read showed it")
}

func TestUnitAgentCloud_Update_ReportsAReadThatNeverShowsTheUpdate(t *testing.T) {
	h := newAgentCloudHarness(t)
	h.r.settleInterval = time.Millisecond
	h.r.settleTimeout = 30 * time.Millisecond
	plan := agentCloudStored()
	plan.Name = types.StringValue("renamed")
	h.mock.EXPECT().UpdateAgentCloud(gomock.Any(), gomock.Any()).Return(agentCloudAPIShowing(7, plan), nil)
	h.mock.EXPECT().GetAgentCloud(gomock.Any(), gomock.Any()).Return(agentCloudAPI(7), nil).AnyTimes()

	resp, _ := h.update(t, plan, agentCloudStored())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "name")
}

func TestUnitAgentCloud_Update_ReadErrorWhileSettlingSurfaces(t *testing.T) {
	h := newAgentCloudHarness(t)
	plan := agentCloudStored()
	plan.Name = types.StringValue("renamed")
	h.mock.EXPECT().UpdateAgentCloud(gomock.Any(), gomock.Any()).Return(agentCloudAPIShowing(7, plan), nil)
	h.mock.EXPECT().GetAgentCloud(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp, _ := h.update(t, plan, agentCloudStored())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
