//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// serviceEndpointNpmObject builds a resource object (plan, state or config) for the
// npm schema: strings by attribute name, every attribute not given null.
func serviceEndpointNpmObject(t *testing.T, values map[string]string, scheme string) (resource.SchemaResponse, tftypes.Value) {
	t.Helper()
	sResp, typ := resourceSchemaAndType(t, NewServiceEndpointNpmResource())
	obj, ok := typ.(tftypes.Object)
	require.True(t, ok)
	vals := make(map[string]tftypes.Value, len(obj.AttributeTypes))
	for name, at := range obj.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	for k, v := range values {
		vals[k] = tftypes.NewValue(tftypes.String, v)
	}
	if scheme != "" {
		vals["authorization"] = tftypes.NewValue(obj.AttributeTypes["authorization"], map[string]tftypes.Value{
			"scheme": tftypes.NewValue(tftypes.String, scheme),
		})
	}
	return sResp, tftypes.NewValue(typ, vals)
}

func serviceEndpointNpmPlan(t *testing.T, values map[string]string) tfsdk.Plan {
	t.Helper()
	sResp, raw := serviceEndpointNpmObject(t, values, "")
	return tfsdk.Plan{Schema: sResp.Schema, Raw: raw}
}

func serviceEndpointNpmState(t *testing.T, values map[string]string, scheme string) tfsdk.State {
	t.Helper()
	sResp, raw := serviceEndpointNpmObject(t, values, scheme)
	return tfsdk.State{Schema: sResp.Schema, Raw: raw}
}

func serviceEndpointNpmConfig(t *testing.T, values map[string]string) tfsdk.Config {
	t.Helper()
	sResp, raw := serviceEndpointNpmObject(t, values, "")
	return tfsdk.Config{Schema: sResp.Schema, Raw: raw}
}

func serviceEndpointNpmEmptyState(t *testing.T) tfsdk.State {
	t.Helper()
	sResp, typ := resourceSchemaAndType(t, NewServiceEndpointNpmResource())
	return tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}
}

func serviceEndpointNpmWantAuth(t *testing.T, state tfsdk.State, wantScheme string) {
	t.Helper()
	var auth types.Map
	require.False(t, state.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
	assert.Equal(t, wantScheme, auth.Elements()["scheme"].(types.String).ValueString())
}

func serviceEndpointNpmTokenPlan(t *testing.T) tfsdk.Plan {
	return serviceEndpointNpmPlan(t, map[string]string{
		"project_id":            importTestProjectID.String(),
		"service_endpoint_name": "npm-ep",
		"description":           "npm desc",
		"url":                   "https://registry.example.com/",
		"access_token":          "tok-1",
	})
}

func serviceEndpointNpmBasicPlan(t *testing.T) tfsdk.Plan {
	return serviceEndpointNpmPlan(t, map[string]string{
		"project_id":            importTestProjectID.String(),
		"service_endpoint_name": "npm-ep",
		"description":           "npm desc",
		"url":                   "https://registry.example.com/",
		"username":              "alice",
		"password":              "pw-1",
	})
}

func serviceEndpointNpmAPIEndpoint(scheme string) *serviceendpoint.ServiceEndpoint {
	params := map[string]string{}
	if scheme == "UsernamePassword" {
		params["username"] = "alice"
	}
	return &serviceendpoint.ServiceEndpoint{
		Id:          &importTestEndpointID,
		Name:        converter.String("npm-ep"),
		Type:        converter.String("externalnpmregistry"),
		Description: converter.String("npm desc"),
		Url:         converter.String("https://registry.example.com/"),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String(scheme),
			Parameters: &params,
		},
	}
}

func TestServiceEndpointNpm_Metadata(t *testing.T) {
	var resp resource.MetadataResponse
	NewServiceEndpointNpmResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_serviceendpoint_npm", resp.TypeName)
}

