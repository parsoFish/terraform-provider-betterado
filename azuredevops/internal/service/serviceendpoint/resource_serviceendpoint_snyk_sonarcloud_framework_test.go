//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// Tests of the Snyk and SonarCloud service endpoint resources: import, the
// not-found handling of Read, and (SonarCloud) the write paths.

const (
	se21SonarCloudToken = "sonar-token-value"
	se21SnykToken       = "00000000-0000-0000-0000-000000000001"
)

type se21ResourceCase struct {
	name        string
	newResource func() resource.Resource
	endpoint    *serviceendpoint.ServiceEndpoint
	// wantAfterImport: attribute -> value after ImportState + Read.
	wantAfterImport map[string]string
	secretAttr      string
}

func se21ResourceCases() []se21ResourceCase {
	token := converter.String("Token")
	return []se21ResourceCase{
		{
			name:        "snyk",
			newResource: NewServiceEndpointSnykResource,
			endpoint: &serviceendpoint.ServiceEndpoint{
				Id:            &importTestEndpointID,
				Name:          converter.String("ep-snyk"),
				Description:   converter.String("snyk desc"),
				Url:           converter.String("https://snyk.example.com/"),
				Authorization: &serviceendpoint.EndpointAuthorization{Scheme: token},
			},
			wantAfterImport: map[string]string{
				"project_id":            importTestProjectID.String(),
				"id":                    importTestEndpointID.String(),
				"service_endpoint_name": "ep-snyk",
				"description":           "snyk desc",
				"server_url":            "https://snyk.example.com/",
			},
			secretAttr: "api_token",
		},
		{
			name:        "sonarcloud",
			newResource: NewServiceEndpointSonarCloudResource,
			endpoint: &serviceendpoint.ServiceEndpoint{
				Id:            &importTestEndpointID,
				Name:          converter.String("ep-sonar"),
				Description:   converter.String("sonar desc"),
				Url:           converter.String(serviceEndpointSonarCloudURL),
				Authorization: &serviceendpoint.EndpointAuthorization{Scheme: token},
			},
			wantAfterImport: map[string]string{
				"project_id":            importTestProjectID.String(),
				"id":                    importTestEndpointID.String(),
				"service_endpoint_name": "ep-sonar",
				"description":           "sonar desc",
			},
			secretAttr: "token",
		},
	}
}

func se21SetResourceClient(t *testing.T, r resource.Resource) *azdosdkmocks.MockServiceendpointClient {
	t.Helper()
	se, _ := se21SetResourceClientWithCore(t, r)
	return se
}

func se21SetResourceClientWithCore(t *testing.T, r resource.Resource) (*azdosdkmocks.MockServiceendpointClient, *azdosdkmocks.MockCoreClient) {
	t.Helper()
	se, co, agg := newImportMocks(t)
	switch v := r.(type) {
	case *ServiceEndpointSnykResource:
		v.client = agg
	case *ServiceEndpointSonarCloudResource:
		v.client = agg
	default:
		t.Fatalf("unexpected resource type %T", r)
	}
	return se, co
}

func TestSe21Resources_ImplementImportState(t *testing.T) {
	for _, tc := range se21ResourceCases() {
		_, ok := tc.newResource().(resource.ResourceWithImportState)
		assert.True(t, ok, tc.name)
	}
}

func TestSe21Resources_ImportThenRead(t *testing.T) {
	for _, tc := range se21ResourceCases() {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.newResource()
			se := se21SetResourceClient(t, r)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String(importTestProjectID.String()),
			}).Return(tc.endpoint, nil)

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
			assert.True(t, stringAttr(t, read.State, tc.secretAttr).IsNull(), "%s must stay null: the API never returns it", tc.secretAttr)
			var auth types.Map
			require.False(t, read.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
			assert.Equal(t, "Token", auth.Elements()["scheme"].(types.String).ValueString())
		})
	}
}

