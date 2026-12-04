//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func azureRMTestModel() serviceEndpointAzureRMModel {
	return serviceEndpointAzureRMModel{
		ID:                                   types.StringUnknown(),
		ProjectID:                            types.StringValue(importTestProjectID.String()),
		ServiceEndpointName:                  types.StringValue("ep-azurerm"),
		Description:                          types.StringValue("Managed by Terraform"),
		Authorization:                        types.MapUnknown(types.StringType),
		AzureRMSpnTenantID:                   types.StringValue("tenant-1"),
		AzureRMSubscriptionID:                types.StringValue("sub-1"),
		AzureRMSubscriptionName:              types.StringValue("Sub One"),
		AzureRMManagementGroupID:             types.StringValue(""),
		AzureRMManagementGroupName:           types.StringValue(""),
		AzureRMMLWorkspaceName:               types.StringValue(""),
		AzureRMMLWorkspaceLocation:           types.StringValue(""),
		ResourceGroup:                        types.StringValue(""),
		Environment:                          types.StringValue("AzureCloud"),
		ServiceEndpointAuthenticationScheme:  types.StringValue("ServicePrincipal"),
		ServerURL:                            types.StringUnknown(),
		WorkloadIdentityFederationIssuer:     types.StringUnknown(),
		WorkloadIdentityFederationSubject:    types.StringUnknown(),
		ServicePrincipalID:                   types.StringUnknown(),
		PublishProfile:                       types.StringNull(),
		Role:                                 types.StringUnknown(),
		AccessToken:                          types.StringNull(),
		AccessTokenFetchingMethod:            types.StringUnknown(),
		OBOAuthorization:                     types.BoolUnknown(),
		AppObjectID:                          types.StringUnknown(),
		SpnObjectID:                          types.StringUnknown(),
		AzSpnRoleAssignmentID:                types.StringUnknown(),
		AzSpnRolePermissions:                 types.StringUnknown(),
		ResourceID:                           types.StringUnknown(),
		IdentityType:                         types.StringUnknown(),
		ScopeLevel:                           types.StringUnknown(),
		CreationMode:                         types.StringUnknown(),
		IsDraft:                              types.BoolUnknown(),
		RevertSchemeDeadline:                 types.StringUnknown(),
		WorkloadIdentityFederationIssuerType: types.StringUnknown(),
		Credentials: []serviceEndpointAzureRMCredentialsModel{{
			ServicePrincipalID:          types.StringValue("spn-1"),
			ServicePrincipalKey:         types.StringValue("secret"),
			ServicePrincipalCertificate: types.StringValue(""),
		}},
	}
}

func azureRMTestResource(t *testing.T) (*ServiceEndpointAzureRMResource, tftypes.Type, resource.SchemaResponse, func(*serviceEndpointAzureRMModel) tfsdk.Plan) {
	t.Helper()
	r := NewServiceEndpointAzureRMResource().(*ServiceEndpointAzureRMResource)
	sResp, typ := resourceSchemaAndType(t, r)
	plan := func(m *serviceEndpointAzureRMModel) tfsdk.Plan {
		st := tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}
		require.False(t, st.Set(context.Background(), m).HasError())
		return tfsdk.Plan{Schema: sResp.Schema, Raw: st.Raw}
	}
	return r, typ, sResp, plan
}

func azureRMData(ep *serviceendpoint.ServiceEndpoint) map[string]string { return *ep.Data }
func azureRMAuth(ep *serviceendpoint.ServiceEndpoint) map[string]string {
	return *ep.Authorization.Parameters
}

