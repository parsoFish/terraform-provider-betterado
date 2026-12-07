//go:build all || graph

package graph

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	servicePrincipalTestOriginID = "99999999-0000-0000-0000-000000000001"
	servicePrincipalTestParentA  = "vssgp.parentA"
	servicePrincipalTestParentB  = "vssgp.parentB"
)

func servicePrincipalSchema(t *testing.T) rschema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewServicePrincipalResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

// nullServicePrincipalModel is a model with every attribute null.
func nullServicePrincipalModel() servicePrincipalResourceModel {
	return servicePrincipalResourceModel{
		ID: types.StringNull(), OriginID: types.StringNull(), ServicePrincipalID: types.StringNull(),
		MemberOf: types.SetNull(types.StringType), Descriptor: types.StringNull(), DisplayName: types.StringNull(),
		Origin: types.StringNull(), ApplicationID: types.StringNull(), SubjectKind: types.StringNull(),
		Domain: types.StringNull(), PrincipalName: types.StringNull(), MailAddress: types.StringNull(),
		DirectoryAlias: types.StringNull(), IsDeletedInOrigin: types.BoolNull(), MetaType: types.StringNull(),
		LegacyDescriptor: types.StringNull(),
	}
}

// unknownServicePrincipalComputed marks the server-computed attributes unknown, as a plan does.
func unknownServicePrincipalComputed(m servicePrincipalResourceModel) servicePrincipalResourceModel {
	m.ID, m.Descriptor, m.DisplayName, m.Origin = types.StringUnknown(), types.StringUnknown(), types.StringUnknown(), types.StringUnknown()
	m.ApplicationID, m.SubjectKind, m.Domain = types.StringUnknown(), types.StringUnknown(), types.StringUnknown()
	m.PrincipalName, m.MailAddress, m.DirectoryAlias = types.StringUnknown(), types.StringUnknown(), types.StringUnknown()
	m.MetaType, m.LegacyDescriptor = types.StringUnknown(), types.StringUnknown()
	m.IsDeletedInOrigin = types.BoolUnknown()
	return m
}

func servicePrincipalRaw(t *testing.T, m servicePrincipalResourceModel) tftypes.Value {
	t.Helper()
	s := servicePrincipalSchema(t)
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan.Raw
}

func newServicePrincipalResource(t *testing.T) (*ServicePrincipalResource, *azdosdkmocks.MockGraphClient) {
	t.Helper()
	fastInterval, fastTimeout := servicePrincipalConvergeInterval, servicePrincipalConvergeTimeout
	servicePrincipalConvergeInterval, servicePrincipalConvergeTimeout = time.Millisecond, 5*time.Second
	t.Cleanup(func() { servicePrincipalConvergeInterval, servicePrincipalConvergeTimeout = fastInterval, fastTimeout })
	mock := azdosdkmocks.NewMockGraphClient(gomock.NewController(t))
	return &ServicePrincipalResource{client: &client.AggregatedClient{GraphClient: mock, Ctx: context.Background()}}, mock
}

func servicePrincipalCreate(t *testing.T, r *ServicePrincipalResource, plan servicePrincipalResourceModel) (*resource.CreateResponse, servicePrincipalResourceModel) {
	t.Helper()
	s := servicePrincipalSchema(t)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: servicePrincipalRaw(t, plan)}}, resp)
	var got servicePrincipalResourceModel
	if !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

// expectServicePrincipalReads stubs the storage key and parent group reads.
func expectServicePrincipalReads(mock *azdosdkmocks.MockGraphClient, parents func() []string) {
	mock.EXPECT().GetStorageKey(gomock.Any(), graph.GetStorageKeyArgs{SubjectDescriptor: converter.String(servicePrincipalTestDescriptor)}).
		Return(&graph.GraphStorageKeyResult{Value: &testStorageKey}, nil).AnyTimes()
	mock.EXPECT().ListMemberships(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graph.ListMembershipsArgs) (*[]graph.GraphMembership, error) {
			out := []graph.GraphMembership{}
			if parents != nil {
				for _, p := range parents() {
					out = append(out, graph.GraphMembership{ContainerDescriptor: converter.String(p)})
				}
			}
			return &out, nil
		},
	).AnyTimes()
}