func TestSe21Resources_ImportResolvesProjectName(t *testing.T) {
	for _, tc := range se21ResourceCases() {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.newResource()
			_, co := se21SetResourceClientWithCore(t, r)
			co.EXPECT().GetProject(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args core.GetProjectArgs) (*core.TeamProject, error) {
					require.NotNil(t, args.ProjectId)
					assert.Equal(t, "my project", *args.ProjectId)
					return &core.TeamProject{Id: &importTestProjectID}, nil
				},
			)
			imp := runImport(t, r, "my project/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
			assert.Equal(t, importTestProjectID.String(), stringAttr(t, imp.State, "project_id").ValueString())
			assert.Equal(t, importTestEndpointID.String(), stringAttr(t, imp.State, "id").ValueString())
		})
	}
}

func TestSe21Resources_ImportRejectsBadInput(t *testing.T) {
	for _, tc := range se21ResourceCases() {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.newResource()
			se21SetResourceClient(t, r) // any API call fails the test
			for _, bad := range []string{"", importTestEndpointID.String(), "p/not-a-uuid", "p/" + importTestEndpointID.String() + "/x"} {
				assert.True(t, runImport(t, r, bad).Diagnostics.HasError(), "id %q", bad)
			}
		})
	}
}

func TestSe21Resources_ReadRemovesDeletedEndpoint(t *testing.T) {
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(404)}
	for _, tc := range se21ResourceCases() {
		for name, result := range map[string]struct {
			ep  *serviceendpoint.ServiceEndpoint
			err error
		}{
			"404":        {err: notFound},
			"empty body": {ep: nil},
		} {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				r := tc.newResource()
				se := se21SetResourceClient(t, r)
				se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(result.ep, result.err)
				imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
				require.False(t, imp.Diagnostics.HasError())

				read := runReadFrom(t, r, imp.State)
				require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
				assert.True(t, read.State.Raw.IsNull(), "a deleted endpoint must be removed from state")
			})
		}
	}
}

func TestSe21Resources_ReadReturnsOtherErrors(t *testing.T) {
	for _, tc := range se21ResourceCases() {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.newResource()
			se := se21SetResourceClient(t, r)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).
				Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("server error")})
			imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError())

			read := runReadFrom(t, r, imp.State)
			assert.True(t, read.Diagnostics.HasError(), "a 500 must be a diagnostic, never treated as gone")
			assert.False(t, read.State.Raw.IsNull())
		})
	}
}

// ── SonarCloud write paths ────────────────────────────────────────────────────

func se21SonarCloudResource(t *testing.T) (*ServiceEndpointSonarCloudResource, *azdosdkmocks.MockServiceendpointClient) {
	t.Helper()
	r := NewServiceEndpointSonarCloudResource().(*ServiceEndpointSonarCloudResource)
	return r, se21SetResourceClient(t, r)
}

func se21SonarCloudPlan(t *testing.T, r resource.Resource, model serviceEndpointSonarCloudModel) tfsdk.Plan {
	t.Helper()
	sResp, typ := resourceSchemaAndType(t, r)
	plan := tfsdk.Plan{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}
	require.False(t, plan.Set(context.Background(), &model).HasError())
	return plan
}

func se21SonarCloudState(t *testing.T, r resource.Resource, model serviceEndpointSonarCloudModel) tfsdk.State {
	t.Helper()
	sResp, typ := resourceSchemaAndType(t, r)
	state := tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}
	require.False(t, state.Set(context.Background(), &model).HasError())
	return state
}

func se21SonarCloudModel(id types.String) serviceEndpointSonarCloudModel {
	return serviceEndpointSonarCloudModel{
		ID:                  id,
		ProjectID:           types.StringValue(importTestProjectID.String()),
		ServiceEndpointName: types.StringValue("ep-sonar"),
		Description:         types.StringValue("Managed by Terraform"),
		Token:               types.StringValue(se21SonarCloudToken),
		Authorization:       types.MapUnknown(types.StringType),
	}
}

