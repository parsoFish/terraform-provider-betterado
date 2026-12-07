//go:build all || identity

package identity

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rsschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	identityServiceTestID         = "6f1c7a52-3d8e-4b5a-9c11-0a2b3c4d5e6f"
	identityServiceTestDescriptor = "Microsoft.TeamFoundation.ServiceIdentity;fabrikam-build"
	identityServiceTestSubject    = "svc.RmFicmlrYW0tYnVpbGQ"
)

func identityServiceSchema(t *testing.T) rsschema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewIdentityServiceResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func identityServiceModel(role types.String) identityServiceResourceModel {
	return identityServiceResourceModel{
		ID:                types.StringUnknown(),
		DisplayName:       types.StringValue("Contoso Web Build"),
		Identifier:        types.StringValue("fabrikam-build"),
		IdentityType:      types.StringValue("serviceIdentity"),
		Role:              role,
		Descriptor:        types.StringUnknown(),
		SubjectDescriptor: types.StringUnknown(),
	}
}

func identityServiceStateOf(t *testing.T, m identityServiceResourceModel) tfsdk.State {
	t.Helper()
	s := identityServiceSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func identityServicePlanOf(t *testing.T, m identityServiceResourceModel) tfsdk.Plan {
	t.Helper()
	return tfsdk.Plan{Schema: identityServiceSchema(t), Raw: identityServiceStateOf(t, m).Raw}
}

func identityServiceEmptyState(t *testing.T) tfsdk.State {
	t.Helper()
	s := identityServiceSchema(t)
	return tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
}

func identityServiceNewResource(mock *azdosdkmocks.MockIdentityClient) *identityServiceResource {
	return &identityServiceResource{client: &client.AggregatedClient{IdentityClient: mock, Ctx: context.Background()}}
}

func identityServiceRecord() *identity.Identity {
	id := uuid.MustParse(identityServiceTestID)
	return &identity.Identity{
		Id:                &id,
		Descriptor:        converter.String(identityServiceTestDescriptor),
		SubjectDescriptor: converter.String(identityServiceTestSubject),
	}
}

func identityServiceStatusError(code int) error {
	return azuredevops.WrappedError{StatusCode: &code}
}

func identityServiceStoredModel() identityServiceResourceModel {
	m := identityServiceModel(types.StringValue(""))
	m.ID = types.StringValue(identityServiceTestID)
	m.Descriptor = types.StringValue(identityServiceTestDescriptor)
	m.SubjectDescriptor = types.StringValue(identityServiceTestSubject)
	return m
}

func TestIdentityServiceResource_Schema(t *testing.T) {
	s := identityServiceSchema(t)
	for _, n := range []string{"display_name", "identifier", "identity_type"} {
		assert.True(t, s.Attributes[n].IsRequired(), n)
	}
	assert.True(t, s.Attributes["role"].IsOptional())
	assert.True(t, s.Attributes["role"].IsComputed())
	for _, n := range []string{"id", "descriptor", "subject_descriptor"} {
		assert.True(t, s.Attributes[n].IsComputed(), n)
		assert.False(t, s.Attributes[n].IsOptional(), n)
	}
}

func TestIdentityServiceResource_IdentityTypeValidator(t *testing.T) {
	s := identityServiceSchema(t)
	attr, ok := s.Attributes["identity_type"].(rsschema.StringAttribute)
	require.True(t, ok)
	for value, valid := range map[string]bool{
		"none": true, "serviceIdentity": true, "aggregateIdentity": true, "importedIdentity": true,
		"ServiceIdentity": false, "user": false, "": false,
	} {
		resp := &validator.StringResponse{}
		for _, v := range attr.Validators {
			v.ValidateString(context.Background(), validator.StringRequest{
				Path: path.Root("identity_type"), ConfigValue: types.StringValue(value),
			}, resp)
		}
		assert.Equal(t, !valid, resp.Diagnostics.HasError(), "identity_type %q", value)
	}
}

func TestIdentityServiceResource_CreateSendsEveryField(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	// No ReadIdentity is expected: state comes from the write's own response, and gomock
	// fails the test on a read the service might still answer with a stale 404.
	mock.EXPECT().CreateIdentity(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args identity.CreateIdentityArgs) (*identity.Identity, error) {
			require.NotNil(t, args.FrameworkIdentityInfo)
			info := args.FrameworkIdentityInfo
			assert.Equal(t, "Contoso Web Build", *info.DisplayName)
			assert.Equal(t, "fabrikam-build", *info.Identifier)
			assert.Equal(t, identity.FrameworkIdentityTypeValues.ServiceIdentity, *info.IdentityType)
			require.NotNil(t, info.Role)
			assert.Equal(t, "Contributor", *info.Role)
			return identityServiceRecord(), nil
		},
	)

	resp := &resource.CreateResponse{State: identityServiceEmptyState(t)}
	identityServiceNewResource(mock).Create(context.Background(),
		resource.CreateRequest{Plan: identityServicePlanOf(t, identityServiceModel(types.StringValue("Contributor")))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got identityServiceResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, identityServiceTestID, got.ID.ValueString())
	assert.Equal(t, identityServiceTestDescriptor, got.Descriptor.ValueString())
	assert.Equal(t, identityServiceTestSubject, got.SubjectDescriptor.ValueString())
	assert.Equal(t, "Contributor", got.Role.ValueString())
	assert.Equal(t, "Contoso Web Build", got.DisplayName.ValueString())
}

func TestIdentityServiceResource_CreateOmitsUnsetRole(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().CreateIdentity(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args identity.CreateIdentityArgs) (*identity.Identity, error) {
			assert.Nil(t, args.FrameworkIdentityInfo.Role)
			return identityServiceRecord(), nil
		},
	)

	resp := &resource.CreateResponse{State: identityServiceEmptyState(t)}
	identityServiceNewResource(mock).Create(context.Background(),
		resource.CreateRequest{Plan: identityServicePlanOf(t, identityServiceModel(types.StringUnknown()))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got identityServiceResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.Role.IsUnknown())
	assert.Equal(t, "", got.Role.ValueString())
}

func TestIdentityServiceResource_CreateErrors(t *testing.T) {
	cases := map[string]struct {
		rec *identity.Identity
		err error
	}{
		"service error":     {err: errors.New("TF400813: access denied")},
		"nil record":        {},
		"record without id": {rec: &identity.Identity{}},
		"nil uuid":          {rec: &identity.Identity{Id: func() *uuid.UUID { u := uuid.Nil; return &u }()}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mock := azdosdkmocks.NewMockIdentityClient(ctrl)
			mock.EXPECT().CreateIdentity(gomock.Any(), gomock.Any()).Return(tc.rec, tc.err)

			resp := &resource.CreateResponse{State: identityServiceEmptyState(t)}
			identityServiceNewResource(mock).Create(context.Background(),
				resource.CreateRequest{Plan: identityServicePlanOf(t, identityServiceModel(types.StringNull()))}, resp)
			assert.True(t, resp.Diagnostics.HasError())
			assert.True(t, resp.State.Raw.IsNull(), "no state is written for a failed create")
		})
	}
}

