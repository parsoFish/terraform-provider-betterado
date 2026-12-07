//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	externalTFSTestURL  = "https://tfs.example.com/DefaultCollection"
	externalTFSTestName = "ep-externaltfs"
)

func externalTFSTestEndpoint(scheme string, params map[string]string) *serviceendpoint.ServiceEndpoint {
	return &serviceendpoint.ServiceEndpoint{
		Id:          &importTestEndpointID,
		Name:        converter.String(externalTFSTestName),
		Type:        converter.String("externaltfs"),
		Description: converter.String("tfs desc"),
		Url:         converter.String(externalTFSTestURL),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String(scheme),
			Parameters: &params,
		},
	}
}

func externalTFSNewResource(agg *client.AggregatedClient) *ServiceEndpointExternalTFSResource {
	return &ServiceEndpointExternalTFSResource{client: agg}
}

// externalTFSRaw builds a raw object value for the resource schema: every
// attribute is null unless given, and each auth block is an empty list unless given.
func externalTFSRaw(t *testing.T, r resource.Resource, vals map[string]tftypes.Value) (resource.SchemaResponse, tftypes.Value) {
	t.Helper()
	sResp, typ := resourceSchemaAndType(t, r)
	obj, ok := typ.(tftypes.Object)
	require.True(t, ok)
	all := make(map[string]tftypes.Value, len(obj.AttributeTypes))
	for name, at := range obj.AttributeTypes {
		if lt, isList := at.(tftypes.List); isList {
			all[name] = tftypes.NewValue(lt, []tftypes.Value{})
			continue
		}
		all[name] = tftypes.NewValue(at, nil)
	}
	for k, v := range vals {
		all[k] = v
	}
	return sResp, tftypes.NewValue(typ, all)
}

func externalTFSBlock(t *testing.T, r resource.Resource, block string, fields map[string]string) tftypes.Value {
	t.Helper()
	_, typ := resourceSchemaAndType(t, r)
	lt, ok := typ.(tftypes.Object).AttributeTypes[block].(tftypes.List)
	require.True(t, ok, block)
	ot, ok := lt.ElementType.(tftypes.Object)
	require.True(t, ok, block)
	elem := make(map[string]tftypes.Value, len(ot.AttributeTypes))
	for name, at := range ot.AttributeTypes {
		elem[name] = tftypes.NewValue(at, nil)
	}
	for k, v := range fields {
		elem[k] = tftypes.NewValue(tftypes.String, v)
	}
	return tftypes.NewValue(lt, []tftypes.Value{tftypes.NewValue(ot, elem)})
}

func externalTFSPlanValues(t *testing.T, r resource.Resource, id *string, auth map[string]tftypes.Value) map[string]tftypes.Value {
	t.Helper()
	_, typ := resourceSchemaAndType(t, r)
	obj := typ.(tftypes.Object)
	vals := map[string]tftypes.Value{
		"project_id":            tftypes.NewValue(tftypes.String, importTestProjectID.String()),
		"service_endpoint_name": tftypes.NewValue(tftypes.String, externalTFSTestName),
		"description":           tftypes.NewValue(tftypes.String, "tfs desc"),
		"connection_url":        tftypes.NewValue(tftypes.String, externalTFSTestURL),
		"authorization":         tftypes.NewValue(obj.AttributeTypes["authorization"], tftypes.UnknownValue),
		"id":                    tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
	}
	if id != nil {
		vals["id"] = tftypes.NewValue(tftypes.String, *id)
	}
	for k, v := range auth {
		vals[k] = v
	}
	return vals
}

func TestExternalTFS_SchemaHasBothAuthBlocks(t *testing.T) {
	sResp, _ := resourceSchemaAndType(t, NewServiceEndpointExternalTFSResource())
	for _, name := range []string{"auth_personal", "auth_basic"} {
		_, isBlock := sResp.Schema.Blocks[name].(schema.ListNestedBlock)
		assert.True(t, isBlock, "%s must be a block so it can be written as `%s { ... }`", name, name)
		_, isAttr := sResp.Schema.Attributes[name]
		assert.False(t, isAttr, name)
	}
	basic := sResp.Schema.Blocks["auth_basic"].(schema.ListNestedBlock).NestedObject.Attributes
	assert.True(t, basic["username"].IsRequired())
	assert.False(t, basic["username"].IsSensitive())
	assert.True(t, basic["password"].IsRequired())
	assert.True(t, basic["password"].IsSensitive())
}

