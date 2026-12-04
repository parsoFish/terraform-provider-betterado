//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// seGHEServiceEndpointMock is the gomock client the GitHub Enterprise tests script.
type seGHEServiceEndpointMock = *azdosdkmocks.MockServiceendpointClient

// seGHEConfig builds a tftypes object for the resource schema: every attribute
// null except the given strings and bools.
func seGHEConfig(t *testing.T, r resource.Resource, values map[string]any) (resource.SchemaResponse, tftypes.Value) {
	t.Helper()
	sResp, typ := resourceSchemaAndType(t, r)
	obj, ok := typ.(tftypes.Object)
	require.True(t, ok)
	vals := make(map[string]tftypes.Value, len(obj.AttributeTypes))
	for name, at := range obj.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	for k, v := range values {
		vals[k] = tftypes.NewValue(obj.AttributeTypes[k], v)
	}
	return sResp, tftypes.NewValue(typ, vals)
}

func seGHEBaseValues() map[string]any {
	return map[string]any{
		"project_id":             importTestProjectID.String(),
		"service_endpoint_name":  "ghe",
		"description":            "Managed by Terraform",
		"url":                    "https://ghe.example.com",
		"accept_untrusted_certs": false,
	}
}

func seGHEWith(extra map[string]any) map[string]any {
	out := seGHEBaseValues()
	for k, v := range extra {
		out[k] = v
	}
	return out
}

// seGHEValidate runs the resource config validators and every string attribute
// validator over the given values, as the framework does at plan time.
func seGHEValidate(t *testing.T, values map[string]any) diag.Diagnostics {
	t.Helper()
	ctx := context.Background()
	r := NewServiceEndpointGitHubEnterpriseResource()
	sResp, raw := seGHEConfig(t, r, values)
	cfg := tfsdk.Config{Schema: sResp.Schema, Raw: raw}

	var diags diag.Diagnostics
	for _, v := range r.(resource.ResourceWithConfigValidators).ConfigValidators(ctx) {
		resp := &resource.ValidateConfigResponse{}
		v.ValidateResource(ctx, resource.ValidateConfigRequest{Config: cfg}, resp)
		diags.Append(resp.Diagnostics...)
	}
	for name, a := range sResp.Schema.Attributes {
		sa, ok := a.(interface{ StringValidators() []validator.String })
		if !ok {
			continue
		}
		var value types.String
		require.False(t, cfg.GetAttribute(ctx, path.Root(name), &value).HasError())
		for _, v := range sa.StringValidators() {
			resp := &validator.StringResponse{}
			v.ValidateString(ctx, validator.StringRequest{
				Path: path.Root(name), PathExpression: path.MatchRoot(name), Config: cfg, ConfigValue: value,
			}, resp)
			diags.Append(resp.Diagnostics...)
		}
	}
	return diags
}

func TestServiceEndpointGitHubEnterprise_AuthValidators(t *testing.T) {
	cases := map[string]struct {
		extra   map[string]any
		wantErr bool
	}{
		"token":                    {extra: map[string]any{"personal_access_token": "tok"}},
		"oauth":                    {extra: map[string]any{"oauth_configuration_id": "cfg"}},
		"username and password":    {extra: map[string]any{"username": "u", "password": "p"}},
		"nothing":                  {extra: map[string]any{}, wantErr: true},
		"username without pwd":     {extra: map[string]any{"username": "u"}, wantErr: true},
		"password without user":    {extra: map[string]any{"password": "p"}, wantErr: true},
		"token and oauth":          {extra: map[string]any{"personal_access_token": "tok", "oauth_configuration_id": "cfg"}, wantErr: true},
		"token and basic":          {extra: map[string]any{"personal_access_token": "tok", "username": "u", "password": "p"}, wantErr: true},
		"oauth and basic":          {extra: map[string]any{"oauth_configuration_id": "cfg", "username": "u", "password": "p"}, wantErr: true},
		"empty username":           {extra: map[string]any{"username": "", "password": "p"}, wantErr: true},
		"empty password":           {extra: map[string]any{"username": "u", "password": ""}, wantErr: true},
		"url without http scheme":  {extra: map[string]any{"personal_access_token": "tok", "url": "ghe.example.com"}, wantErr: true},
		"url with https scheme":    {extra: map[string]any{"personal_access_token": "tok", "url": "https://ghe.example.com"}},
		"accepts untrusted certs":  {extra: map[string]any{"personal_access_token": "tok", "accept_untrusted_certs": true}},
		"basic with untrusted too": {extra: map[string]any{"username": "u", "password": "p", "accept_untrusted_certs": true}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			diags := seGHEValidate(t, seGHEWith(tc.extra))
			assert.Equal(t, tc.wantErr, diags.HasError(), "%v", diags)
		})
	}
}