func TestAzureRMExpand_Schemes(t *testing.T) {
	r := &ServiceEndpointAzureRMResource{}

	t.Run("service principal manual sends credentials and no automatic parameters", func(t *testing.T) {
		m := azureRMTestModel()
		m.Role, m.AccessToken = types.StringValue("Contributor"), types.StringValue("tok")
		m.OBOAuthorization = types.BoolNull()
		ep, err := r.expandToServiceEndpoint(&m)
		require.NoError(t, err)
		assert.Equal(t, "spn-1", azureRMAuth(ep)["serviceprincipalid"])
		for _, key := range []string{"role", "accessToken", "accessTokenFetchingMethod"} {
			assert.NotContains(t, azureRMAuth(ep), key, "manual mode never sends %s", key)
		}
		assert.Equal(t, "Manual", azureRMData(ep)["creationMode"])
		assert.NotContains(t, azureRMData(ep), "oboAuthorization")
	})

	t.Run("automatic creation sends role, token and fetching method", func(t *testing.T) {
		m := azureRMTestModel()
		m.Credentials = nil
		m.Role = types.StringValue("Contributor")
		m.AccessToken = types.StringValue("tok")
		m.AccessTokenFetchingMethod = types.StringValue("obo")
		m.OBOAuthorization = types.BoolValue(true)
		ep, err := r.expandToServiceEndpoint(&m)
		require.NoError(t, err)
		assert.Equal(t, "Contributor", azureRMAuth(ep)["role"])
		assert.Equal(t, "tok", azureRMAuth(ep)["accessToken"])
		assert.Equal(t, "obo", azureRMAuth(ep)["accessTokenFetchingMethod"])
		assert.Equal(t, "Automatic", azureRMData(ep)["creationMode"])
		assert.Equal(t, "true", azureRMData(ep)["oboAuthorization"])
	})

	t.Run("automatic creation leaves unset parameters out", func(t *testing.T) {
		m := azureRMTestModel()
		m.Credentials = nil
		m.Role, m.AccessTokenFetchingMethod, m.OBOAuthorization = types.StringNull(), types.StringNull(), types.BoolNull()
		ep, err := r.expandToServiceEndpoint(&m)
		require.NoError(t, err)
		for _, key := range []string{"role", "accessToken", "accessTokenFetchingMethod"} {
			assert.NotContains(t, azureRMAuth(ep), key)
		}
		assert.NotContains(t, azureRMData(ep), "oboAuthorization")
	})

	t.Run("publish profile", func(t *testing.T) {
		m := azureRMTestModel()
		m.Credentials = nil
		m.AzureRMSubscriptionID = types.StringValue("")
		m.ServiceEndpointAuthenticationScheme = types.StringValue("PublishProfile")
		m.PublishProfile = types.StringValue("<publishData/>")
		m.ResourceID = types.StringValue("/subscriptions/sub-1/resourceGroups/rg/providers/Microsoft.Web/sites/app")
		m.AccessToken = types.StringValue("tok")
		ep, err := r.expandToServiceEndpoint(&m)
		require.NoError(t, err)
		assert.Equal(t, "PublishProfile", *ep.Authorization.Scheme)
		assert.Equal(t, "/subscriptions/sub-1/resourceGroups/rg/providers/Microsoft.Web/sites/app", azureRMData(ep)["resourceId"])
		assert.Equal(t, "<publishData/>", azureRMAuth(ep)["publishProfile"])
		assert.Equal(t, "tenant-1", azureRMAuth(ep)["tenantid"])
		assert.Equal(t, "tok", azureRMAuth(ep)["accessToken"])
		assert.NotContains(t, azureRMData(ep), "creationMode")
		assert.Equal(t, "Sub One", azureRMData(ep)["subscriptionName"])
		for _, key := range []string{"subscriptionId", "scopeLevel"} {
			assert.NotContains(t, azureRMData(ep), key, "the service rejects %s for a publish profile", key)
		}
	})

	t.Run("publish profile needs a subscription name", func(t *testing.T) {
		m := azureRMTestModel()
		m.Credentials = nil
		m.ServiceEndpointAuthenticationScheme = types.StringValue("PublishProfile")
		m.AzureRMSubscriptionID, m.AzureRMSubscriptionName = types.StringValue(""), types.StringValue("")
		m.PublishProfile = types.StringValue("<publishData/>")
		m.ResourceID = types.StringValue("/subscriptions/sub-1")
		_, err := r.expandToServiceEndpoint(&m)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "azurerm_subscription_name")
	})

	t.Run("publish profile rejects subscription scope", func(t *testing.T) {
		m := azureRMTestModel()
		m.Credentials = nil
		m.ServiceEndpointAuthenticationScheme = types.StringValue("PublishProfile")
		m.PublishProfile = types.StringValue("<publishData/>")
		m.ResourceID = types.StringValue("/subscriptions/sub-1")
		_, err := r.expandToServiceEndpoint(&m)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "azurerm_subscription")
	})

	t.Run("publish profile without a resource id is rejected", func(t *testing.T) {
		m := azureRMTestModel()
		m.Credentials = nil
		m.ServiceEndpointAuthenticationScheme = types.StringValue("PublishProfile")
		m.AzureRMSubscriptionID = types.StringValue("")
		m.PublishProfile = types.StringValue("<publishData/>")
		m.ResourceID = types.StringNull()
		_, err := r.expandToServiceEndpoint(&m)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "resource_id")
	})

	t.Run("a resource id is sent for any scheme when configured", func(t *testing.T) {
		m := azureRMTestModel()
		m.ResourceID = types.StringValue("/subscriptions/sub-1")
		ep, err := r.expandToServiceEndpoint(&m)
		require.NoError(t, err)
		assert.Equal(t, "/subscriptions/sub-1", azureRMData(ep)["resourceId"])
	})

	t.Run("publish profile without a document is rejected", func(t *testing.T) {
		m := azureRMTestModel()
		m.Credentials = nil
		m.ServiceEndpointAuthenticationScheme = types.StringValue("PublishProfile")
		m.AzureRMSubscriptionID = types.StringValue("")
		m.PublishProfile = types.StringNull()
		m.ResourceID = types.StringValue("/subscriptions/sub-1")
		_, err := r.expandToServiceEndpoint(&m)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "publish_profile")
	})

	t.Run("unknown scheme is an error, not a crash", func(t *testing.T) {
		m := azureRMTestModel()
		m.ServiceEndpointAuthenticationScheme = types.StringValue("Nope")
		_, err := r.expandToServiceEndpoint(&m)
		require.Error(t, err)
	})
}