func TestExternalTFS_ValidateConfigRequiresExactlyOneAuthBlock(t *testing.T) {
	r := NewServiceEndpointExternalTFSResource()
	pat := externalTFSBlock(t, r, "auth_personal", map[string]string{"personal_access_token": "tok"})
	basic := externalTFSBlock(t, r, "auth_basic", map[string]string{"username": "u", "password": "p"})

	cases := map[string]struct {
		auth    map[string]tftypes.Value
		wantErr bool
	}{
		"personal only": {auth: map[string]tftypes.Value{"auth_personal": pat}},
		"basic only":    {auth: map[string]tftypes.Value{"auth_basic": basic}},
		"neither":       {auth: nil, wantErr: true},
		"both":          {auth: map[string]tftypes.Value{"auth_personal": pat, "auth_basic": basic}, wantErr: true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			sResp, raw := externalTFSRaw(t, r, externalTFSPlanValues(t, r, nil, c.auth))
			resp := &resource.ValidateConfigResponse{}
			r.(resource.ResourceWithValidateConfig).ValidateConfig(context.Background(),
				resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: raw}}, resp)
			assert.Equal(t, c.wantErr, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		})
	}
}

func TestExternalTFS_ImportBasicThenRead(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
		EndpointId: &importTestEndpointID,
		Project:    converter.String(importTestProjectID.String()),
	}).Return(externalTFSTestEndpoint("UsernamePassword", map[string]string{"username": "alice"}), nil)

	r := externalTFSNewResource(agg)
	imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
	require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)

	read := runReadFrom(t, r, imp.State)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	for attr, want := range map[string]string{
		"project_id": importTestProjectID.String(), "id": importTestEndpointID.String(),
		"service_endpoint_name": externalTFSTestName, "description": "tfs desc", "connection_url": externalTFSTestURL,
	} {
		assert.Equal(t, want, stringAttr(t, read.State, attr).ValueString(), attr)
	}
	var basic []serviceEndpointExternalTFSAuthBasicModel
	require.False(t, read.State.GetAttribute(context.Background(), path.Root("auth_basic"), &basic).HasError())
	require.Len(t, basic, 1)
	assert.Equal(t, "alice", basic[0].Username.ValueString())
	assert.True(t, basic[0].Password.IsNull(), "the API never returns the password")
	var personal []serviceEndpointExternalTFSAuthPersonalModel
	require.False(t, read.State.GetAttribute(context.Background(), path.Root("auth_personal"), &personal).HasError())
	assert.Empty(t, personal)
	var auth types.Map
	require.False(t, read.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
	assert.Equal(t, "UsernamePassword", auth.Elements()["scheme"].(types.String).ValueString())
}

func TestExternalTFS_ImportTokenThenRead(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).
		Return(externalTFSTestEndpoint("Token", map[string]string{}), nil)

	r := externalTFSNewResource(agg)
	imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
	require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
	read := runReadFrom(t, r, imp.State)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)

	var personal []serviceEndpointExternalTFSAuthPersonalModel
	require.False(t, read.State.GetAttribute(context.Background(), path.Root("auth_personal"), &personal).HasError())
	assert.Empty(t, personal, "the token is never returned by the API")
	var basic []serviceEndpointExternalTFSAuthBasicModel
	require.False(t, read.State.GetAttribute(context.Background(), path.Root("auth_basic"), &basic).HasError())
	assert.Empty(t, basic)
	var auth types.Map
	require.False(t, read.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
	assert.Equal(t, "Token", auth.Elements()["scheme"].(types.String).ValueString())
}