func TestServiceEndpointGitHubEnterprise_Schema(t *testing.T) {
	sResp, _ := resourceSchemaAndType(t, NewServiceEndpointGitHubEnterpriseResource())
	attrs := sResp.Schema.Attributes

	assert.True(t, attrs["username"].IsOptional())
	assert.False(t, attrs["username"].IsSensitive())
	assert.True(t, attrs["password"].IsOptional())
	assert.True(t, attrs["password"].IsSensitive())
	assert.True(t, attrs["accept_untrusted_certs"].IsOptional())
	assert.True(t, attrs["accept_untrusted_certs"].IsComputed())
	for _, existing := range []string{"id", "project_id", "service_endpoint_name", "description", "url", "personal_access_token", "oauth_configuration_id", "authorization"} {
		assert.Contains(t, attrs, existing, "an existing attribute must not be removed")
	}
}

func seGHEPlan(t *testing.T, r resource.Resource, values map[string]any) tfsdk.Plan {
	t.Helper()
	sResp, raw := seGHEConfig(t, r, values)
	return tfsdk.Plan{Schema: sResp.Schema, Raw: raw}
}

func seGHEExpectedAuth(t *testing.T, ep *serviceendpoint.ServiceEndpoint, scheme string, params map[string]string) {
	t.Helper()
	require.NotNil(t, ep.Authorization)
	assert.Equal(t, scheme, *ep.Authorization.Scheme)
	assert.Equal(t, params, *ep.Authorization.Parameters)
}

func TestServiceEndpointGitHubEnterprise_CreateBuildsBodyAndNeverReadsBack(t *testing.T) {
	cases := map[string]struct {
		extra  map[string]any
		scheme string
		params map[string]string
		certs  string
	}{
		"token":     {extra: map[string]any{"personal_access_token": "tok"}, scheme: "Token", params: map[string]string{"apitoken": "tok"}, certs: "false"},
		"oauth":     {extra: map[string]any{"oauth_configuration_id": "cfg"}, scheme: "OAuth2", params: map[string]string{"ConfigurationId": "cfg", "AccessToken": ""}, certs: "false"},
		"basic":     {extra: map[string]any{"username": "u", "password": "p"}, scheme: "UsernamePassword", params: map[string]string{"username": "u", "password": "p"}, certs: "false"},
		"untrusted": {extra: map[string]any{"personal_access_token": "tok", "accept_untrusted_certs": true}, scheme: "Token", params: map[string]string{"apitoken": "tok"}, certs: "true"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			// The mock has no GetServiceEndpointDetails expectation: a read issued straight
			// after the write (stale on an eventually consistent service) fails the test.
			se, _, agg := newImportMocks(t)
			se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args serviceendpoint.CreateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
					ep := args.Endpoint
					assert.Equal(t, "githubenterprise", *ep.Type)
					assert.Equal(t, "https://ghe.example.com", *ep.Url)
					assert.Equal(t, map[string]string{"acceptUntrustedCerts": tc.certs}, *ep.Data)
					seGHEExpectedAuth(t, ep, tc.scheme, tc.params)
					created := *ep
					created.Id = &importTestEndpointID
					return &created, nil
				},
			)

			r := NewServiceEndpointGitHubEnterpriseResource().(*ServiceEndpointGitHubEnterpriseResource)
			r.client = agg
			sResp, typ := resourceSchemaAndType(t, r)
			resp := &resource.CreateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
			r.Create(context.Background(), resource.CreateRequest{Plan: seGHEPlan(t, r, seGHEWith(tc.extra))}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			assert.Equal(t, importTestEndpointID.String(), stringAttr(t, resp.State, "id").ValueString())
			var certs types.Bool
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("accept_untrusted_certs"), &certs).HasError())
			assert.Equal(t, tc.certs == "true", certs.ValueBool())
			var auth types.Map
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
			assert.Equal(t, tc.scheme, auth.Elements()["scheme"].(types.String).ValueString())
		})
	}
}

