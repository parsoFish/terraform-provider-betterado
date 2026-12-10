//go:build all || resource_agent_pool

package taskagent

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// fakePoolMetadata is an in-memory poolmetadata.Client.
type fakePoolMetadata struct {
	stored map[int]string
	sets   []string
	getErr error
	// getFn, when set, serves GetPoolMetadata instead of stored.
	getFn func(id int) string
}

func newFakePoolMetadata() *fakePoolMetadata { return &fakePoolMetadata{stored: map[int]string{}} }

func (f *fakePoolMetadata) GetPoolMetadata(_ context.Context, id int) (string, error) {
	if f.getFn != nil {
		return f.getFn(id), f.getErr
	}
	return f.stored[id], f.getErr
}

func (f *fakePoolMetadata) SetPoolMetadata(_ context.Context, id int, md string) error {
	f.stored[id] = md
	f.sets = append(f.sets, md)
	return nil
}

func poolSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	resp := resource.SchemaResponse{}
	NewAgentPoolResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func nullIdentity() types.Object { return types.ObjectNull(agentPoolIdentityAttrTypes) }

// baseModel is a model as the framework hands it over for a plan: unset
// computed attributes are unknown.
func baseModel(name string) agentPoolModel {
	return agentPoolModel{
		ID:            types.StringUnknown(),
		Name:          types.StringValue(name),
		PoolType:      types.StringValue("automation"),
		AutoProvision: types.BoolValue(false),
		AutoUpdate:    types.BoolValue(true),
		AgentCloudID:  types.Int64Null(),
		AutoSize:      types.BoolUnknown(),
		Options:       types.StringUnknown(),
		Metadata:      types.StringNull(),
		Owner:         types.ObjectUnknown(agentPoolIdentityAttrTypes),
		CreatedBy:     types.ObjectUnknown(agentPoolIdentityAttrTypes),
		CreatedOn:     types.StringUnknown(),
		IsHosted:      types.BoolUnknown(),
		IsLegacy:      types.BoolUnknown(),
		Size:          types.Int64Unknown(),
		TargetSize:    types.Int64Unknown(),
		Scope:         types.StringUnknown(),
		Properties:    types.MapUnknown(types.StringType),
	}
}

func apiPool(id int, name string) *taskagent.TaskAgentPool {
	created := azuredevops.Time{Time: time.Date(2026, 7, 2, 12, 41, 8, 0, time.UTC)}
	scope := uuid.MustParse("c7331e41-8ebd-4afb-a765-7929e93c660f")
	ident := &webapi.IdentityRef{
		Id:          converter.String("49e26c2f-ec33-6e72-b494-dedb0aee09e1"),
		DisplayName: converter.String("Pool Owner"),
		UniqueName:  converter.String("owner@example.invalid"),
		Descriptor:  converter.String("msa.abc"),
	}
	return &taskagent.TaskAgentPool{
		Id:            &id,
		Name:          &name,
		PoolType:      converter.ToPtr(taskagent.TaskAgentPoolTypeValues.Automation),
		AutoProvision: converter.Bool(false),
		AutoUpdate:    converter.Bool(true),
		AutoSize:      converter.Bool(true),
		Options:       converter.ToPtr(taskagent.TaskAgentPoolOptionsValues.None),
		CreatedOn:     &created,
		CreatedBy:     ident,
		Owner:         ident,
		IsHosted:      converter.Bool(false),
		IsLegacy:      converter.Bool(false),
		Size:          converter.Int(0),
		Scope:         &scope,
	}
}

type poolHarness struct {
	r        *AgentPoolResource
	mock     *azdosdkmocks.MockTaskagentClient
	metadata *fakePoolMetadata
	schema   resource.SchemaResponse
}

func newPoolHarness(t *testing.T) poolHarness {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	md := newFakePoolMetadata()
	return poolHarness{
		r: &AgentPoolResource{client: &client.AggregatedClient{
			TaskAgentClient: mock, PoolMetadataClient: md,
		}},
		mock: mock, metadata: md, schema: poolSchema(t),
	}
}

// expectGet serves the pool the way the service does: the single-pool GET
// leaves autoSize null, only the pool list reports it. times 0 means any number.
func (h poolHarness) expectGet(pool *taskagent.TaskAgentPool, times int) {
	single := *pool
	single.AutoSize = nil
	list := []taskagent.TaskAgentPool{*pool}
	get := h.mock.EXPECT().GetAgentPool(gomock.Any(), gomock.Any()).Return(&single, nil)
	lst := h.mock.EXPECT().GetAgentPools(gomock.Any(), gomock.Any()).Return(&list, nil)
	if times == 0 {
		get.AnyTimes()
		lst.AnyTimes()
		return
	}
	get.Times(times)
	lst.Times(times)
}

