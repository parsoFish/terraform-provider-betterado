//go:build all || serviceendpoint_github

package serviceendpoint

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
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

var (
	ghProjectID  = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	ghEndpointID = uuid.MustParse("22222222-2222-2222-2222-222222222222")
)

// ── fixtures ──────────────────────────────────────────────────────────────────

func ghNewMocks(t *testing.T) (*azdosdkmocks.MockServiceendpointClient, *azdosdkmocks.MockCoreClient, *endpointResource) {
	t.Helper()
	ctrl := gomock.NewController(t)
	se := azdosdkmocks.NewMockServiceendpointClient(ctrl)
	co := azdosdkmocks.NewMockCoreClient(ctrl)
	r := endpointResourceWithClient(serviceEndpointGitHubSpec(), &client.AggregatedClient{ServiceEndpointClient: se, CoreClient: co, Ctx: context.Background()})
	return se, co, r
}

func ghSchema(t *testing.T) (resource.SchemaResponse, tftypes.Object) {
	t.Helper()
	var resp resource.SchemaResponse
	(newEndpointResource(serviceEndpointGitHubSpec())).Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	obj, ok := resp.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	require.True(t, ok)
	return resp, obj
}

// ghObject builds a whole-resource raw value: attributes not named are null,
// blocks not named are empty lists (what Terraform hands a provider).
func ghObject(obj tftypes.Object, vals map[string]tftypes.Value) tftypes.Value {
	all := make(map[string]tftypes.Value, len(obj.AttributeTypes))
	for name, typ := range obj.AttributeTypes {
		if v, ok := vals[name]; ok {
			all[name] = v
			continue
		}
		if _, isList := typ.(tftypes.List); isList {
			all[name] = tftypes.NewValue(typ, []tftypes.Value{})
			continue
		}
		all[name] = tftypes.NewValue(typ, nil)
	}
	return tftypes.NewValue(obj, all)
}

func ghStr(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }

func ghBlock(t *testing.T, obj tftypes.Object, block, attr string, value tftypes.Value) tftypes.Value {
	t.Helper()
	list, ok := obj.AttributeTypes[block].(tftypes.List)
	require.True(t, ok, block)
	elem, ok := list.ElementType.(tftypes.Object)
	require.True(t, ok, block)
	return tftypes.NewValue(list, []tftypes.Value{tftypes.NewValue(elem, map[string]tftypes.Value{attr: value})})
}

func ghPlan(t *testing.T, obj tftypes.Object, vals map[string]tftypes.Value) tfsdk.Plan {
	t.Helper()
	sResp, _ := ghSchema(t)
	base := map[string]tftypes.Value{
		"project_id":            ghStr(ghProjectID.String()),
		"service_endpoint_name": ghStr("ep"),
		"description":           ghStr("Managed by Terraform"),
		"id":                    tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"authorization":         tftypes.NewValue(obj.AttributeTypes["authorization"], tftypes.UnknownValue),
	}
	for k, v := range vals {
		base[k] = v
	}
	return tfsdk.Plan{Schema: sResp.Schema, Raw: ghObject(obj, base)}
}

func ghEmptyState(t *testing.T, obj tftypes.Object) tfsdk.State {
	t.Helper()
	sResp, _ := ghSchema(t)
	return tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(obj, nil)}
}

func ghStateStr(t *testing.T, state tfsdk.State, name string) types.String {
	t.Helper()
	var v types.String
	require.False(t, state.GetAttribute(context.Background(), path.Root(name), &v).HasError(), name)
	return v
}

func ghAuthScheme(t *testing.T, state tfsdk.State) string {
	t.Helper()
	var m types.Map
	require.False(t, state.GetAttribute(context.Background(), path.Root("authorization"), &m).HasError())
	return m.Elements()["scheme"].(types.String).ValueString()
}

// ── schema and registration ───────────────────────────────────────────────────