func servicePrincipalPlan() servicePrincipalResourceModel {
	m := unknownServicePrincipalComputed(nullServicePrincipalModel())
	m.OriginID = types.StringValue(servicePrincipalTestOriginID)
	m.ServicePrincipalID = types.StringUnknown()
	return m
}

// ── schema ────────────────────────────────────────────────────────────────────

func TestServicePrincipalResource_Schema(t *testing.T) {
	s := servicePrincipalSchema(t)

	assert.True(t, s.Attributes["origin_id"].IsRequired())
	for _, n := range []string{"member_of", "service_principal_id"} {
		assert.True(t, s.Attributes[n].IsOptional(), n)
	}
	assert.True(t, s.Attributes["service_principal_id"].IsComputed(), "the service chooses the storage key when none is configured")
	assert.False(t, s.Attributes["member_of"].IsComputed(), "member_of manages only the listed parents")
	for _, n := range []string{
		"id", "descriptor", "display_name", "origin", "application_id", "subject_kind", "domain",
		"principal_name", "mail_address", "directory_alias", "is_deleted_in_origin", "meta_type", "legacy_descriptor",
	} {
		a, ok := s.Attributes[n]
		require.True(t, ok, n)
		assert.True(t, a.IsComputed(), n)
		assert.False(t, a.IsOptional(), n)
	}
	_, hasMapping := s.Attributes["update_mapping"]
	assert.False(t, hasMapping, "the service has no operation to change the mapping of a service principal")
}

func TestServicePrincipalResource_OriginIDAndStorageKeyMustBeUUIDs(t *testing.T) {
	s := servicePrincipalSchema(t)
	for _, name := range []string{"origin_id", "service_principal_id"} {
		attr, ok := s.Attributes[name].(rschema.StringAttribute)
		require.True(t, ok, name)
		rejected := false
		for _, v := range attr.Validators {
			resp := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root(name), ConfigValue: types.StringValue("not-a-uuid")}, resp)
			rejected = rejected || resp.Diagnostics.HasError()
			ok := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root(name), ConfigValue: types.StringValue(servicePrincipalTestOriginID)}, ok)
			assert.False(t, ok.Diagnostics.HasError(), name)
		}
		assert.True(t, rejected, name)
	}
}

func TestServicePrincipalResource_ImportStateUsesDescriptor(t *testing.T) {
	var _ resource.ResourceWithImportState = NewServicePrincipalResource().(*ServicePrincipalResource)

	r := NewServicePrincipalResource().(*ServicePrincipalResource)
	s := servicePrincipalSchema(t)
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: servicePrincipalTestDescriptor}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var id types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, servicePrincipalTestDescriptor, id.ValueString())
}

// ── create ────────────────────────────────────────────────────────────────────

func TestServicePrincipalResource_Create_SendsOriginIDAndBuildsStateFromTheResponse(t *testing.T) {
	r, mock := newServicePrincipalResource(t)
	mock.EXPECT().CreateServicePrincipal(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graph.CreateServicePrincipalArgs) (*graph.GraphServicePrincipal, error) {
			require.NotNil(t, args.CreationContext)
			assert.Equal(t, servicePrincipalTestOriginID, *args.CreationContext.OriginId)
			assert.Nil(t, args.CreationContext.StorageKey, "no storage key is sent when none is configured")
			assert.Nil(t, args.GroupDescriptors)
			return fullAPIServicePrincipal(), nil
		},
	)
	expectServicePrincipalReads(mock, nil)

	resp, got := servicePrincipalCreate(t, r, servicePrincipalPlan())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, servicePrincipalTestDescriptor, got.ID.ValueString())
	assert.Equal(t, servicePrincipalTestDescriptor, got.Descriptor.ValueString())
	assert.Equal(t, servicePrincipalTestOriginID, got.OriginID.ValueString())
	assert.Equal(t, testStorageKey.String(), got.ServicePrincipalID.ValueString())
	assert.Equal(t, "my-app", got.DisplayName.ValueString())
	assert.Equal(t, "99999999-0000-0000-0000-000000000002", got.ApplicationID.ValueString())
	assert.Equal(t, "s2s.legacy", got.LegacyDescriptor.ValueString())
	assert.False(t, got.IsDeletedInOrigin.ValueBool())
	assert.True(t, got.MemberOf.IsNull(), "member_of stays unset when it is not configured")
}