func (h poolHarness) plan(t *testing.T, m agentPoolModel) tfsdk.Plan {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return tfsdk.Plan{Schema: h.schema.Schema, Raw: st.Raw}
}

func (h poolHarness) state(t *testing.T, m agentPoolModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

func (h poolHarness) create(t *testing.T, m agentPoolModel) (*resource.CreateResponse, agentPoolModel) {
	t.Helper()
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: h.plan(t, m)}, resp)
	var out agentPoolModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func TestUnitAgentPool_Create_SendsNewFields(t *testing.T) {
	h := newPoolHarness(t)
	m := baseModel("p1")
	m.PoolType = types.StringValue("Automation") // documented spelling
	m.AutoSize = types.BoolValue(false)
	m.Options = types.StringValue("singleUseAgents, preserveAgentOnJobFailure")
	m.AgentCloudID = types.Int64Value(7)
	m.Metadata = types.StringValue("notes")

	created := apiPool(11, "p1")
	created.AutoSize = converter.Bool(false)
	created.AgentCloudId = converter.Int(7)
	created.Options = converter.ToPtr(taskagent.TaskAgentPoolOptions("singleUseAgents, preserveAgentOnJobFailure"))
	created.Properties = map[string]interface{}{"$type": "x", "$count": 1.0, "k": map[string]interface{}{"$type": "System.String", "$value": "v"}}

	var sent *taskagent.TaskAgentPool
	h.mock.EXPECT().AddAgentPool(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.AddAgentPoolArgs) (*taskagent.TaskAgentPool, error) {
			sent = a.Pool
			return created, nil
		},
	)
	h.expectGet(created, 1)

	resp, got := h.create(t, m)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, taskagent.TaskAgentPoolType("automation"), *sent.PoolType, "pool type is sent in the API's case")
	assert.False(t, *sent.AutoSize)
	assert.Equal(t, 7, *sent.AgentCloudId)
	assert.Equal(t, taskagent.TaskAgentPoolOptions("singleUseAgents, preserveAgentOnJobFailure"), *sent.Options)
	assert.Equal(t, []string{"notes"}, h.metadata.sets)

	assert.Equal(t, "Automation", got.PoolType.ValueString(), "configured spelling is kept")
	assert.Equal(t, "11", got.ID.ValueString())
	assert.False(t, got.AutoSize.ValueBool())
	assert.Equal(t, int64(7), got.AgentCloudID.ValueInt64())
	assert.Equal(t, "notes", got.Metadata.ValueString())
	assert.Equal(t, "2026-07-02T12:41:08Z", got.CreatedOn.ValueString())
	assert.Equal(t, "c7331e41-8ebd-4afb-a765-7929e93c660f", got.Scope.ValueString())
	assert.True(t, got.IsHosted.ValueBool() == false && got.IsLegacy.ValueBool() == false)
	assert.Equal(t, int64(0), got.Size.ValueInt64())
	assert.True(t, got.TargetSize.IsNull())
	owner := got.Owner.Attributes()
	assert.Equal(t, "Pool Owner", owner["display_name"].(types.String).ValueString())
	assert.Equal(t, "owner@example.invalid", got.CreatedBy.Attributes()["unique_name"].(types.String).ValueString())
	assert.Equal(t, map[string]attr.Value{"k": types.StringValue("v")}, got.Properties.Elements())
}

func TestUnitAgentPool_Create_OmitsUnsetOptionalFields(t *testing.T) {
	h := newPoolHarness(t)
	created := apiPool(12, "p2")

	var sent *taskagent.TaskAgentPool
	h.mock.EXPECT().AddAgentPool(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.AddAgentPoolArgs) (*taskagent.TaskAgentPool, error) {
			sent = a.Pool
			return created, nil
		},
	)
	h.expectGet(created, 1)

	resp, got := h.create(t, baseModel("p2"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Nil(t, sent.AutoSize)
	assert.Nil(t, sent.Options)
	assert.Nil(t, sent.AgentCloudId)
	assert.Empty(t, h.metadata.sets, "no metadata PUT when none is configured")
	assert.True(t, got.Metadata.IsNull())
	assert.True(t, got.AgentCloudID.IsNull())
	assert.Equal(t, "none", got.Options.ValueString())
	assert.Empty(t, got.Properties.Elements())
	assert.False(t, got.Properties.IsNull())
}

func TestUnitAgentPool_Read(t *testing.T) {
	cases := map[string]struct {
		getErr      error
		wantRemoved bool
		wantError   bool
	}{
		"found":         {},
		"gone":          {getErr: azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}, wantRemoved: true},
		"other failure": {getErr: errors.New("boom"), wantError: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h := newPoolHarness(t)
			h.metadata.stored[5] = "from api"
			if tc.getErr != nil {
				h.mock.EXPECT().GetAgentPool(gomock.Any(), gomock.Any()).Return(nil, tc.getErr)
			} else {
				h.expectGet(apiPool(5, "x"), 1)
			}
			prior := baseModel("x")
			prior.ID = types.StringValue("5")
			resp := &resource.ReadResponse{State: h.state(t, prior)}
			h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)

			assert.Equal(t, tc.wantError, resp.Diagnostics.HasError())
			if tc.wantRemoved {
				assert.True(t, resp.State.Raw.IsNull(), "a 404 removes the resource from state")
			}
			if tc.getErr == nil {
				var got agentPoolModel
				require.False(t, resp.State.Get(context.Background(), &got).HasError())
				assert.Equal(t, "from api", got.Metadata.ValueString())
			}
		})
	}
}

