//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var (
	importTestProjectID  = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	importTestEndpointID = uuid.MustParse("22222222-2222-2222-2222-222222222222")
)

func TestParseServiceEndpointImportID(t *testing.T) {
	cases := []struct {
		in       string
		project  string
		endpoint string
		wantErr  bool
	}{
		{in: importTestProjectID.String() + "/" + importTestEndpointID.String(), project: importTestProjectID.String(), endpoint: importTestEndpointID.String()},
		{in: "my project/" + importTestEndpointID.String(), project: "my project", endpoint: importTestEndpointID.String()},
		{in: "  p/" + importTestEndpointID.String() + " ", project: "p", endpoint: importTestEndpointID.String()},
		{in: importTestEndpointID.String(), wantErr: true},
		{in: "", wantErr: true},
		{in: "/" + importTestEndpointID.String(), wantErr: true},
		{in: "p/", wantErr: true},
		{in: "p/not-a-uuid", wantErr: true},
		{in: "p/" + importTestEndpointID.String() + "/extra", wantErr: true},
	}
	for _, tc := range cases {
		project, endpoint, err := parseServiceEndpointImportID(tc.in)
		if tc.wantErr {
			assert.Error(t, err, "input %q", tc.in)
			continue
		}
		require.NoError(t, err, "input %q", tc.in)
		assert.Equal(t, tc.project, project, "input %q", tc.in)
		assert.Equal(t, tc.endpoint, endpoint, "input %q", tc.in)
	}
}

// typedResourceCase describes one typed service endpoint resource for the shared import tests.
type typedResourceCase struct {
	name        string
	newResource func() resource.Resource
	setClient   func(r resource.Resource, c *client.AggregatedClient)
	endpoint    *serviceendpoint.ServiceEndpoint
	// wantAfterImport: attribute -> value after ImportState + Read.
	wantAfterImport map[string]string
	// wantNullAfterImport: attributes that must stay null (secrets the API never returns).
	wantNullAfterImport []string
}

func typedResourceCases() []typedResourceCase {
	scheme := converter.String("UsernamePassword")
	return []typedResourceCase{
		{
			name:        "generic",
			newResource: NewServiceEndpointGenericResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointGenericResource).client = c
			},
			endpoint: &serviceendpoint.ServiceEndpoint{
				Id:          &importTestEndpointID,
				Name:        converter.String("ep-generic"),
				Description: converter.String("generic desc"),
				Url:         converter.String("https://generic.example.com"),
				Authorization: &serviceendpoint.EndpointAuthorization{
					Scheme:     scheme,
					Parameters: &map[string]string{"username": "alice"},
				},
			},
			wantAfterImport: map[string]string{
				"project_id":            importTestProjectID.String(),
				"id":                    importTestEndpointID.String(),
				"service_endpoint_name": "ep-generic",
				"description":           "generic desc",
				"server_url":            "https://generic.example.com",
				"username":              "alice",
				"password":              "",
			},
		},
		{
			name:        "checkmarx_sca",
			newResource: NewServiceEndpointCheckMarxSCAResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointCheckMarxSCAResource).client = c
			},
			endpoint: &serviceendpoint.ServiceEndpoint{
				Id:          &importTestEndpointID,
				Name:        converter.String("ep-sca"),
				Description: converter.String("sca desc"),
				Url:         converter.String("https://sca.example.com"),
				Authorization: &serviceendpoint.EndpointAuthorization{
					Scheme:     scheme,
					Parameters: &map[string]string{"username": "bob"},
				},
				Data: &map[string]string{
					"dependencyAccessControlURL": "https://ac.example.com",
					"dependencyWebAppURL":        "https://web.example.com",
					"dependencyTenant":           "acct",
				},
			},
			wantAfterImport: map[string]string{
				"project_id":            importTestProjectID.String(),
				"id":                    importTestEndpointID.String(),
				"service_endpoint_name": "ep-sca",
				"description":           "sca desc",
				"server_url":            "https://sca.example.com",
				"access_control_url":    "https://ac.example.com",
				"web_app_url":           "https://web.example.com",
				"account":               "acct",
				"username":              "bob",
				"team":                  "",
			},
			wantNullAfterImport: []string{"password"},
		},
		{
			name:        "dynamics_lifecycle_services",
			newResource: NewServiceEndpointDynamicsLifecycleServicesResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointDynamicsLifecycleServicesResource).client = c
			},
			endpoint: &serviceendpoint.ServiceEndpoint{
				Id:          &importTestEndpointID,
				Name:        converter.String("ep-lcs"),
				Description: converter.String("lcs desc"),
				Url:         converter.String("https://login.example.com/org"),
				Authorization: &serviceendpoint.EndpointAuthorization{
					Scheme:     scheme,
					Parameters: &map[string]string{"username": "carol", "clientid": "cid"},
				},
				Data: &map[string]string{"apiurl": "https://lcsapi.example.com"},
			},
			wantAfterImport: map[string]string{
				"project_id":                      importTestProjectID.String(),
				"id":                              importTestEndpointID.String(),
				"service_endpoint_name":           "ep-lcs",
				"description":                     "lcs desc",
				"authorization_endpoint":          "https://login.example.com/org",
				"lifecycle_services_api_endpoint": "https://lcsapi.example.com",
				"client_id":                       "cid",
				"username":                        "carol",
			},
			wantNullAfterImport: []string{"password"},
		},
	}
}

func resourceSchemaAndType(t *testing.T, r resource.Resource) (resource.SchemaResponse, tftypes.Type) {
	t.Helper()
	ctx := context.Background()
	sResp := resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, &sResp)
	require.False(t, sResp.Diagnostics.HasError(), "schema: %v", sResp.Diagnostics)
	return sResp, sResp.Schema.Type().TerraformType(ctx)
}

