//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"errors"
	"testing"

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

func nuGetTestResource(c *client.AggregatedClient) *endpointResource {
	return endpointResourceWithClient(serviceEndpointNuGetSpec(), c)
}

func nuGetTestEndpoint(scheme string, params map[string]string) *serviceendpoint.ServiceEndpoint {
	return &serviceendpoint.ServiceEndpoint{
		Id:          &importTestEndpointID,
		Name:        converter.String("ep-nuget"),
		Description: converter.String("nuget desc"),
		Type:        converter.String(serviceEndpointNuGetType),
		Url:         converter.String("https://nuget.example.com/v3/index.json"),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String(scheme),
			Parameters: &params,
		},
	}
}

func nuGetImportID() string {
	return importTestProjectID.String() + "/" + importTestEndpointID.String()
}

func TestServiceEndpointNuGet_ImplementsImportState(t *testing.T) {
	_, ok := NewServiceEndpointNuGetResource().(resource.ResourceWithImportState)
	assert.True(t, ok)
}

func TestServiceEndpointNuGet_ImportThenRead(t *testing.T) {
	cases := map[string]struct {
		endpoint *serviceendpoint.ServiceEndpoint
		want     map[string]string
		wantNull []string
	}{
		"api key": {
			endpoint: nuGetTestEndpoint("None", map[string]string{}),
			want:     map[string]string{"authorization.scheme": "None"},
			wantNull: []string{"api_key", "personal_access_token", "username", "password"},
		},
		"personal access token": {
			endpoint: nuGetTestEndpoint("Token", map[string]string{}),
			want:     map[string]string{"authorization.scheme": "Token"},
			wantNull: []string{"api_key", "personal_access_token", "username", "password"},
		},
		"username and password": {
			endpoint: nuGetTestEndpoint("UsernamePassword", map[string]string{"username": "alice"}),
			want:     map[string]string{"authorization.scheme": "UsernamePassword", "username": "alice"},
			wantNull: []string{"api_key", "personal_access_token", "password"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String(importTestProjectID.String()),
			}).Return(tc.endpoint, nil)
			r := nuGetTestResource(agg)

			imp := runImport(t, r, nuGetImportID())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
			read := runReadFrom(t, r, imp.State)
			require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
			require.False(t, read.State.Raw.IsNull())

			assert.Equal(t, importTestProjectID.String(), stringAttr(t, read.State, "project_id").ValueString())
			assert.Equal(t, importTestEndpointID.String(), stringAttr(t, read.State, "id").ValueString())
			assert.Equal(t, "ep-nuget", stringAttr(t, read.State, "service_endpoint_name").ValueString())
			assert.Equal(t, "nuget desc", stringAttr(t, read.State, "description").ValueString())
			assert.Equal(t, "https://nuget.example.com/v3/index.json", stringAttr(t, read.State, "feed_url").ValueString())
			var auth types.Map
			require.False(t, read.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
			assert.Equal(t, tc.want["authorization.scheme"], auth.Elements()["scheme"].(types.String).ValueString())
			if u, ok := tc.want["username"]; ok {
				assert.Equal(t, u, stringAttr(t, read.State, "username").ValueString())
			}
			for _, attr := range tc.wantNull {
				assert.True(t, stringAttr(t, read.State, attr).IsNull(), "%s must stay null: the API never returns it", attr)
			}
		})
	}
}

func TestServiceEndpointNuGet_ImportResolvesProjectName(t *testing.T) {
	_, co, agg := newImportMocks(t)
	co.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	imp := runImport(t, nuGetTestResource(agg), "some project/"+importTestEndpointID.String())
	require.True(t, imp.Diagnostics.HasError())
	assert.Contains(t, imp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestServiceEndpointNuGet_ImportRejectsBadInput(t *testing.T) {
	_, _, agg := newImportMocks(t) // any API call fails the test
	r := nuGetTestResource(agg)
	for _, bad := range []string{"", importTestEndpointID.String(), "p/not-a-uuid", "p/" + importTestEndpointID.String() + "/x"} {
		assert.True(t, runImport(t, r, bad).Diagnostics.HasError(), "id %q", bad)
	}
}

func TestServiceEndpointNuGet_ReadRemovesDeletedEndpoint(t *testing.T) {
	for name, tc := range map[string]struct {
		ep  *serviceendpoint.ServiceEndpoint
		err error
	}{
		"404":        {err: azuredevops.WrappedError{StatusCode: converter.Int(404)}},
		"empty body": {},
	} {
		t.Run(name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(tc.ep, tc.err)
			r := nuGetTestResource(agg)
			imp := runImport(t, r, nuGetImportID())
			require.False(t, imp.Diagnostics.HasError())
			read := runReadFrom(t, r, imp.State)
			require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
			assert.True(t, read.State.Raw.IsNull(), "a deleted endpoint must be removed from state")
		})
	}
}

func TestServiceEndpointNuGet_ReadReturnsOtherErrors(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).
		Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("server error")})
	r := nuGetTestResource(agg)
	imp := runImport(t, r, nuGetImportID())
	require.False(t, imp.Diagnostics.HasError())
	read := runReadFrom(t, r, imp.State)
	assert.True(t, read.Diagnostics.HasError(), "a 500 must be a diagnostic, never treated as gone")
	assert.False(t, read.State.Raw.IsNull())
}

