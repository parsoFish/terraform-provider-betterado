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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// seOpenshiftRunPipelineCase describes one of the two resources of this
// package for the shared import and read tests.
type seOpenshiftRunPipelineCase struct {
	name        string
	newResource func() resource.Resource
	newDS       func() datasource.DataSource
	setClient   func(r resource.Resource, c *seOpenshiftRunPipelineClients)
	setDSClient func(d datasource.DataSource, c *seOpenshiftRunPipelineClients)
	endpointTyp string
	endpoint    func() *serviceendpoint.ServiceEndpoint
	// wantAfterImport: string attribute -> value after ImportState + Read.
	wantAfterImport map[string]string
	// wantDataSource: string attribute -> value read by the data source.
	wantDataSource map[string]string
	// computedOnly: data source attributes that must be computed and not settable.
	computedOnly []string
}

func seOpenshiftRunPipelineCases() []seOpenshiftRunPipelineCase {
	return []seOpenshiftRunPipelineCase{
		{
			name:        "openshift",
			newResource: NewServiceEndpointOpenshiftResource,
			newDS:       NewServiceEndpointOpenshiftDataSource,
			setClient: func(r resource.Resource, c *seOpenshiftRunPipelineClients) {
				r.(*ServiceEndpointOpenshiftResource).client = c.agg
			},
			setDSClient: func(d datasource.DataSource, c *seOpenshiftRunPipelineClients) {
				d.(*ServiceEndpointOpenshiftDataSource).client = c.agg
			},
			endpointTyp: "openshift",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-openshift"), Type: converter.String("openshift"),
					Description: converter.String("openshift desc"), Url: converter.String("https://openshift.example.com"),
					Authorization: &serviceendpoint.EndpointAuthorization{
						Scheme: converter.String("UsernamePassword"),
						Parameters: &map[string]string{
							"username":                 "alice",
							"acceptUntrustedCerts":     "true",
							"certificateAuthorityFile": "/opt/ca.pem",
						},
					},
				}
			},
			wantAfterImport: map[string]string{
				"project_id":                 importTestProjectID.String(),
				"id":                         importTestEndpointID.String(),
				"service_endpoint_name":      "ep-openshift",
				"description":                "openshift desc",
				"server_url":                 "https://openshift.example.com",
				"certificate_authority_file": "/opt/ca.pem",
			},
			wantDataSource: map[string]string{
				"service_endpoint_id":        importTestEndpointID.String(),
				"service_endpoint_name":      "ep-openshift",
				"description":                "openshift desc",
				"server_url":                 "https://openshift.example.com",
				"certificate_authority_file": "/opt/ca.pem",
				"username":                   "alice",
			},
			computedOnly: []string{"description", "server_url", "certificate_authority_file", "username", "authorization"},
		},
		{
			name:        "runpipeline",
			newResource: NewServiceEndpointRunPipelineResource,
			newDS:       NewServiceEndpointRunPipelineDataSource,
			setClient: func(r resource.Resource, c *seOpenshiftRunPipelineClients) {
				r.(*ServiceEndpointRunPipelineResource).client = c.agg
			},
			setDSClient: func(d datasource.DataSource, c *seOpenshiftRunPipelineClients) {
				d.(*ServiceEndpointRunPipelineDataSource).client = c.agg
			},
			endpointTyp: "azdoapi",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-run"), Type: converter.String("azdoapi"),
					Description: converter.String("run desc"), Url: converter.String("https://dev.azure.com/some-org"),
					Authorization: &serviceendpoint.EndpointAuthorization{
						Scheme:     converter.String("Token"),
						Parameters: &map[string]string{},
					},
					Data: &map[string]string{"releaseUrl": "https://vsrm.dev.azure.com/some-org"},
				}
			},
			wantAfterImport: map[string]string{
				"project_id":            importTestProjectID.String(),
				"id":                    importTestEndpointID.String(),
				"service_endpoint_name": "ep-run",
				"description":           "run desc",
				"organization_name":     "some-org",
			},
			wantDataSource: map[string]string{
				"service_endpoint_id":   importTestEndpointID.String(),
				"service_endpoint_name": "ep-run",
				"description":           "run desc",
				"organization_name":     "some-org",
			},
			computedOnly: []string{"description", "organization_name", "authorization"},
		},
	}
}