func TestServiceEndpointNpm_Schema(t *testing.T) {
	sResp, _ := resourceSchemaAndType(t, NewServiceEndpointNpmResource())
	attrs := sResp.Schema.Attributes
	for _, n := range []string{"project_id", "service_endpoint_name", "url"} {
		assert.True(t, attrs[n].IsRequired(), n)
	}
	for _, n := range []string{"access_token", "username", "password", "description"} {
		assert.True(t, attrs[n].IsOptional(), n)
	}
	for _, n := range []string{"id", "authorization", "description"} {
		assert.True(t, attrs[n].IsComputed(), n)
	}
	for _, n := range []string{"access_token", "password"} {
		assert.True(t, attrs[n].IsSensitive(), n)
	}
	assert.False(t, attrs["username"].IsSensitive())
	_, ok := NewServiceEndpointNpmResource().(resource.ResourceWithImportState)
	assert.True(t, ok, "ResourceWithImportState")
}

func TestServiceEndpointNpm_AuthenticationValidators(t *testing.T) {
	base := map[string]string{
		"project_id":            importTestProjectID.String(),
		"service_endpoint_name": "n",
		"url":                   "https://registry.example.com/",
	}
	with := func(extra map[string]string) map[string]string {
		out := map[string]string{}
		for k, v := range base {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	cases := []struct {
		name    string
		extra   map[string]string
		wantErr bool
	}{
		{name: "token", extra: map[string]string{"access_token": "t"}},
		{name: "username and password", extra: map[string]string{"username": "u", "password": "p"}},
		{name: "no authentication", extra: nil, wantErr: true},
		{name: "token and username", extra: map[string]string{"access_token": "t", "username": "u", "password": "p"}, wantErr: true},
		{name: "token and password", extra: map[string]string{"access_token": "t", "password": "p"}, wantErr: true},
		{name: "username without password", extra: map[string]string{"username": "u"}, wantErr: true},
		{name: "password without username", extra: map[string]string{"password": "p"}, wantErr: true},
	}
	r := NewServiceEndpointNpmResource().(resource.ResourceWithConfigValidators)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			failed := false
			for _, v := range r.ConfigValidators(context.Background()) {
				resp := &resource.ValidateConfigResponse{}
				v.ValidateResource(context.Background(), resource.ValidateConfigRequest{Config: serviceEndpointNpmConfig(t, with(tc.extra))}, resp)
				failed = failed || resp.Diagnostics.HasError()
			}
			assert.Equal(t, tc.wantErr, failed)
		})
	}
}

func TestServiceEndpointNpm_AttributeValidators(t *testing.T) {
	sResp, _ := resourceSchemaAndType(t, NewServiceEndpointNpmResource())
	check := func(attr, value string) bool {
		sa, isString := sResp.Schema.Attributes[attr].(schema.StringAttribute)
		require.True(t, isString, attr)
		for _, v := range sa.Validators {
			resp := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{
				Path: path.Root(attr), ConfigValue: types.StringValue(value),
			}, resp)
			if resp.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}
	for _, ok := range []string{"http://registry.npmjs.org", "https://registry.npmjs.org/", "https://pkgs.dev.azure.com/org/_packaging/f/npm/registry/"} {
		assert.True(t, check("url", ok), "url %q must be accepted", ok)
	}
	for _, bad := range []string{"", "registry.npmjs.org", "ftp://registry.npmjs.org", "https://", "https:// spaced.example.com"} {
		assert.False(t, check("url", bad), "url %q must be rejected", bad)
	}
	assert.True(t, check("project_id", importTestProjectID.String()))
	assert.False(t, check("project_id", "my project"))
	assert.False(t, check("service_endpoint_name", "   "))
	assert.True(t, check("service_endpoint_name", "name"))
	assert.False(t, check("access_token", " "))
	assert.False(t, check("password", ""))
	assert.False(t, check("username", ""))
	long := make([]byte, 1025)
	for i := range long {
		long[i] = 'a'
	}
	assert.False(t, check("description", string(long)))
	assert.True(t, check("description", string(long[:1024])))
}