func TestSe21SonarCloud_CreateSendsEndpointAndBuildsStateWithoutReading(t *testing.T) {
	r, se := se21SonarCloudResource(t)
	// No GetServiceEndpointDetails is expected: a read straight after the write
	// could return stale data, so state is built from the plan and the write's ID.
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args serviceendpoint.CreateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
			ep := args.Endpoint
			require.NotNil(t, ep)
			assert.Equal(t, "sonarcloud", *ep.Type)
			assert.Equal(t, "https://sonarcloud.io", *ep.Url)
			assert.Equal(t, "ep-sonar", *ep.Name)
			assert.Equal(t, "Managed by Terraform", *ep.Description)
			assert.Equal(t, "Token", *ep.Authorization.Scheme)
			assert.Equal(t, map[string]string{"apitoken": se21SonarCloudToken}, *ep.Authorization.Parameters)
			refs := *ep.ServiceEndpointProjectReferences
			require.Len(t, refs, 1)
			assert.Equal(t, importTestProjectID, *refs[0].ProjectReference.Id)
			assert.Nil(t, ep.Id)
			return &serviceendpoint.ServiceEndpoint{Id: &importTestEndpointID, Name: converter.String("stale-name")}, nil
		},
	)

	model := se21SonarCloudModel(types.StringUnknown())
	resp := &resource.CreateResponse{State: se21SonarCloudState(t, r, model)}
	r.Create(context.Background(), resource.CreateRequest{Plan: se21SonarCloudPlan(t, r, model)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, importTestEndpointID.String(), stringAttr(t, resp.State, "id").ValueString())
	assert.Equal(t, "ep-sonar", stringAttr(t, resp.State, "service_endpoint_name").ValueString(), "state follows the plan, not a stale response")
	assert.Equal(t, se21SonarCloudToken, stringAttr(t, resp.State, "token").ValueString())
	var auth types.Map
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
	assert.Equal(t, "Token", auth.Elements()["scheme"].(types.String).ValueString())
}

func TestSe21SonarCloud_CreateErrors(t *testing.T) {
	cases := map[string]struct {
		ep   *serviceendpoint.ServiceEndpoint
		err  error
		want string
	}{
		"api error":      {err: errors.New("kaboom"), want: "kaboom"},
		"empty response": {ep: nil, want: "returned no endpoint"},
		"no id":          {ep: &serviceendpoint.ServiceEndpoint{}, want: "returned no endpoint"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r, se := se21SonarCloudResource(t)
			se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(c.ep, c.err)
			model := se21SonarCloudModel(types.StringUnknown())
			resp := &resource.CreateResponse{State: se21SonarCloudState(t, r, model)}
			r.Create(context.Background(), resource.CreateRequest{Plan: se21SonarCloudPlan(t, r, model)}, resp)
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), c.want)
		})
	}
}

func TestSe21SonarCloud_CreateRejectsInvalidProjectID(t *testing.T) {
	r, _ := se21SonarCloudResource(t) // no API call expected
	model := se21SonarCloudModel(types.StringUnknown())
	model.ProjectID = types.StringValue("not-a-uuid")
	resp := &resource.CreateResponse{State: se21SonarCloudState(t, r, model)}
	r.Create(context.Background(), resource.CreateRequest{Plan: se21SonarCloudPlan(t, r, model)}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestSe21SonarCloud_UpdateSendsEndpointAndBuildsStateWithoutReading(t *testing.T) {
	r, se := se21SonarCloudResource(t)
	se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args serviceendpoint.UpdateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
			assert.Equal(t, importTestEndpointID, *args.EndpointId)
			ep := args.Endpoint
			assert.Equal(t, importTestEndpointID, *ep.Id)
			assert.Equal(t, "renamed", *ep.Name)
			assert.Equal(t, "new description", *ep.Description)
			assert.Equal(t, map[string]string{"apitoken": "second-token"}, *ep.Authorization.Parameters)
			return &serviceendpoint.ServiceEndpoint{Id: &importTestEndpointID, Name: converter.String("old-name")}, nil
		},
	)

	id := types.StringValue(importTestEndpointID.String())
	plan := se21SonarCloudModel(types.StringUnknown())
	plan.ServiceEndpointName = types.StringValue("renamed")
	plan.Description = types.StringValue("new description")
	plan.Token = types.StringValue("second-token")
	resp := &resource.UpdateResponse{State: se21SonarCloudState(t, r, se21SonarCloudModel(id))}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  se21SonarCloudPlan(t, r, plan),
		State: se21SonarCloudState(t, r, se21SonarCloudModel(id)),
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, importTestEndpointID.String(), stringAttr(t, resp.State, "id").ValueString())
	assert.Equal(t, "renamed", stringAttr(t, resp.State, "service_endpoint_name").ValueString(), "a stale response must not turn a rename back")
	assert.Equal(t, "new description", stringAttr(t, resp.State, "description").ValueString())
	assert.Equal(t, "second-token", stringAttr(t, resp.State, "token").ValueString())
}