func TestAzureRMExpand_MLWorkspaceScope(t *testing.T) {
	r := &ServiceEndpointAzureRMResource{}
	m := azureRMTestModel()
	m.ResourceGroup = types.StringValue("rg-1")
	m.AzureRMMLWorkspaceName = types.StringValue("ws-1")
	m.AzureRMMLWorkspaceLocation = types.StringValue("westeurope")
	ep, err := r.expandToServiceEndpoint(&m)
	require.NoError(t, err)
	data := azureRMData(ep)
	assert.Equal(t, "AzureMLWorkspace", data["scopeLevel"])
	assert.Equal(t, "ws-1", data["mlWorkspaceName"])
	assert.Equal(t, "westeurope", data["mlWorkspaceLocation"])
	assert.Equal(t, "rg-1", data["resourceGroupName"])
	assert.Equal(t, "sub-1", data["subscriptionId"])

	cases := map[string]func(*serviceEndpointAzureRMModel){
		"name without location":   func(m *serviceEndpointAzureRMModel) { m.AzureRMMLWorkspaceLocation = types.StringValue("") },
		"location without name":   func(m *serviceEndpointAzureRMModel) { m.AzureRMMLWorkspaceName = types.StringValue("") },
		"without resource group":  func(m *serviceEndpointAzureRMModel) { m.ResourceGroup = types.StringValue("") },
		"with a management group": func(m *serviceEndpointAzureRMModel) { m.AzureRMManagementGroupID = types.StringValue("mg") },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			bad := azureRMTestModel()
			bad.ResourceGroup = types.StringValue("rg-1")
			bad.AzureRMMLWorkspaceName = types.StringValue("ws-1")
			bad.AzureRMMLWorkspaceLocation = types.StringValue("westeurope")
			mutate(&bad)
			bad.AzureRMManagementGroupName = types.StringValue("")
			if bad.AzureRMManagementGroupID.ValueString() != "" {
				bad.AzureRMManagementGroupName = types.StringValue("mg name")
			}
			_, err := r.expandToServiceEndpoint(&bad)
			require.Error(t, err)
		})
	}
}