func TestServiceEndpointNpm_CreateWithToken(t *testing.T) {
	se, _, agg := newImportMocks(t)
	// No GetServiceEndpointDetails is expected: state must come from the write's response.
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args serviceendpoint.CreateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
			ep := args.Endpoint
			assert.Equal(t, "externalnpmregistry", *ep.Type)
			assert.Equal(t, "library", *ep.Owner)
			assert.Equal(t, "npm-ep", *ep.Name)
			assert.Equal(t, "npm desc", *ep.Description)
			assert.Equal(t, "https://registry.example.com/", *ep.Url)
			assert.Equal(t, "Token", *ep.Authorization.Scheme)
			assert.Equal(t, map[string]string{"apitoken": "tok-1"}, *ep.Authorization.Parameters)
			refs := *ep.ServiceEndpointProjectReferences
			require.Len(t, refs, 1)
			assert.Equal(t, importTestProjectID, *refs[0].ProjectReference.Id)
			assert.Equal(t, "npm-ep", *refs[0].Name)
			return serviceEndpointNpmAPIEndpoint("Token"), nil
		},
	)
	r := endpointResourceWithClient(serviceEndpointNpmSpec(), agg)

	resp := &resource.CreateResponse{State: serviceEndpointNpmEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: serviceEndpointNpmTokenPlan(t)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, importTestEndpointID.String(), stringAttr(t, resp.State, "id").ValueString())
	assert.Equal(t, "tok-1", stringAttr(t, resp.State, "access_token").ValueString())
	assert.True(t, stringAttr(t, resp.State, "username").IsNull())
	serviceEndpointNpmWantAuth(t, resp.State, "Token")
}

func TestServiceEndpointNpm_CreateWithUsernamePassword(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args serviceendpoint.CreateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
			assert.Equal(t, "UsernamePassword", *args.Endpoint.Authorization.Scheme)
			assert.Equal(t, map[string]string{"username": "alice", "password": "pw-1"}, *args.Endpoint.Authorization.Parameters)
			return serviceEndpointNpmAPIEndpoint("UsernamePassword"), nil
		},
	)
	r := endpointResourceWithClient(serviceEndpointNpmSpec(), agg)

	resp := &resource.CreateResponse{State: serviceEndpointNpmEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: serviceEndpointNpmBasicPlan(t)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "alice", stringAttr(t, resp.State, "username").ValueString())
	assert.Equal(t, "pw-1", stringAttr(t, resp.State, "password").ValueString())
	assert.True(t, stringAttr(t, resp.State, "access_token").IsNull())
	serviceEndpointNpmWantAuth(t, resp.State, "UsernamePassword")
}

func TestServiceEndpointNpm_CreateErrors(t *testing.T) {
	cases := map[string]struct {
		created *serviceendpoint.ServiceEndpoint
		err     error
		want    string
	}{
		"api error":  {err: errors.New("kaboom"), want: "kaboom"},
		"empty body": {created: nil, want: "no ID"},
		"no id":      {created: &serviceendpoint.ServiceEndpoint{Name: converter.String("x")}, want: "no ID"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(tc.created, tc.err)
			r := endpointResourceWithClient(serviceEndpointNpmSpec(), agg)
			resp := &resource.CreateResponse{State: serviceEndpointNpmEmptyState(t)}
			r.Create(context.Background(), resource.CreateRequest{Plan: serviceEndpointNpmTokenPlan(t)}, resp)
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tc.want)
			assert.True(t, resp.State.Raw.IsNull(), "a failed create must leave no state")
		})
	}
}