func TestServicePrincipalResource_Create_SendsStorageKeyAndParentGroups(t *testing.T) {
	r, mock := newServicePrincipalResource(t)
	key := uuid.MustParse("55555555-5555-5555-5555-555555555555")
	mock.EXPECT().CreateServicePrincipal(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graph.CreateServicePrincipalArgs) (*graph.GraphServicePrincipal, error) {
			require.NotNil(t, args.CreationContext.StorageKey)
			assert.Equal(t, key, *args.CreationContext.StorageKey)
			require.NotNil(t, args.GroupDescriptors)
			assert.ElementsMatch(t, []string{servicePrincipalTestParentA, servicePrincipalTestParentB}, *args.GroupDescriptors)
			return fullAPIServicePrincipal(), nil
		},
	)
	mock.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).Return(&graph.GraphStorageKeyResult{Value: &key}, nil).AnyTimes()
	mock.EXPECT().ListMemberships(gomock.Any(), gomock.Any()).Return(&[]graph.GraphMembership{
		{ContainerDescriptor: converter.String(servicePrincipalTestParentA)},
		{ContainerDescriptor: converter.String(servicePrincipalTestParentB)},
		{ContainerDescriptor: converter.String("vssgp.addedByTheService")},
	}, nil).AnyTimes()

	plan := servicePrincipalPlan()
	plan.ServicePrincipalID = types.StringValue(key.String())
	plan.MemberOf = strSet(servicePrincipalTestParentA, servicePrincipalTestParentB)
	resp, got := servicePrincipalCreate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, key.String(), got.ServicePrincipalID.ValueString())
	assert.True(t, strSet(servicePrincipalTestParentA, servicePrincipalTestParentB).Equal(got.MemberOf),
		"member_of holds only the parents the configuration manages, not the one the service added")
}

func TestServicePrincipalResource_Create_StaleReadConverges(t *testing.T) {
	r, mock := newServicePrincipalResource(t)
	mock.EXPECT().CreateServicePrincipal(gomock.Any(), gomock.Any()).Return(fullAPIServicePrincipal(), nil)
	var reads atomic.Int32
	expectServicePrincipalReads(mock, func() []string {
		if reads.Add(1) <= 4 {
			return nil // the membership just written is not served yet
		}
		return []string{servicePrincipalTestParentA}
	})

	plan := servicePrincipalPlan()
	plan.MemberOf = strSet(servicePrincipalTestParentA)
	resp, got := servicePrincipalCreate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.True(t, strSet(servicePrincipalTestParentA).Equal(got.MemberOf), "the apply waited for the written membership")
	assert.GreaterOrEqual(t, int(reads.Load()), 4+servicePrincipalConvergeStable)
}

func TestServicePrincipalResource_Create_NeverConvergingFailsClearlyAndKeepsTheServicePrincipal(t *testing.T) {
	r, mock := newServicePrincipalResource(t)
	servicePrincipalConvergeTimeout = 50 * time.Millisecond
	mock.EXPECT().CreateServicePrincipal(gomock.Any(), gomock.Any()).Return(fullAPIServicePrincipal(), nil)
	expectServicePrincipalReads(mock, nil)

	plan := servicePrincipalPlan()
	plan.MemberOf = strSet(servicePrincipalTestParentA)
	resp, got := servicePrincipalCreate(t, r, plan)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "member_of")
	assert.Equal(t, servicePrincipalTestDescriptor, got.ID.ValueString(), "the created service principal stays in state")
}