func TestServiceEndpointGitHub_SchemaIsValid(t *testing.T) {
	sResp, obj := ghSchema(t)
	assert.False(t, sResp.Schema.ValidateImplementation(context.Background()).HasError())
	for _, name := range []string{"auth_personal", "auth_oauth"} {
		_, isBlock := sResp.Schema.Blocks[name]
		assert.True(t, isBlock, "%s must be a block", name)
	}
	// The flat attributes stay: stored state keeps its shape.
	for _, name := range []string{"personal_access_token", "oauth_configuration_id", "installation_name", "app_configuration_id", "authorization"} {
		_, ok := obj.AttributeTypes[name]
		assert.True(t, ok, name)
	}
}

func TestServiceEndpointGitHub_ImplementsImportState(t *testing.T) {
	_, ok := NewServiceEndpointGitHubResource().(resource.ResourceWithImportState)
	assert.True(t, ok)
}

// ── validation ────────────────────────────────────────────────────────────────

func TestServiceEndpointGitHub_ValidateConfig(t *testing.T) {
	_, obj := ghSchema(t)
	unknown := tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
	pat := ghBlock(t, obj, "auth_personal", "personal_access_token", ghStr("tok"))
	emptyPAT := ghBlock(t, obj, "auth_personal", "personal_access_token", tftypes.NewValue(tftypes.String, nil))
	oauth := ghBlock(t, obj, "auth_oauth", "oauth_configuration_id", ghStr("cfg"))

	cases := []struct {
		name    string
		env     string
		cfg     map[string]tftypes.Value
		wantErr string
	}{
		{name: "flat pat", cfg: map[string]tftypes.Value{"personal_access_token": ghStr("tok")}},
		{name: "flat oauth", cfg: map[string]tftypes.Value{"oauth_configuration_id": ghStr("cfg")}},
		{name: "installation", cfg: map[string]tftypes.Value{"installation_name": ghStr("acct")}},
		{name: "installation with app configuration", cfg: map[string]tftypes.Value{"installation_name": ghStr("acct"), "app_configuration_id": ghStr("c")}},
		{name: "pat block", cfg: map[string]tftypes.Value{"auth_personal": pat}},
		{name: "pat block without token, env set", env: "from-env", cfg: map[string]tftypes.Value{"auth_personal": emptyPAT}},
		{name: "oauth block", cfg: map[string]tftypes.Value{"auth_oauth": oauth}},
		{name: "unknown token is judged at apply", cfg: map[string]tftypes.Value{"personal_access_token": unknown}},
		{name: "nothing", cfg: map[string]tftypes.Value{}, wantErr: "Missing authentication"},
		{name: "pat and oauth", cfg: map[string]tftypes.Value{"personal_access_token": ghStr("t"), "oauth_configuration_id": ghStr("c")}, wantErr: "Conflicting authentication"},
		{name: "pat block and oauth block", cfg: map[string]tftypes.Value{"auth_personal": pat, "auth_oauth": oauth}, wantErr: "Conflicting authentication"},
		{name: "flat pat and oauth block", cfg: map[string]tftypes.Value{"personal_access_token": ghStr("t"), "auth_oauth": oauth}, wantErr: "Conflicting authentication"},
		{name: "installation and pat", cfg: map[string]tftypes.Value{"installation_name": ghStr("a"), "personal_access_token": ghStr("t")}, wantErr: "Conflicting authentication"},
		{name: "app configuration alone", cfg: map[string]tftypes.Value{"app_configuration_id": ghStr("c"), "personal_access_token": ghStr("t")}, wantErr: "Missing installation_name"},
		{name: "pat block without token, no env", cfg: map[string]tftypes.Value{"auth_personal": emptyPAT}, wantErr: "Missing personal access token"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(seGitHubPATEnvVar, tc.env)
			sResp, _ := ghSchema(t)
			resp := &resource.ValidateConfigResponse{}
			(newEndpointResource(serviceEndpointGitHubSpec())).ValidateConfig(context.Background(),
				resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: ghObject(obj, tc.cfg)}}, resp)
			if tc.wantErr == "" {
				assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
				return
			}
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), tc.wantErr)
		})
	}
}