type seOpenshiftRunPipelineClients struct {
	se   *azdosdkmocks.MockServiceendpointClient
	core *azdosdkmocks.MockCoreClient
	agg  *client.AggregatedClient
}

func newSeOpenshiftRunPipelineClients(t *testing.T) *seOpenshiftRunPipelineClients {
	t.Helper()
	se, co, agg := newImportMocks(t)
	return &seOpenshiftRunPipelineClients{se: se, core: co, agg: agg}
}

func seOpenshiftRunPipelineProject() *core.TeamProject {
	return &core.TeamProject{Id: &importTestProjectID}
}

func TestSeOpenshiftRunPipeline_ImplementsImportState(t *testing.T) {
	for _, tc := range seOpenshiftRunPipelineCases() {
		_, ok := tc.newResource().(resource.ResourceWithImportState)
		assert.True(t, ok, tc.name)
	}
}

func TestSeOpenshiftRunPipeline_ImportThenRead(t *testing.T) {
	for _, tc := range seOpenshiftRunPipelineCases() {
		t.Run(tc.name, func(t *testing.T) {
			c := newSeOpenshiftRunPipelineClients(t)
			c.se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String(importTestProjectID.String()),
			}).Return(tc.endpoint(), nil)
			r := tc.newResource()
			tc.setClient(r, c)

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
			var auth types.Map
			require.False(t, read.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
			assert.NotEmpty(t, auth.Elements()["scheme"].(types.String).ValueString())
		})
	}
}

func TestSeOpenshift_ImportThenReadAcceptUntrustedCerts(t *testing.T) {
	for want, params := range map[bool]map[string]string{
		true:  {"acceptUntrustedCerts": "true"},
		false: {"acceptUntrustedCerts": "false"},
	} {
		c := newSeOpenshiftRunPipelineClients(t)
		ep := seOpenshiftRunPipelineCases()[0].endpoint()
		ep.Authorization.Parameters = &params
		c.se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)
		r := NewServiceEndpointOpenshiftResource()
		r.(*ServiceEndpointOpenshiftResource).client = c.agg

		imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
		read := runReadFrom(t, r, imp.State)
		require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
		var got types.Bool
		require.False(t, read.State.GetAttribute(context.Background(), path.Root("accept_untrusted_certs"), &got).HasError())
		assert.Equal(t, want, got.ValueBool())
	}
}

// An endpoint whose API response carries no acceptUntrustedCerts or CA file
// reads back with the schema default and a null CA file, so a config that sets
// neither plans clean after import.
func TestSeOpenshift_ImportThenReadWithoutOptionalParameters(t *testing.T) {
	c := newSeOpenshiftRunPipelineClients(t)
	ep := seOpenshiftRunPipelineCases()[0].endpoint()
	ep.Authorization.Parameters = &map[string]string{"username": "alice"}
	c.se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)
	r := NewServiceEndpointOpenshiftResource()
	r.(*ServiceEndpointOpenshiftResource).client = c.agg

	imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
	read := runReadFrom(t, r, imp.State)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	var got types.Bool
	require.False(t, read.State.GetAttribute(context.Background(), path.Root("accept_untrusted_certs"), &got).HasError())
	assert.False(t, got.IsNull())
	assert.False(t, got.ValueBool())
	assert.True(t, stringAttr(t, read.State, "certificate_authority_file").IsNull())
}