func TestUnitAgentPool_Read_MetadataErrorIsReported(t *testing.T) {
	h := newPoolHarness(t)
	h.metadata.getErr = errors.New("metadata boom")
	h.expectGet(apiPool(5, "x"), 1)
	prior := baseModel("x")
	prior.ID = types.StringValue("5")
	resp := &resource.ReadResponse{State: h.state(t, prior)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "metadata boom")
}

func TestUnitAgentPool_Update_WritesMetadataOnlyWhenChanged(t *testing.T) {
	for name, tc := range map[string]struct {
		before, after types.String
		wantSets      []string
	}{
		"unchanged": {types.StringValue("a"), types.StringValue("a"), nil},
		"changed":   {types.StringValue("a"), types.StringValue("b"), []string{"b"}},
		"removed":   {types.StringValue("a"), types.StringNull(), []string{""}},
		"added":     {types.StringNull(), types.StringValue("n"), []string{"n"}},
	} {
		t.Run(name, func(t *testing.T) {
			h := newPoolHarness(t)
			h.metadata.stored[9] = tc.after.ValueString()
			pool := apiPool(9, "x")

			state := baseModel("x")
			state.ID = types.StringValue("9")
			state.Metadata = tc.before
			plan := baseModel("x")
			plan.ID = types.StringValue("9")
			plan.Metadata = tc.after
			plan.AutoSize = types.BoolValue(true)
			plan.Options = types.StringValue("none")

			var sent *taskagent.TaskAgentPool
			h.mock.EXPECT().UpdateAgentPool(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, a taskagent.UpdateAgentPoolArgs) (*taskagent.TaskAgentPool, error) {
					sent = a.Pool
					return pool, nil
				},
			)
			h.expectGet(pool, 0)

			resp := &resource.UpdateResponse{State: h.state(t, state)}
			h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, plan), State: h.state(t, state)}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, tc.wantSets, h.metadata.sets)
			assert.True(t, *sent.AutoSize)
			assert.Equal(t, taskagent.TaskAgentPoolOptions("none"), *sent.Options)
		})
	}
}

func TestUnitAgentPool_Read_PoolTypeCase(t *testing.T) {
	h := newPoolHarness(t)
	h.expectGet(apiPool(5, "x"), 2)

	m := agentPoolModel{ID: types.StringValue("5"), PoolType: types.StringValue("AUTOMATION")}
	require.False(t, h.r.readIntoModel(context.Background(), &m).HasError())
	assert.Equal(t, "AUTOMATION", m.PoolType.ValueString(), "case-only difference keeps the configured spelling")

	imported := agentPoolModel{ID: types.StringValue("5")}
	require.False(t, h.r.readIntoModel(context.Background(), &imported).HasError())
	assert.Equal(t, "automation", imported.PoolType.ValueString(), "import takes the API value")
}

func TestUnitAgentPool_RequiresReplaceFold(t *testing.T) {
	run := func(state, plan types.String) bool {
		resp := &planmodifier.StringResponse{}
		requiresReplaceFold().PlanModifyString(context.Background(),
			planmodifier.StringRequest{StateValue: state, PlanValue: plan}, resp)
		return resp.RequiresReplace
	}
	assert.False(t, run(types.StringValue("automation"), types.StringValue("Automation")))
	assert.False(t, run(types.StringNull(), types.StringValue("automation")))
	assert.True(t, run(types.StringValue("automation"), types.StringValue("deployment")))
}

