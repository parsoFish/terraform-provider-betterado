//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var bbUnknown = tftypes.UnknownValue

// bbValue builds a tftypes object for the resource schema: attributes not in vals are null.
func bbValue(t *testing.T, vals map[string]any) (resource.SchemaResponse, tftypes.Value) {
	t.Helper()
	sResp, typ := resourceSchemaAndType(t, NewServiceEndpointBitBucketResource())
	attrTypes := typ.(tftypes.Object).AttributeTypes
	out := make(map[string]tftypes.Value, len(attrTypes))
	for name, at := range attrTypes {
		v, ok := vals[name]
		switch {
		case !ok || v == nil:
			out[name] = tftypes.NewValue(at, nil)
		case v == bbUnknown:
			out[name] = tftypes.NewValue(at, tftypes.UnknownValue)
		case name == "authorization":
			out[name] = tftypes.NewValue(at, map[string]tftypes.Value{"scheme": tftypes.NewValue(tftypes.String, v)})
		default:
			out[name] = tftypes.NewValue(at, v)
		}
	}
	return sResp, tftypes.NewValue(typ, out)
}

func bbResource(t *testing.T, ctrl *gomock.Controller) (*endpointResource, *azdosdkmocks.MockServiceendpointClient) {
	t.Helper()
	se := azdosdkmocks.NewMockServiceendpointClient(ctrl)
	r := endpointResourceWithClient(serviceEndpointBitBucketSpec(), &client.AggregatedClient{ServiceEndpointClient: se, Ctx: context.Background()})
	return r, se
}

func bbModelFrom(t *testing.T, state tfsdk.State) serviceEndpointBitBucketModel {
	t.Helper()
	var m serviceEndpointBitBucketModel
	require.False(t, state.Get(context.Background(), &m).HasError())
	return m
}

func bbValidate(t *testing.T, vals map[string]any) resource.ValidateConfigResponse {
	t.Helper()
	sResp, raw := bbValue(t, vals)
	resp := resource.ValidateConfigResponse{}
	seBitBucketCredentialsValidator{}.ValidateResource(context.Background(),
		resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: raw}}, &resp)
	return resp
}

func TestServiceEndpointBitBucket_CredentialValidator(t *testing.T) {
	oauthID := uuid.NewString()
	cases := map[string]struct {
		vals    map[string]any
		wantErr bool
	}{
		"username and password":        {vals: map[string]any{"username": "u", "password": "p"}},
		"email and api token":          {vals: map[string]any{"email": "a@example.com", "api_token": "tok"}},
		"oauth configuration":          {vals: map[string]any{"oauth_configuration_id": oauthID}},
		"unknown password":             {vals: map[string]any{"username": "u", "password": bbUnknown}},
		"unknown oauth id":             {vals: map[string]any{"oauth_configuration_id": bbUnknown}},
		"nothing set":                  {wantErr: true},
		"username without password":    {vals: map[string]any{"username": "u"}, wantErr: true},
		"password without username":    {vals: map[string]any{"password": "p"}, wantErr: true},
		"email without api token":      {vals: map[string]any{"email": "a@example.com"}, wantErr: true},
		"api token without email":      {vals: map[string]any{"api_token": "tok"}, wantErr: true},
		"two schemes":                  {vals: map[string]any{"username": "u", "password": "p", "email": "a@example.com", "api_token": "t"}, wantErr: true},
		"oauth with token":             {vals: map[string]any{"oauth_configuration_id": oauthID, "api_token": "t", "email": "e"}, wantErr: true},
		"oauth id is not a UUID":       {vals: map[string]any{"oauth_configuration_id": "not-a-uuid"}, wantErr: true},
		"username with oauth":          {vals: map[string]any{"username": "u", "password": "p", "oauth_configuration_id": oauthID}, wantErr: true},
		"partial token and legacy mix": {vals: map[string]any{"username": "u", "api_token": "t"}, wantErr: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resp := bbValidate(t, tc.vals)
			assert.Equal(t, tc.wantErr, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		})
	}
}

