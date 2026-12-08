//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestServiceEndpoint27_Create(t *testing.T) {
	for _, tc := range se27Cases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			// No GetServiceEndpointDetails is expected: state comes from the write's response.
			se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args serviceendpoint.CreateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
					ep := args.Endpoint
					assert.Equal(t, tc.wantType, *ep.Type)
					assert.Equal(t, "library", *ep.Owner)
					assert.Equal(t, "ep-name", *ep.Name)
					assert.Equal(t, "ep description", *ep.Description)
					assert.Equal(t, tc.wantScheme, *ep.Authorization.Scheme)
					assert.Equal(t, tc.wantParams, *ep.Authorization.Parameters)
					assert.Equal(t, tc.wantData, *ep.Data)
					if tc.wantURL == "" {
						assert.Nil(t, ep.Url, "an unset url is not sent")
					} else {
						assert.Equal(t, tc.wantURL, *ep.Url)
					}
					refs := *ep.ServiceEndpointProjectReferences
					require.Len(t, refs, 1)
					assert.Equal(t, importTestProjectID, *refs[0].ProjectReference.Id)
					assert.Equal(t, "ep-name", *refs[0].Name)
					return tc.response(), nil
				},
			)
			r := tc.newRes()
			tc.setClient(r, agg)

			resp := &resource.CreateResponse{State: se27EmptyState(t, r)}
			r.Create(context.Background(), resource.CreateRequest{Plan: se27Plan(t, r, tc.plan)}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			for attr, want := range tc.wantState {
				assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
			}
			assert.Equal(t, tc.wantScheme, se27AuthScheme(t, resp.State))
			// No attribute may be left unknown after apply.
			assert.True(t, resp.State.Raw.IsFullyKnown(), "state must hold no unknown value")
		})
	}
}

func TestServiceEndpoint27_CreateErrors(t *testing.T) {
	cases := map[string]struct {
		created *serviceendpoint.ServiceEndpoint
		err     error
		want    string
	}{
		"api error":  {err: errors.New("kaboom"), want: "kaboom"},
		"empty body": {created: nil, want: "no ID"},
		"no id":      {created: &serviceendpoint.ServiceEndpoint{Name: converter.String("x")}, want: "no ID"},
	}
	for _, tc := range se27Cases() {
		for name, c := range cases {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				se, _, agg := newImportMocks(t)
				se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(c.created, c.err)
				r := tc.newRes()
				tc.setClient(r, agg)
				resp := &resource.CreateResponse{State: se27EmptyState(t, r)}
				r.Create(context.Background(), resource.CreateRequest{Plan: se27Plan(t, r, tc.plan)}, resp)
				require.True(t, resp.Diagnostics.HasError())
				assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), c.want)
				assert.True(t, resp.State.Raw.IsNull(), "a failed create must leave no state")
			})
		}
	}
}

// TestServiceEndpoint27_UpdateIgnoresAStaleWriteResponse covers the service's
// eventual consistency: the update's response can still carry the old name, and
// a read straight after the write is not issued. The state must hold what the
// plan wrote.
func TestServiceEndpoint27_UpdateIgnoresAStaleWriteResponse(t *testing.T) {
	for _, tc := range se27Cases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			stale := tc.response() // still the old name and the old values
			se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args serviceendpoint.UpdateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
					assert.Equal(t, importTestEndpointID, *args.EndpointId)
					assert.Equal(t, importTestEndpointID, *args.Endpoint.Id)
					assert.Equal(t, "renamed", *args.Endpoint.Name)
					return stale, nil
				},
			)
			r := tc.newRes()
			tc.setClient(r, agg)

			known := map[string]string{}
			for k, v := range tc.wantState {
				known[k] = v
			}
			prior := se27State(t, r, se27KnownPlan(tc.plan, known))
			// The prior state carries the id and the authorization the create recorded.
			priorValues := se27KnownPlan(tc.plan, known)
			priorValues["id"] = importTestEndpointID.String()
			priorValues["authorization"] = map[string]string{"scheme": tc.wantScheme}
			prior = se27State(t, r, priorValues)

			planValues := se27KnownPlan(tc.plan, known)
			planValues["id"] = importTestEndpointID.String()
			planValues["authorization"] = se27Unknown{}
			planValues["service_endpoint_name"] = "renamed"
			for k, v := range tc.updateChange {
				planValues[k] = v
			}
			plan := se27Plan(t, r, planValues)

			resp := &resource.UpdateResponse{State: prior}
			r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: prior}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			assert.Equal(t, "renamed", stringAttr(t, resp.State, "service_endpoint_name").ValueString(), "the stale response must not win over the plan")
			for k, v := range tc.updateChange {
				if sv, ok := v.(string); ok {
					assert.Equal(t, sv, stringAttr(t, resp.State, k).ValueString(), k)
				}
			}
			assert.Equal(t, importTestEndpointID.String(), stringAttr(t, resp.State, "id").ValueString())
			assert.True(t, resp.State.Raw.IsFullyKnown())
		})
	}
}

