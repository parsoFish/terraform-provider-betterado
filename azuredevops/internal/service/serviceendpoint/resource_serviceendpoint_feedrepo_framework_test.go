//go:build all || serviceendpoint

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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// Tests of the credentialed repository endpoints: betterado_serviceendpoint_python_download,
// _python_upload and _subversion.

// feedRepoCase describes one of the three resources.
type feedRepoCase struct {
	name         string
	endpointType string
	newResource  func() resource.Resource
	setClient    func(r resource.Resource, c *client.AggregatedClient)
	// config is the string attributes of a plan with the username and password credentials.
	config map[string]string
	// wantData is the data map Create must send.
	wantData map[string]string
	// readEndpoint is what the service answers on a read.
	readEndpoint func() *serviceendpoint.ServiceEndpoint
	// wantRead is the attribute values after a read.
	wantRead map[string]string
}

func feedRepoCases() []feedRepoCase {
	basic := &serviceendpoint.EndpointAuthorization{
		Scheme:     converter.String("UsernamePassword"),
		Parameters: &map[string]string{"username": "alice"},
	}
	return []feedRepoCase{
		{
			name:         "python_download",
			endpointType: "externalPythonDownloadFeed",
			newResource:  NewServiceEndpointPythonDownloadResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointPythonDownloadResource).client = c
			},
			config: map[string]string{
				"service_endpoint_name": "ep-py-down", "description": "down desc",
				"url": "https://pypi.example.com/simple", "username": "alice", "password": "s3cret",
			},
			readEndpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-py-down"), Description: converter.String("down desc"),
					Url: converter.String("https://pypi.example.com/simple"), Authorization: basic,
				}
			},
			wantRead: map[string]string{
				"service_endpoint_name": "ep-py-down", "description": "down desc",
				"url": "https://pypi.example.com/simple", "username": "alice",
			},
		},
		{
			name:         "python_upload",
			endpointType: "externalPythonUploadFeed",
			newResource:  NewServiceEndpointPythonUploadResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointPythonUploadResource).client = c
			},
			config: map[string]string{
				"service_endpoint_name": "ep-py-up", "description": "up desc", "repository_name": "myrepo",
				"url": "https://upload.example.com/legacy", "username": "alice", "password": "s3cret",
			},
			wantData: map[string]string{"EndpointName": "myrepo"},
			readEndpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-py-up"), Description: converter.String("up desc"),
					Url: converter.String("https://upload.example.com/legacy"), Authorization: basic,
					Data: &map[string]string{"EndpointName": "myrepo"},
				}
			},
			wantRead: map[string]string{
				"service_endpoint_name": "ep-py-up", "description": "up desc", "repository_name": "myrepo",
				"url": "https://upload.example.com/legacy", "username": "alice",
			},
		},
		{
			name:         "subversion",
			endpointType: "subversion",
			newResource:  NewServiceEndpointSubversionResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointSubversionResource).client = c
			},
			config: map[string]string{
				"service_endpoint_name": "ep-svn", "description": "svn desc", "realm_name": "My Realm",
				"url": "svn://svn.example.com:3690/repo", "username": "alice", "password": "s3cret",
			},
			wantData: map[string]string{"acceptUntrustedCerts": "true", "realmName": "My Realm"},
			readEndpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-svn"), Description: converter.String("svn desc"),
					Url: converter.String("svn://svn.example.com:3690/repo"), Authorization: basic,
					Data: &map[string]string{"acceptUntrustedCerts": "True", "realmName": "My Realm"},
				}
			},
			wantRead: map[string]string{
				"service_endpoint_name": "ep-svn", "description": "svn desc", "realm_name": "My Realm",
				"url": "svn://svn.example.com:3690/repo", "username": "alice",
			},
		},
	}
}

// feedRepoObject builds a resource-schema value from string, bool and map values; every other attribute is null.
func feedRepoObject(t *testing.T, r resource.Resource, values map[string]string) (resource.SchemaResponse, tftypes.Value) {
	t.Helper()
	sResp, typ := resourceSchemaAndType(t, r)
	obj, ok := typ.(tftypes.Object)
	require.True(t, ok)
	vals := make(map[string]tftypes.Value, len(obj.AttributeTypes))
	for name, at := range obj.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	for k, v := range values {
		require.True(t, obj.AttributeTypes[k].Is(tftypes.String), "attribute %q is not a string", k)
		vals[k] = tftypes.NewValue(tftypes.String, v)
	}
	return sResp, tftypes.NewValue(typ, vals)
}