func TestServiceEndpointNpm_CreateWithoutAuthenticationIsRejectedBeforeTheAPI(t *testing.T) {
	_, _, agg := newImportMocks(t) // any API call fails the test
	r := endpointResourceWithClient(serviceEndpointNpmSpec(), agg)
	plan := serviceEndpointNpmPlan(t, map[string]string{
		"project_id": importTestProjectID.String(), "service_endpoint_name": "n", "url": "https://r.example.com", "description": "d",
	})
	resp := &resource.CreateResponse{State: serviceEndpointNpmEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

// TestServiceEndpointNpm_UpdateDoesNotTrustAReadAfterTheWrite covers the service's eventual
// consistency: after the update a read would still show the old name, and the update
// must neither issue one nor lose the new values.
func TestServiceEndpointNpm_UpdateDoesNotTrustAReadAfterTheWrite(t *testing.T) {
	se, _, agg := newImportMocks(t)
	// A GetServiceEndpointDetails call is not expected (the mock would fail the test); if it
	// were issued it would return the stale object.
	se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args serviceendpoint.UpdateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
			assert.Equal(t, importTestEndpointID, *args.EndpointId)
			assert.Equal(t, importTestEndpointID, *args.Endpoint.Id)
			assert.Equal(t, "renamed", *args.Endpoint.Name)
			assert.Equal(t, "https://registry.example.com/2", *args.Endpoint.Url)
			assert.Equal(t, "Token", *args.Endpoint.Authorization.Scheme)
			assert.Equal(t, map[string]string{"apitoken": "tok-2"}, *args.Endpoint.Authorization.Parameters)
			return &serviceendpoint.ServiceEndpoint{
				Name: converter.String("renamed"), Description: converter.String("npm desc"),
				Url: converter.String("https://registry.example.com/2"),
			}, nil
		},
	)
	r := endpointResourceWithClient(serviceEndpointNpmSpec(), agg)

	prior := serviceEndpointNpmState(t, map[string]string{
		"id": importTestEndpointID.String(), "project_id": importTestProjectID.String(),
		"service_endpoint_name": "npm-ep", "description": "npm desc",
		"url": "https://registry.example.com/", "access_token": "tok-1",
	}, "Token")
	plan := serviceEndpointNpmPlan(t, map[string]string{
		"id": importTestEndpointID.String(), "project_id": importTestProjectID.String(),
		"service_endpoint_name": "renamed", "description": "npm desc",
		"url": "https://registry.example.com/2", "access_token": "tok-2",
	})
	resp := &resource.UpdateResponse{State: prior}
	r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: prior}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "renamed", stringAttr(t, resp.State, "service_endpoint_name").ValueString())
	assert.Equal(t, "https://registry.example.com/2", stringAttr(t, resp.State, "url").ValueString())
	assert.Equal(t, "tok-2", stringAttr(t, resp.State, "access_token").ValueString())
	assert.Equal(t, importTestEndpointID.String(), stringAttr(t, resp.State, "id").ValueString())
}

func TestServiceEndpointNpm_UpdateSwitchesScheme(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args serviceendpoint.UpdateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
			assert.Equal(t, "UsernamePassword", *args.Endpoint.Authorization.Scheme)
			return nil, nil // an empty body: the plan stands
		},
	)
	r := endpointResourceWithClient(serviceEndpointNpmSpec(), agg)

	prior := serviceEndpointNpmState(t, map[string]string{
		"id": importTestEndpointID.String(), "project_id": importTestProjectID.String(),
		"service_endpoint_name": "npm-ep", "description": "npm desc",
		"url": "https://registry.example.com/", "access_token": "tok-1",
	}, "Token")
	plan := serviceEndpointNpmPlan(t, map[string]string{
		"id": importTestEndpointID.String(), "project_id": importTestProjectID.String(),
		"service_endpoint_name": "npm-ep", "description": "npm desc",
		"url": "https://registry.example.com/", "username": "alice", "password": "pw",
	})
	resp := &resource.UpdateResponse{State: prior}
	r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: prior}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	serviceEndpointNpmWantAuth(t, resp.State, "UsernamePassword")
	assert.Equal(t, "npm-ep", stringAttr(t, resp.State, "service_endpoint_name").ValueString())
}

func TestServiceEndpointNpm_UpdateError(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).Return(nil, errors.New("kaboom"))
	r := endpointResourceWithClient(serviceEndpointNpmSpec(), agg)
	prior := serviceEndpointNpmState(t, map[string]string{
		"id": importTestEndpointID.String(), "project_id": importTestProjectID.String(),
		"service_endpoint_name": "npm-ep", "description": "d", "url": "https://r.example.com", "access_token": "t",
	}, "Token")
	resp := &resource.UpdateResponse{State: prior}
	r.Update(context.Background(), resource.UpdateRequest{Plan: tfsdk.Plan{Schema: prior.Schema, Raw: prior.Raw}, State: prior}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "kaboom")
}

