//go:build all || identity

package identity

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rsschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	identity09ClaimsSource = `Microsoft.IdentityModel.Claims.ClaimsIdentity;00000000-0000-0000-0000-000000000001\alex@fabrikam.example`
	identity09ClaimsBound  = "aad.ZmFicmlrYW0tYWxleA"
)

var identity09ClaimsIdentityID = uuid.MustParse("3a4b5c6d-7e8f-4091-a2b3-c4d5e6f70812")

func identity09ClaimsSchema(t *testing.T) rsschema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewIdentityClaimsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func identity09ClaimsRaw(t *testing.T, model identityClaimsModel) tftypes.Value {
	t.Helper()
	s := identity09ClaimsSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &model).HasError())
	return st.Raw
}

func identity09ClaimsPlan() identityClaimsModel {
	return identityClaimsModel{
		ID:                types.StringUnknown(),
		SourceDescriptor:  types.StringValue(identity09ClaimsSource),
		ProviderName:      types.StringValue("Alex Example"),
		Account:           types.StringValue("alex@fabrikam.example"),
		Mail:              types.StringNull(),
		Descriptor:        types.StringUnknown(),
		SubjectDescriptor: types.StringUnknown(),
		DisplayName:       types.StringUnknown(),
		IsActive:          types.BoolUnknown(),
	}
}

func identity09ClaimsBoundIdentity() *identity.Identity {
	return &identity.Identity{
		Id:                  &identity09ClaimsIdentityID,
		Descriptor:          identity09Ptr(identity09ClaimsBound),
		SubjectDescriptor:   identity09Ptr("aad.subject"),
		ProviderDisplayName: identity09Ptr("Alex Example"),
		IsActive:            identity09Ptr(false),
	}
}

func identity09ClaimsResource(mock *azdosdkmocks.MockIdentityClient) *identityClaimsResource {
	return &identityClaimsResource{client: identity09Client(mock)}
}

func TestIdentityClaims_CreateBindsAndBuildsStateFromTheWriteResponse(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	// ReadIdentity is deliberately not expected: the service is eventually
	// consistent after a write, so Create must trust the PUT's own response.
	// gomock fails the test on an unexpected ReadIdentity call.
	mock.EXPECT().CreateOrBindWithClaims(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args identity.CreateOrBindWithClaimsArgs) (*identity.Identity, error) {
			require.NotNil(t, args.SourceIdentity)
			assert.Equal(t, identity09ClaimsSource, *args.SourceIdentity.Descriptor)
			assert.Equal(t, "Alex Example", *args.SourceIdentity.ProviderDisplayName)
			props, ok := args.SourceIdentity.Properties.(map[string]interface{})
			require.True(t, ok)
			assert.Equal(t, map[string]interface{}{"$type": "System.String", "$value": "alex@fabrikam.example"}, props["Account"])
			assert.NotContains(t, props, "Mail", "an unset mail is not sent")
			return identity09ClaimsBoundIdentity(), nil
		},
	)

	r := identity09ClaimsResource(mock)
	s := identity09ClaimsSchema(t)
	req := resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: identity09ClaimsRaw(t, identity09ClaimsPlan())}}
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), req, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got identityClaimsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, identity09ClaimsIdentityID.String(), got.ID.ValueString())
	assert.Equal(t, identity09ClaimsBound, got.Descriptor.ValueString())
	assert.Equal(t, "aad.subject", got.SubjectDescriptor.ValueString())
	assert.Equal(t, "Alex Example", got.DisplayName.ValueString())
	assert.False(t, got.IsActive.IsUnknown())
	assert.Equal(t, identity09ClaimsSource, got.SourceDescriptor.ValueString(), "the configured source descriptor is kept")
	assert.Equal(t, "Alex Example", got.ProviderName.ValueString())
	assert.True(t, got.Mail.IsNull())
}

func TestIdentityClaims_CreateErrors(t *testing.T) {
	t.Run("service error", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mock := azdosdkmocks.NewMockIdentityClient(ctrl)
		mock.EXPECT().CreateOrBindWithClaims(gomock.Any(), gomock.Any()).Return(nil, errors.New("bind refused"))
		r := identity09ClaimsResource(mock)
		s := identity09ClaimsSchema(t)
		resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
		r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: identity09ClaimsRaw(t, identity09ClaimsPlan())}}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "bind refused")
		assert.True(t, resp.State.Raw.IsNull(), "no state is stored for a failed create")
	})
	t.Run("response without an id", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mock := azdosdkmocks.NewMockIdentityClient(ctrl)
		mock.EXPECT().CreateOrBindWithClaims(gomock.Any(), gomock.Any()).Return(&identity.Identity{}, nil)
		r := identity09ClaimsResource(mock)
		s := identity09ClaimsSchema(t)
		resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
		r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: identity09ClaimsRaw(t, identity09ClaimsPlan())}}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
}