// nuGetResourceConfig builds a resource config with the given string values and every other attribute null.
func nuGetResourceConfig(t *testing.T, values map[string]string) tfsdk.Config {
	t.Helper()
	sResp, typ := resourceSchemaAndType(t, NewServiceEndpointNuGetResource())
	obj, ok := typ.(tftypes.Object)
	require.True(t, ok)
	vals := make(map[string]tftypes.Value, len(obj.AttributeTypes))
	for name, at := range obj.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	for k, v := range values {
		vals[k] = tftypes.NewValue(tftypes.String, v)
	}
	return tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)}
}

func TestServiceEndpointNuGet_AuthenticationValidators(t *testing.T) {
	base := map[string]string{"project_id": "p", "service_endpoint_name": "n", "feed_url": "https://f.example.com"}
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
	cases := map[string]struct {
		cfg     map[string]string
		wantErr bool
	}{
		"api key":                      {cfg: with(map[string]string{"api_key": "k"})},
		"personal access token":        {cfg: with(map[string]string{"personal_access_token": "t"})},
		"username and password":        {cfg: with(map[string]string{"username": "u", "password": "p"})},
		"no authentication":            {cfg: with(nil), wantErr: true},
		"username without password":    {cfg: with(map[string]string{"username": "u"}), wantErr: true},
		"password without username":    {cfg: with(map[string]string{"api_key": "k", "password": "p"}), wantErr: true},
		"api key and token":            {cfg: with(map[string]string{"api_key": "k", "personal_access_token": "t"}), wantErr: true},
		"api key and username/passwd":  {cfg: with(map[string]string{"api_key": "k", "username": "u", "password": "p"}), wantErr: true},
		"token and username/password":  {cfg: with(map[string]string{"personal_access_token": "t", "username": "u", "password": "p"}), wantErr: true},
		"all three authentication set": {cfg: with(map[string]string{"api_key": "k", "personal_access_token": "t", "username": "u", "password": "p"}), wantErr: true},
	}
	r := NewServiceEndpointNuGetResource().(resource.ResourceWithConfigValidators)
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			failed := false
			for _, v := range r.ConfigValidators(context.Background()) {
				resp := &resource.ValidateConfigResponse{}
				v.ValidateResource(context.Background(), resource.ValidateConfigRequest{Config: nuGetResourceConfig(t, tc.cfg)}, resp)
				failed = failed || resp.Diagnostics.HasError()
			}
			assert.Equal(t, tc.wantErr, failed)
		})
	}
}

func TestServiceEndpointNuGet_BuildEndpointAuthentication(t *testing.T) {
	str := types.StringValue
	cases := map[string]struct {
		model      endpointValues
		wantScheme string
		wantParams map[string]string
	}{
		"api key": {
			model:      endpointValues{"api_key": str("k"), "personal_access_token": types.StringNull(), "username": types.StringNull(), "password": types.StringNull()},
			wantScheme: "None", wantParams: map[string]string{"nugetkey": "k"},
		},
		"personal access token": {
			model:      endpointValues{"api_key": types.StringNull(), "personal_access_token": str("t"), "username": types.StringNull(), "password": types.StringNull()},
			wantScheme: "Token", wantParams: map[string]string{"apitoken": "t"},
		},
		"username and password": {
			model:      endpointValues{"api_key": types.StringNull(), "personal_access_token": types.StringNull(), "username": str("u"), "password": str("p")},
			wantScheme: "UsernamePassword", wantParams: map[string]string{"username": "u", "password": "p"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			model := tc.model.
				with("service_endpoint_name", str("n")).
				with("feed_url", str("https://f.example.com")).
				with("description", str("d"))
			ep, scheme, err := buildEndpointForTest(serviceEndpointNuGetSpec(), model)
			require.NoError(t, err)
			assert.Equal(t, tc.wantScheme, scheme)
			require.NotNil(t, ep.Authorization)
			assert.Equal(t, tc.wantScheme, *ep.Authorization.Scheme)
			assert.Equal(t, tc.wantParams, *ep.Authorization.Parameters)
			assert.Equal(t, serviceEndpointNuGetType, *ep.Type)
		})
	}
}