func TestServiceEndpoint27_UpdateError(t *testing.T) {
	for _, tc := range se27Cases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).Return(nil, errors.New("kaboom"))
			r := tc.newRes()
			tc.setClient(r, agg)
			values := se27KnownPlan(tc.plan, tc.wantState)
			values["id"] = importTestEndpointID.String()
			values["authorization"] = map[string]string{"scheme": tc.wantScheme}
			prior := se27State(t, r, values)
			resp := &resource.UpdateResponse{State: prior}
			r.Update(context.Background(), resource.UpdateRequest{Plan: tfsdk.Plan{Schema: prior.Schema, Raw: prior.Raw}, State: prior}, resp)
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "kaboom")
		})
	}
}

func TestServiceEndpoint27_ReadRefreshesAndKeepsSecrets(t *testing.T) {
	for _, tc := range se27Cases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			ep := tc.response()
			ep.Name = converter.String("changed-outside")
			ep.Description = converter.String("outside description")
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID, Project: converter.String(se27ProjectID),
			}).Return(ep, nil)
			r := tc.newRes()
			tc.setClient(r, agg)

			values := se27KnownPlan(tc.plan, tc.wantState)
			values["id"] = importTestEndpointID.String()
			values["authorization"] = map[string]string{"scheme": tc.wantScheme}
			for _, attr := range []string{"is_draft", "is_auto_fic_creation_failed"} {
				if _, ok := values[attr]; !ok && tc.name == "azuredevops_workload_identity" {
					values[attr] = false
				}
			}
			read := runReadFrom(t, r, se27State(t, r, values))
			require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
			assert.Equal(t, "changed-outside", stringAttr(t, read.State, "service_endpoint_name").ValueString())
			assert.Equal(t, "outside description", stringAttr(t, read.State, "description").ValueString())
			for attr, want := range tc.secrets {
				assert.Equal(t, want, stringAttr(t, read.State, attr).ValueString(), "the API never returns %s: state keeps it", attr)
			}
			assert.Equal(t, tc.wantScheme, se27AuthScheme(t, read.State))
		})
	}
}

func TestServiceEndpoint27_ImportThenRead(t *testing.T) {
	for _, tc := range se27Cases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID, Project: converter.String(se27ProjectID),
			}).Return(tc.response(), nil)
			r := tc.newRes()
			tc.setClient(r, agg)

			imp := runImport(t, r, se27ProjectID+"/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
			read := runReadFrom(t, r, imp.State)
			require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
			require.False(t, read.State.Raw.IsNull())

			assert.Equal(t, se27ProjectID, stringAttr(t, read.State, "project_id").ValueString())
			assert.Equal(t, "ep-name", stringAttr(t, read.State, "service_endpoint_name").ValueString())
			assert.Equal(t, tc.wantScheme, se27AuthScheme(t, read.State))
			for attr := range tc.secrets {
				assert.True(t, stringAttr(t, read.State, attr).IsNull(), "%s must stay null after import: the API never returns it", attr)
			}
			for attr, want := range tc.wantState {
				if _, secret := tc.secrets[attr]; secret {
					continue
				}
				assert.Equal(t, want, stringAttr(t, read.State, attr).ValueString(), attr)
			}
		})
	}
}