func TestSe21SonarCloud_UpdateError(t *testing.T) {
	r, se := se21SonarCloudResource(t)
	se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).Return(nil, errors.New("kaboom"))
	id := types.StringValue(importTestEndpointID.String())
	resp := &resource.UpdateResponse{State: se21SonarCloudState(t, r, se21SonarCloudModel(id))}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  se21SonarCloudPlan(t, r, se21SonarCloudModel(types.StringUnknown())),
		State: se21SonarCloudState(t, r, se21SonarCloudModel(id)),
	}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "kaboom")
}

func TestSe21SonarCloud_Delete(t *testing.T) {
	id := types.StringValue(importTestEndpointID.String())
	cases := map[string]struct {
		err     error
		wantErr bool
	}{
		"deleted":              {},
		"already gone is fine": {err: azuredevops.WrappedError{StatusCode: converter.Int(404)}},
		"other error":          {err: errors.New("kaboom"), wantErr: true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r, se := se21SonarCloudResource(t)
			se.EXPECT().DeleteServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args serviceendpoint.DeleteServiceEndpointArgs) error {
					assert.Equal(t, importTestEndpointID, *args.EndpointId)
					assert.Equal(t, []string{importTestProjectID.String()}, *args.ProjectIds)
					return c.err
				},
			)
			resp := &resource.DeleteResponse{}
			r.Delete(context.Background(), resource.DeleteRequest{State: se21SonarCloudState(t, r, se21SonarCloudModel(id))}, resp)
			assert.Equal(t, c.wantErr, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		})
	}
}

func TestSe21SonarCloud_WithoutClient(t *testing.T) {
	r := NewServiceEndpointSonarCloudResource().(*ServiceEndpointSonarCloudResource)
	model := se21SonarCloudModel(types.StringValue(importTestEndpointID.String()))
	cResp := &resource.CreateResponse{}
	r.Create(context.Background(), resource.CreateRequest{Plan: se21SonarCloudPlan(t, r, model)}, cResp)
	assert.True(t, cResp.Diagnostics.HasError())
	rResp := &resource.ReadResponse{State: se21SonarCloudState(t, r, model)}
	r.Read(context.Background(), resource.ReadRequest{State: se21SonarCloudState(t, r, model)}, rResp)
	assert.True(t, rResp.Diagnostics.HasError())
}

func TestSe21SonarCloud_SchemaValidators(t *testing.T) {
	r := NewServiceEndpointSonarCloudResource()
	sResp, _ := resourceSchemaAndType(t, r)
	attrs := sResp.Schema.Attributes

	assert.True(t, attrs["token"].IsSensitive())
	assert.True(t, attrs["description"].IsOptional())
	assert.True(t, attrs["description"].IsComputed())
	assert.True(t, attrs["authorization"].IsComputed())

	check := func(attr string, value string) bool {
		a, ok := attrs[attr].(interface{ StringValidators() []validator.String })
		require.True(t, ok, attr)
		failed := false
		for _, v := range a.StringValidators() {
			resp := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{
				Path: path.Root(attr), ConfigValue: types.StringValue(value),
			}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}

	assert.False(t, check("project_id", importTestProjectID.String()))
	assert.True(t, check("project_id", "not-a-uuid"))
	assert.False(t, check("service_endpoint_name", "name"))
	assert.True(t, check("service_endpoint_name", "   "))
	assert.True(t, check("service_endpoint_name", ""))
	assert.False(t, check("token", se21SonarCloudToken))
	assert.True(t, check("token", " "))
	assert.False(t, check("description", ""))
	long := make([]byte, serviceEndpointSonarCloudMaxDescription)
	for i := range long {
		long[i] = 'a'
	}
	assert.False(t, check("description", string(long)))
	assert.True(t, check("description", string(long)+"a"))
}