func TestIdentityServiceResource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	rec := identityServiceRecord()
	rec.Descriptor = converter.String("Microsoft.TeamFoundation.ServiceIdentity;renamed")
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args identity.ReadIdentityArgs) (*identity.Identity, error) {
			assert.Equal(t, identityServiceTestID, *args.IdentityId)
			return rec, nil
		},
	)

	resp := &resource.ReadResponse{State: identityServiceStateOf(t, identityServiceStoredModel())}
	identityServiceNewResource(mock).Read(context.Background(),
		resource.ReadRequest{State: identityServiceStateOf(t, identityServiceStoredModel())}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got identityServiceResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "Microsoft.TeamFoundation.ServiceIdentity;renamed", got.Descriptor.ValueString())
	assert.Equal(t, "Contoso Web Build", got.DisplayName.ValueString(), "creation arguments stay as configured")
}

func TestIdentityServiceResource_ReadGone(t *testing.T) {
	cases := map[string]struct {
		rec *identity.Identity
		err error
	}{
		"404":          {err: identityServiceStatusError(http.StatusNotFound)},
		"empty record": {rec: &identity.Identity{}},
		"nil record":   {},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mock := azdosdkmocks.NewMockIdentityClient(ctrl)
			mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(tc.rec, tc.err)

			resp := &resource.ReadResponse{State: identityServiceStateOf(t, identityServiceStoredModel())}
			identityServiceNewResource(mock).Read(context.Background(),
				resource.ReadRequest{State: identityServiceStateOf(t, identityServiceStoredModel())}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.True(t, resp.State.Raw.IsNull(), "the resource is removed from state")
		})
	}
}