func TestServiceEndpointGitHubEnterprise_CreateWithoutAuthIsAnErrorAndMakesNoCall(t *testing.T) {
	_, _, agg := newImportMocks(t)
	r := NewServiceEndpointGitHubEnterpriseResource().(*ServiceEndpointGitHubEnterpriseResource)
	r.client = agg
	sResp, typ := resourceSchemaAndType(t, r)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: seGHEPlan(t, r, seGHEBaseValues())}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "personal_access_token")
}

func TestServiceEndpointGitHubEnterprise_CreateAPIErrorsAreReturned(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(nil, errors.New("kaboom"))
	r := NewServiceEndpointGitHubEnterpriseResource().(*ServiceEndpointGitHubEnterpriseResource)
	r.client = agg
	sResp, typ := resourceSchemaAndType(t, r)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: seGHEPlan(t, r, seGHEWith(map[string]any{"personal_access_token": "tok"}))}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "kaboom")
}

func TestServiceEndpointGitHubEnterprise_UpdateSwitchesSchemeAndNeverReadsBack(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args serviceendpoint.UpdateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
			assert.Equal(t, importTestEndpointID, *args.EndpointId)
			assert.Equal(t, importTestEndpointID, *args.Endpoint.Id)
			assert.Equal(t, map[string]string{"acceptUntrustedCerts": "true"}, *args.Endpoint.Data)
			seGHEExpectedAuth(t, args.Endpoint, "UsernamePassword", map[string]string{"username": "u2", "password": "p2"})
			return args.Endpoint, nil
		},
	)

	r := NewServiceEndpointGitHubEnterpriseResource().(*ServiceEndpointGitHubEnterpriseResource)
	r.client = agg
	sResp, _ := resourceSchemaAndType(t, r)
	_, stateRaw := seGHEConfig(t, r, seGHEWith(map[string]any{
		"id": importTestEndpointID.String(), "personal_access_token": "tok",
	}))
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: stateRaw}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan: seGHEPlan(t, r, seGHEWith(map[string]any{
			"id": importTestEndpointID.String(), "username": "u2", "password": "p2", "accept_untrusted_certs": true,
		})),
		State: tfsdk.State{Schema: sResp.Schema, Raw: stateRaw},
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "u2", stringAttr(t, resp.State, "username").ValueString())
	assert.Equal(t, "p2", stringAttr(t, resp.State, "password").ValueString())
	assert.True(t, stringAttr(t, resp.State, "personal_access_token").IsNull())
}

func seGHEEndpoint(scheme string, params map[string]string, data map[string]string) *serviceendpoint.ServiceEndpoint {
	return &serviceendpoint.ServiceEndpoint{
		Id:            &importTestEndpointID,
		Name:          converter.String("ghe"),
		Type:          converter.String("githubenterprise"),
		Description:   converter.String("ghe desc"),
		Url:           converter.String("https://ghe.example.com"),
		Authorization: &serviceendpoint.EndpointAuthorization{Scheme: converter.String(scheme), Parameters: &params},
		Data:          &data,
	}
}

func TestServiceEndpointGitHubEnterprise_ImportThenRead(t *testing.T) {
	cases := map[string]struct {
		ep       *serviceendpoint.ServiceEndpoint
		username string
		oauth    string
		certs    bool
	}{
		"basic": {
			ep:       seGHEEndpoint("UsernamePassword", map[string]string{"username": "alice"}, map[string]string{"acceptUntrustedCerts": "True"}),
			username: "alice", certs: true,
		},
		"oauth": {
			ep:    seGHEEndpoint("OAuth2", map[string]string{"ConfigurationId": "cfg-1"}, map[string]string{}),
			oauth: "cfg-1",
		},
		"token": {
			ep: seGHEEndpoint("Token", map[string]string{}, map[string]string{"acceptUntrustedCerts": "false"}),
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String(importTestProjectID.String()),
			}).Return(tc.ep, nil)

			r := NewServiceEndpointGitHubEnterpriseResource().(*ServiceEndpointGitHubEnterpriseResource)
			r.client = agg
			imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
			read := runReadFrom(t, r, imp.State)
			require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)

			assert.Equal(t, "https://ghe.example.com", stringAttr(t, read.State, "url").ValueString())
			assert.Equal(t, "ghe desc", stringAttr(t, read.State, "description").ValueString())
			assert.True(t, stringAttr(t, read.State, "password").IsNull(), "the API never returns the password")
			assert.True(t, stringAttr(t, read.State, "personal_access_token").IsNull(), "the API never returns the token")
			assert.Equal(t, tc.username, stringAttr(t, read.State, "username").ValueString())
			assert.Equal(t, tc.oauth, stringAttr(t, read.State, "oauth_configuration_id").ValueString())
			var certs types.Bool
			require.False(t, read.State.GetAttribute(context.Background(), path.Root("accept_untrusted_certs"), &certs).HasError())
			assert.Equal(t, tc.certs, certs.ValueBool())
		})
	}
}