// Read after a normal apply keeps the secrets the API never returns.
func TestSeOpenshiftRunPipeline_ReadKeepsBlockSecrets(t *testing.T) {
	ctx := context.Background()

	t.Run("openshift", func(t *testing.T) {
		c := newSeOpenshiftRunPipelineClients(t)
		c.se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(seOpenshiftRunPipelineCases()[0].endpoint(), nil)
		r := NewServiceEndpointOpenshiftResource()
		r.(*ServiceEndpointOpenshiftResource).client = c.agg
		model := serviceEndpointOpenshiftModel{
			ID: types.StringValue(importTestEndpointID.String()), ProjectID: types.StringValue(importTestProjectID.String()),
			ServiceEndpointName: types.StringValue("old"), Description: types.StringValue("old"),
			AcceptUntrustedCerts: types.BoolValue(false), Authorization: types.MapNull(types.StringType),
			AuthBasic: []seOpenshiftBasicModel{{Username: types.StringValue("alice"), Password: types.StringValue("s3cret")}},
		}
		state := seOpenshiftRunPipelineState(t, r, &model)
		read := runReadFrom(t, r, state)
		require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
		var got serviceEndpointOpenshiftModel
		require.False(t, read.State.Get(ctx, &got).HasError())
		require.Len(t, got.AuthBasic, 1)
		assert.Equal(t, "s3cret", got.AuthBasic[0].Password.ValueString())
		assert.Equal(t, "ep-openshift", got.ServiceEndpointName.ValueString())
		assert.True(t, got.AcceptUntrustedCerts.ValueBool(), "the API's value wins over the stale state")
	})

	t.Run("runpipeline", func(t *testing.T) {
		c := newSeOpenshiftRunPipelineClients(t)
		c.se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(seOpenshiftRunPipelineCases()[1].endpoint(), nil)
		r := NewServiceEndpointRunPipelineResource()
		r.(*ServiceEndpointRunPipelineResource).client = c.agg
		model := serviceEndpointRunPipelineModel{
			ID: types.StringValue(importTestEndpointID.String()), ProjectID: types.StringValue(importTestProjectID.String()),
			ServiceEndpointName: types.StringValue("old"), Description: types.StringValue("old"),
			OrganizationName: types.StringValue("old-org"), Authorization: types.MapNull(types.StringType),
			AuthPersonal: []seRunPipelinePATModel{{PAT: types.StringValue("pat-value")}},
		}
		state := seOpenshiftRunPipelineState(t, r, &model)
		read := runReadFrom(t, r, state)
		require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
		var got serviceEndpointRunPipelineModel
		require.False(t, read.State.Get(ctx, &got).HasError())
		require.Len(t, got.AuthPersonal, 1)
		assert.Equal(t, "pat-value", got.AuthPersonal[0].PAT.ValueString())
		assert.Equal(t, "some-org", got.OrganizationName.ValueString())
	})
}

func TestSeOpenshiftRunPipeline_ImportResolvesProjectName(t *testing.T) {
	for _, tc := range seOpenshiftRunPipelineCases() {
		t.Run(tc.name, func(t *testing.T) {
			c := newSeOpenshiftRunPipelineClients(t)
			c.core.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(seOpenshiftRunPipelineProject(), nil)
			r := tc.newResource()
			tc.setClient(r, c)
			imp := runImport(t, r, "my project/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
			assert.Equal(t, importTestProjectID.String(), stringAttr(t, imp.State, "project_id").ValueString())
			assert.Equal(t, importTestEndpointID.String(), stringAttr(t, imp.State, "id").ValueString())
		})
	}
}

func TestSeOpenshiftRunPipeline_ImportRejectsBadInput(t *testing.T) {
	for _, tc := range seOpenshiftRunPipelineCases() {
		t.Run(tc.name, func(t *testing.T) {
			c := newSeOpenshiftRunPipelineClients(t) // any API call fails the test
			r := tc.newResource()
			tc.setClient(r, c)
			for _, bad := range []string{"", importTestEndpointID.String(), "p/not-a-uuid", "p/" + importTestEndpointID.String() + "/x"} {
				assert.True(t, runImport(t, r, bad).Diagnostics.HasError(), "id %q", bad)
			}
		})
	}
}

func TestSeOpenshiftRunPipeline_ReadRemovesDeletedEndpoint(t *testing.T) {
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(404)}
	for _, tc := range seOpenshiftRunPipelineCases() {
		for name, result := range map[string]struct {
			ep  *serviceendpoint.ServiceEndpoint
			err error
		}{
			"404":        {err: notFound},
			"empty body": {ep: nil},
		} {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				c := newSeOpenshiftRunPipelineClients(t)
				c.se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(result.ep, result.err)
				r := tc.newResource()
				tc.setClient(r, c)
				imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
				require.False(t, imp.Diagnostics.HasError())

				read := runReadFrom(t, r, imp.State)
				require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
				assert.True(t, read.State.Raw.IsNull(), "a deleted endpoint must be removed from state")
			})
		}
	}
}