// feedRepoPlan builds the plan of a resource with the given string values, a true
// accept_untrusted_certs when the resource has one, and the schema defaults for description.
func feedRepoPlan(t *testing.T, r resource.Resource, values map[string]string) tfsdk.Plan {
	t.Helper()
	sResp, raw := feedRepoObject(t, r, values)
	plan := tfsdk.Plan{Schema: sResp.Schema, Raw: raw}
	project := types.StringValue(importTestProjectID.String())
	require.False(t, plan.SetAttribute(context.Background(), path.Root("project_id"), project).HasError())
	if _, has := sResp.Schema.Attributes["accept_untrusted_certs"]; has {
		require.False(t, plan.SetAttribute(context.Background(), path.Root("accept_untrusted_certs"), types.BoolValue(true)).HasError())
	}
	// The id and the authorization map are computed: unknown in a plan.
	require.False(t, plan.SetAttribute(context.Background(), path.Root("id"), types.StringUnknown()).HasError())
	require.False(t, plan.SetAttribute(context.Background(), path.Root("authorization"), types.MapUnknown(types.StringType)).HasError())
	return plan
}

func feedRepoNewResource(t *testing.T, tc feedRepoCase) (resource.Resource, *azdosdkmocks.MockServiceendpointClient) {
	t.Helper()
	se, _, agg := newImportMocks(t)
	r := tc.newResource()
	tc.setClient(r, agg)
	return r, se
}

func feedRepoEmptyState(t *testing.T, r resource.Resource) tfsdk.State {
	t.Helper()
	sResp, typ := resourceSchemaAndType(t, r)
	return tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}
}

func TestFeedRepoResources_SchemasAreValid(t *testing.T) {
	for _, tc := range feedRepoCases() {
		t.Run(tc.name, func(t *testing.T) {
			sResp, _ := resourceSchemaAndType(t, tc.newResource())
			assert.Empty(t, sResp.Schema.ValidateImplementation(context.Background()))
			attrs := sResp.Schema.Attributes
			assert.True(t, attrs["project_id"].IsRequired())
			assert.True(t, attrs["url"].IsRequired())
			assert.True(t, attrs["id"].IsComputed())
			assert.True(t, attrs["authorization"].IsComputed())
			assert.True(t, attrs["password"].IsSensitive())
		})
	}
}

func TestFeedRepoCreate_SendsTheTypeDataAndCredentialsWithoutReadingBack(t *testing.T) {
	for _, tc := range feedRepoCases() {
		t.Run(tc.name, func(t *testing.T) {
			r, se := feedRepoNewResource(t, tc)
			// No GetServiceEndpointDetails is expected: a read straight after the write may be stale.
			se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args serviceendpoint.CreateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
					ep := args.Endpoint
					require.NotNil(t, ep)
					assert.Equal(t, tc.endpointType, *ep.Type)
					assert.Equal(t, tc.config["service_endpoint_name"], *ep.Name)
					assert.Equal(t, tc.config["url"], *ep.Url)
					assert.Equal(t, "UsernamePassword", *ep.Authorization.Scheme)
					assert.Equal(t, map[string]string{"username": "alice", "password": "s3cret"}, *ep.Authorization.Parameters)
					if tc.wantData == nil {
						assert.Nil(t, ep.Data)
					} else {
						require.NotNil(t, ep.Data)
						assert.Equal(t, tc.wantData, *ep.Data)
					}
					refs := *ep.ServiceEndpointProjectReferences
					require.Len(t, refs, 1)
					assert.Equal(t, importTestProjectID, *refs[0].ProjectReference.Id)
					return &serviceendpoint.ServiceEndpoint{Id: &importTestEndpointID, Authorization: &serviceendpoint.EndpointAuthorization{Scheme: converter.String("UsernamePassword")}}, nil
				},
			)

			resp := &resource.CreateResponse{State: feedRepoEmptyState(t, r)}
			r.Create(context.Background(), resource.CreateRequest{Plan: feedRepoPlan(t, r, tc.config)}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			assert.Equal(t, importTestEndpointID.String(), stringAttr(t, resp.State, "id").ValueString())
			assert.Equal(t, tc.config["url"], stringAttr(t, resp.State, "url").ValueString())
			assert.Equal(t, "s3cret", stringAttr(t, resp.State, "password").ValueString())
			var auth types.Map
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
			assert.Equal(t, "UsernamePassword", auth.Elements()["scheme"].(types.String).ValueString())
		})
	}
}