func TestSeGitHubBuildAuth(t *testing.T) {
	str := types.StringValue
	cases := []struct {
		name       string
		env        string
		model      serviceEndpointGitHubModel
		wantScheme string
		wantParams map[string]string
		wantErr    bool
	}{
		{name: "flat pat", model: serviceEndpointGitHubModel{PersonalAccessToken: str("t")}, wantScheme: "Token", wantParams: map[string]string{"AccessToken": "t"}},
		{name: "pat block", model: serviceEndpointGitHubModel{AuthPersonal: []seGitHubAuthPersonalModel{{PersonalAccessToken: str("b")}}}, wantScheme: "Token", wantParams: map[string]string{"AccessToken": "b"}},
		{name: "pat block takes env", env: "e", model: serviceEndpointGitHubModel{AuthPersonal: []seGitHubAuthPersonalModel{{PersonalAccessToken: types.StringNull()}}}, wantScheme: "Token", wantParams: map[string]string{"AccessToken": "e"}},
		{name: "flat oauth", model: serviceEndpointGitHubModel{OAuthConfigurationID: str("c")}, wantScheme: "OAuth", wantParams: map[string]string{"ConfigurationId": "c", "AccessToken": ""}},
		{name: "oauth block", model: serviceEndpointGitHubModel{AuthOAuth: []seGitHubAuthOAuthModel{{OAuthConfigurationID: str("c")}}}, wantScheme: "OAuth", wantParams: map[string]string{"ConfigurationId": "c", "AccessToken": ""}},
		{name: "installation", model: serviceEndpointGitHubModel{InstallationName: str("acct")}, wantScheme: "InstallationToken", wantParams: map[string]string{"installationName": "acct"}},
		{
			name:       "installation with app configuration",
			model:      serviceEndpointGitHubModel{InstallationName: str("acct"), AppConfigurationID: str("app")},
			wantScheme: "InstallationToken",
			wantParams: map[string]string{"installationName": "acct", "ConfigurationId": "app"},
		},
		{name: "nothing is an error, not an empty InstallationToken", model: serviceEndpointGitHubModel{}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(seGitHubPATEnvVar, tc.env)
			scheme, params, err := seGitHubBuildAuth(valuesOfModel(t, serviceEndpointGitHubSpec(), tc.model))
			if tc.wantErr {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.wantScheme, scheme)
			assert.Equal(t, tc.wantParams, params)
		})
	}
}

// ── Create / Update ───────────────────────────────────────────────────────────

func TestServiceEndpointGitHub_CreateSendsScheme(t *testing.T) {
	_, obj := ghSchema(t)
	cases := []struct {
		name       string
		plan       map[string]tftypes.Value
		wantScheme string
		wantParams map[string]string
	}{
		{"flat pat", map[string]tftypes.Value{"personal_access_token": ghStr("tok")}, "Token", map[string]string{"AccessToken": "tok"}},
		{"oauth block", map[string]tftypes.Value{"auth_oauth": ghBlock(t, obj, "auth_oauth", "oauth_configuration_id", ghStr("cfg"))}, "OAuth", map[string]string{"ConfigurationId": "cfg", "AccessToken": ""}},
		{"installation", map[string]tftypes.Value{"installation_name": ghStr("acct"), "app_configuration_id": ghStr("app")}, "InstallationToken", map[string]string{"installationName": "acct", "ConfigurationId": "app"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// No GetServiceEndpointDetails is expected: state comes from the
			// plan and the write's response, never from a read straight after
			// the write (the service may still return the old object).
			se, _, r := ghNewMocks(t)
			se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args serviceendpoint.CreateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
					assert.Equal(t, tc.wantScheme, *args.Endpoint.Authorization.Scheme)
					assert.Equal(t, tc.wantParams, *args.Endpoint.Authorization.Parameters)
					assert.Equal(t, "github", *args.Endpoint.Type)
					created := *args.Endpoint
					created.Id = &ghEndpointID
					return &created, nil
				},
			)

			resp := &resource.CreateResponse{State: ghEmptyState(t, obj)}
			r.Create(context.Background(), resource.CreateRequest{Plan: ghPlan(t, obj, tc.plan)}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, ghEndpointID.String(), ghStateStr(t, resp.State, "id").ValueString())
			assert.Equal(t, tc.wantScheme, ghAuthScheme(t, resp.State))
		})
	}
}