func TestServiceEndpointBitBucket_SchemaIsValid(t *testing.T) {
	sResp, _ := resourceSchemaAndType(t, NewServiceEndpointBitBucketResource())
	assert.False(t, sResp.Schema.ValidateImplementation(context.Background()).HasError())
	for _, secret := range []string{"password", "api_token"} {
		a, ok := sResp.Schema.Attributes[secret]
		require.True(t, ok, secret)
		assert.True(t, a.IsSensitive(), secret)
	}
	for _, optional := range []string{"username", "password", "email", "api_token", "oauth_configuration_id"} {
		assert.True(t, sResp.Schema.Attributes[optional].IsOptional(), optional)
		assert.False(t, sResp.Schema.Attributes[optional].IsRequired(), optional)
	}
	for _, computed := range []string{"display_name", "avatar_url"} {
		assert.True(t, sResp.Schema.Attributes[computed].IsComputed(), computed)
	}
}

func TestServiceEndpointBitBucket_CreateBuildsTheSchemeFromTheCredentials(t *testing.T) {
	projectID := uuid.New()
	endpointID := uuid.New()
	oauthID := uuid.NewString()
	cases := map[string]struct {
		vals       map[string]any
		wantScheme string
		wantParams map[string]string
	}{
		"token": {
			vals:       map[string]any{"email": "a@example.com", "api_token": "tok"},
			wantScheme: "Token",
			wantParams: map[string]string{"email": "a@example.com", "apitoken": "tok"},
		},
		"oauth": {
			vals:       map[string]any{"oauth_configuration_id": oauthID},
			wantScheme: "OAuth2",
			wantParams: map[string]string{"ConfigurationId": oauthID},
		},
		"legacy": {
			vals:       map[string]any{"username": "u", "password": "p"},
			wantScheme: "UsernamePassword",
			wantParams: map[string]string{"username": "u", "password": "p"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r, se := bbResource(t, gomock.NewController(t))
			vals := map[string]any{
				"project_id": projectID.String(), "service_endpoint_name": "ep", "description": "desc",
				"id": bbUnknown, "display_name": bbUnknown, "avatar_url": bbUnknown, "authorization": bbUnknown,
			}
			for k, v := range tc.vals {
				vals[k] = v
			}
			se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args serviceendpoint.CreateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
					require.NotNil(t, args.Endpoint.Authorization)
					assert.Equal(t, tc.wantScheme, *args.Endpoint.Authorization.Scheme)
					assert.Equal(t, tc.wantParams, *args.Endpoint.Authorization.Parameters)
					assert.Equal(t, "Bitbucket", *args.Endpoint.Type)
					return &serviceendpoint.ServiceEndpoint{
						Id:   &endpointID,
						Data: &map[string]string{"displayName": "Octo Cat", "avatarUrl": "https://avatar.example.com/x.png"},
					}, nil
				},
			)

			sResp, raw := bbValue(t, vals)
			resp := &resource.CreateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(raw.Type(), nil)}}
			r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: sResp.Schema, Raw: raw}}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			m := bbModelFrom(t, resp.State)
			assert.Equal(t, endpointID.String(), m.ID.ValueString())
			assert.Equal(t, "Octo Cat", m.DisplayName.ValueString())
			assert.Equal(t, "https://avatar.example.com/x.png", m.AvatarURL.ValueString())
			assert.Equal(t, tc.wantScheme, m.Authorization.Elements()["scheme"].(types.String).ValueString())
		})
	}
}