func TestServicePrincipalResource_Create_Errors(t *testing.T) {
	t.Run("api error is reported with the origin id", func(t *testing.T) {
		r, mock := newServicePrincipalResource(t)
		mock.EXPECT().CreateServicePrincipal(gomock.Any(), gomock.Any()).Return(nil, errors.New("only supported for Entra backed organizations"))
		resp, got := servicePrincipalCreate(t, r, servicePrincipalPlan())
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "only supported for Entra backed organizations")
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), servicePrincipalTestOriginID)
		assert.True(t, got.ID.IsNull(), "nothing was created, so nothing is in state")
	})
	t.Run("response without a descriptor", func(t *testing.T) {
		r, mock := newServicePrincipalResource(t)
		mock.EXPECT().CreateServicePrincipal(gomock.Any(), gomock.Any()).Return(&graph.GraphServicePrincipal{}, nil)
		resp, _ := servicePrincipalCreate(t, r, servicePrincipalPlan())
		require.True(t, resp.Diagnostics.HasError())
	})
	t.Run("an unreadable storage key keeps the created service principal in state", func(t *testing.T) {
		r, mock := newServicePrincipalResource(t)
		mock.EXPECT().CreateServicePrincipal(gomock.Any(), gomock.Any()).Return(fullAPIServicePrincipal(), nil)
		mock.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).Return(nil, errors.New("key read failed")).AnyTimes()
		resp, got := servicePrincipalCreate(t, r, servicePrincipalPlan())
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "key read failed")
		assert.Equal(t, servicePrincipalTestDescriptor, got.ID.ValueString(), "the created service principal is not orphaned")
		assert.True(t, got.ServicePrincipalID.IsNull())
	})
}

func TestServicePrincipalResource_Create_KeepsTheConfiguredGUIDSpelling(t *testing.T) {
	r, mock := newServicePrincipalResource(t)
	sp := fullAPIServicePrincipal()
	key := uuid.MustParse("55555555-5555-5555-5555-55555555555a")
	mock.EXPECT().CreateServicePrincipal(gomock.Any(), gomock.Any()).Return(sp, nil)
	mock.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).Return(&graph.GraphStorageKeyResult{Value: &key}, nil).AnyTimes()

	plan := servicePrincipalPlan()
	upper := "99999999-AAAA-0000-0000-000000000001"
	plan.OriginID = types.StringValue(upper)
	sp.OriginId = converter.String("99999999-aaaa-0000-0000-000000000001")
	plan.ServicePrincipalID = types.StringValue("55555555-5555-5555-5555-55555555555A")
	resp, got := servicePrincipalCreate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, upper, got.OriginID.ValueString(), "Required origin_id must read back as configured")
	assert.Equal(t, "55555555-5555-5555-5555-55555555555A", got.ServicePrincipalID.ValueString())
}

// ── read ──────────────────────────────────────────────────────────────────────

func servicePrincipalRead(t *testing.T, r *ServicePrincipalResource, prior servicePrincipalResourceModel) (*resource.ReadResponse, servicePrincipalResourceModel) {
	t.Helper()
	s := servicePrincipalSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &prior).HasError())
	resp := &resource.ReadResponse{State: st}
	r.Read(context.Background(), resource.ReadRequest{State: st}, resp)
	var got servicePrincipalResourceModel
	if !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func servicePrincipalPrior() servicePrincipalResourceModel {
	m := nullServicePrincipalModel()
	m.ID = types.StringValue(servicePrincipalTestDescriptor)
	return m
}