func TestServiceEndpointGitHub_CreateRejectsBadInput(t *testing.T) {
	_, obj := ghSchema(t)
	t.Run("project is not a UUID", func(t *testing.T) {
		_, _, r := ghNewMocks(t)
		resp := &resource.CreateResponse{State: ghEmptyState(t, obj)}
		r.Create(context.Background(), resource.CreateRequest{Plan: ghPlan(t, obj, map[string]tftypes.Value{
			"project_id": ghStr("nope"), "personal_access_token": ghStr("t"),
		})}, resp)
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("no authentication is never sent as an empty InstallationToken", func(t *testing.T) {
		_, _, r := ghNewMocks(t)
		resp := &resource.CreateResponse{State: ghEmptyState(t, obj)}
		r.Create(context.Background(), resource.CreateRequest{Plan: ghPlan(t, obj, nil)}, resp)
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("API error is returned", func(t *testing.T) {
		se, _, r := ghNewMocks(t)
		se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		resp := &resource.CreateResponse{State: ghEmptyState(t, obj)}
		r.Create(context.Background(), resource.CreateRequest{Plan: ghPlan(t, obj, map[string]tftypes.Value{"personal_access_token": ghStr("t")})}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
	})
}

func TestServiceEndpointGitHub_UpdateBuildsStateFromPlan(t *testing.T) {
	sResp, obj := ghSchema(t)
	se, _, r := ghNewMocks(t)
	se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args serviceendpoint.UpdateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
			assert.Equal(t, ghEndpointID, *args.EndpointId)
			assert.Equal(t, ghEndpointID, *args.Endpoint.Id)
			assert.Equal(t, "OAuth", *args.Endpoint.Authorization.Scheme)
			assert.Equal(t, "renamed", *args.Endpoint.Name)
			return args.Endpoint, nil
		},
	)
	// A read straight after the write could still return the old name; Update
	// must not issue one (no GetServiceEndpointDetails expectation).
	state := tfsdk.State{Schema: sResp.Schema, Raw: ghObject(obj, map[string]tftypes.Value{
		"id": ghStr(ghEndpointID.String()), "project_id": ghStr(ghProjectID.String()), "service_endpoint_name": ghStr("ep"),
		"personal_access_token": ghStr("tok"),
	})}
	resp := &resource.UpdateResponse{State: state}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan: ghPlan(t, obj, map[string]tftypes.Value{
			"service_endpoint_name":  ghStr("renamed"),
			"oauth_configuration_id": ghStr("cfg"),
		}),
		State: state,
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "renamed", ghStateStr(t, resp.State, "service_endpoint_name").ValueString())
	assert.Equal(t, ghEndpointID.String(), ghStateStr(t, resp.State, "id").ValueString())
	assert.Equal(t, "OAuth", ghAuthScheme(t, resp.State))
}

// ── import and read ───────────────────────────────────────────────────────────

func ghImport(t *testing.T, r *endpointResource, obj tftypes.Object, id string) *resource.ImportStateResponse {
	t.Helper()
	resp := &resource.ImportStateResponse{State: ghEmptyState(t, obj)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
	return resp
}

func ghRead(r *endpointResource, state tfsdk.State) *resource.ReadResponse {
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	return resp
}

func ghEndpoint(scheme string, params map[string]string) *serviceendpoint.ServiceEndpoint {
	return &serviceendpoint.ServiceEndpoint{
		Id:          &ghEndpointID,
		Name:        converter.String("ep-gh"),
		Description: converter.String("gh desc"),
		Type:        converter.String("github"),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String(scheme),
			Parameters: &params,
		},
	}
}

func TestServiceEndpointGitHub_ImportThenRead(t *testing.T) {
	_, obj := ghSchema(t)
	cases := []struct {
		name     string
		endpoint *serviceendpoint.ServiceEndpoint
		want     map[string]string
		wantNull []string
	}{
		{
			name:     "token endpoint: the secret stays out of state",
			endpoint: ghEndpoint("Token", map[string]string{"AccessToken": ""}),
			wantNull: []string{"personal_access_token", "oauth_configuration_id", "installation_name"},
		},
		{
			name:     "OAuth2 endpoint",
			endpoint: ghEndpoint("OAuth2", map[string]string{"ConfigurationId": "cfg-1"}),
			want:     map[string]string{"oauth_configuration_id": "cfg-1"},
			wantNull: []string{"personal_access_token"},
		},
		{
			name:     "legacy OAuth endpoint",
			endpoint: ghEndpoint("OAuth", map[string]string{"ConfigurationId": "cfg-2"}),
			want:     map[string]string{"oauth_configuration_id": "cfg-2"},
		},
		{
			name:     "installation endpoint",
			endpoint: ghEndpoint("InstallationToken", map[string]string{"installationName": "acct", "ConfigurationId": "app-1"}),
			want:     map[string]string{"installation_name": "acct", "app_configuration_id": "app-1"},
			wantNull: []string{"oauth_configuration_id"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			se, _, r := ghNewMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &ghEndpointID,
				Project:    converter.String(ghProjectID.String()),
			}).Return(tc.endpoint, nil)

			imp := ghImport(t, r, obj, ghProjectID.String()+"/"+ghEndpointID.String())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
			read := ghRead(r, imp.State)
			require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)

			assert.Equal(t, ghProjectID.String(), ghStateStr(t, read.State, "project_id").ValueString())
			assert.Equal(t, ghEndpointID.String(), ghStateStr(t, read.State, "id").ValueString())
			assert.Equal(t, "ep-gh", ghStateStr(t, read.State, "service_endpoint_name").ValueString())
			assert.Equal(t, "gh desc", ghStateStr(t, read.State, "description").ValueString())
			assert.Equal(t, *tc.endpoint.Authorization.Scheme, ghAuthScheme(t, read.State))
			for attr, want := range tc.want {
				assert.Equal(t, want, ghStateStr(t, read.State, attr).ValueString(), attr)
			}
			for _, attr := range tc.wantNull {
				assert.True(t, ghStateStr(t, read.State, attr).IsNull(), "%s must stay null", attr)
			}
		})
	}
}