func identity09ClaimsState() identityClaimsModel {
	return identityClaimsModel{
		ID:                types.StringValue(identity09ClaimsIdentityID.String()),
		SourceDescriptor:  types.StringValue(identity09ClaimsSource),
		ProviderName:      types.StringValue("Alex Example"),
		Account:           types.StringNull(),
		Mail:              types.StringNull(),
		Descriptor:        types.StringValue(identity09ClaimsBound),
		SubjectDescriptor: types.StringValue("aad.subject"),
		DisplayName:       types.StringValue("Alex Example"),
		IsActive:          types.BoolValue(false),
	}
}

func identity09ClaimsRead(t *testing.T, mock *azdosdkmocks.MockIdentityClient, state identityClaimsModel) *resource.ReadResponse {
	t.Helper()
	s := identity09ClaimsSchema(t)
	raw := identity09ClaimsRaw(t, state)
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: raw}}
	identity09ClaimsResource(mock).Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: raw}}, resp)
	return resp
}

func TestIdentityClaims_ReadRefreshesComputedAttributes(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	changed := identity09ClaimsBoundIdentity()
	changed.CustomDisplayName = identity09Ptr("Alex (custom)")
	changed.IsActive = identity09Ptr(true)
	mock.EXPECT().ReadIdentity(gomock.Any(), identity.ReadIdentityArgs{IdentityId: identity09Ptr(identity09ClaimsIdentityID.String())}).Return(changed, nil)

	resp := identity09ClaimsRead(t, mock, identity09ClaimsState())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got identityClaimsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "Alex (custom)", got.DisplayName.ValueString())
	assert.True(t, got.IsActive.ValueBool())
	assert.Equal(t, identity09ClaimsSource, got.SourceDescriptor.ValueString(), "a configured input is not overwritten by a read")
}

func TestIdentityClaims_ReadOfADeletedIdentityRemovesState(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(nil, identity09WrappedError(404, "identity not found"))
	resp := identity09ClaimsRead(t, mock, identity09ClaimsState())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a 404 means deleted outside Terraform")
}

func TestIdentityClaims_ReadOtherErrorsAreNotTreatedAsGone(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(nil, identity09WrappedError(500, "server error"))
	resp := identity09ClaimsRead(t, mock, identity09ClaimsState())
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull())
}

func TestIdentityClaims_ImportTakesTheCurrentDescriptorAsSource(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identity09ClaimsBoundIdentity(), nil)

	r := identity09ClaimsResource(mock)
	s := identity09ClaimsSchema(t)
	importResp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: identity09ClaimsIdentityID.String()}, importResp)
	require.False(t, importResp.Diagnostics.HasError(), "%v", importResp.Diagnostics)

	readResp := &resource.ReadResponse{State: importResp.State}
	r.Read(context.Background(), resource.ReadRequest{State: importResp.State}, readResp)
	require.False(t, readResp.Diagnostics.HasError(), "%v", readResp.Diagnostics)
	var got identityClaimsModel
	require.False(t, readResp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, identity09ClaimsBound, got.SourceDescriptor.ValueString())
	assert.Equal(t, identity09ClaimsBound, got.Descriptor.ValueString())
}

func TestIdentityClaims_ImportRejectsANonGUID(t *testing.T) {
	r := identity09ClaimsResource(azdosdkmocks.NewMockIdentityClient(gomock.NewController(t)))
	s := identity09ClaimsSchema(t)
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "alex"}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestIdentityClaims_DeleteIsStateOnlyAndSaysSo(t *testing.T) {
	// No client call is expected: the Identity API has no delete route.
	r := identity09ClaimsResource(azdosdkmocks.NewMockIdentityClient(gomock.NewController(t)))
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{}, resp)
	assert.False(t, resp.Diagnostics.HasError())
	assert.Equal(t, 1, resp.Diagnostics.WarningsCount())
}

func TestIdentityClaims_EveryInputForcesReplacement(t *testing.T) {
	s := identity09ClaimsSchema(t)
	for _, name := range []string{"source_descriptor", "provider_display_name", "account", "mail"} {
		attribute, ok := s.Attributes[name].(rsschema.StringAttribute)
		require.True(t, ok, name)
		assert.NotEmpty(t, attribute.PlanModifiers, "%s must force replacement", name)
	}
}

func TestIdentityClaims_Metadata(t *testing.T) {
	var resp resource.MetadataResponse
	NewIdentityClaimsResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_identity_claims", resp.TypeName)
}