func TestServiceEndpointNpm_ReadRefreshesFromTheAPI(t *testing.T) {
	se, _, agg := newImportMocks(t)
	ep := serviceEndpointNpmAPIEndpoint("UsernamePassword")
	ep.Name = converter.String("changed-outside")
	ep.Description = converter.String("outside desc")
	ep.Url = converter.String("https://other.example.com/")
	(*ep.Authorization.Parameters)["username"] = "bob"
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
		EndpointId: &importTestEndpointID, Project: converter.String(importTestProjectID.String()),
	}).Return(ep, nil)
	r := endpointResourceWithClient(serviceEndpointNpmSpec(), agg)

	state := serviceEndpointNpmState(t, map[string]string{
		"id": importTestEndpointID.String(), "project_id": importTestProjectID.String(),
		"service_endpoint_name": "npm-ep", "description": "npm desc", "url": "https://registry.example.com/",
		"username": "alice", "password": "pw-1",
	}, "UsernamePassword")
	read := runReadFrom(t, r, state)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	assert.Equal(t, "changed-outside", stringAttr(t, read.State, "service_endpoint_name").ValueString())
	assert.Equal(t, "outside desc", stringAttr(t, read.State, "description").ValueString())
	assert.Equal(t, "https://other.example.com/", stringAttr(t, read.State, "url").ValueString())
	assert.Equal(t, "bob", stringAttr(t, read.State, "username").ValueString())
	assert.Equal(t, "pw-1", stringAttr(t, read.State, "password").ValueString(), "the API never returns the password: state keeps it")
}

func TestServiceEndpointNpm_ReadKeepsTheTokenAndLeavesUsernameNullForTokenScheme(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(serviceEndpointNpmAPIEndpoint("Token"), nil)
	r := endpointResourceWithClient(serviceEndpointNpmSpec(), agg)
	state := serviceEndpointNpmState(t, map[string]string{
		"id": importTestEndpointID.String(), "project_id": importTestProjectID.String(),
		"service_endpoint_name": "npm-ep", "description": "npm desc", "url": "https://registry.example.com/",
		"access_token": "tok-1",
	}, "Token")
	read := runReadFrom(t, r, state)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	assert.Equal(t, "tok-1", stringAttr(t, read.State, "access_token").ValueString())
	assert.True(t, stringAttr(t, read.State, "username").IsNull())
	serviceEndpointNpmWantAuth(t, read.State, "Token")
}

func TestServiceEndpointNpm_ReadRemovesADeletedEndpointAndReturnsOtherErrors(t *testing.T) {
	state := func() tfsdk.State {
		return serviceEndpointNpmState(t, map[string]string{
			"id": importTestEndpointID.String(), "project_id": importTestProjectID.String(),
			"service_endpoint_name": "n", "description": "d", "url": "https://r.example.com", "access_token": "t",
		}, "Token")
	}
	for name, result := range map[string]struct {
		ep  *serviceendpoint.ServiceEndpoint
		err error
	}{
		"404":        {err: azuredevops.WrappedError{StatusCode: converter.Int(404)}},
		"empty body": {},
	} {
		t.Run(name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(result.ep, result.err)
			read := runReadFrom(t, endpointResourceWithClient(serviceEndpointNpmSpec(), agg), state())
			require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
			assert.True(t, read.State.Raw.IsNull())
		})
	}
	t.Run("500", func(t *testing.T) {
		se, _, agg := newImportMocks(t)
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).
			Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("server error")})
		read := runReadFrom(t, endpointResourceWithClient(serviceEndpointNpmSpec(), agg), state())
		assert.True(t, read.Diagnostics.HasError(), "a 500 must never be treated as gone")
		assert.False(t, read.State.Raw.IsNull())
	})
}