func TestServiceEndpointGitHubEnterprise_ImportRejectsBadID(t *testing.T) {
	_, _, agg := newImportMocks(t)
	r := NewServiceEndpointGitHubEnterpriseResource().(*ServiceEndpointGitHubEnterpriseResource)
	r.client = agg
	for _, bad := range []string{"", importTestEndpointID.String(), "p/not-a-uuid"} {
		assert.True(t, runImport(t, r, bad).Diagnostics.HasError(), "id %q", bad)
	}
}

func TestServiceEndpointGitHubEnterprise_ReadNotFoundRemovesAndOtherErrorsAreReturned(t *testing.T) {
	cases := map[string]struct {
		ep         *serviceendpoint.ServiceEndpoint
		err        error
		wantGone   bool
		wantDiagOn bool
	}{
		"404":        {err: azuredevops.WrappedError{StatusCode: converter.Int(404)}, wantGone: true},
		"empty body": {wantGone: true},
		"500":        {err: azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("server error")}, wantDiagOn: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(tc.ep, tc.err)
			r := NewServiceEndpointGitHubEnterpriseResource().(*ServiceEndpointGitHubEnterpriseResource)
			r.client = agg
			imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError())
			read := runReadFrom(t, r, imp.State)
			assert.Equal(t, tc.wantDiagOn, read.Diagnostics.HasError(), "%v", read.Diagnostics)
			assert.Equal(t, tc.wantGone, read.State.Raw.IsNull())
		})
	}
}

// ── data source ───────────────────────────────────────────────────────────────

func seGHEDataSourceRead(t *testing.T, cfg map[string]string, setup func(se seGHEServiceEndpointMock)) *datasource.ReadResponse {
	t.Helper()
	se, _, agg := newImportMocks(t)
	setup(se)
	ds := NewServiceEndpointGitHubEnterpriseDataSource().(*ServiceEndpointGitHubEnterpriseDataSource)
	ds.client = agg
	return readDS(t, ds, cfg)
}

func TestServiceEndpointGitHubEnterpriseDataSource_Schema(t *testing.T) {
	ds := NewServiceEndpointGitHubEnterpriseDataSource()
	sResp, _ := dataSourceSchemaAndType(t, ds)
	attrs := sResp.Schema.Attributes
	assert.True(t, attrs["project_id"].IsRequired())
	for _, n := range []string{"service_endpoint_id", "service_endpoint_name"} {
		assert.True(t, attrs[n].IsOptional(), n)
		assert.True(t, attrs[n].IsComputed(), n)
	}
	for _, n := range []string{"description", "url", "accept_untrusted_certs", "oauth_configuration_id", "username", "authorization"} {
		a, ok := attrs[n]
		require.True(t, ok, n)
		assert.True(t, a.IsComputed(), n)
		assert.False(t, a.IsOptional(), n)
	}
	for _, secret := range []string{"password", "personal_access_token"} {
		assert.NotContains(t, attrs, secret)
	}
	var meta datasource.MetadataResponse
	ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_serviceendpoint_github_enterprise", meta.TypeName)
	_, ok := ds.(datasource.DataSourceWithConfigValidators)
	assert.True(t, ok)
}