func TestIdentityServiceResource_ReadErrorIsNotGone(t *testing.T) {
	for _, code := range []int{http.StatusForbidden, http.StatusInternalServerError} {
		ctrl := gomock.NewController(t)
		mock := azdosdkmocks.NewMockIdentityClient(ctrl)
		mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(nil, identityServiceStatusError(code))

		resp := &resource.ReadResponse{State: identityServiceStateOf(t, identityServiceStoredModel())}
		identityServiceNewResource(mock).Read(context.Background(),
			resource.ReadRequest{State: identityServiceStateOf(t, identityServiceStoredModel())}, resp)
		assert.True(t, resp.Diagnostics.HasError(), "status %d", code)
		assert.False(t, resp.State.Raw.IsNull(), "status %d must not drop the resource", code)
	}
}

func TestIdentityServiceResource_DeleteDropsStateWithWarning(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl) // any call to it fails the test: there is no delete route

	resp := &resource.DeleteResponse{State: identityServiceStateOf(t, identityServiceStoredModel())}
	identityServiceNewResource(mock).Delete(context.Background(),
		resource.DeleteRequest{State: identityServiceStateOf(t, identityServiceStoredModel())}, resp)
	assert.False(t, resp.Diagnostics.HasError())
	require.Equal(t, 1, resp.Diagnostics.WarningsCount())
	assert.Contains(t, resp.Diagnostics.Warnings()[0].Detail(), identityServiceTestID)
}

func TestIdentityServiceResource_ImportState(t *testing.T) {
	r := identityServiceNewResource(nil)

	resp := &resource.ImportStateResponse{State: identityServiceEmptyState(t)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: identityServiceTestID}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var id types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, identityServiceTestID, id.ValueString())

	bad := &resource.ImportStateResponse{State: identityServiceEmptyState(t)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "not-a-uuid"}, bad)
	assert.True(t, bad.Diagnostics.HasError())
}

// An imported identity has no creation arguments in state: the first apply records the
// configured values without calling the service.
func TestIdentityServiceResource_UpdateAdoptsImportedIdentity(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)

	prior := identityServiceResourceModel{
		ID: types.StringValue(identityServiceTestID), DisplayName: types.StringNull(), Identifier: types.StringNull(),
		IdentityType: types.StringNull(), Role: types.StringNull(),
		Descriptor: types.StringValue(identityServiceTestDescriptor), SubjectDescriptor: types.StringValue(identityServiceTestSubject),
	}
	plan := identityServiceModel(types.StringUnknown())
	plan.ID = prior.ID
	plan.Descriptor = prior.Descriptor
	plan.SubjectDescriptor = prior.SubjectDescriptor

	resp := &resource.UpdateResponse{State: identityServiceStateOf(t, prior)}
	identityServiceNewResource(mock).Update(context.Background(),
		resource.UpdateRequest{Plan: identityServicePlanOf(t, plan), State: identityServiceStateOf(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got identityServiceResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "Contoso Web Build", got.DisplayName.ValueString())
	assert.Equal(t, "serviceIdentity", got.IdentityType.ValueString())
	assert.Equal(t, identityServiceTestID, got.ID.ValueString())
	assert.Equal(t, "", got.Role.ValueString())
}

func TestIdentityServiceResource_ClientNotConfigured(t *testing.T) {
	r := &identityServiceResource{}
	resp := &resource.CreateResponse{State: identityServiceEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: identityServicePlanOf(t, identityServiceModel(types.StringNull()))}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestIdentityServiceResource_ReplaceUnlessAdopted(t *testing.T) {
	cases := map[string]struct {
		state, plan types.String
		replace     bool
	}{
		"changed after create":         {types.StringValue("a"), types.StringValue("b"), true},
		"unchanged":                    {types.StringValue("a"), types.StringValue("a"), false},
		"imported, first value":        {types.StringNull(), types.StringValue("a"), false},
		"set at create, later removed": {types.StringValue("a"), types.StringNull(), true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resp := &planmodifier.StringResponse{PlanValue: tc.plan}
			// The framework only consults the modifier for an existing resource: both raw values are non-null.
			existing := identityServiceStateOf(t, identityServiceStoredModel())
			identityServiceReplaceUnlessAdopted().PlanModifyString(context.Background(),
				planmodifier.StringRequest{
					State: existing, Plan: tfsdk.Plan{Schema: existing.Schema, Raw: existing.Raw},
					StateValue: tc.state, PlanValue: tc.plan, ConfigValue: tc.plan,
				}, resp)
			assert.Equal(t, tc.replace, resp.RequiresReplace)
		})
	}
}