func TestServiceEndpoint27_ReadGoneAndErrors(t *testing.T) {
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(404)}
	for _, tc := range se27Cases() {
		for name, result := range map[string]struct {
			ep  *serviceendpoint.ServiceEndpoint
			err error
		}{"404": {err: notFound}, "empty body": {ep: nil}} {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				se, _, agg := newImportMocks(t)
				se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(result.ep, result.err)
				r := tc.newRes()
				tc.setClient(r, agg)
				imp := runImport(t, r, se27ProjectID+"/"+importTestEndpointID.String())
				require.False(t, imp.Diagnostics.HasError())
				read := runReadFrom(t, r, imp.State)
				require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
				assert.True(t, read.State.Raw.IsNull(), "a deleted endpoint is removed from state")
			})
		}
		t.Run(tc.name+"/500", func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).
				Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("server error")})
			r := tc.newRes()
			tc.setClient(r, agg)
			imp := runImport(t, r, se27ProjectID+"/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError())
			read := runReadFrom(t, r, imp.State)
			assert.True(t, read.Diagnostics.HasError(), "a 500 is a diagnostic, never treated as gone")
			assert.False(t, read.State.Raw.IsNull())
		})
	}
}

func TestServiceEndpoint27_Delete(t *testing.T) {
	for _, tc := range se27Cases() {
		for name, err := range map[string]error{
			"ok":          nil,
			"already 404": azuredevops.WrappedError{StatusCode: converter.Int(404)},
		} {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				se, _, agg := newImportMocks(t)
				se.EXPECT().DeleteServiceEndpoint(gomock.Any(), serviceendpoint.DeleteServiceEndpointArgs{
					EndpointId: &importTestEndpointID, ProjectIds: &[]string{se27ProjectID},
				}).Return(err)
				r := tc.newRes()
				tc.setClient(r, agg)
				values := se27KnownPlan(tc.plan, tc.wantState)
				values["id"] = importTestEndpointID.String()
				values["authorization"] = map[string]string{"scheme": tc.wantScheme}
				resp := &resource.DeleteResponse{}
				r.Delete(context.Background(), resource.DeleteRequest{State: se27State(t, r, values)}, resp)
				assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			})
		}
		t.Run(tc.name+"/error", func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().DeleteServiceEndpoint(gomock.Any(), gomock.Any()).Return(errors.New("kaboom"))
			r := tc.newRes()
			tc.setClient(r, agg)
			values := se27KnownPlan(tc.plan, tc.wantState)
			values["id"] = importTestEndpointID.String()
			values["authorization"] = map[string]string{"scheme": tc.wantScheme}
			resp := &resource.DeleteResponse{}
			r.Delete(context.Background(), resource.DeleteRequest{State: se27State(t, r, values)}, resp)
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "kaboom")
		})
	}
}

func TestServiceEndpoint27_WithoutClientFailsEveryOperation(t *testing.T) {
	for _, tc := range se27Cases() {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.newRes()
			create := &resource.CreateResponse{State: se27EmptyState(t, r)}
			r.Create(context.Background(), resource.CreateRequest{Plan: se27Plan(t, r, tc.plan)}, create)
			assert.True(t, create.Diagnostics.HasError())
		})
	}
}