func TestServiceEndpointGitHub_ImportResolvesProjectName(t *testing.T) {
	_, obj := ghSchema(t)
	_, co, r := ghNewMocks(t)
	co.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(nil, errors.New("no such project"))
	imp := ghImport(t, r, obj, "some-name/"+ghEndpointID.String())
	require.True(t, imp.Diagnostics.HasError())
	assert.Contains(t, imp.Diagnostics.Errors()[0].Detail(), "no such project")

	assert.True(t, ghImport(t, r, obj, ghEndpointID.String()).Diagnostics.HasError(), "an ID without a project is rejected")
}

func TestServiceEndpointGitHub_ReadKeepsOAuthInTheBlockThatHoldsIt(t *testing.T) {
	sResp, obj := ghSchema(t)
	se, _, r := ghNewMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).
		Return(ghEndpoint("OAuth2", map[string]string{"ConfigurationId": "changed-outside"}), nil)

	state := tfsdk.State{Schema: sResp.Schema, Raw: ghObject(obj, map[string]tftypes.Value{
		"id": ghStr(ghEndpointID.String()), "project_id": ghStr(ghProjectID.String()), "service_endpoint_name": ghStr("ep"),
		"auth_oauth": ghBlock(t, obj, "auth_oauth", "oauth_configuration_id", ghStr("cfg")),
	})}
	read := ghRead(r, state)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)

	var blocks []seGitHubAuthOAuthModel
	require.False(t, read.State.GetAttribute(context.Background(), path.Root("auth_oauth"), &blocks).HasError())
	require.Len(t, blocks, 1)
	assert.Equal(t, "changed-outside", blocks[0].OAuthConfigurationID.ValueString())
	assert.True(t, ghStateStr(t, read.State, "oauth_configuration_id").IsNull(), "the flat attribute stays unset when the block is used")
}

func TestServiceEndpointGitHub_ReadKeepsStoredToken(t *testing.T) {
	sResp, obj := ghSchema(t)
	se, _, r := ghNewMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).
		Return(ghEndpoint("Token", map[string]string{"AccessToken": ""}), nil)
	state := tfsdk.State{Schema: sResp.Schema, Raw: ghObject(obj, map[string]tftypes.Value{
		"id": ghStr(ghEndpointID.String()), "project_id": ghStr(ghProjectID.String()), "service_endpoint_name": ghStr("ep"),
		"personal_access_token": ghStr("tok"),
	})}
	read := ghRead(r, state)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	assert.Equal(t, "tok", ghStateStr(t, read.State, "personal_access_token").ValueString())
}