func TestSeOpenshiftRunPipeline_ReadReturnsOtherErrors(t *testing.T) {
	for _, tc := range seOpenshiftRunPipelineCases() {
		t.Run(tc.name, func(t *testing.T) {
			c := newSeOpenshiftRunPipelineClients(t)
			c.se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).
				Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("server error")})
			r := tc.newResource()
			tc.setClient(r, c)
			imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError())

			read := runReadFrom(t, r, imp.State)
			assert.True(t, read.Diagnostics.HasError(), "a 500 must be a diagnostic, never treated as gone")
			assert.False(t, read.State.Raw.IsNull())
		})
	}
}

func TestSeOpenshiftRunPipelineDataSource_Schema(t *testing.T) {
	for _, tc := range seOpenshiftRunPipelineCases() {
		t.Run(tc.name, func(t *testing.T) {
			sResp, _ := dataSourceSchemaAndType(t, tc.newDS())
			attrs := sResp.Schema.Attributes
			assert.True(t, attrs["project_id"].IsRequired())
			for _, n := range []string{"service_endpoint_id", "service_endpoint_name"} {
				assert.True(t, attrs[n].IsOptional(), n)
				assert.True(t, attrs[n].IsComputed(), n)
			}
			for _, n := range tc.computedOnly {
				a, ok := attrs[n]
				require.True(t, ok, n)
				assert.True(t, a.IsComputed(), n)
				assert.False(t, a.IsOptional(), n)
			}
			for _, secret := range []string{"password", "token", "personal_access_token", "kube_config"} {
				_, has := attrs[secret]
				assert.False(t, has, "the API never returns %s, so the data source must not expose it", secret)
			}
			var meta datasource.MetadataResponse
			tc.newDS().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			assert.Equal(t, "betterado_serviceendpoint_"+tc.name, meta.TypeName)
		})
	}
}

func TestSeOpenshiftRunPipelineDataSource_ExactlyOneOfIDAndName(t *testing.T) {
	for _, tc := range seOpenshiftRunPipelineCases() {
		t.Run(tc.name, func(t *testing.T) {
			ds := tc.newDS()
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
		})
	}
}

func TestSeOpenshiftRunPipelineDataSource_ReadByID(t *testing.T) {
	for _, tc := range seOpenshiftRunPipelineCases() {
		t.Run(tc.name, func(t *testing.T) {
			c := newSeOpenshiftRunPipelineClients(t)
			c.se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String("some project"),
			}).Return(tc.endpoint(), nil)
			ds := tc.newDS()
			tc.setDSClient(ds, c)

			resp := readDS(t, ds, map[string]string{"project_id": "some project", "service_endpoint_id": importTestEndpointID.String()})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, "some project", stringAttr(t, resp.State, "project_id").ValueString())
			for attr, want := range tc.wantDataSource {
				assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
			}
			var auth types.Map
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
			assert.NotEmpty(t, auth.Elements()["scheme"].(types.String).ValueString())
		})
	}
}

func TestSeOpenshiftRunPipelineDataSource_ReadByName(t *testing.T) {
	for _, tc := range seOpenshiftRunPipelineCases() {
		t.Run(tc.name, func(t *testing.T) {
			c := newSeOpenshiftRunPipelineClients(t)
			c.se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), serviceendpoint.GetServiceEndpointsByNamesArgs{
				Project:       converter.String("p"),
				EndpointNames: &[]string{"the-name"},
				Type:          converter.String(tc.endpointTyp),
			}).Return(&[]serviceendpoint.ServiceEndpoint{*tc.endpoint()}, nil)
			ds := tc.newDS()
			tc.setDSClient(ds, c)

			resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_name": "the-name"})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			for attr, want := range tc.wantDataSource {
				assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
			}
		})
	}
}