func TestAzureRMFlatten_ServerComputedValues(t *testing.T) {
	r := &ServiceEndpointAzureRMResource{}
	state := azureRMTestModel()
	ep := &serviceendpoint.ServiceEndpoint{
		Name: converter.String("ep-azurerm"),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme: converter.String("WorkloadIdentityFederation"),
			Parameters: &map[string]string{
				"tenantid":                             "tenant-1",
				"serviceprincipalid":                   "spn-1",
				"workloadIdentityFederationIssuer":     "https://issuer",
				"workloadIdentityFederationSubject":    "sc://subject",
				"workloadIdentityFederationIssuerType": "EntraID",
				"role":                                 "Contributor",
				"accessTokenFetchingMethod":            "obo",
			},
		},
		Data: &map[string]string{
			"appObjectId":              "app-1",
			"spnObjectId":              "spn-obj-1",
			"azureSpnRoleAssignmentId": "ra-1",
			"azureSpnPermissions":      `{"a":1}`,
			"resourceId":               "/subscriptions/sub-1",
			"identityType":             "AppRegistrationManual",
			"scopeLevel":               "Subscription",
			"creationMode":             "Manual",
			"isDraft":                  "False",
			"oboAuthorization":         "true",
			"revertSchemeDeadline":     "2030-01-01T00:00:00Z",
			"mlWorkspaceName":          "ws-1",
			"mlWorkspaceLocation":      "westeurope",
		},
	}
	require.NoError(t, r.flattenFromServiceEndpoint(context.Background(), ep, &state))
	assert.Equal(t, "app-1", state.AppObjectID.ValueString())
	assert.Equal(t, "spn-obj-1", state.SpnObjectID.ValueString())
	assert.Equal(t, "ra-1", state.AzSpnRoleAssignmentID.ValueString())
	assert.Equal(t, `{"a":1}`, state.AzSpnRolePermissions.ValueString())
	assert.Equal(t, "/subscriptions/sub-1", state.ResourceID.ValueString())
	assert.Equal(t, "AppRegistrationManual", state.IdentityType.ValueString())
	assert.Equal(t, "Subscription", state.ScopeLevel.ValueString())
	assert.Equal(t, "Manual", state.CreationMode.ValueString())
	assert.False(t, state.IsDraft.ValueBool())
	assert.False(t, state.IsDraft.IsNull())
	assert.True(t, state.OBOAuthorization.ValueBool())
	assert.Equal(t, "2030-01-01T00:00:00Z", state.RevertSchemeDeadline.ValueString())
	assert.Equal(t, "EntraID", state.WorkloadIdentityFederationIssuerType.ValueString())
	assert.Equal(t, "Contributor", state.Role.ValueString())
	assert.Equal(t, "obo", state.AccessTokenFetchingMethod.ValueString())
	assert.Equal(t, "ws-1", state.AzureRMMLWorkspaceName.ValueString())
	assert.Equal(t, "westeurope", state.AzureRMMLWorkspaceLocation.ValueString())
}

func TestAzureRMFlatten_AbsentComputedValuesResolveToNull(t *testing.T) {
	r := &ServiceEndpointAzureRMResource{}
	state := azureRMTestModel()
	require.NoError(t, r.flattenFromServiceEndpoint(context.Background(), &serviceendpoint.ServiceEndpoint{
		Authorization: &serviceendpoint.EndpointAuthorization{Scheme: converter.String("ManagedServiceIdentity")},
		Data:          &map[string]string{"environment": "AzureCloud"},
	}, &state))
	for name, v := range map[string]attr.Value{
		"app_object_id": state.AppObjectID, "spn_object_id": state.SpnObjectID, "scope_level": state.ScopeLevel,
		"creation_mode": state.CreationMode, "is_draft": state.IsDraft, "obo": state.OBOAuthorization,
		"role": state.Role, "issuer_type": state.WorkloadIdentityFederationIssuerType,
	} {
		assert.False(t, v.IsUnknown(), "%s must not stay unknown after apply", name)
		assert.True(t, v.IsNull(), name)
	}
}

func TestAzureRMFlatten_KeepsWhatTheServiceDoesNotReturn(t *testing.T) {
	r := &ServiceEndpointAzureRMResource{}
	state := azureRMTestModel()
	state.Role = types.StringValue("Reader")
	state.AccessToken = types.StringValue("tok")
	state.PublishProfile = types.StringValue("<xml/>")
	require.NoError(t, r.flattenFromServiceEndpoint(context.Background(), &serviceendpoint.ServiceEndpoint{
		Authorization: &serviceendpoint.EndpointAuthorization{Scheme: converter.String("ServicePrincipal")},
	}, &state))
	assert.Equal(t, "Reader", state.Role.ValueString())
	assert.Equal(t, "tok", state.AccessToken.ValueString())
	assert.Equal(t, "<xml/>", state.PublishProfile.ValueString())
}