func TestServiceEndpointBitBucket_CreateWithoutOwnerDataStoresEmptyStrings(t *testing.T) {
	endpointID := uuid.New()
	r, se := bbResource(t, gomock.NewController(t))
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(&serviceendpoint.ServiceEndpoint{Id: &endpointID}, nil)
	sResp, raw := bbValue(t, map[string]any{
		"project_id": uuid.NewString(), "service_endpoint_name": "ep", "description": "d", "username": "u", "password": "p",
		"id": bbUnknown, "display_name": bbUnknown, "avatar_url": bbUnknown, "authorization": bbUnknown,
	})
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(raw.Type(), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: sResp.Schema, Raw: raw}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	m := bbModelFrom(t, resp.State)
	assert.False(t, m.DisplayName.IsUnknown() || m.DisplayName.IsNull(), "a computed value must be known after apply")
	assert.Equal(t, "", m.DisplayName.ValueString())
	assert.Equal(t, "", m.AvatarURL.ValueString())
}

func TestServiceEndpointBitBucket_CreateRejectsAnEmptyResponse(t *testing.T) {
	r, se := bbResource(t, gomock.NewController(t))
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(&serviceendpoint.ServiceEndpoint{}, nil)
	sResp, raw := bbValue(t, map[string]any{
		"project_id": uuid.NewString(), "service_endpoint_name": "ep", "description": "d", "username": "u", "password": "p",
		"id": bbUnknown, "display_name": bbUnknown, "avatar_url": bbUnknown, "authorization": bbUnknown,
	})
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(raw.Type(), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: sResp.Schema, Raw: raw}}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