func TestExternalTFS_ImportResolvesProjectNameAndRejectsBadInput(t *testing.T) {
	_, co, agg := newImportMocks(t)
	co.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	r := externalTFSNewResource(agg)

	for _, bad := range []string{"", importTestEndpointID.String(), "p/not-a-uuid", "p/" + importTestEndpointID.String() + "/x"} {
		assert.True(t, runImport(t, r, bad).Diagnostics.HasError(), "id %q", bad)
	}
	imp := runImport(t, r, "some project/"+importTestEndpointID.String())
	require.True(t, imp.Diagnostics.HasError())
	assert.Contains(t, imp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestExternalTFS_ReadDriftAndDeletion(t *testing.T) {
	r := func(agg *client.AggregatedClient) *ServiceEndpointExternalTFSResource {
		return externalTFSNewResource(agg)
	}

	t.Run("username changed outside terraform is refreshed, password kept", func(t *testing.T) {
		se, _, agg := newImportMocks(t)
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).
			Return(externalTFSTestEndpoint("UsernamePassword", map[string]string{"username": "changed"}), nil)
		res := r(agg)
		id := importTestEndpointID.String()
		auth := map[string]tftypes.Value{"auth_basic": externalTFSBlock(t, res, "auth_basic", map[string]string{"username": "alice", "password": "secret"})}
		vals := externalTFSPlanValues(t, res, &id, auth)
		vals["authorization"] = tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, map[string]tftypes.Value{"scheme": tftypes.NewValue(tftypes.String, "UsernamePassword")})
		sResp, raw := externalTFSRaw(t, res, vals)

		read := runReadFrom(t, res, tfsdk.State{Schema: sResp.Schema, Raw: raw})
		require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
		var basic []serviceEndpointExternalTFSAuthBasicModel
		require.False(t, read.State.GetAttribute(context.Background(), path.Root("auth_basic"), &basic).HasError())
		require.Len(t, basic, 1)
		assert.Equal(t, "changed", basic[0].Username.ValueString())
		assert.Equal(t, "secret", basic[0].Password.ValueString())
	})

	for name, result := range map[string]struct {
		ep  *serviceendpoint.ServiceEndpoint
		err error
	}{
		"404":        {err: azuredevops.WrappedError{StatusCode: converter.Int(404)}},
		"empty body": {},
	} {
		t.Run("deleted outside terraform: "+name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(result.ep, result.err)
			res := r(agg)
			imp := runImport(t, res, importTestProjectID.String()+"/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError())
			read := runReadFrom(t, res, imp.State)
			require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
			assert.True(t, read.State.Raw.IsNull())
		})
	}

	t.Run("other errors are returned, not treated as gone", func(t *testing.T) {
		se, _, agg := newImportMocks(t)
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, errors.New("kaboom"))
		res := r(agg)
		imp := runImport(t, res, importTestProjectID.String()+"/"+importTestEndpointID.String())
		read := runReadFrom(t, res, imp.State)
		require.True(t, read.Diagnostics.HasError())
		assert.Contains(t, read.Diagnostics.Errors()[0].Detail(), "kaboom")
		assert.False(t, read.State.Raw.IsNull())
	})
}