func TestServiceEndpointGitHubEnterpriseDataSource_ReadByIDAndByName(t *testing.T) {
	ep := seGHEEndpoint("UsernamePassword", map[string]string{"username": "alice"}, map[string]string{"acceptUntrustedCerts": "true"})
	want := func(t *testing.T, resp *datasource.ReadResponse) {
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, importTestEndpointID.String(), stringAttr(t, resp.State, "service_endpoint_id").ValueString())
		assert.Equal(t, "ghe", stringAttr(t, resp.State, "service_endpoint_name").ValueString())
		assert.Equal(t, "ghe desc", stringAttr(t, resp.State, "description").ValueString())
		assert.Equal(t, "https://ghe.example.com", stringAttr(t, resp.State, "url").ValueString())
		assert.Equal(t, "alice", stringAttr(t, resp.State, "username").ValueString())
		var certs types.Bool
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("accept_untrusted_certs"), &certs).HasError())
		assert.True(t, certs.ValueBool())
		var auth types.Map
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
		assert.Equal(t, "UsernamePassword", auth.Elements()["scheme"].(types.String).ValueString())
	}

	t.Run("by id", func(t *testing.T) {
		resp := seGHEDataSourceRead(t, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()}, func(se seGHEServiceEndpointMock) {
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID, Project: converter.String("p"),
			}).Return(ep, nil)
		})
		want(t, resp)
	})
	t.Run("by name", func(t *testing.T) {
		resp := seGHEDataSourceRead(t, map[string]string{"project_id": "p", "service_endpoint_name": "ghe"}, func(se seGHEServiceEndpointMock) {
			se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), serviceendpoint.GetServiceEndpointsByNamesArgs{
				Project: converter.String("p"), EndpointNames: &[]string{"ghe"}, Type: converter.String("githubenterprise"),
			}).Return(&[]serviceendpoint.ServiceEndpoint{*ep}, nil)
		})
		want(t, resp)
	})
	t.Run("oauth", func(t *testing.T) {
		oauth := seGHEEndpoint("OAuth2", map[string]string{"ConfigurationId": "cfg-1"}, map[string]string{})
		resp := seGHEDataSourceRead(t, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()}, func(se seGHEServiceEndpointMock) {
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(oauth, nil)
		})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, "cfg-1", stringAttr(t, resp.State, "oauth_configuration_id").ValueString())
		var certs types.Bool
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("accept_untrusted_certs"), &certs).HasError())
		assert.False(t, certs.ValueBool())
	})
}

func TestServiceEndpointGitHubEnterpriseDataSource_Errors(t *testing.T) {
	wrongType := seGHEEndpoint("Token", map[string]string{}, map[string]string{})
	wrongType.Type = converter.String("github")
	byID := map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()}
	byName := map[string]string{"project_id": "p", "service_endpoint_name": "n"}

	cases := map[string]struct {
		cfg   map[string]string
		setup func(se seGHEServiceEndpointMock)
		want  string
	}{
		"404 by id": {byID, func(se seGHEServiceEndpointMock) {
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(404)})
		}, "no service endpoint with ID"},
		"api error by id": {byID, func(se seGHEServiceEndpointMock) {
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, errors.New("kaboom"))
		}, "kaboom"},
		"wrong type": {byID, func(se seGHEServiceEndpointMock) {
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(wrongType, nil)
		}, `"github"`},
		"no match by name": {byName, func(se seGHEServiceEndpointMock) {
			se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), gomock.Any()).Return(&[]serviceendpoint.ServiceEndpoint{}, nil)
		}, "found in project"},
		"api error by name": {byName, func(se seGHEServiceEndpointMock) {
			se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), gomock.Any()).Return(nil, errors.New("kaboom"))
		}, "kaboom"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resp := seGHEDataSourceRead(t, tc.cfg, tc.setup)
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tc.want)
		})
	}
}

func TestServiceEndpointGitHubEnterpriseDataSource_ExactlyOneOfIDAndName(t *testing.T) {
	ds := NewServiceEndpointGitHubEnterpriseDataSource()
	validate := func(values map[string]string) bool {
		failed := false
		for _, v := range ds.(datasource.DataSourceWithConfigValidators).ConfigValidators(context.Background()) {
			resp := &datasource.ValidateConfigResponse{}
			v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: dataSourceConfig(t, ds, values)}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}
	assert.False(t, validate(map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()}))
	assert.False(t, validate(map[string]string{"project_id": "p", "service_endpoint_name": "n"}))
	assert.True(t, validate(map[string]string{"project_id": "p"}))
	assert.True(t, validate(map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "n"}))
}

func TestServiceEndpointGitHubEnterpriseDataSource_ReadWithoutClient(t *testing.T) {
	resp := readDS(t, NewServiceEndpointGitHubEnterpriseDataSource(), map[string]string{"project_id": "p", "service_endpoint_name": "n"})
	assert.True(t, resp.Diagnostics.HasError())
}