func TestAzureRMFlatten_RejectsNonBooleanFlags(t *testing.T) {
	r := &ServiceEndpointAzureRMResource{}
	for _, key := range []string{"isDraft", "oboAuthorization"} {
		state := azureRMTestModel()
		err := r.flattenFromServiceEndpoint(context.Background(), &serviceendpoint.ServiceEndpoint{
			Data: &map[string]string{key: "maybe"},
		}, &state)
		require.Error(t, err, key)
		assert.Contains(t, err.Error(), key)
	}
}

func TestAzureRMValidateConfig(t *testing.T) {
	str := types.StringValue
	null := types.StringNull
	noCreds := types.ListNull(types.ObjectType{})
	withCreds := types.ListValueMust(types.StringType, []attr.Value{str("x")})
	base := func() azureRMConfigAttrs {
		return azureRMConfigAttrs{
			scheme: null(), publishProfile: null(), resourceID: null(), role: null(), accessToken: null(), fetchingMethod: null(),
			mlName: null(), mlLocation: null(), subscriptionID: str("sub"), resourceGroup: null(),
			managementGroupID: null(), subscriptionName: null(), managementGroupName: null(), credentials: withCreds,
		}
	}
	cases := []struct {
		name    string
		mutate  func(*azureRMConfigAttrs)
		wantErr string // attribute name of the first problem; "" = valid
	}{
		{"defaults are valid", func(*azureRMConfigAttrs) {}, ""},
		{"publish profile scheme needs a document", func(a *azureRMConfigAttrs) { a.scheme = str("PublishProfile"); a.credentials = noCreds }, "publish_profile"},
		{"publish profile scheme with a document and resource", func(a *azureRMConfigAttrs) {
			a.scheme = str("PublishProfile")
			a.credentials = noCreds
			a.subscriptionID = null()
			a.subscriptionName = str("name")
			a.publishProfile = str("<x/>")
			a.resourceID = str("/subscriptions/s")
		}, ""},
		{"publish profile scheme needs a subscription name", func(a *azureRMConfigAttrs) {
			a.scheme = str("PublishProfile")
			a.credentials = noCreds
			a.subscriptionID = null()
			a.publishProfile = str("<x/>")
			a.resourceID = str("/subscriptions/s")
		}, "azurerm_subscription_name"},
		{"publish profile scheme with a subscription", func(a *azureRMConfigAttrs) {
			a.scheme = str("PublishProfile")
			a.credentials = noCreds
			a.subscriptionName = str("name")
			a.publishProfile = str("<x/>")
			a.resourceID = str("/subscriptions/s")
		}, "azurerm_subscription_id"},
		{"publish profile scheme needs a resource id", func(a *azureRMConfigAttrs) {
			a.scheme = str("PublishProfile")
			a.credentials = noCreds
			a.subscriptionID = null()
			a.subscriptionName = str("name")
			a.publishProfile = str("<x/>")
		}, "resource_id"},
		{"publish profile outside its scheme", func(a *azureRMConfigAttrs) { a.publishProfile = str("<x/>") }, "publish_profile"},
		{"unknown scheme skips the scheme rules", func(a *azureRMConfigAttrs) { a.scheme = types.StringUnknown(); a.publishProfile = str("<x/>") }, ""},
		{"role with credentials", func(a *azureRMConfigAttrs) { a.role = str("Contributor") }, "role"},
		{"access token with credentials", func(a *azureRMConfigAttrs) { a.accessToken = str("t") }, "access_token"},
		{"role for an automatic connection", func(a *azureRMConfigAttrs) { a.role = str("Contributor"); a.credentials = noCreds }, ""},
		{"role for a managed identity", func(a *azureRMConfigAttrs) {
			a.scheme = str("ManagedServiceIdentity")
			a.role = str("Contributor")
			a.credentials = noCreds
		}, "role"},
		{"token for a publish profile", func(a *azureRMConfigAttrs) {
			a.scheme = str("PublishProfile")
			a.subscriptionID = null()
			a.subscriptionName = str("name")
			a.publishProfile = str("<x/>")
			a.resourceID = str("/subscriptions/s")
			a.accessToken = str("t")
			a.credentials = noCreds
		}, ""},
		{"unknown credentials skip the automatic-only rule", func(a *azureRMConfigAttrs) {
			a.role = str("Contributor")
			a.credentials = types.ListUnknown(types.StringType)
		}, ""},
		{"ml workspace complete", func(a *azureRMConfigAttrs) {
			a.mlName, a.mlLocation, a.resourceGroup = str("ws"), str("westeurope"), str("rg")
		}, ""},
		{"ml workspace name without location", func(a *azureRMConfigAttrs) { a.mlName, a.resourceGroup = str("ws"), str("rg") }, "azurerm_ml_workspace_name"},
		{"ml workspace location without name", func(a *azureRMConfigAttrs) { a.mlLocation, a.resourceGroup = str("westeurope"), str("rg") }, "azurerm_ml_workspace_name"},
		{"ml workspace without resource group", func(a *azureRMConfigAttrs) { a.mlName, a.mlLocation = str("ws"), str("westeurope") }, "azurerm_ml_workspace_name"},
		{"ml workspace with unknown resource group", func(a *azureRMConfigAttrs) {
			a.mlName, a.mlLocation, a.resourceGroup = str("ws"), str("westeurope"), types.StringUnknown()
		}, ""},
		{"ml workspace with a management group", func(a *azureRMConfigAttrs) {
			a.mlName, a.mlLocation, a.resourceGroup, a.managementGroupID = str("ws"), str("westeurope"), str("rg"), str("mg")
		}, "azurerm_management_group_id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := base()
			tc.mutate(&a)
			problems := validateAzureRMConfig(a)
			if tc.wantErr == "" {
				assert.Empty(t, problems)
				return
			}
			require.NotEmpty(t, problems)
			assert.Equal(t, tc.wantErr, problems[0].path.String())
		})
	}
}