func TestFeedRepoCreate_ReturnsTheAPIError(t *testing.T) {
	for _, tc := range feedRepoCases() {
		t.Run(tc.name, func(t *testing.T) {
			r, se := feedRepoNewResource(t, tc)
			se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).
				Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(400), Message: converter.String("rejected")})
			resp := &resource.CreateResponse{State: feedRepoEmptyState(t, r)}
			r.Create(context.Background(), resource.CreateRequest{Plan: feedRepoPlan(t, r, tc.config)}, resp)
			require.True(t, resp.Diagnostics.HasError())
			assert.True(t, resp.State.Raw.IsNull(), "a failed create must leave no state")
		})
	}
}

func TestFeedRepoCreate_RejectsAResponseWithoutAnID(t *testing.T) {
	tc := feedRepoCases()[0]
	r, se := feedRepoNewResource(t, tc)
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(&serviceendpoint.ServiceEndpoint{}, nil)
	resp := &resource.CreateResponse{State: feedRepoEmptyState(t, r)}
	r.Create(context.Background(), resource.CreateRequest{Plan: feedRepoPlan(t, r, tc.config)}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestFeedRepoCreate_RejectsABadProjectID(t *testing.T) {
	for _, tc := range feedRepoCases() {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := feedRepoNewResource(t, tc)
			plan := feedRepoPlan(t, r, tc.config)
			require.False(t, plan.SetAttribute(context.Background(), path.Root("project_id"), types.StringValue("not-a-uuid")).HasError())
			resp := &resource.CreateResponse{State: feedRepoEmptyState(t, r)}
			r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
			assert.True(t, resp.Diagnostics.HasError(), "a bad project ID is an error, not a panic")
		})
	}
}

func TestFeedRepoUpdate_SendsTheIDAndUsesTheWriteResponse(t *testing.T) {
	for _, tc := range feedRepoCases() {
		t.Run(tc.name, func(t *testing.T) {
			r, se := feedRepoNewResource(t, tc)
			// No GetServiceEndpointDetails is expected: it could return the name from before the write.
			se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args serviceendpoint.UpdateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
					assert.Equal(t, importTestEndpointID, *args.EndpointId)
					assert.Equal(t, importTestEndpointID, *args.Endpoint.Id)
					assert.Equal(t, tc.endpointType, *args.Endpoint.Type)
					return &serviceendpoint.ServiceEndpoint{Id: &importTestEndpointID}, nil
				},
			)

			prior := feedRepoPlan(t, r, tc.config)
			require.False(t, prior.SetAttribute(context.Background(), path.Root("id"), types.StringValue(importTestEndpointID.String())).HasError())
			resp := &resource.UpdateResponse{State: tfsdk.State{Schema: prior.Schema, Raw: prior.Raw}}
			r.Update(context.Background(), resource.UpdateRequest{Plan: feedRepoPlan(t, r, tc.config), State: tfsdk.State{Schema: prior.Schema, Raw: prior.Raw}}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, importTestEndpointID.String(), stringAttr(t, resp.State, "id").ValueString())
			var auth types.Map
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
			assert.Equal(t, "UsernamePassword", auth.Elements()["scheme"].(types.String).ValueString(), "the requested scheme stands when the response omits it")
		})
	}
}