func TestServicePrincipalResource_Read_PopulatesEveryAttribute(t *testing.T) {
	r, mock := newServicePrincipalResource(t)
	mock.EXPECT().GetServicePrincipal(gomock.Any(), graph.GetServicePrincipalArgs{ServicePrincipalDescriptor: converter.String(servicePrincipalTestDescriptor)}).
		Return(fullAPIServicePrincipal(), nil)
	expectServicePrincipalReads(mock, nil)

	resp, got := servicePrincipalRead(t, r, servicePrincipalPrior())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, servicePrincipalTestOriginID, got.OriginID.ValueString(), "an imported service principal reports its origin id")
	assert.Equal(t, testStorageKey.String(), got.ServicePrincipalID.ValueString())
	assert.Equal(t, "servicePrincipal", got.SubjectKind.ValueString())
	assert.Equal(t, "myapp", got.DirectoryAlias.ValueString())
	assert.Equal(t, "member", got.MetaType.ValueString())
	assert.True(t, got.MemberOf.IsNull(), "an unmanaged member_of stays null whatever groups the service principal is in")
}

func TestServicePrincipalResource_Read_DropsManagedParentRemovedOutsideTerraform(t *testing.T) {
	r, mock := newServicePrincipalResource(t)
	mock.EXPECT().GetServicePrincipal(gomock.Any(), gomock.Any()).Return(fullAPIServicePrincipal(), nil)
	expectServicePrincipalReads(mock, func() []string { return []string{servicePrincipalTestParentA} })

	prior := servicePrincipalPrior()
	prior.MemberOf = strSet(servicePrincipalTestParentA, servicePrincipalTestParentB)
	resp, got := servicePrincipalRead(t, r, prior)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, strSet(servicePrincipalTestParentA).Equal(got.MemberOf))
}

func TestServicePrincipalResource_Read_NotFoundRemovesResource(t *testing.T) {
	r, mock := newServicePrincipalResource(t)
	mock.EXPECT().GetServicePrincipal(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())

	resp, _ := servicePrincipalRead(t, r, servicePrincipalPrior())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a 404 means the service principal is gone")
}

func TestServicePrincipalResource_Read_OtherErrorsAreReturnedNotTreatedAsGone(t *testing.T) {
	for name, err := range map[string]error{
		"403": azuredevops.WrappedError{StatusCode: converter.Int(403), Message: converter.String("forbidden")},
		"400": azuredevops.WrappedError{StatusCode: converter.Int(400), Message: converter.String("only supported for Entra backed organizations")},
		"500": errors.New("boom"),
	} {
		t.Run(name, func(t *testing.T) {
			r, mock := newServicePrincipalResource(t)
			mock.EXPECT().GetServicePrincipal(gomock.Any(), gomock.Any()).Return(nil, err)
			resp, _ := servicePrincipalRead(t, r, servicePrincipalPrior())
			require.True(t, resp.Diagnostics.HasError())
			assert.False(t, resp.State.Raw.IsNull(), "the resource stays in state")
		})
	}
}

// ── update ────────────────────────────────────────────────────────────────────

func TestServicePrincipalResource_Update_AddsAndRemovesOnlyTheDifference(t *testing.T) {
	r, mock := newServicePrincipalResource(t)
	mock.EXPECT().GetServicePrincipal(gomock.Any(), gomock.Any()).Return(fullAPIServicePrincipal(), nil)
	// Only parent B is added and only parent A is removed.
	mock.EXPECT().AddMembership(gomock.Any(), graph.AddMembershipArgs{
		SubjectDescriptor: converter.String(servicePrincipalTestDescriptor), ContainerDescriptor: converter.String(servicePrincipalTestParentB),
	}).Return(&graph.GraphMembership{}, nil)
	mock.EXPECT().RemoveMembership(gomock.Any(), graph.RemoveMembershipArgs{
		SubjectDescriptor: converter.String(servicePrincipalTestDescriptor), ContainerDescriptor: converter.String(servicePrincipalTestParentA),
	}).Return(nil)
	expectServicePrincipalReads(mock, func() []string { return []string{servicePrincipalTestParentB} })

	s := servicePrincipalSchema(t)
	state := servicePrincipalPrior()
	state.OriginID = types.StringValue(servicePrincipalTestOriginID)
	state.MemberOf = strSet(servicePrincipalTestParentA)
	plan := unknownServicePrincipalComputed(state)
	plan.ID = state.ID
	plan.ServicePrincipalID = types.StringValue(testStorageKey.String())
	plan.MemberOf = strSet(servicePrincipalTestParentB)

	st := tfsdk.State{Schema: s, Raw: servicePrincipalRaw(t, state)}
	resp := &resource.UpdateResponse{State: st}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: servicePrincipalRaw(t, plan)},
		State: st,
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got servicePrincipalResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, strSet(servicePrincipalTestParentB).Equal(got.MemberOf))
	assert.Equal(t, "my-app", got.DisplayName.ValueString(), "computed attributes are known after the update")
}