func TestAzureRMSchema_AcceptsPublishProfileScheme(t *testing.T) {
	r := NewServiceEndpointAzureRMResource()
	sResp, _ := resourceSchemaAndType(t, r)
	for _, name := range []string{
		"publish_profile", "azurerm_ml_workspace_name", "azurerm_ml_workspace_location", "role", "access_token",
		"access_token_fetching_method", "obo_authorization", "app_object_id", "spn_object_id", "az_spn_role_assignment_id",
		"az_spn_role_permissions", "resource_id", "identity_type", "scope_level", "creation_mode", "is_draft",
		"revert_scheme_deadline", "workload_identity_federation_issuer_type",
	} {
		_, ok := sResp.Schema.Attributes[name]
		assert.True(t, ok, name)
	}
	assert.True(t, sResp.Schema.Attributes["publish_profile"].IsSensitive())
	assert.True(t, sResp.Schema.Attributes["access_token"].IsSensitive())
	assert.True(t, sResp.Schema.Attributes["app_object_id"].IsComputed())
	assert.False(t, sResp.Schema.Attributes["app_object_id"].IsOptional())
}

func azureRMCreatedEndpoint(name string) *serviceendpoint.ServiceEndpoint {
	return &serviceendpoint.ServiceEndpoint{
		Id:          &importTestEndpointID,
		Name:        converter.String(name),
		Description: converter.String("Managed by Terraform"),
		Url:         converter.String("https://management.azure.com/"),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String("ServicePrincipal"),
			Parameters: &map[string]string{"tenantid": "tenant-1", "serviceprincipalid": "spn-1", "authenticationType": "spnKey"},
		},
		Data: &map[string]string{
			"environment": "AzureCloud", "subscriptionId": "sub-1", "subscriptionName": "Sub One",
			"scopeLevel": "Subscription", "creationMode": "Manual", "identityType": "AppRegistrationManual",
		},
	}
}

func TestAzureRMCreate_BuildsStateFromTheWriteResponse(t *testing.T) {
	se, _, agg := newImportMocks(t)
	// Only the write is expected: any read after it fails the test (gomock rejects unexpected calls).
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(azureRMCreatedEndpoint("ep-azurerm"), nil)

	r, typ, sResp, plan := azureRMTestResource(t)
	r.client = agg
	m := azureRMTestModel()
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan(&m)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, importTestEndpointID.String(), stringAttr(t, resp.State, "id").ValueString())
	assert.Equal(t, "Subscription", stringAttr(t, resp.State, "scope_level").ValueString())
	assert.Equal(t, "Manual", stringAttr(t, resp.State, "creation_mode").ValueString())
	assert.Equal(t, "AppRegistrationManual", stringAttr(t, resp.State, "identity_type").ValueString())
	assert.True(t, stringAttr(t, resp.State, "app_object_id").IsNull())
	assert.False(t, stringAttr(t, resp.State, "role").IsUnknown())
}