func TestFeedRepoImportThenRead_FillsEveryAttributeButTheSecrets(t *testing.T) {
	for _, tc := range feedRepoCases() {
		t.Run(tc.name, func(t *testing.T) {
			r, se := feedRepoNewResource(t, tc)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String(importTestProjectID.String()),
			}).Return(tc.readEndpoint(), nil)

			imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
			read := runReadFrom(t, r, imp.State)
			require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)

			for attr, want := range tc.wantRead {
				assert.Equal(t, want, stringAttr(t, read.State, attr).ValueString(), attr)
			}
			assert.True(t, stringAttr(t, read.State, "password").IsNull(), "the API never returns the password")
			if _, has := read.State.Schema.GetAttributes()["personal_access_token"]; has {
				assert.True(t, stringAttr(t, read.State, "personal_access_token").IsNull())
			}
		})
	}
}

func TestFeedRepoRead_RemovesAnEndpointDeletedOutsideTerraform(t *testing.T) {
	for _, tc := range feedRepoCases() {
		for name, result := range map[string]struct {
			ep  *serviceendpoint.ServiceEndpoint
			err error
		}{
			"404":         {err: azuredevops.WrappedError{StatusCode: converter.Int(404)}},
			"404 pointer": {err: &azuredevops.WrappedError{StatusCode: converter.Int(404)}},
			"empty body":  {},
		} {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				r, se := feedRepoNewResource(t, tc)
				se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(result.ep, result.err)
				imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
				read := runReadFrom(t, r, imp.State)
				require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
				assert.True(t, read.State.Raw.IsNull())
			})
		}
	}
}

func TestFeedRepoRead_OtherErrorsAreNotTreatedAsGone(t *testing.T) {
	for _, tc := range feedRepoCases() {
		t.Run(tc.name, func(t *testing.T) {
			r, se := feedRepoNewResource(t, tc)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500)})
			imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
			read := runReadFrom(t, r, imp.State)
			assert.True(t, read.Diagnostics.HasError())
			assert.False(t, read.State.Raw.IsNull())
		})
	}
}

func TestFeedRepoDelete_RemovesFromTheProjectAndToleratesGone(t *testing.T) {
	for _, tc := range feedRepoCases() {
		for name, deleteErr := range map[string]error{
			"deleted":      nil,
			"gone":         azuredevops.WrappedError{StatusCode: converter.Int(404)},
			"gone pointer": &azuredevops.WrappedError{StatusCode: converter.Int(404)},
		} {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				r, se := feedRepoNewResource(t, tc)
				se.EXPECT().DeleteServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
					func(_ context.Context, args serviceendpoint.DeleteServiceEndpointArgs) error {
						assert.Equal(t, importTestEndpointID, *args.EndpointId)
						assert.Equal(t, []string{importTestProjectID.String()}, *args.ProjectIds)
						return deleteErr
					},
				)
				imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
				resp := &resource.DeleteResponse{State: imp.State}
				r.Delete(context.Background(), resource.DeleteRequest{State: imp.State}, resp)
				assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			})
		}
	}
}

func TestFeedRepoDelete_ReturnsOtherErrors(t *testing.T) {
	tc := feedRepoCases()[0]
	r, se := feedRepoNewResource(t, tc)
	se.EXPECT().DeleteServiceEndpoint(gomock.Any(), gomock.Any()).Return(azuredevops.WrappedError{StatusCode: converter.Int(403)})
	imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
	resp := &resource.DeleteResponse{State: imp.State}
	r.Delete(context.Background(), resource.DeleteRequest{State: imp.State}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestSubversionRead_DataEntriesTheServiceOmitsReadAsDefaults(t *testing.T) {
	for name, data := range map[string]*map[string]string{
		"no data":      nil,
		"empty data":   {},
		"only a realm": {"realmName": "r"},
	} {
		t.Run(name, func(t *testing.T) {
			r, se := feedRepoNewResource(t, feedRepoCases()[2])
			ep := feedRepoCases()[2].readEndpoint()
			ep.Data = data
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)
			imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
			read := runReadFrom(t, r, imp.State)
			require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
			var accept types.Bool
			require.False(t, read.State.GetAttribute(context.Background(), path.Root("accept_untrusted_certs"), &accept).HasError())
			assert.False(t, accept.IsNull())
			assert.False(t, accept.ValueBool())
			want := ""
			if data != nil {
				want = (*data)["realmName"]
			}
			assert.Equal(t, want, stringAttr(t, read.State, "realm_name").ValueString())
		})
	}
}