func runImport(t *testing.T, r resource.Resource, id string) *resource.ImportStateResponse {
	t.Helper()
	sResp, typ := resourceSchemaAndType(t, r)
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	r.(resource.ResourceWithImportState).ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
	return resp
}

// runReadFrom runs Read on the given state and returns the response.
func runReadFrom(t *testing.T, r resource.Resource, state tfsdk.State) *resource.ReadResponse {
	t.Helper()
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	return resp
}

func stringAttr(t *testing.T, state tfsdk.State, name string) types.String {
	t.Helper()
	var v types.String
	require.False(t, state.GetAttribute(context.Background(), path.Root(name), &v).HasError(), name)
	return v
}

func newImportMocks(t *testing.T) (*azdosdkmocks.MockServiceendpointClient, *azdosdkmocks.MockCoreClient, *client.AggregatedClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	se := azdosdkmocks.NewMockServiceendpointClient(ctrl)
	co := azdosdkmocks.NewMockCoreClient(ctrl)
	return se, co, &client.AggregatedClient{ServiceEndpointClient: se, CoreClient: co, Ctx: context.Background()}
}

func TestTypedServiceEndpoint_ImplementsImportState(t *testing.T) {
	for _, tc := range typedResourceCases() {
		_, ok := tc.newResource().(resource.ResourceWithImportState)
		assert.True(t, ok, tc.name)
	}
}

func TestTypedServiceEndpoint_ImportThenRead(t *testing.T) {
	for _, tc := range typedResourceCases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String(importTestProjectID.String()),
			}).Return(tc.endpoint, nil)

			r := tc.newResource()
			tc.setClient(r, agg)

			imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)

			read := runReadFrom(t, r, imp.State)
			require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
			require.False(t, read.State.Raw.IsNull(), "state must survive Read")

			for attr, want := range tc.wantAfterImport {
				got := stringAttr(t, read.State, attr)
				assert.False(t, got.IsNull(), attr)
				assert.Equal(t, want, got.ValueString(), attr)
			}
			for _, attr := range tc.wantNullAfterImport {
				assert.True(t, stringAttr(t, read.State, attr).IsNull(), "%s must stay null: the API never returns it", attr)
			}
			var auth types.Map
			require.False(t, read.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
			assert.Equal(t, "UsernamePassword", auth.Elements()["scheme"].(types.String).ValueString())
		})
	}
}

func TestTypedServiceEndpoint_ImportResolvesProjectName(t *testing.T) {
	for _, tc := range typedResourceCases() {
		t.Run(tc.name, func(t *testing.T) {
			_, co, agg := newImportMocks(t)
			co.EXPECT().GetProject(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args core.GetProjectArgs) (*core.TeamProject, error) {
					require.NotNil(t, args.ProjectId)
					assert.Equal(t, "my project", *args.ProjectId)
					return &core.TeamProject{Id: &importTestProjectID}, nil
				},
			)

			r := tc.newResource()
			tc.setClient(r, agg)
			imp := runImport(t, r, "my project/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
			assert.Equal(t, importTestProjectID.String(), stringAttr(t, imp.State, "project_id").ValueString())
			assert.Equal(t, importTestEndpointID.String(), stringAttr(t, imp.State, "id").ValueString())
		})
	}
}

func TestTypedServiceEndpoint_ImportRejectsBadInput(t *testing.T) {
	for _, tc := range typedResourceCases() {
		t.Run(tc.name, func(t *testing.T) {
			// No API call is expected for a malformed ID: the mocks fail the test on any call.
			_, _, agg := newImportMocks(t)
			r := tc.newResource()
			tc.setClient(r, agg)
			for _, bad := range []string{"", importTestEndpointID.String(), "p/not-a-uuid", "p/" + importTestEndpointID.String() + "/x"} {
				assert.True(t, runImport(t, r, bad).Diagnostics.HasError(), "id %q", bad)
			}
		})
	}
}

func TestTypedServiceEndpoint_ImportProjectLookupFailure(t *testing.T) {
	for _, tc := range typedResourceCases() {
		t.Run(tc.name, func(t *testing.T) {
			_, co, agg := newImportMocks(t)
			co.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
			r := tc.newResource()
			tc.setClient(r, agg)
			imp := runImport(t, r, "missing/"+importTestEndpointID.String())
			require.True(t, imp.Diagnostics.HasError())
			assert.Contains(t, imp.Diagnostics.Errors()[0].Detail(), "boom")
		})
	}
}

func TestTypedServiceEndpoint_ReadRemovesDeletedEndpoint(t *testing.T) {
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(404)}
	for _, tc := range typedResourceCases() {
		for name, result := range map[string]struct {
			ep  *serviceendpoint.ServiceEndpoint
			err error
		}{
			"404":        {err: notFound},
			"empty body": {ep: nil},
		} {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				se, _, agg := newImportMocks(t)
				se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(result.ep, result.err)
				r := tc.newResource()
				tc.setClient(r, agg)
				imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
				require.False(t, imp.Diagnostics.HasError())

				read := runReadFrom(t, r, imp.State)
				require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
				assert.True(t, read.State.Raw.IsNull(), "a deleted endpoint must be removed from state")
			})
		}
	}
}

func TestTypedServiceEndpoint_ReadReturnsOtherErrors(t *testing.T) {
	for _, tc := range typedResourceCases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).
				Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("server error")})
			r := tc.newResource()
			tc.setClient(r, agg)
			imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError())

			read := runReadFrom(t, r, imp.State)
			assert.True(t, read.Diagnostics.HasError(), "a 500 must be a diagnostic, never treated as gone")
			assert.False(t, read.State.Raw.IsNull())
		})
	}
}