// An update never reads the endpoint back: the service can still return the old values straight
// after a write. gomock fails the test on any GetServiceEndpointDetails call.
func TestServiceEndpointBitBucket_UpdateSwitchesSchemeAndTrustsThePlanNotARead(t *testing.T) {
	projectID, endpointID := uuid.New(), uuid.New()
	r, se := bbResource(t, gomock.NewController(t))
	se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args serviceendpoint.UpdateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
			assert.Equal(t, endpointID, *args.EndpointId)
			assert.Equal(t, "Token", *args.Endpoint.Authorization.Scheme)
			assert.Equal(t, "new-name", *args.Endpoint.Name)
			// A stale response: the old name comes back.
			return &serviceendpoint.ServiceEndpoint{Id: &endpointID, Name: converter.String("old-name")}, nil
		},
	)

	sResp, planRaw := bbValue(t, map[string]any{
		"id": endpointID.String(), "project_id": projectID.String(), "service_endpoint_name": "new-name", "description": "new desc",
		"email": "a@example.com", "api_token": "tok", "display_name": "Octo Cat", "avatar_url": "https://a.example.com/x", "authorization": "UsernamePassword",
	})
	_, stateRaw := bbValue(t, map[string]any{
		"id": endpointID.String(), "project_id": projectID.String(), "service_endpoint_name": "old-name", "description": "old desc",
		"username": "u", "password": "p", "display_name": "Octo Cat", "avatar_url": "https://a.example.com/x", "authorization": "UsernamePassword",
	})
	state := tfsdk.State{Schema: sResp.Schema, Raw: stateRaw}
	resp := &resource.UpdateResponse{State: state}
	r.Update(context.Background(), resource.UpdateRequest{Plan: tfsdk.Plan{Schema: sResp.Schema, Raw: planRaw}, State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	m := bbModelFrom(t, resp.State)
	assert.Equal(t, "new-name", m.ServiceEndpointName.ValueString())
	assert.Equal(t, "new desc", m.Description.ValueString())
	assert.Equal(t, "a@example.com", m.Email.ValueString())
	assert.True(t, m.Username.IsNull(), "the legacy credential is dropped with the scheme")
	assert.Equal(t, "Token", m.Authorization.Elements()["scheme"].(types.String).ValueString())
	assert.Equal(t, "Octo Cat", m.DisplayName.ValueString())
}

func bbReadState(t *testing.T, vals map[string]any) (resource.SchemaResponse, tfsdk.State) {
	t.Helper()
	sResp, raw := bbValue(t, vals)
	return sResp, tfsdk.State{Schema: sResp.Schema, Raw: raw}
}

func TestServiceEndpointBitBucket_ReadTokenEndpointKeepsTheSecretAndFillsOwnerData(t *testing.T) {
	projectID, endpointID := uuid.New(), uuid.New()
	r, se := bbResource(t, gomock.NewController(t))
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(&serviceendpoint.ServiceEndpoint{
		Id:          &endpointID,
		Name:        converter.String("ep"),
		Description: converter.String("desc"),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String("Token"),
			Parameters: &map[string]string{"email": "a@example.com"},
		},
		Data: &map[string]string{"displayName": "Octo Cat", "avatarUrl": "https://a.example.com/x"},
	}, nil)

	_, state := bbReadState(t, map[string]any{
		"id": endpointID.String(), "project_id": projectID.String(), "service_endpoint_name": "ep", "description": "desc",
		"email": "a@example.com", "api_token": "kept", "authorization": "Token",
	})
	resp := runReadFrom(t, r, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	m := bbModelFrom(t, resp.State)
	assert.Equal(t, "kept", m.APIToken.ValueString(), "the API never returns the token: the state value stays")
	assert.Equal(t, "a@example.com", m.Email.ValueString())
	assert.Equal(t, "Octo Cat", m.DisplayName.ValueString())
	assert.Equal(t, "https://a.example.com/x", m.AvatarURL.ValueString())
	assert.Equal(t, "Token", m.Authorization.Elements()["scheme"].(types.String).ValueString())
}

func TestServiceEndpointBitBucket_ReadOAuthEndpoint(t *testing.T) {
	projectID, endpointID := uuid.New(), uuid.New()
	oauthID := uuid.NewString()
	r, se := bbResource(t, gomock.NewController(t))
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(&serviceendpoint.ServiceEndpoint{
		Id:   &endpointID,
		Name: converter.String("ep"),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String("OAuth2"),
			Parameters: &map[string]string{"ConfigurationId": oauthID},
		},
	}, nil)
	_, state := bbReadState(t, map[string]any{"id": endpointID.String(), "project_id": projectID.String()})
	resp := runReadFrom(t, r, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	m := bbModelFrom(t, resp.State)
	assert.Equal(t, oauthID, m.OAuthConfigurationID.ValueString())
	assert.Equal(t, "OAuth2", m.Authorization.Elements()["scheme"].(types.String).ValueString())
	assert.Equal(t, "", m.DisplayName.ValueString())
}

func TestServiceEndpointBitBucket_ImportThenRead(t *testing.T) {
	projectID, endpointID := uuid.New(), uuid.New()
	r, se := bbResource(t, gomock.NewController(t))
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
		EndpointId: &endpointID, Project: converter.String(projectID.String()),
	}).Return(&serviceendpoint.ServiceEndpoint{
		Id:          &endpointID,
		Name:        converter.String("imported"),
		Description: converter.String("imported desc"),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String("UsernamePassword"),
			Parameters: &map[string]string{"username": "alice"},
		},
	}, nil)

	imp := runImport(t, r, projectID.String()+"/"+endpointID.String())
	require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
	read := runReadFrom(t, r, imp.State)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	m := bbModelFrom(t, read.State)
	assert.Equal(t, projectID.String(), m.ProjectID.ValueString())
	assert.Equal(t, endpointID.String(), m.ID.ValueString())
	assert.Equal(t, "imported", m.ServiceEndpointName.ValueString())
	assert.Equal(t, "alice", m.Username.ValueString())
	assert.True(t, m.Password.IsNull(), "secrets are never returned")
	assert.True(t, m.APIToken.IsNull())
}

func TestServiceEndpointBitBucket_ImportRejectsBadIDs(t *testing.T) {
	r, _ := bbResource(t, gomock.NewController(t))
	for _, bad := range []string{"", uuid.NewString(), "p/not-a-uuid"} {
		assert.True(t, runImport(t, r, bad).Diagnostics.HasError(), "id %q", bad)
	}
}