// nuGetPlan builds a plan with the id and authorization unknown, as Terraform sends it to Create.
func nuGetPlan(t *testing.T, r resource.Resource, id string, values map[string]string) tfsdk.Plan {
	t.Helper()
	sResp, typ := resourceSchemaAndType(t, r)
	obj := typ.(tftypes.Object)
	vals := make(map[string]tftypes.Value, len(obj.AttributeTypes))
	for name, at := range obj.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	vals["authorization"] = tftypes.NewValue(obj.AttributeTypes["authorization"], tftypes.UnknownValue)
	vals["id"] = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
	if id != "" {
		vals["id"] = tftypes.NewValue(tftypes.String, id)
	}
	for k, v := range values {
		vals[k] = tftypes.NewValue(tftypes.String, v)
	}
	return tfsdk.Plan{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)}
}

var nuGetPlanValues = map[string]string{
	"project_id":            importTestProjectID.String(),
	"service_endpoint_name": "renamed",
	"description":           "d",
	"feed_url":              "https://nuget.example.com/v3/index.json",
	"api_key":               "k",
}

// The service is eventually consistent after a write: Create and Update build
// state from the plan and the write's own response and never read back (the mock
// has no GetServiceEndpointDetails expectation, so a read-back fails the test).
func TestServiceEndpointNuGet_CreateUsesWriteResponseNotReadBack(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args serviceendpoint.CreateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
			assert.Equal(t, "renamed", *args.Endpoint.Name)
			return &serviceendpoint.ServiceEndpoint{Id: &importTestEndpointID, Name: converter.String("renamed")}, nil
		},
	)
	r := nuGetTestResource(agg)
	sResp, typ := resourceSchemaAndType(t, r)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: nuGetPlan(t, r, "", nuGetPlanValues)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, importTestEndpointID.String(), stringAttr(t, resp.State, "id").ValueString())
	assert.Equal(t, "renamed", stringAttr(t, resp.State, "service_endpoint_name").ValueString())
}

func TestServiceEndpointNuGet_UpdateUsesPlanNotReadBack(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args serviceendpoint.UpdateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
			assert.Equal(t, importTestEndpointID, *args.EndpointId)
			// A stale read of the old name must never reach state.
			return &serviceendpoint.ServiceEndpoint{Id: &importTestEndpointID, Name: converter.String("old-name")}, nil
		},
	)
	r := nuGetTestResource(agg)
	sResp, typ := resourceSchemaAndType(t, r)
	prior := nuGetPlan(t, r, importTestEndpointID.String(), map[string]string{
		"project_id": importTestProjectID.String(), "service_endpoint_name": "old-name", "feed_url": "https://nuget.example.com/v3/index.json",
	})
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  nuGetPlan(t, r, importTestEndpointID.String(), nuGetPlanValues),
		State: tfsdk.State{Schema: prior.Schema, Raw: prior.Raw},
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "renamed", stringAttr(t, resp.State, "service_endpoint_name").ValueString())
	assert.Equal(t, importTestEndpointID.String(), stringAttr(t, resp.State, "id").ValueString())
}

// ── data source ───────────────────────────────────────────────────────────────

func nuGetDataSourceReadValues() map[string]string {
	return map[string]string{
		"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-nuget",
		"description": "nuget desc", "feed_url": "https://nuget.example.com/v3/index.json", "username": "alice",
	}
}

func TestServiceEndpointNuGetDataSource_Schema(t *testing.T) {
	ds := NewServiceEndpointNuGetDataSource()
	sResp, _ := dataSourceSchemaAndType(t, ds)
	attrs := sResp.Schema.Attributes
	assert.True(t, attrs["project_id"].IsRequired())
	for _, n := range []string{"service_endpoint_id", "service_endpoint_name"} {
		assert.True(t, attrs[n].IsOptional(), n)
		assert.True(t, attrs[n].IsComputed(), n)
	}
	for _, n := range []string{"description", "feed_url", "username", "authorization"} {
		assert.True(t, attrs[n].IsComputed(), n)
		assert.False(t, attrs[n].IsOptional(), n)
	}
	for _, n := range []string{"api_key", "personal_access_token", "password"} {
		_, present := attrs[n]
		assert.False(t, present, "the API never returns %s, so the data source must not expose it", n)
	}
	var meta datasource.MetadataResponse
	ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_serviceendpoint_nuget", meta.TypeName)
}