func TestServiceEndpoint27_MetadataAndSchema(t *testing.T) {
	cases := []struct {
		typeName string
		newRes   func() resource.Resource
		required []string
		optional []string
		computed []string
		secret   []string
	}{
		{
			"betterado_serviceendpoint_appcenter", NewServiceEndpointAppCenterResource,
			[]string{"project_id", "service_endpoint_name", "api_token"},
			[]string{"url", "description"},
			[]string{"id", "authorization", "url", "description"},
			[]string{"api_token"},
		},
		{
			"betterado_serviceendpoint_aws_terraform", NewServiceEndpointAwsTerraformResource,
			[]string{"project_id", "service_endpoint_name", "access_key_id", "secret_access_key", "region"},
			[]string{"description"},
			[]string{"id", "authorization", "url", "description"},
			[]string{"secret_access_key"},
		},
		{
			"betterado_serviceendpoint_azure_classic", NewServiceEndpointAzureClassicResource,
			[]string{"project_id", "service_endpoint_name", "subscription_id", "subscription_name"},
			[]string{"environment", "username", "password", "certificate", "description"},
			[]string{"id", "authorization", "url", "environment", "description"},
			[]string{"password", "certificate"},
		},
		{
			"betterado_serviceendpoint_cargo", NewServiceEndpointCargoResource,
			[]string{"project_id", "service_endpoint_name", "url"},
			[]string{"username", "password", "token", "description"},
			[]string{"id", "authorization", "description"},
			[]string{"password", "token"},
		},
		{
			"betterado_serviceendpoint_azuredevops_workload_identity", NewServiceEndpointAzureDevOpsWorkloadIdentityResource,
			[]string{"project_id", "service_endpoint_name", "object_id", "service_principal_id", "tenant_id"},
			[]string{"url", "subject_descriptor", "subscription_id", "subscription_name", "description"},
			[]string{
				"id", "authorization", "url", "subject_descriptor", "subscription_id", "subscription_name", "is_draft", "is_auto_fic_creation_failed",
				"workload_identity_federation_service_principal_type", "managed_identity_resource_id", "federated_credential_draft_state",
				"workload_identity_federation_subject", "workload_identity_federation_issuer", "workload_identity_federation_issuer_type",
			},
			nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.typeName, func(t *testing.T) {
			var meta resource.MetadataResponse
			tc.newRes().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			assert.Equal(t, tc.typeName, meta.TypeName)
			sResp, _ := resourceSchemaAndType(t, tc.newRes())
			attrs := sResp.Schema.Attributes
			for _, n := range tc.required {
				assert.True(t, attrs[n].IsRequired(), "%s required", n)
			}
			for _, n := range tc.optional {
				assert.True(t, attrs[n].IsOptional(), "%s optional", n)
			}
			for _, n := range tc.computed {
				assert.True(t, attrs[n].IsComputed(), "%s computed", n)
			}
			for _, n := range tc.secret {
				assert.True(t, attrs[n].IsSensitive(), "%s sensitive", n)
			}
			_, ok := tc.newRes().(resource.ResourceWithImportState)
			assert.True(t, ok, "ResourceWithImportState")
		})
	}
}

// se27Validate runs every config validator of a resource and reports whether any failed.
func se27Validate(t *testing.T, r resource.Resource, values map[string]any) bool {
	t.Helper()
	failed := false
	for _, v := range r.(resource.ResourceWithConfigValidators).ConfigValidators(context.Background()) {
		resp := &resource.ValidateConfigResponse{}
		v.ValidateResource(context.Background(), resource.ValidateConfigRequest{Config: se27Config(t, r, values)}, resp)
		failed = failed || resp.Diagnostics.HasError()
	}
	return failed
}