func TestAzureRMUpdate_RenameIsNotMaskedByAStaleRead(t *testing.T) {
	se, _, agg := newImportMocks(t)
	// The service answers the write with the new name. A read after the write may still return
	// the old name; state must come from the write, so no read is expected here.
	se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).Return(azureRMCreatedEndpoint("ep-renamed"), nil)

	r, typ, sResp, plan := azureRMTestResource(t)
	r.client = agg
	planModel := azureRMTestModel()
	planModel.ID = types.StringValue(importTestEndpointID.String())
	planModel.ServiceEndpointName = types.StringValue("ep-renamed")
	stateModel := azureRMTestModel()
	stateModel.ID = types.StringValue(importTestEndpointID.String())
	stateModel.ServiceEndpointName = types.StringValue("ep-old")
	st := tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}
	require.False(t, st.Set(context.Background(), &stateModel).HasError())

	resp := &resource.UpdateResponse{State: st}
	r.Update(context.Background(), resource.UpdateRequest{Plan: plan(&planModel), State: st}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "ep-renamed", stringAttr(t, resp.State, "service_endpoint_name").ValueString())
}

func azureRMValidatePlan(validate bool) serviceEndpointAzureRMModel {
	m := azureRMTestModel()
	m.Features = []serviceEndpointAzureRMFeaturesModel{{Validate: types.BoolValue(validate)}}
	return m
}

func TestAzureRMCreate_FeaturesValidate(t *testing.T) {
	ok, bad := "ok", "failed"
	reason := "AADSTS7000215: Invalid client secret"
	cases := []struct {
		name     string
		validate bool
		result   *serviceendpoint.ServiceEndpointRequestResult
		execErr  error
		calls    int
		wantErr  string
	}{
		{name: "off does not call the service", validate: false, calls: 0},
		{name: "on and ok", validate: true, result: &serviceendpoint.ServiceEndpointRequestResult{StatusCode: &ok}, calls: 1},
		{name: "on and failed", validate: true, result: &serviceendpoint.ServiceEndpointRequestResult{StatusCode: &bad, ErrorMessage: &reason}, calls: 1, wantErr: "Invalid client secret"},
		{name: "on and the request errors", validate: true, execErr: errors.New("boom"), calls: 1, wantErr: "boom"},
		{name: "on and no result", validate: true, result: &serviceendpoint.ServiceEndpointRequestResult{}, calls: 1, wantErr: "no result"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(azureRMCreatedEndpoint("ep-azurerm"), nil)
			se.EXPECT().ExecuteServiceEndpointRequest(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args serviceendpoint.ExecuteServiceEndpointRequestArgs) (*serviceendpoint.ServiceEndpointRequestResult, error) {
					assert.Equal(t, importTestProjectID.String(), *args.Project)
					assert.Equal(t, importTestEndpointID.String(), *args.EndpointId)
					assert.Equal(t, "TestConnection", *args.ServiceEndpointRequest.DataSourceDetails.DataSourceName)
					assert.Equal(t, "azurerm", *args.ServiceEndpointRequest.ServiceEndpointDetails.Type)
					return tc.result, tc.execErr
				},
			).Times(tc.calls)

			r, typ, sResp, plan := azureRMTestResource(t)
			r.client = agg
			m := azureRMValidatePlan(tc.validate)
			resp := &resource.CreateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
			r.Create(context.Background(), resource.CreateRequest{Plan: plan(&m)}, resp)

			if tc.wantErr == "" {
				require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
				return
			}
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tc.wantErr)
			assert.False(t, resp.State.Raw.IsNull(), "the created endpoint must stay in state (tainted) so destroy removes it")
			assert.Equal(t, importTestEndpointID.String(), stringAttr(t, resp.State, "id").ValueString())
		})
	}
}

func TestAzureRMUpdate_FeaturesValidateFailure(t *testing.T) {
	se, _, agg := newImportMocks(t)
	bad := "failed"
	se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).Return(azureRMCreatedEndpoint("ep-azurerm"), nil)
	se.EXPECT().ExecuteServiceEndpointRequest(gomock.Any(), gomock.Any()).Return(&serviceendpoint.ServiceEndpointRequestResult{StatusCode: &bad}, nil)

	r, typ, sResp, plan := azureRMTestResource(t)
	r.client = agg
	m := azureRMValidatePlan(true)
	m.ID = types.StringValue(importTestEndpointID.String())
	st := tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	resp := &resource.UpdateResponse{State: st}
	r.Update(context.Background(), resource.UpdateRequest{Plan: plan(&m), State: st}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "validation failed")
}