func TestServiceEndpointNuGetDataSource_ExactlyOneOfIDAndName(t *testing.T) {
	ds := NewServiceEndpointNuGetDataSource()
	failed := func(values map[string]string) bool {
		bad := false
		for _, v := range ds.(datasource.DataSourceWithConfigValidators).ConfigValidators(context.Background()) {
			resp := &datasource.ValidateConfigResponse{}
			v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: dataSourceConfig(t, ds, values)}, resp)
			bad = bad || resp.Diagnostics.HasError()
		}
		return bad
	}
	assert.False(t, failed(map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()}))
	assert.False(t, failed(map[string]string{"project_id": "p", "service_endpoint_name": "n"}))
	assert.True(t, failed(map[string]string{"project_id": "p"}))
	assert.True(t, failed(map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "n"}))
}

func TestServiceEndpointNuGetDataSource_ReadByID(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
		EndpointId: &importTestEndpointID,
		Project:    converter.String("some project"),
	}).Return(nuGetTestEndpoint("UsernamePassword", map[string]string{"username": "alice"}), nil)
	ds := endpointDataSourceWithClient(serviceEndpointNuGetSpec(), agg)

	resp := readDS(t, ds, map[string]string{"project_id": "some project", "service_endpoint_id": importTestEndpointID.String()})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "some project", stringAttr(t, resp.State, "project_id").ValueString())
	for attr, want := range nuGetDataSourceReadValues() {
		assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
	}
	var auth types.Map
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
	assert.Equal(t, "UsernamePassword", auth.Elements()["scheme"].(types.String).ValueString())
}

func TestServiceEndpointNuGetDataSource_ReadByName(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), serviceendpoint.GetServiceEndpointsByNamesArgs{
		Project:       converter.String("p"),
		EndpointNames: &[]string{"the-name"},
		Type:          converter.String(serviceEndpointNuGetType),
	}).Return(&[]serviceendpoint.ServiceEndpoint{*nuGetTestEndpoint("None", map[string]string{})}, nil)
	ds := endpointDataSourceWithClient(serviceEndpointNuGetSpec(), agg)

	resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_name": "the-name"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, importTestEndpointID.String(), stringAttr(t, resp.State, "service_endpoint_id").ValueString())
	assert.Equal(t, "https://nuget.example.com/v3/index.json", stringAttr(t, resp.State, "feed_url").ValueString())
	assert.Equal(t, "", stringAttr(t, resp.State, "username").ValueString())
}

func TestServiceEndpointNuGetDataSource_Errors(t *testing.T) {
	byID := map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()}
	wrongType := nuGetTestEndpoint("None", map[string]string{})
	wrongType.Type = converter.String("someothertype")

	cases := map[string]struct {
		cfg   map[string]string
		setup func(se *azdosdkmocks.MockServiceendpointClient)
		want  string
	}{
		"invalid id": {
			cfg:   map[string]string{"project_id": "p", "service_endpoint_id": "nope"},
			setup: func(*azdosdkmocks.MockServiceendpointClient) {},
			want:  "invalid service endpoint ID",
		},
		"404 by id": {
			cfg: byID,
			setup: func(se *azdosdkmocks.MockServiceendpointClient) {
				se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(404)})
			},
			want: "no service endpoint with ID",
		},
		"api error by id": {
			cfg: byID,
			setup: func(se *azdosdkmocks.MockServiceendpointClient) {
				se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, errors.New("kaboom"))
			},
			want: "kaboom",
		},
		"wrong type by id": {
			cfg: byID,
			setup: func(se *azdosdkmocks.MockServiceendpointClient) {
				se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(wrongType, nil)
			},
			want: "someothertype",
		},
		"no match by name": {
			cfg: map[string]string{"project_id": "p", "service_endpoint_name": "n"},
			setup: func(se *azdosdkmocks.MockServiceendpointClient) {
				se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), gomock.Any()).Return(&[]serviceendpoint.ServiceEndpoint{}, nil)
			},
			want: "found in project",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			c.setup(se)
			resp := readDS(t, endpointDataSourceWithClient(serviceEndpointNuGetSpec(), agg), c.cfg)
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), c.want)
		})
	}
}

func TestServiceEndpointNuGetDataSource_UnconfiguredProvider(t *testing.T) {
	resp := readDS(t, newEndpointDataSource(serviceEndpointNuGetSpec()), map[string]string{"project_id": "p", "service_endpoint_name": "n"})
	assert.True(t, resp.Diagnostics.HasError())
}