func TestSeOpenshiftRunPipelineDataSource_Errors(t *testing.T) {
	for _, tc := range seOpenshiftRunPipelineCases() {
		t.Run(tc.name, func(t *testing.T) {
			wrongType := tc.endpoint()
			wrongType.Type = converter.String("someothertype")
			byID := map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()}

			cases := map[string]struct {
				cfg   map[string]string
				setup func(c *seOpenshiftRunPipelineClients)
				want  string
			}{
				"404 by id": {cfg: byID, want: "no service endpoint with ID", setup: func(c *seOpenshiftRunPipelineClients) {
					c.se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(404)})
				}},
				"api error by id": {cfg: byID, want: "kaboom", setup: func(c *seOpenshiftRunPipelineClients) {
					c.se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, errors.New("kaboom"))
				}},
				"wrong type by id": {cfg: byID, want: "someothertype", setup: func(c *seOpenshiftRunPipelineClients) {
					c.se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(wrongType, nil)
				}},
				"no match by name": {cfg: map[string]string{"project_id": "p", "service_endpoint_name": "n"}, want: "found in project", setup: func(c *seOpenshiftRunPipelineClients) {
					c.se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), gomock.Any()).Return(&[]serviceendpoint.ServiceEndpoint{}, nil)
				}},
			}
			for name, cs := range cases {
				t.Run(name, func(t *testing.T) {
					c := newSeOpenshiftRunPipelineClients(t)
					cs.setup(c)
					ds := tc.newDS()
					tc.setDSClient(ds, c)
					resp := readDS(t, ds, cs.cfg)
					require.True(t, resp.Diagnostics.HasError())
					assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), cs.want)
				})
			}
		})
	}
}

func TestSeOpenshiftRunPipelineDataSource_ReadWithoutClient(t *testing.T) {
	for _, tc := range seOpenshiftRunPipelineCases() {
		t.Run(tc.name, func(t *testing.T) {
			resp := readDS(t, tc.newDS(), map[string]string{"project_id": "p", "service_endpoint_name": "n"})
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

// seOpenshiftRunPipelineState builds a populated state for a resource from a model.
func seOpenshiftRunPipelineState(t *testing.T, r resource.Resource, model any) tfsdk.State {
	t.Helper()
	sResp, typ := resourceSchemaAndType(t, r)
	state := tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}
	require.False(t, state.Set(context.Background(), model).HasError())
	return state
}

func TestSeOpenshiftDataSource_RejectsUnparsableAcceptUntrustedCerts(t *testing.T) {
	c := newSeOpenshiftRunPipelineClients(t)
	ep := seOpenshiftRunPipelineCases()[0].endpoint()
	ep.Authorization.Parameters = &map[string]string{"acceptUntrustedCerts": "maybe"}
	c.se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)
	ds := NewServiceEndpointOpenshiftDataSource()
	ds.(*ServiceEndpointOpenshiftDataSource).client = c.agg

	resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "maybe")
}

// An unparsable acceptUntrustedCerts value in Read is a diagnostic naming the
// endpoint and the raw value, and the prior state is not replaced.
func TestSeOpenshift_ReadRejectsUnparsableAcceptUntrustedCerts(t *testing.T) {
	c := newSeOpenshiftRunPipelineClients(t)
	good := seOpenshiftRunPipelineCases()[0].endpoint()
	good.Authorization.Parameters = &map[string]string{"acceptUntrustedCerts": "true"}
	bad := seOpenshiftRunPipelineCases()[0].endpoint()
	bad.Authorization.Parameters = &map[string]string{"acceptUntrustedCerts": "maybe"}
	gomock.InOrder(
		c.se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(good, nil),
		c.se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(bad, nil),
	)
	r := NewServiceEndpointOpenshiftResource()
	r.(*ServiceEndpointOpenshiftResource).client = c.agg

	imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
	first := runReadFrom(t, r, imp.State)
	require.False(t, first.Diagnostics.HasError(), "%v", first.Diagnostics)

	read := runReadFrom(t, r, first.State)
	require.True(t, read.Diagnostics.HasError())
	detail := read.Diagnostics.Errors()[0].Detail()
	assert.Contains(t, detail, "maybe")
	assert.Contains(t, detail, importTestEndpointID.String())
	assert.False(t, read.State.Raw.IsNull(), "an unparsable value must not remove the resource")
	var got types.Bool
	require.False(t, read.State.GetAttribute(context.Background(), path.Root("accept_untrusted_certs"), &got).HasError())
	assert.True(t, got.ValueBool(), "the prior state value is untouched, the failure is reported")
}