func TestUnitAgentPool_Validators(t *testing.T) {
	s := poolSchema(t).Schema
	check := func(attrName, value string) bool {
		a := s.Attributes[attrName]
		sv, ok := a.(interface{ StringValidators() []validator.String })
		require.True(t, ok, attrName)
		bad := false
		for _, v := range sv.StringValidators() {
			resp := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
			bad = bad || resp.Diagnostics.HasError()
		}
		return !bad
	}
	for _, v := range []string{"my pool", "a"} {
		assert.True(t, check("name", v), v)
	}
	for _, v := range []string{"", "   ", "\t\n"} {
		assert.False(t, check("name", v), "%q", v)
	}
	for _, v := range []string{"automation", "deployment", "Automation", "DEPLOYMENT"} {
		assert.True(t, check("pool_type", v), v)
	}
	for _, v := range []string{"", "build", "automationn"} {
		assert.False(t, check("pool_type", v), "%q", v)
	}
	for _, v := range []string{"none", "singleUseAgents", "singleUseAgents, preserveAgentOnJobFailure"} {
		assert.True(t, check("options", v), v)
	}
	for _, v := range []string{"", "elasticPool", "preserveAgentOnJobFailure", "singleUseAgents,preserveAgentOnJobFailure"} {
		assert.False(t, check("options", v), "%q", v)
	}
}

func TestUnitAgentPool_FlattenProperties(t *testing.T) {
	got, diags := flattenAgentPoolProperties(map[string]interface{}{
		"$type": "System.Collections.Hashtable", "$count": 3.0,
		"typed":  map[string]interface{}{"$type": "System.Int32", "$value": 4.0},
		"plain":  "text",
		"flag":   true,
		"nested": map[string]interface{}{"a": "b"},
	})
	require.False(t, diags.HasError())
	assert.Equal(t, map[string]attr.Value{
		"typed":  types.StringValue("4"),
		"plain":  types.StringValue("text"),
		"flag":   types.StringValue("true"),
		"nested": types.StringValue(`{"a":"b"}`),
	}, got.Elements())

	empty, diags := flattenAgentPoolProperties(nil)
	require.False(t, diags.HasError())
	assert.False(t, empty.IsNull())
	assert.Empty(t, empty.Elements())

	_, diags = flattenAgentPoolProperties("not an object")
	assert.True(t, diags.HasError())
}

func TestUnitAgentPool_FlattenIdentity(t *testing.T) {
	got, diags := flattenAgentPoolIdentity(nil)
	require.False(t, diags.HasError())
	assert.True(t, got.IsNull())
}

func TestUnitAgentPool_Read_AutoSizeComesFromTheList(t *testing.T) {
	pool := apiPool(5, "x")
	pool.AutoSize = converter.Bool(false)
	single := *pool
	single.AutoSize = nil

	t.Run("list reports it", func(t *testing.T) {
		h := newPoolHarness(t)
		h.expectGet(pool, 1)
		m := agentPoolModel{ID: types.StringValue("5"), AutoSize: types.BoolUnknown()}
		require.False(t, h.r.readIntoModel(context.Background(), &m).HasError())
		assert.True(t, m.AutoSize.Equal(types.BoolValue(false)))
	})

	t.Run("list does not show the pool yet: keep the known value", func(t *testing.T) {
		h := newPoolHarness(t)
		h.mock.EXPECT().GetAgentPool(gomock.Any(), gomock.Any()).Return(&single, nil)
		h.mock.EXPECT().GetAgentPools(gomock.Any(), gomock.Any()).Return(&[]taskagent.TaskAgentPool{}, nil)
		m := agentPoolModel{ID: types.StringValue("5"), AutoSize: types.BoolValue(true)}
		require.False(t, h.r.readIntoModel(context.Background(), &m).HasError())
		assert.True(t, m.AutoSize.Equal(types.BoolValue(true)))
	})

	t.Run("list does not show the pool and nothing is known: null", func(t *testing.T) {
		h := newPoolHarness(t)
		h.mock.EXPECT().GetAgentPool(gomock.Any(), gomock.Any()).Return(&single, nil)
		h.mock.EXPECT().GetAgentPools(gomock.Any(), gomock.Any()).Return(&[]taskagent.TaskAgentPool{}, nil)
		m := agentPoolModel{ID: types.StringValue("5"), AutoSize: types.BoolUnknown()}
		require.False(t, h.r.readIntoModel(context.Background(), &m).HasError())
		assert.True(t, m.AutoSize.IsNull())
	})

	t.Run("list failure is reported", func(t *testing.T) {
		h := newPoolHarness(t)
		h.mock.EXPECT().GetAgentPool(gomock.Any(), gomock.Any()).Return(&single, nil)
		h.mock.EXPECT().GetAgentPools(gomock.Any(), gomock.Any()).Return(nil, errors.New("list boom"))
		m := agentPoolModel{ID: types.StringValue("5")}
		diags := h.r.readIntoModel(context.Background(), &m)
		require.True(t, diags.HasError())
		assert.Contains(t, diags.Errors()[0].Detail(), "list boom")
	})
}