// The mocks have no GetServiceEndpointDetails expectation here: a read issued
// straight after a write (which the service can answer with the pre-write
// object) would fail the test as an unexpected call, and the update's own
// response is deliberately stale.
func TestExternalTFS_CreateAndUpdateBuildStateFromTheWrite(t *testing.T) {
	cases := map[string]struct {
		blockName  string
		fields     map[string]string
		wantScheme string
		wantParams map[string]string
	}{
		"personal access token": {
			blockName: "auth_personal", fields: map[string]string{"personal_access_token": "tok"},
			wantScheme: "Token", wantParams: map[string]string{"apitoken": "tok"},
		},
		"username and password": {
			blockName: "auth_basic", fields: map[string]string{"username": "alice", "password": "secret"},
			wantScheme: "UsernamePassword", wantParams: map[string]string{"username": "alice", "password": "secret"},
		},
	}
	for name, c := range cases {
		t.Run(name+"/create", func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			res := externalTFSNewResource(agg)
			se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args serviceendpoint.CreateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
					ep := args.Endpoint
					assert.Equal(t, "externaltfs", *ep.Type)
					assert.Equal(t, externalTFSTestURL, *ep.Url)
					assert.Equal(t, c.wantScheme, *ep.Authorization.Scheme)
					assert.Equal(t, c.wantParams, *ep.Authorization.Parameters)
					assert.Nil(t, ep.Id)
					require.Len(t, *ep.ServiceEndpointProjectReferences, 1)
					assert.Equal(t, importTestProjectID, *(*ep.ServiceEndpointProjectReferences)[0].ProjectReference.Id)
					return &serviceendpoint.ServiceEndpoint{Id: &importTestEndpointID}, nil
				},
			)

			auth := map[string]tftypes.Value{c.blockName: externalTFSBlock(t, res, c.blockName, c.fields)}
			sResp, raw := externalTFSRaw(t, res, externalTFSPlanValues(t, res, nil, auth))
			resp := &resource.CreateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(raw.Type(), nil)}}
			res.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: sResp.Schema, Raw: raw}}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			assert.Equal(t, importTestEndpointID.String(), stringAttr(t, resp.State, "id").ValueString())
			var authMap types.Map
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorization"), &authMap).HasError())
			assert.Equal(t, c.wantScheme, authMap.Elements()["scheme"].(types.String).ValueString())
		})

		t.Run(name+"/update", func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			res := externalTFSNewResource(agg)
			se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args serviceendpoint.UpdateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
					assert.Equal(t, importTestEndpointID, *args.EndpointId)
					assert.Equal(t, importTestEndpointID, *args.Endpoint.Id)
					assert.Equal(t, c.wantScheme, *args.Endpoint.Authorization.Scheme)
					assert.Equal(t, c.wantParams, *args.Endpoint.Authorization.Parameters)
					// The write's response may be stale or empty: state must not depend on it.
					return &serviceendpoint.ServiceEndpoint{Id: &importTestEndpointID, Name: converter.String("stale-old-name")}, nil
				},
			)

			id := importTestEndpointID.String()
			auth := map[string]tftypes.Value{c.blockName: externalTFSBlock(t, res, c.blockName, c.fields)}
			sResp, plan := externalTFSRaw(t, res, externalTFSPlanValues(t, res, &id, auth))
			_, prior := externalTFSRaw(t, res, externalTFSPlanValues(t, res, &id, nil))
			resp := &resource.UpdateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: prior}}
			res.Update(context.Background(), resource.UpdateRequest{
				Plan:  tfsdk.Plan{Schema: sResp.Schema, Raw: plan},
				State: tfsdk.State{Schema: sResp.Schema, Raw: prior},
			}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, externalTFSTestName, stringAttr(t, resp.State, "service_endpoint_name").ValueString())
			assert.Equal(t, id, stringAttr(t, resp.State, "id").ValueString())
		})
	}
}

func TestExternalTFS_WriteErrorsAreReported(t *testing.T) {
	se, _, agg := newImportMocks(t)
	res := externalTFSNewResource(agg)
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(nil, errors.New("create failed"))
	auth := map[string]tftypes.Value{"auth_personal": externalTFSBlock(t, res, "auth_personal", map[string]string{"personal_access_token": "t"})}
	sResp, raw := externalTFSRaw(t, res, externalTFSPlanValues(t, res, nil, auth))
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(raw.Type(), nil)}}
	res.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: sResp.Schema, Raw: raw}}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "create failed")

	// No auth block at all is rejected before any API call.
	_, raw = externalTFSRaw(t, res, externalTFSPlanValues(t, res, nil, nil))
	resp = &resource.CreateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(raw.Type(), nil)}}
	res.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: sResp.Schema, Raw: raw}}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

// ── data source ───────────────────────────────────────────────────────────────

func externalTFSReadDataSource(t *testing.T, agg *client.AggregatedClient, cfg map[string]string) *datasource.ReadResponse {
	t.Helper()
	ds := &ServiceEndpointExternalTFSDataSource{client: agg}
	return readDS(t, ds, cfg)
}

