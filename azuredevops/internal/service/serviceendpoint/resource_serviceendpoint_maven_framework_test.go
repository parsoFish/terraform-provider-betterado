//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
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

func serviceEndpointMavenTestEndpoint(scheme string) *serviceendpoint.ServiceEndpoint {
	return &serviceendpoint.ServiceEndpoint{
		Id:          &importTestEndpointID,
		Name:        converter.String("ep-maven"),
		Type:        converter.String(serviceEndpointMavenType),
		Description: converter.String("maven desc"),
		Url:         converter.String("https://maven.example.com/repo"),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme: converter.String(scheme),
		},
		Data: &map[string]string{"RepositoryId": "central"},
	}
}

func serviceEndpointMavenResource(t *testing.T) (*endpointResource, *serviceendpoint.ServiceEndpoint, func(*serviceendpoint.ServiceEndpoint, error)) {
	t.Helper()
	se, _, agg := newImportMocks(t)
	r := endpointResourceWithClient(serviceEndpointMavenSpec(), agg)
	ep := serviceEndpointMavenTestEndpoint("Token")
	expect := func(result *serviceendpoint.ServiceEndpoint, err error) {
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
			EndpointId: &importTestEndpointID,
			Project:    converter.String(importTestProjectID.String()),
		}).Return(result, err)
	}
	return r, ep, expect
}

func TestServiceEndpointMaven_ImplementsImportStateAndConfigValidators(t *testing.T) {
	var r resource.Resource = NewServiceEndpointMavenResource()
	_, ok := r.(resource.ResourceWithImportState)
	assert.True(t, ok, "ResourceWithImportState")
	_, ok = r.(resource.ResourceWithConfigValidators)
	assert.True(t, ok, "ResourceWithConfigValidators")
}

func TestServiceEndpointMaven_ImportThenRead(t *testing.T) {
	for scheme, wantAuth := range map[string]string{"Token": "Token", "UsernamePassword": "UsernamePassword"} {
		t.Run(scheme, func(t *testing.T) {
			r, _, expect := serviceEndpointMavenResource(t)
			expect(serviceEndpointMavenTestEndpoint(scheme), nil)

			imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)

			read := runReadFrom(t, r, imp.State)
			require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
			require.False(t, read.State.Raw.IsNull())

			for attr, want := range map[string]string{
				"project_id":            importTestProjectID.String(),
				"id":                    importTestEndpointID.String(),
				"service_endpoint_name": "ep-maven",
				"description":           "maven desc",
				"url":                   "https://maven.example.com/repo",
				"repository_id":         "central",
			} {
				assert.Equal(t, want, stringAttr(t, read.State, attr).ValueString(), attr)
			}
			var auth types.Map
			require.False(t, read.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
			assert.Equal(t, wantAuth, auth.Elements()["scheme"].(types.String).ValueString())
		})
	}
}

func TestServiceEndpointMaven_ImportResolvesProjectName(t *testing.T) {
	_, co, agg := newImportMocks(t)
	co.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(&core.TeamProject{Id: &importTestProjectID}, nil)
	r := endpointResourceWithClient(serviceEndpointMavenSpec(), agg)
	imp := runImport(t, r, "my project/"+importTestEndpointID.String())
	require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
	assert.Equal(t, importTestProjectID.String(), stringAttr(t, imp.State, "project_id").ValueString())
	assert.Equal(t, importTestEndpointID.String(), stringAttr(t, imp.State, "id").ValueString())
}

func TestServiceEndpointMaven_ImportRejectsBadIDs(t *testing.T) {
	_, _, agg := newImportMocks(t)
	r := endpointResourceWithClient(serviceEndpointMavenSpec(), agg)
	// No API call is expected for a malformed ID: the mocks fail the test on any call.
	for _, bad := range []string{"", importTestEndpointID.String(), "p/not-a-uuid", "p/" + importTestEndpointID.String() + "/x"} {
		assert.True(t, runImport(t, r, bad).Diagnostics.HasError(), "id %q", bad)
	}
}

func TestServiceEndpointMaven_ReadRemovesDeletedEndpoint(t *testing.T) {
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(404)}
	for name, result := range map[string]struct {
		ep  *serviceendpoint.ServiceEndpoint
		err error
	}{
		"404":        {err: notFound},
		"empty body": {},
	} {
		t.Run(name, func(t *testing.T) {
			r, _, expect := serviceEndpointMavenResource(t)
			expect(result.ep, result.err)
			imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError())
			read := runReadFrom(t, r, imp.State)
			require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
			assert.True(t, read.State.Raw.IsNull(), "a deleted endpoint must be removed from state")
		})
	}
}

func TestServiceEndpointMaven_ReadReturnsOtherErrors(t *testing.T) {
	r, _, expect := serviceEndpointMavenResource(t)
	expect(nil, azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("server error")})
	imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
	require.False(t, imp.Diagnostics.HasError())
	read := runReadFrom(t, r, imp.State)
	assert.True(t, read.Diagnostics.HasError(), "a 500 must be a diagnostic, never treated as gone")
	assert.False(t, read.State.Raw.IsNull())
}

// serviceEndpointMavenConfig builds a resource config where the two auth blocks hold the given
// number of elements (-1 makes the block list unknown) and every other attribute is null.
func serviceEndpointMavenConfig(t *testing.T, tokenBlocks, basicBlocks int) tfsdk.Config {
	t.Helper()
	r := NewServiceEndpointMavenResource()
	sResp, typ := resourceSchemaAndType(t, r)
	obj, ok := typ.(tftypes.Object)
	require.True(t, ok)
	vals := make(map[string]tftypes.Value, len(obj.AttributeTypes))
	for name, at := range obj.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	blockList := func(name string, n int) tftypes.Value {
		lt := obj.AttributeTypes[name].(tftypes.List)
		if n < 0 {
			return tftypes.NewValue(lt, tftypes.UnknownValue)
		}
		elems := make([]tftypes.Value, 0, n)
		for i := 0; i < n; i++ {
			et := lt.ElementType.(tftypes.Object)
			ev := make(map[string]tftypes.Value, len(et.AttributeTypes))
			for k, at := range et.AttributeTypes {
				ev[k] = tftypes.NewValue(at, "x")
			}
			elems = append(elems, tftypes.NewValue(et, ev))
		}
		return tftypes.NewValue(lt, elems)
	}
	vals["authentication_token"] = blockList("authentication_token", tokenBlocks)
	vals["authentication_basic"] = blockList("authentication_basic", basicBlocks)
	return tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)}
}

func TestServiceEndpointMaven_ConfigValidatorExactlyOneAuthBlock(t *testing.T) {
	r := NewServiceEndpointMavenResource().(resource.ResourceWithConfigValidators)
	cases := []struct {
		name         string
		token, basic int
		wantErr      bool
	}{
		{"token only", 1, 0, false},
		{"basic only", 0, 1, false},
		{"neither", 0, 0, true},
		{"both", 1, 1, true},
		{"two token blocks", 2, 0, true},
		{"token unknown, basic absent", -1, 0, false},
		{"token absent, basic unknown", 0, -1, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			failed := false
			for _, v := range r.ConfigValidators(context.Background()) {
				resp := &resource.ValidateConfigResponse{}
				v.ValidateResource(context.Background(), resource.ValidateConfigRequest{Config: serviceEndpointMavenConfig(t, tc.token, tc.basic)}, resp)
				failed = failed || resp.Diagnostics.HasError()
			}
			assert.Equal(t, tc.wantErr, failed)
		})
	}
}