func TestServiceEndpointNpm_ImportThenRead(t *testing.T) {
	for scheme, wantUser := range map[string]string{"Token": "", "UsernamePassword": "alice"} {
		t.Run(scheme, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID, Project: converter.String(importTestProjectID.String()),
			}).Return(serviceEndpointNpmAPIEndpoint(scheme), nil)
			r := endpointResourceWithClient(serviceEndpointNpmSpec(), agg)

			imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
			read := runReadFrom(t, r, imp.State)
			require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
			require.False(t, read.State.Raw.IsNull())

			for attr, want := range map[string]string{
				"project_id": importTestProjectID.String(), "id": importTestEndpointID.String(),
				"service_endpoint_name": "npm-ep", "description": "npm desc", "url": "https://registry.example.com/",
			} {
				assert.Equal(t, want, stringAttr(t, read.State, attr).ValueString(), attr)
			}
			if wantUser == "" {
				assert.True(t, stringAttr(t, read.State, "username").IsNull())
			} else {
				assert.Equal(t, wantUser, stringAttr(t, read.State, "username").ValueString())
			}
			for _, secret := range []string{"access_token", "password"} {
				assert.True(t, stringAttr(t, read.State, secret).IsNull(), "%s is never returned by the API", secret)
			}
			serviceEndpointNpmWantAuth(t, read.State, scheme)
		})
	}
}

func TestServiceEndpointNpm_ImportResolvesProjectNameAndRejectsBadIDs(t *testing.T) {
	_, co, agg := newImportMocks(t)
	co.EXPECT().GetProject(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args core.GetProjectArgs) (*core.TeamProject, error) {
			assert.Equal(t, "my project", *args.ProjectId)
			return &core.TeamProject{Id: &importTestProjectID}, nil
		},
	)
	r := endpointResourceWithClient(serviceEndpointNpmSpec(), agg)
	imp := runImport(t, r, "my project/"+importTestEndpointID.String())
	require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
	assert.Equal(t, importTestProjectID.String(), stringAttr(t, imp.State, "project_id").ValueString())

	for _, bad := range []string{"", importTestEndpointID.String(), "p/not-a-uuid", "p/" + importTestEndpointID.String() + "/x"} {
		assert.True(t, runImport(t, r, bad).Diagnostics.HasError(), "id %q", bad)
	}
}

func TestServiceEndpointNpm_Delete(t *testing.T) {
	state := serviceEndpointNpmState(t, map[string]string{
		"id": importTestEndpointID.String(), "project_id": importTestProjectID.String(),
		"service_endpoint_name": "n", "description": "d", "url": "https://r.example.com", "access_token": "t",
	}, "Token")
	run := func(t *testing.T, err error) *resource.DeleteResponse {
		se, _, agg := newImportMocks(t)
		se.EXPECT().DeleteServiceEndpoint(gomock.Any(), serviceendpoint.DeleteServiceEndpointArgs{
			EndpointId: &importTestEndpointID, ProjectIds: &[]string{importTestProjectID.String()},
		}).Return(err)
		resp := &resource.DeleteResponse{State: state}
		(endpointResourceWithClient(serviceEndpointNpmSpec(), agg)).Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
		return resp
	}
	assert.False(t, run(t, nil).Diagnostics.HasError())
	assert.False(t, run(t, azuredevops.WrappedError{StatusCode: converter.Int(404)}).Diagnostics.HasError(), "already gone is a success")
	assert.True(t, run(t, errors.New("kaboom")).Diagnostics.HasError())
}

func TestServiceEndpointNpm_OperationsWithoutClient(t *testing.T) {
	r := NewServiceEndpointNpmResource()
	state := serviceEndpointNpmEmptyState(t)
	create := &resource.CreateResponse{State: state}
	r.Create(context.Background(), resource.CreateRequest{Plan: serviceEndpointNpmTokenPlan(t)}, create)
	assert.True(t, create.Diagnostics.HasError())
	read := runReadFrom(t, r, state)
	assert.True(t, read.Diagnostics.HasError())
}