func TestExternalTFSDataSource_SchemaAndLookup(t *testing.T) {
	ds := NewServiceEndpointExternalTFSDataSource()
	sResp, _ := dataSourceSchemaAndType(t, ds)
	attrs := sResp.Schema.Attributes
	assert.True(t, attrs["project_id"].IsRequired())
	for _, n := range []string{"service_endpoint_id", "service_endpoint_name"} {
		assert.True(t, attrs[n].IsOptional() && attrs[n].IsComputed(), n)
	}
	for _, n := range []string{"description", "connection_url", "authorization"} {
		assert.True(t, attrs[n].IsComputed() && !attrs[n].IsOptional(), n)
	}
	for _, secret := range []string{"password", "personal_access_token", "auth_personal", "auth_basic"} {
		_, present := attrs[secret]
		assert.False(t, present, "the data source must not expose %s", secret)
	}
	var meta datasource.MetadataResponse
	ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_serviceendpoint_externaltfs", meta.TypeName)
	assert.Len(t, ds.(datasource.DataSourceWithConfigValidators).ConfigValidators(context.Background()), 1)
}

func TestExternalTFSDataSource_ReadByIDAndByName(t *testing.T) {
	ep := externalTFSTestEndpoint("Token", map[string]string{})
	want := map[string]string{
		"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": externalTFSTestName,
		"description": "tfs desc", "connection_url": externalTFSTestURL,
	}
	check := func(t *testing.T, resp *datasource.ReadResponse) {
		t.Helper()
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		for attr, v := range want {
			assert.Equal(t, v, stringAttr(t, resp.State, attr).ValueString(), attr)
		}
		var auth types.Map
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
		assert.Equal(t, "Token", auth.Elements()["scheme"].(types.String).ValueString())
	}

	t.Run("by id", func(t *testing.T) {
		se, _, agg := newImportMocks(t)
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
			EndpointId: &importTestEndpointID, Project: converter.String("p"),
		}).Return(ep, nil)
		check(t, externalTFSReadDataSource(t, agg, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()}))
	})
	t.Run("by name filters on the type", func(t *testing.T) {
		se, _, agg := newImportMocks(t)
		se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), serviceendpoint.GetServiceEndpointsByNamesArgs{
			Project: converter.String("p"), EndpointNames: &[]string{externalTFSTestName}, Type: converter.String("externaltfs"),
		}).Return(&[]serviceendpoint.ServiceEndpoint{*ep}, nil)
		check(t, externalTFSReadDataSource(t, agg, map[string]string{"project_id": "p", "service_endpoint_name": externalTFSTestName}))
	})
}

func TestExternalTFSDataSource_Errors(t *testing.T) {
	byID := map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()}
	wrongType := externalTFSTestEndpoint("Token", map[string]string{})
	wrongType.Type = converter.String("generic")

	run := func(name, want string, cfg map[string]string, setup func(t *testing.T) *client.AggregatedClient) {
		t.Run(name, func(t *testing.T) {
			resp := externalTFSReadDataSource(t, setup(t), cfg)
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), want)
		})
	}
	withGet := func(ep *serviceendpoint.ServiceEndpoint, err error) func(t *testing.T) *client.AggregatedClient {
		return func(t *testing.T) *client.AggregatedClient {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, err)
			return agg
		}
	}
	run("404", "no service endpoint with ID", byID, withGet(nil, azuredevops.WrappedError{StatusCode: converter.Int(404)}))
	run("api error", "kaboom", byID, withGet(nil, errors.New("kaboom")))
	run("wrong type", `has type "generic"`, byID, withGet(wrongType, nil))
	run("no match by name", "found in project", map[string]string{"project_id": "p", "service_endpoint_name": "n"},
		func(t *testing.T) *client.AggregatedClient {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), gomock.Any()).Return(&[]serviceendpoint.ServiceEndpoint{}, nil)
			return agg
		})

	t.Run("no client", func(t *testing.T) {
		assert.True(t, externalTFSReadDataSource(t, nil, map[string]string{"project_id": "p", "service_endpoint_name": "n"}).Diagnostics.HasError())
	})
}