func TestAzureRMImport_ThenRead(t *testing.T) {
	se, _, agg := newImportMocks(t)
	ep := azureRMCreatedEndpoint("ep-imported")
	ep.Description = converter.String("imported desc")
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
		EndpointId: &importTestEndpointID,
		Project:    converter.String(importTestProjectID.String()),
	}).Return(ep, nil)

	r := NewServiceEndpointAzureRMResource().(*ServiceEndpointAzureRMResource)
	r.client = agg
	_, ok := resource.Resource(r).(resource.ResourceWithImportState)
	require.True(t, ok)

	imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
	require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
	read := runReadFrom(t, r, imp.State)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)

	for attr, want := range map[string]string{
		"project_id":                             importTestProjectID.String(),
		"id":                                     importTestEndpointID.String(),
		"service_endpoint_name":                  "ep-imported",
		"description":                            "imported desc",
		"azurerm_spn_tenantid":                   "tenant-1",
		"azurerm_subscription_id":                "sub-1",
		"azurerm_management_group_id":            "",
		"azurerm_ml_workspace_name":              "",
		"resource_group":                         "",
		"environment":                            "AzureCloud",
		"scope_level":                            "Subscription",
		"creation_mode":                          "Manual",
		"service_principal_id":                   "spn-1",
		"service_endpoint_authentication_scheme": "ServicePrincipal",
		"workload_identity_federation_issuer":    "",
	} {
		assert.Equal(t, want, stringAttr(t, read.State, attr).ValueString(), attr)
	}
	for _, secret := range []string{"publish_profile", "access_token"} {
		assert.True(t, stringAttr(t, read.State, secret).IsNull(), "%s is never returned by the service", secret)
	}
	// The recovered credentials block carries the service principal id and empty secrets.
	var creds types.List
	require.False(t, read.State.GetAttribute(context.Background(), path.Root("credentials"), &creds).HasError())
	require.Len(t, creds.Elements(), 1)
	first := creds.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, "spn-1", first["serviceprincipalid"].(types.String).ValueString())
	assert.Equal(t, "", first["serviceprincipalkey"].(types.String).ValueString())
}

func TestAzureRMRead_NotFoundRemovesTheResource(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(404)})
	r := NewServiceEndpointAzureRMResource().(*ServiceEndpointAzureRMResource)
	r.client = agg
	imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
	require.False(t, imp.Diagnostics.HasError())
	read := runReadFrom(t, r, imp.State)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	assert.True(t, read.State.Raw.IsNull())
}

func TestAzureRMRead_OtherErrorsAreReturned(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500)})
	r := NewServiceEndpointAzureRMResource().(*ServiceEndpointAzureRMResource)
	r.client = agg
	imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
	require.False(t, imp.Diagnostics.HasError())
	read := runReadFrom(t, r, imp.State)
	assert.True(t, read.Diagnostics.HasError())
	assert.False(t, read.State.Raw.IsNull(), "a server error is not a deletion")
}

func TestAzureRMDataSource_Description(t *testing.T) {
	ds := NewServiceEndpointAzureRMDataSource()
	sResp, _ := dataSourceSchemaAndType(t, ds)
	desc, ok := sResp.Schema.Attributes["description"]
	require.True(t, ok, "the data source must expose description, as the resource does")
	assert.True(t, desc.IsComputed())
	assert.False(t, desc.IsOptional())

	for name, tc := range map[string]struct {
		description *string
		want        string
	}{
		"set":   {description: converter.String("the description"), want: "the description"},
		"unset": {description: nil, want: ""},
	} {
		t.Run(name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			ep := azureRMCreatedEndpoint("ep-azurerm")
			ep.Description = tc.description
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)
			ds := NewServiceEndpointAzureRMDataSource().(*ServiceEndpointAzureRMDataSource)
			ds.client = agg
			resp := readDS(t, ds, map[string]string{"project_id": importTestProjectID.String(), "service_endpoint_id": importTestEndpointID.String()})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			var got types.String
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("description"), &got).HasError())
			assert.Equal(t, tc.want, got.ValueString())
		})
	}
}