func TestServiceEndpointGitHub_ReadGoneAndErrors(t *testing.T) {
	sResp, obj := ghSchema(t)
	state := func() tfsdk.State {
		return tfsdk.State{Schema: sResp.Schema, Raw: ghObject(obj, map[string]tftypes.Value{
			"id": ghStr(ghEndpointID.String()), "project_id": ghStr(ghProjectID.String()), "service_endpoint_name": ghStr("ep"),
			"personal_access_token": ghStr("tok"),
		})}
	}
	t.Run("404 removes the resource", func(t *testing.T) {
		se, _, r := ghNewMocks(t)
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(404)})
		read := ghRead(r, state())
		require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
		assert.True(t, read.State.Raw.IsNull())
	})
	t.Run("an empty body removes the resource", func(t *testing.T) {
		se, _, r := ghNewMocks(t)
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, nil)
		read := ghRead(r, state())
		require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
		assert.True(t, read.State.Raw.IsNull())
	})
	t.Run("any other error is a diagnostic, never treated as gone", func(t *testing.T) {
		se, _, r := ghNewMocks(t)
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).
			Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("server error")})
		read := ghRead(r, state())
		assert.True(t, read.Diagnostics.HasError())
		assert.False(t, read.State.Raw.IsNull())
	})
}

// ── data source ───────────────────────────────────────────────────────────────

func TestServiceEndpointGitHubDataSource_ExposesDescriptionAuthorizationAndOAuth(t *testing.T) {
	ctx := context.Background()
	ds := NewServiceEndpointGitHubDataSource().(*ServiceEndpointGitHubDataSource)
	var sResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &sResp)
	require.False(t, sResp.Diagnostics.HasError())
	for _, name := range []string{"description", "oauth_configuration_id", "authorization"} {
		attr, ok := sResp.Schema.Attributes[name]
		require.True(t, ok, name)
		assert.True(t, attr.IsComputed(), name)
		assert.False(t, attr.IsOptional() || attr.IsRequired(), "%s must not be settable", name)
	}
	obj := sResp.Schema.Type().TerraformType(ctx).(tftypes.Object)

	cases := []struct {
		name      string
		endpoint  *serviceendpoint.ServiceEndpoint
		wantOAuth string
		wantNull  bool
		wantAuth  string
	}{
		{"OAuth2", ghEndpoint("OAuth2", map[string]string{"ConfigurationId": "cfg-9"}), "cfg-9", false, "OAuth2"},
		{"legacy OAuth", ghEndpoint("OAuth", map[string]string{"ConfigurationId": "cfg-8"}), "cfg-8", false, "OAuth"},
		{"token has no OAuth configuration", ghEndpoint("Token", map[string]string{}), "", true, "Token"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			se := azdosdkmocks.NewMockServiceendpointClient(ctrl)
			ds.client = &client.AggregatedClient{ServiceEndpointClient: se, Ctx: ctx}
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(tc.endpoint, nil)

			vals := map[string]tftypes.Value{}
			for n, typ := range obj.AttributeTypes {
				vals[n] = tftypes.NewValue(typ, nil)
			}
			vals["project_id"] = ghStr(ghProjectID.String())
			vals["service_endpoint_id"] = ghStr(ghEndpointID.String())
			cfg := tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(obj, vals)}
			resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(obj, nil)}}
			ds.Read(ctx, datasource.ReadRequest{Config: cfg}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			assert.Equal(t, "gh desc", ghStateStr(t, resp.State, "description").ValueString())
			oauth := ghStateStr(t, resp.State, "oauth_configuration_id")
			assert.Equal(t, tc.wantNull, oauth.IsNull())
			assert.Equal(t, tc.wantOAuth, oauth.ValueString())
			var auth types.Map
			require.False(t, resp.State.GetAttribute(ctx, path.Root("authorization"), &auth).HasError())
			assert.Equal(t, tc.wantAuth, auth.Elements()["scheme"].(types.String).ValueString())
		})
	}
}