func TestServicePrincipalResource_Update_ReportsAMembershipFailure(t *testing.T) {
	r, mock := newServicePrincipalResource(t)
	mock.EXPECT().AddMembership(gomock.Any(), gomock.Any()).Return(nil, errors.New("add refused"))

	s := servicePrincipalSchema(t)
	state := servicePrincipalPrior()
	state.MemberOf = types.SetNull(types.StringType)
	plan := unknownServicePrincipalComputed(state)
	plan.ID = state.ID
	plan.MemberOf = strSet(servicePrincipalTestParentA)
	st := tfsdk.State{Schema: s, Raw: servicePrincipalRaw(t, state)}
	resp := &resource.UpdateResponse{State: st}
	r.Update(context.Background(), resource.UpdateRequest{Plan: tfsdk.Plan{Schema: s, Raw: servicePrincipalRaw(t, plan)}, State: st}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "add refused")
}

// ── delete ────────────────────────────────────────────────────────────────────

func servicePrincipalDelete(t *testing.T, r *ServicePrincipalResource) *resource.DeleteResponse {
	t.Helper()
	s := servicePrincipalSchema(t)
	st := tfsdk.State{Schema: s, Raw: servicePrincipalRaw(t, servicePrincipalPrior())}
	resp := &resource.DeleteResponse{State: st}
	r.Delete(context.Background(), resource.DeleteRequest{State: st}, resp)
	return resp
}

func TestServicePrincipalResource_Delete(t *testing.T) {
	t.Run("disables the service principal", func(t *testing.T) {
		r, mock := newServicePrincipalResource(t)
		mock.EXPECT().DeleteServicePrincipal(gomock.Any(), graph.DeleteServicePrincipalArgs{ServicePrincipalDescriptor: converter.String(servicePrincipalTestDescriptor)}).Return(nil)
		assert.False(t, servicePrincipalDelete(t, r).Diagnostics.HasError())
	})
	t.Run("already gone is success", func(t *testing.T) {
		r, mock := newServicePrincipalResource(t)
		mock.EXPECT().DeleteServicePrincipal(gomock.Any(), gomock.Any()).Return(notFoundErr())
		assert.False(t, servicePrincipalDelete(t, r).Diagnostics.HasError())
	})
	t.Run("any other error is reported", func(t *testing.T) {
		r, mock := newServicePrincipalResource(t)
		mock.EXPECT().DeleteServicePrincipal(gomock.Any(), gomock.Any()).Return(errors.New("denied"))
		resp := servicePrincipalDelete(t, r)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
	})
}

func TestServicePrincipalResource_Configure(t *testing.T) {
	r := &ServicePrincipalResource{}
	resp := &resource.ConfigureResponse{}
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: "wrong"}, resp)
	assert.True(t, resp.Diagnostics.HasError())

	agg := &client.AggregatedClient{}
	ok := &resource.ConfigureResponse{}
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: agg}, ok)
	assert.False(t, ok.Diagnostics.HasError())
	assert.Same(t, agg, r.client)
}