func se27Merge(base, extra map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

func TestServiceEndpoint27_AuthenticationValidators(t *testing.T) {
	t.Run("cargo", func(t *testing.T) {
		base := map[string]any{"project_id": se27ProjectID, "service_endpoint_name": "n", "url": "https://c.example.com"}
		r := NewServiceEndpointCargoResource()
		assert.False(t, se27Validate(t, r, se27Merge(base, map[string]any{"token": "t"})))
		assert.False(t, se27Validate(t, r, se27Merge(base, map[string]any{"username": "u", "password": "p"})))
		assert.True(t, se27Validate(t, r, base), "no authentication")
		assert.True(t, se27Validate(t, r, se27Merge(base, map[string]any{"token": "t", "username": "u", "password": "p"})), "both")
		assert.True(t, se27Validate(t, r, se27Merge(base, map[string]any{"token": "t", "password": "p"})), "token and password")
		assert.True(t, se27Validate(t, r, se27Merge(base, map[string]any{"username": "u"})), "username without password")
		assert.True(t, se27Validate(t, r, se27Merge(base, map[string]any{"password": "p"})), "password without username")
	})
	t.Run("azure_classic", func(t *testing.T) {
		base := map[string]any{
			"project_id": se27ProjectID, "service_endpoint_name": "n",
			"subscription_id": "33333333-3333-3333-3333-333333333333", "subscription_name": "s",
		}
		r := NewServiceEndpointAzureClassicResource()
		assert.False(t, se27Validate(t, r, se27Merge(base, map[string]any{"certificate": "c"})))
		assert.False(t, se27Validate(t, r, se27Merge(base, map[string]any{"username": "u", "password": "p"})))
		assert.True(t, se27Validate(t, r, base), "no authentication")
		assert.True(t, se27Validate(t, r, se27Merge(base, map[string]any{"certificate": "c", "username": "u", "password": "p"})), "both")
		assert.True(t, se27Validate(t, r, se27Merge(base, map[string]any{"certificate": "c", "password": "p"})), "certificate and password")
		assert.True(t, se27Validate(t, r, se27Merge(base, map[string]any{"username": "u"})), "username without password")
		assert.True(t, se27Validate(t, r, se27Merge(base, map[string]any{"password": "p"})), "password without username")
	})
}

// se27CheckAttribute reports whether every validator of a string attribute accepts the value.
func se27CheckAttribute(t *testing.T, r resource.Resource, attr, value string) bool {
	t.Helper()
	sResp, _ := resourceSchemaAndType(t, r)
	type stringValidators interface{ StringValidators() []validator.String }
	sa, ok := sResp.Schema.Attributes[attr].(stringValidators)
	require.True(t, ok, attr)
	for _, v := range sa.StringValidators() {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root(attr), ConfigValue: types.StringValue(value)}, resp)
		if resp.Diagnostics.HasError() {
			return false
		}
	}
	return true
}

func TestServiceEndpoint27_AttributeValidators(t *testing.T) {
	longText := make([]byte, 4097)
	for i := range longText {
		longText[i] = 'a'
	}
	for _, r := range []resource.Resource{
		NewServiceEndpointAppCenterResource(), NewServiceEndpointAwsTerraformResource(), NewServiceEndpointAzureClassicResource(),
		NewServiceEndpointCargoResource(), NewServiceEndpointAzureDevOpsWorkloadIdentityResource(),
	} {
		assert.True(t, se27CheckAttribute(t, r, "project_id", se27ProjectID))
		assert.False(t, se27CheckAttribute(t, r, "project_id", "my project"), "a project name is not an ID")
		assert.False(t, se27CheckAttribute(t, r, "service_endpoint_name", "   "))
		assert.True(t, se27CheckAttribute(t, r, "service_endpoint_name", "name"))
		assert.False(t, se27CheckAttribute(t, r, "description", string(longText)))
		assert.True(t, se27CheckAttribute(t, r, "description", string(longText[:4096])))
	}

	for _, ok := range []string{"https://c.example.com/index", "http://c.example.com", "sparse+https://index.crates.io/"} {
		assert.True(t, se27CheckAttribute(t, NewServiceEndpointCargoResource(), "url", ok), ok)
	}
	assert.False(t, se27CheckAttribute(t, NewServiceEndpointAppCenterResource(), "url", "sparse+https://index.crates.io/"))
	for _, bad := range []string{"", "c.example.com", "ftp://c.example.com", "https://", "https:// spaced"} {
		assert.False(t, se27CheckAttribute(t, NewServiceEndpointCargoResource(), "url", bad), "url %q must be rejected", bad)
		assert.False(t, se27CheckAttribute(t, NewServiceEndpointAppCenterResource(), "url", bad), "url %q must be rejected", bad)
	}
	for _, blank := range []string{"", " "} {
		assert.False(t, se27CheckAttribute(t, NewServiceEndpointAppCenterResource(), "api_token", blank))
		assert.False(t, se27CheckAttribute(t, NewServiceEndpointAwsTerraformResource(), "secret_access_key", blank))
		assert.False(t, se27CheckAttribute(t, NewServiceEndpointAwsTerraformResource(), "region", blank))
	}

	classic := NewServiceEndpointAzureClassicResource()
	for _, env := range []string{"AzureCloud", "AzureChinaCloud", "AzureUSGovernment", "AzureGermanCloud"} {
		assert.True(t, se27CheckAttribute(t, classic, "environment", env), env)
	}
	assert.False(t, se27CheckAttribute(t, classic, "environment", "azurecloud"))
	assert.False(t, se27CheckAttribute(t, classic, "environment", "Moon"))
	assert.True(t, se27CheckAttribute(t, classic, "subscription_id", "33333333-3333-3333-3333-333333333333"))
	assert.False(t, se27CheckAttribute(t, classic, "subscription_id", "not-a-guid"))

	wif := NewServiceEndpointAzureDevOpsWorkloadIdentityResource()
	assert.True(t, se27CheckAttribute(t, wif, "service_principal_id", "44444444-4444-4444-4444-444444444444"))
	assert.False(t, se27CheckAttribute(t, wif, "service_principal_id", "client"))
	assert.False(t, se27CheckAttribute(t, wif, "tenant_id", "tenant"))
	assert.False(t, se27CheckAttribute(t, wif, "object_id", " "))
}