func TestServiceEndpointBitBucket_ReadGoneAndErrors(t *testing.T) {
	projectID, endpointID := uuid.New(), uuid.New()
	vals := map[string]any{"id": endpointID.String(), "project_id": projectID.String()}

	t.Run("404 removes the resource", func(t *testing.T) {
		r, se := bbResource(t, gomock.NewController(t))
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(404)})
		_, state := bbReadState(t, vals)
		resp := runReadFrom(t, r, state)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("another error is a diagnostic and keeps the state", func(t *testing.T) {
		r, se := bbResource(t, gomock.NewController(t))
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("boom")})
		_, state := bbReadState(t, vals)
		resp := runReadFrom(t, r, state)
		assert.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
	t.Run("a malformed ID is a diagnostic, not a panic", func(t *testing.T) {
		r, _ := bbResource(t, gomock.NewController(t))
		_, state := bbReadState(t, map[string]any{"id": "not-a-uuid", "project_id": projectID.String()})
		assert.NotPanics(t, func() {
			resp := runReadFrom(t, r, state)
			assert.True(t, resp.Diagnostics.HasError())
		})
	})
}

func TestServiceEndpointBitBucket_DataSourceExposesUsernameAndDescription(t *testing.T) {
	endpointID := uuid.New()
	for name, tc := range map[string]struct {
		ep           *serviceendpoint.ServiceEndpoint
		wantUsername string
		wantDesc     string
	}{
		"legacy scheme": {
			ep: &serviceendpoint.ServiceEndpoint{
				Id: &endpointID, Name: converter.String("ep"), Type: converter.String("Bitbucket"), Description: converter.String("desc"),
				Authorization: &serviceendpoint.EndpointAuthorization{
					Scheme: converter.String("UsernamePassword"), Parameters: &map[string]string{"username": "alice"},
				},
			},
			wantUsername: "alice", wantDesc: "desc",
		},
		"token scheme has no username": {
			ep: &serviceendpoint.ServiceEndpoint{
				Id: &endpointID, Name: converter.String("ep"), Type: converter.String("Bitbucket"),
				Authorization: &serviceendpoint.EndpointAuthorization{
					Scheme: converter.String("Token"), Parameters: &map[string]string{"email": "a@example.com"},
				},
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			se := azdosdkmocks.NewMockServiceendpointClient(gomock.NewController(t))
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(tc.ep, nil)
			d := endpointDataSourceWithClient(serviceEndpointBitBucketSpec(), &client.AggregatedClient{ServiceEndpointClient: se, Ctx: context.Background()})

			ctx := context.Background()
			sResp := datasource.SchemaResponse{}
			d.Schema(ctx, datasource.SchemaRequest{}, &sResp)
			require.False(t, sResp.Diagnostics.HasError())
			typ := sResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
			vals := map[string]tftypes.Value{}
			for attr, at := range typ.AttributeTypes {
				vals[attr] = tftypes.NewValue(at, nil)
			}
			vals["project_id"] = tftypes.NewValue(tftypes.String, uuid.NewString())
			vals["service_endpoint_id"] = tftypes.NewValue(tftypes.String, endpointID.String())
			raw := tftypes.NewValue(typ, vals)

			resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
			d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: raw}}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			var got serviceEndpointBitBucketDataModel
			require.False(t, resp.State.Get(ctx, &got).HasError())
			assert.Equal(t, tc.wantUsername, got.Username.ValueString())
			assert.False(t, got.Username.IsNull())
			assert.Equal(t, tc.wantDesc, got.Description.ValueString())
			assert.False(t, got.Description.IsNull())
			assert.Equal(t, "ep", got.ServiceEndpointName.ValueString())
			assert.Equal(t, endpointID.String(), got.ServiceEndpointID.ValueString())
		})
	}
}