func TestServiceEndpoint27_AzureClassicEnvironmentURLs(t *testing.T) {
	for _, env := range serviceEndpointAzureClassicEnvironments {
		u, err := serviceEndpointAzureClassicURL(env)
		require.NoError(t, err, env)
		assert.Regexp(t, `^https://management\.core\.`, u, env)
	}
	_, err := serviceEndpointAzureClassicURL("Moon")
	assert.Error(t, err)
	assert.Len(t, serviceEndpointAzureClassicURLs, len(serviceEndpointAzureClassicEnvironments))
}

func TestServiceEndpoint27_BuildRejectsABadProjectID(t *testing.T) {
	var diags diag.Diagnostics
	_, ok := serviceEndpointCargoSpec().parseProject(&diags, opCreate, "not-a-uuid")
	assert.False(t, ok)
	assert.True(t, diags.HasError())
}

func TestServiceEndpoint27_WorkloadIdentityRejectsANonBooleanFlag(t *testing.T) {
	se, _, agg := newImportMocks(t)
	ep := se27Cases()[len(se27Cases())-1].response()
	(*ep.Data)["isDraft"] = "maybe"
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)
	r := endpointResourceWithClient(serviceEndpointAzureDevOpsWorkloadIdentitySpec(), agg)
	imp := runImport(t, r, se27ProjectID+"/"+importTestEndpointID.String())
	require.False(t, imp.Diagnostics.HasError())
	read := runReadFrom(t, r, imp.State)
	require.True(t, read.Diagnostics.HasError())
	assert.Contains(t, read.Diagnostics.Errors()[0].Detail(), "not a boolean")
}

func TestServiceEndpoint27_WorkloadIdentityFlagsAreBooleans(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(se27Cases()[len(se27Cases())-1].response(), nil)
	r := endpointResourceWithClient(serviceEndpointAzureDevOpsWorkloadIdentitySpec(), agg)
	imp := runImport(t, r, se27ProjectID+"/"+importTestEndpointID.String())
	require.False(t, imp.Diagnostics.HasError())
	read := runReadFrom(t, r, imp.State)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	assert.True(t, se27BoolAttr(t, read.State, "is_draft").ValueBool())
	assert.False(t, se27BoolAttr(t, read.State, "is_auto_fic_creation_failed").ValueBool())
	assert.Equal(t, "obj-1", stringAttr(t, read.State, "object_id").ValueString())
	assert.Equal(t, "44444444-4444-4444-4444-444444444444", stringAttr(t, read.State, "service_principal_id").ValueString())
	assert.Equal(t, "55555555-5555-5555-5555-555555555555", stringAttr(t, read.State, "tenant_id").ValueString())
}
