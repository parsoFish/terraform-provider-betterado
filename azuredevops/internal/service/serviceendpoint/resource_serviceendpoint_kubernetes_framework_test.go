//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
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

const kubeClusterID = "/subscriptions/sub-1/resourcegroups/rg-1/providers/Microsoft.ContainerService/managedClusters/aks-1"

func kubeResource(c *client.AggregatedClient) *endpointResource {
	return endpointResourceWithClient(serviceEndpointKubernetesSpec(), c)
}

func kubeAzureEndpoint() *serviceendpoint.ServiceEndpoint {
	return &serviceendpoint.ServiceEndpoint{
		Id:          &importTestEndpointID,
		Name:        converter.String("ep-kube"),
		Description: converter.String("kube desc"),
		Url:         converter.String("https://aks.example.com"),
		Type:        converter.String("kubernetes"),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme: converter.String("Kubernetes"),
			Parameters: &map[string]string{
				"azureEnvironment":          "AzureUSGovernment",
				"azureTenantId":             "tenant-1",
				"spnId":                     "spn-1",
				"spnCreationMethod":         "Manual",
				"accessTokenFetchingMethod": "OnBehalfOf",
				"serviceAccountName":        "sa-1",
				"secretName":                "secret-1",
				"roleBindingName":           "rb-1",
			},
		},
		Data: &map[string]string{
			"authorizationType":         "AzureSubscription",
			"azureSubscriptionId":       "sub-1",
			"azureSubscriptionName":     "Sub One",
			"clusterId":                 kubeClusterID,
			"namespace":                 "ns-1",
			"clusterAdmin":              "true",
			"operation.createNamespace": "true",
			"operation.type":            "create",
		},
	}
}

func kubeKubeconfigEndpoint() *serviceendpoint.ServiceEndpoint {
	return &serviceendpoint.ServiceEndpoint{
		Id:   &importTestEndpointID,
		Name: converter.String("ep-kube"),
		Type: converter.String("kubernetes"),
		Url:  converter.String("https://kube.example.com"),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String("Kubernetes"),
			Parameters: &map[string]string{"clusterContext": "dev-frontend"},
		},
		Data: &map[string]string{"authorizationType": "Kubeconfig", "acceptUntrustedCerts": "false"},
	}
}

func kubeServiceAccountEndpoint() *serviceendpoint.ServiceEndpoint {
	return &serviceendpoint.ServiceEndpoint{
		Id:   &importTestEndpointID,
		Name: converter.String("ep-kube"),
		Type: converter.String("kubernetes"),
		Url:  converter.String("https://kube.example.com"),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String("Token"),
			Parameters: &map[string]string{"isCreatedFromSecretYaml": "true"},
		},
		Data: &map[string]string{"authorizationType": "ServiceAccount", "acceptUntrustedCerts": "true"},
	}
}

// kubeStateFromModel serialises a model into resource state.
func kubeStateFromModel(t *testing.T, m serviceEndpointKubernetesModel) tfsdk.State {
	t.Helper()
	sResp, typ := resourceSchemaAndType(t, kubeResource(nil))
	state := tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}
	require.False(t, state.Set(context.Background(), &m).HasError())
	return state
}

func kubeModel(t *testing.T, st tfsdk.State) serviceEndpointKubernetesModel {
	t.Helper()
	var m serviceEndpointKubernetesModel
	require.False(t, st.Get(context.Background(), &m).HasError())
	return m
}

func kubeBaseModel(authType string) serviceEndpointKubernetesModel {
	return serviceEndpointKubernetesModel{
		ID:                  types.StringValue(importTestEndpointID.String()),
		ProjectID:           types.StringValue(importTestProjectID.String()),
		ServiceEndpointName: types.StringValue("ep-kube"),
		Description:         types.StringValue("Managed by Terraform"),
		ApiserverURL:        types.StringValue("https://kube.example.com"),
		AuthorizationType:   types.StringValue(authType),
		Authorization:       types.MapNull(types.StringType),
		ServiceAccountName:  types.StringNull(),
		SecretName:          types.StringNull(),
		RoleBindingName:     types.StringNull(),
		AzureSubscription:   []seKubernetesAzureSubModel{},
		Kubeconfig:          []seKubernetesKubeconfigModel{},
		ServiceAccount:      []seKubernetesServiceAccountModel{},
	}
}

func TestKubernetes_ImportAzureSubscriptionThenRead(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(kubeAzureEndpoint(), nil)
	r := kubeResource(agg)

	imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
	require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
	read := runReadFrom(t, r, imp.State)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)

	m := kubeModel(t, read.State)
	assert.Equal(t, "AzureSubscription", m.AuthorizationType.ValueString())
	assert.Equal(t, "https://aks.example.com", m.ApiserverURL.ValueString())
	assert.Equal(t, "sa-1", m.ServiceAccountName.ValueString())
	assert.Equal(t, "secret-1", m.SecretName.ValueString())
	assert.Equal(t, "rb-1", m.RoleBindingName.ValueString())
	require.Len(t, m.AzureSubscription, 1)
	assert.Empty(t, m.Kubeconfig)
	assert.Empty(t, m.ServiceAccount)

	sub := m.AzureSubscription[0]
	assert.Equal(t, "AzureUSGovernment", sub.AzureEnvironment.ValueString())
	assert.Equal(t, "tenant-1", sub.TenantID.ValueString())
	assert.Equal(t, "sub-1", sub.SubscriptionID.ValueString())
	assert.Equal(t, "Sub One", sub.SubscriptionName.ValueString())
	assert.Equal(t, "rg-1", sub.ResourceGroupID.ValueString())
	assert.Equal(t, "aks-1", sub.ClusterName.ValueString())
	assert.Equal(t, "ns-1", sub.Namespace.ValueString())
	assert.True(t, sub.ClusterAdmin.ValueBool())
	assert.Equal(t, "spn-1", sub.SPNID.ValueString())
	assert.Equal(t, "Manual", sub.SPNCreationMethod.ValueString())
	assert.Equal(t, "OnBehalfOf", sub.AzureAccessTokenFetchingMethod.ValueString())
	assert.True(t, sub.CreateNamespace.ValueBool())
	assert.True(t, sub.CreateOrReuseNamespace.IsNull(), "a flag the API does not carry stays null")
	assert.Equal(t, "create", sub.OperationType.ValueString())
	assert.True(t, sub.SPNKey.IsNull(), "secrets are never returned")
	assert.True(t, sub.AzureAccessToken.IsNull(), "secrets are never returned")
}

func TestKubernetes_ImportKubeconfigAndServiceAccountThenRead(t *testing.T) {
	se, _, agg := newImportMocks(t)
	gomock.InOrder(
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(kubeKubeconfigEndpoint(), nil),
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(kubeServiceAccountEndpoint(), nil),
	)
	r := kubeResource(agg)
	id := importTestProjectID.String() + "/" + importTestEndpointID.String()

	imp := runImport(t, r, id)
	kc := kubeModel(t, runReadFrom(t, r, imp.State).State)
	require.Len(t, kc.Kubeconfig, 1)
	assert.Equal(t, "dev-frontend", kc.Kubeconfig[0].ClusterContext.ValueString())
	assert.False(t, kc.Kubeconfig[0].AcceptUntrustedCerts.ValueBool())
	assert.True(t, kc.Kubeconfig[0].KubeConfig.IsNull())
	assert.Empty(t, kc.AzureSubscription)
	assert.Empty(t, kc.ServiceAccount)

	imp = runImport(t, r, id)
	sa := kubeModel(t, runReadFrom(t, r, imp.State).State)
	require.Len(t, sa.ServiceAccount, 1)
	assert.True(t, sa.ServiceAccount[0].AcceptUntrustedCerts.ValueBool())
	assert.True(t, sa.ServiceAccount[0].IsCreatedFromSecretYaml.ValueBool())
	assert.True(t, sa.ServiceAccount[0].Token.IsNull())
	assert.True(t, sa.ServiceAccount[0].CACert.IsNull())
	assert.True(t, sa.ServiceAccount[0].AcceptUntrustedCerts.ValueBool())
	assert.True(t, sa.ServiceAccountName.IsNull(), "no server-provisioned names: null, not empty")
	assert.Equal(t, "Token", sa.Authorization.Elements()["scheme"].(types.String).ValueString())
}

func TestKubernetes_ReadKeepsSecretsAndConfiguredValuesFromState(t *testing.T) {
	se, _, agg := newImportMocks(t)
	// The API returns neither secrets nor the optional values the configuration set.
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(&serviceendpoint.ServiceEndpoint{
		Id:   &importTestEndpointID,
		Name: converter.String("ep-kube"),
		Type: converter.String("kubernetes"),
		Url:  converter.String("https://kube.example.com"),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme: converter.String("Kubernetes"), Parameters: &map[string]string{"azureEnvironment": "AzureCloud", "azureTenantId": "tenant-1"},
		},
		Data: &map[string]string{
			"authorizationType": "AzureSubscription", "azureSubscriptionId": "sub-1", "azureSubscriptionName": "Sub One",
			"clusterId": kubeClusterID, "namespace": "default", "clusterAdmin": "false",
		},
	}, nil)

	prior := kubeBaseModel("AzureSubscription")
	prior.AzureSubscription = []seKubernetesAzureSubModel{{
		AzureEnvironment: types.StringValue("AzureCloud"), ClusterName: types.StringValue("aks-1"),
		SubscriptionID: types.StringValue("sub-1"), SubscriptionName: types.StringValue("Sub One"),
		TenantID: types.StringValue("tenant-1"), ResourceGroupID: types.StringValue("rg-1"),
		Namespace: types.StringValue("default"), ClusterAdmin: types.BoolValue(false),
		SPNID: types.StringValue("spn-cfg"), SPNKey: types.StringValue("key-cfg"),
		SPNCreationMethod: types.StringValue("Manual"), AzureAccessToken: types.StringValue("tok-cfg"),
		AzureAccessTokenFetchingMethod: types.StringNull(), CreateNamespace: types.BoolValue(true),
		CreateOrReuseNamespace: types.BoolNull(), OperationType: types.StringNull(),
	}}
	read := runReadFrom(t, kubeResource(agg), kubeStateFromModel(t, prior))
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	sub := kubeModel(t, read.State).AzureSubscription[0]
	assert.Equal(t, "key-cfg", sub.SPNKey.ValueString())
	assert.Equal(t, "tok-cfg", sub.AzureAccessToken.ValueString())
	assert.Equal(t, "spn-cfg", sub.SPNID.ValueString())
	assert.Equal(t, "Manual", sub.SPNCreationMethod.ValueString())
	assert.True(t, sub.CreateNamespace.ValueBool())
	assert.True(t, sub.AzureAccessTokenFetchingMethod.IsNull())
}

func TestKubernetes_ReadIgnoresServerDefaultForUnmanagedOptional(t *testing.T) {
	ep := kubeAzureEndpoint()
	prior := kubeBaseModel("AzureSubscription")
	prior.AzureSubscription = []seKubernetesAzureSubModel{{
		AzureEnvironment: types.StringValue("AzureCloud"), SPNID: types.StringNull(), SPNKey: types.StringNull(),
		SPNCreationMethod: types.StringNull(), AzureAccessToken: types.StringNull(), AzureAccessTokenFetchingMethod: types.StringNull(),
		CreateNamespace: types.BoolNull(), CreateOrReuseNamespace: types.BoolNull(), OperationType: types.StringNull(),
	}}
	got := seKubernetesFlattenAzureSubscription(ep, &prior.AzureSubscription[0])
	assert.True(t, got.SPNID.IsNull(), "an optional the configuration leaves unset must not pick up a server default")
	assert.True(t, got.SPNCreationMethod.IsNull())
	assert.True(t, got.CreateNamespace.IsNull())
	assert.True(t, got.OperationType.IsNull())
}

func TestKubernetes_ReadRemovesDeletedAndReportsOtherErrors(t *testing.T) {
	se, _, agg := newImportMocks(t)
	gomock.InOrder(
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(404)}),
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, nil),
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("boom")}),
	)
	state := kubeStateFromModel(t, kubeBaseModel("Kubeconfig"))
	r := kubeResource(agg)
	assert.True(t, runReadFrom(t, r, state).State.Raw.IsNull(), "404")
	assert.True(t, runReadFrom(t, r, state).State.Raw.IsNull(), "empty body")
	resp := runReadFrom(t, r, state)
	assert.True(t, resp.Diagnostics.HasError(), "a 500 is a diagnostic, never treated as gone")
	assert.False(t, resp.State.Raw.IsNull())
}

func TestKubernetes_BuildEndpointSendsNewFields(t *testing.T) {
	plan := kubeBaseModel("AzureSubscription")
	plan.AzureSubscription = []seKubernetesAzureSubModel{{
		AzureEnvironment: types.StringValue("AzureCloud"), ClusterName: types.StringValue("aks-1"),
		SubscriptionID: types.StringValue("sub-1"), SubscriptionName: types.StringValue("Sub One"),
		TenantID: types.StringValue("tenant-1"), ResourceGroupID: types.StringValue("rg-1"),
		Namespace: types.StringValue("ns"), ClusterAdmin: types.BoolValue(false),
		SPNID: types.StringValue("spn-1"), SPNKey: types.StringValue("key-1"), SPNCreationMethod: types.StringValue("Manual"),
		AzureAccessToken: types.StringValue("tok"), AzureAccessTokenFetchingMethod: types.StringValue("OnBehalfOf"),
		CreateNamespace: types.BoolValue(true), CreateOrReuseNamespace: types.BoolValue(false), OperationType: types.StringValue("create"),
	}}
	ep, err := seKubernetesBuildEndpoint(plan)
	require.NoError(t, err)
	params, data := *ep.Authorization.Parameters, *ep.Data
	assert.Equal(t, "spn-1", params["spnId"])
	assert.Equal(t, "key-1", params["spnKey"])
	assert.Equal(t, "Manual", params["spnCreationMethod"])
	assert.Equal(t, "tok", params["azureAccessToken"])
	assert.Equal(t, "OnBehalfOf", params["accessTokenFetchingMethod"])
	assert.Equal(t, "true", data["operation.createNamespace"])
	assert.Equal(t, "false", data["operation.createOrReuseNamespace"])
	assert.Equal(t, "create", data["operation.type"])

	// Unset optionals are not sent at all.
	plan.AzureSubscription[0].SPNID = types.StringNull()
	plan.AzureSubscription[0].CreateNamespace = types.BoolNull()
	ep, err = seKubernetesBuildEndpoint(plan)
	require.NoError(t, err)
	assert.NotContains(t, *ep.Authorization.Parameters, "spnId")
	assert.NotContains(t, *ep.Data, "operation.createNamespace")

	sa := kubeBaseModel("ServiceAccount")
	sa.ServiceAccount = []seKubernetesServiceAccountModel{{
		CACert: types.StringValue("ca"), Token: types.StringValue("t"),
		AcceptUntrustedCerts: types.BoolValue(false), IsCreatedFromSecretYaml: types.BoolValue(true),
	}}
	ep, err = seKubernetesBuildEndpoint(sa)
	require.NoError(t, err)
	assert.Equal(t, "true", (*ep.Authorization.Parameters)["isCreatedFromSecretYaml"])
	assert.Equal(t, "Token", *ep.Authorization.Scheme)
}

func TestKubernetes_CreateBuildsStateFromTheWriteResponseWithoutReading(t *testing.T) {
	// No GetServiceEndpointDetails is expected: a read straight after a write can be stale.
	se, _, agg := newImportMocks(t)
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(kubeServiceAccountEndpoint(), nil)

	plan := kubeBaseModel("ServiceAccount")
	plan.ID = types.StringUnknown()
	plan.Authorization = types.MapUnknown(types.StringType)
	plan.ServiceAccountName = types.StringUnknown()
	plan.SecretName = types.StringUnknown()
	plan.RoleBindingName = types.StringUnknown()
	plan.ServiceAccount = []seKubernetesServiceAccountModel{{
		CACert: types.StringValue("ca"), Token: types.StringValue("t"),
		AcceptUntrustedCerts: types.BoolValue(true), IsCreatedFromSecretYaml: types.BoolValue(true),
	}}
	sResp, typ := resourceSchemaAndType(t, kubeResource(nil))
	planState := tfsdk.Plan{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}
	require.False(t, planState.Set(context.Background(), &plan).HasError())

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	kubeResource(agg).Create(context.Background(), resource.CreateRequest{Plan: planState}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	m := kubeModel(t, resp.State)
	assert.Equal(t, importTestEndpointID.String(), m.ID.ValueString())
	assert.False(t, m.Authorization.IsUnknown())
	assert.Equal(t, "Token", m.Authorization.Elements()["scheme"].(types.String).ValueString())
	assert.False(t, m.ServiceAccountName.IsUnknown(), "computed values must be known after apply")
	assert.True(t, m.ServiceAccountName.IsNull())
}

func TestKubernetes_UpdateTakesServerNamesFromTheWriteResponse(t *testing.T) {
	se, _, agg := newImportMocks(t)
	var sent *serviceendpoint.ServiceEndpoint
	se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args serviceendpoint.UpdateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
			sent = args.Endpoint
			return kubeAzureEndpoint(), nil
		},
	)

	prior := kubeBaseModel("AzureSubscription")
	prior.ServiceAccountName = types.StringValue("old-sa")
	plan := kubeBaseModel("AzureSubscription")
	plan.Authorization = types.MapUnknown(types.StringType)
	plan.ServiceAccountName = types.StringUnknown()
	plan.SecretName = types.StringUnknown()
	plan.RoleBindingName = types.StringUnknown()
	plan.AzureSubscription = []seKubernetesAzureSubModel{{
		AzureEnvironment: types.StringValue("AzureCloud"), ClusterName: types.StringValue("aks-1"),
		SubscriptionID: types.StringValue("sub-1"), SubscriptionName: types.StringValue("Sub One"),
		TenantID: types.StringValue("tenant-1"), ResourceGroupID: types.StringValue("rg-1"),
		Namespace: types.StringValue("ns"), ClusterAdmin: types.BoolValue(false),
		SPNID: types.StringValue("spn-1"), SPNKey: types.StringNull(), SPNCreationMethod: types.StringNull(),
		AzureAccessToken: types.StringNull(), AzureAccessTokenFetchingMethod: types.StringNull(),
		CreateNamespace: types.BoolNull(), CreateOrReuseNamespace: types.BoolNull(), OperationType: types.StringNull(),
	}}
	sResp, typ := resourceSchemaAndType(t, kubeResource(nil))
	planState := tfsdk.Plan{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}
	require.False(t, planState.Set(context.Background(), &plan).HasError())

	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	kubeResource(agg).Update(context.Background(), resource.UpdateRequest{Plan: planState, State: kubeStateFromModel(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent)
	assert.Equal(t, "spn-1", (*sent.Authorization.Parameters)["spnId"])
	m := kubeModel(t, resp.State)
	assert.Equal(t, "sa-1", m.ServiceAccountName.ValueString())
	assert.Equal(t, "secret-1", m.SecretName.ValueString())
	assert.Equal(t, "rb-1", m.RoleBindingName.ValueString())
	assert.Equal(t, "Kubernetes", m.Authorization.Elements()["scheme"].(types.String).ValueString())
}

func TestKubernetes_CreateResolvesUnknownClusterContext(t *testing.T) {
	plan := kubeBaseModel("Kubeconfig")
	plan.Kubeconfig = []seKubernetesKubeconfigModel{{
		KubeConfig: types.StringValue("cfg"), ClusterContext: types.StringUnknown(), AcceptUntrustedCerts: types.BoolValue(true),
	}}
	seKubernetesApplyResult(context.Background(), &plan, &serviceendpoint.ServiceEndpoint{}, kubeKubeconfigEndpoint(), serviceEndpointKubernetesModel{})
	assert.Equal(t, "dev-frontend", plan.Kubeconfig[0].ClusterContext.ValueString())

	plan.Kubeconfig[0].ClusterContext = types.StringUnknown()
	seKubernetesApplyResult(context.Background(), &plan, &serviceendpoint.ServiceEndpoint{}, &serviceendpoint.ServiceEndpoint{}, serviceEndpointKubernetesModel{})
	assert.Equal(t, "", plan.Kubeconfig[0].ClusterContext.ValueString(), "unknown must become known")
}

// kubeConfigFor wraps a model as a Config for the config validator.
func kubeConfigFor(t *testing.T, m serviceEndpointKubernetesModel) tfsdk.Config {
	t.Helper()
	st := kubeStateFromModel(t, m)
	return tfsdk.Config{Schema: st.Schema, Raw: st.Raw}
}

func TestKubernetes_AuthTypeMustMatchBlocks(t *testing.T) {
	azure := []seKubernetesAzureSubModel{{}}
	kube := []seKubernetesKubeconfigModel{{}}
	sa := []seKubernetesServiceAccountModel{{}}
	cases := []struct {
		name     string
		authType string
		azure    []seKubernetesAzureSubModel
		kube     []seKubernetesKubeconfigModel
		sa       []seKubernetesServiceAccountModel
		wantErr  bool
	}{
		{"azure ok", "AzureSubscription", azure, nil, nil, false},
		{"kubeconfig ok", "Kubeconfig", nil, kube, nil, false},
		{"service account ok", "ServiceAccount", nil, nil, sa, false},
		{"azure missing block", "AzureSubscription", nil, nil, nil, true},
		{"kubeconfig with service account block", "Kubeconfig", nil, kube, sa, true},
		{"kubeconfig mismatched block", "Kubeconfig", nil, nil, sa, true},
		{"two blocks of the right kind", "Kubeconfig", nil, []seKubernetesKubeconfigModel{{}, {}}, nil, true},
		{"a block with an unknown auth type", "Nope", azure, nil, nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := kubeBaseModel(tc.authType)
			if tc.azure != nil {
				m.AzureSubscription = tc.azure
			}
			if tc.kube != nil {
				m.Kubeconfig = tc.kube
			}
			if tc.sa != nil {
				m.ServiceAccount = tc.sa
			}
			resp := &resource.ValidateConfigResponse{}
			seKubernetesAuthBlockValidator{}.ValidateResource(context.Background(),
				resource.ValidateConfigRequest{Config: kubeConfigFor(t, m)}, resp)
			assert.Equal(t, tc.wantErr, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		})
	}
}

func TestKubernetes_AuthorizationTypeSchemaValidator(t *testing.T) {
	sResp, _ := resourceSchemaAndType(t, kubeResource(nil))
	attr, ok := sResp.Schema.Attributes["authorization_type"].(rschema.StringAttribute)
	require.True(t, ok)
	require.NotEmpty(t, attr.Validators)
	for authType, wantErr := range map[string]bool{
		"AzureSubscription": false, "Kubeconfig": false, "ServiceAccount": false,
		"kubeconfig": true, "Token": true, "": true,
	} {
		resp := &validator.StringResponse{}
		for _, v := range attr.Validators {
			v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("authorization_type"), ConfigValue: types.StringValue(authType)}, resp)
		}
		assert.Equal(t, wantErr, resp.Diagnostics.HasError(), "authorization_type %q", authType)
	}
}

func TestKubernetes_DataSourceReadsByIDAndByName(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(kubeAzureEndpoint(), nil)
	se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), serviceendpoint.GetServiceEndpointsByNamesArgs{
		Project: converter.String("p"), EndpointNames: &[]string{"ep-kube"}, Type: converter.String("kubernetes"),
	}).Return(&[]serviceendpoint.ServiceEndpoint{*kubeServiceAccountEndpoint()}, nil)

	ds := endpointDataSourceWithClient(serviceEndpointKubernetesSpec(), agg)
	byID := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()})
	require.False(t, byID.Diagnostics.HasError(), "%v", byID.Diagnostics)
	assert.Equal(t, "AzureSubscription", stringAttr(t, byID.State, "authorization_type").ValueString())
	assert.Equal(t, "sa-1", stringAttr(t, byID.State, "service_account_name").ValueString())
	var azure []seKubernetesAzureSubData
	require.False(t, byID.State.GetAttribute(context.Background(), path.Root("azure_subscription"), &azure).HasError())
	require.Len(t, azure, 1)
	assert.Equal(t, "aks-1", azure[0].ClusterName.ValueString())
	assert.Equal(t, "spn-1", azure[0].SPNID.ValueString())

	byName := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_name": "ep-kube"})
	require.False(t, byName.Diagnostics.HasError(), "%v", byName.Diagnostics)
	var sa []seKubernetesServiceAcctData
	require.False(t, byName.State.GetAttribute(context.Background(), path.Root("service_account"), &sa).HasError())
	require.Len(t, sa, 1)
	assert.True(t, sa[0].IsCreatedFromSecretYaml.ValueBool())
	assert.Equal(t, "", stringAttr(t, byName.State, "service_account_name").ValueString())
}

func TestKubernetes_DataSourceRejectsAnotherType(t *testing.T) {
	se, _, agg := newImportMocks(t)
	other := kubeAzureEndpoint()
	other.Type = converter.String("generic")
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(other, nil)
	resp := readDS(t, endpointDataSourceWithClient(serviceEndpointKubernetesSpec(), agg), map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()})
	assert.True(t, resp.Diagnostics.HasError())
}

func TestKubernetes_DataSourceRequiresExactlyOneOfIDAndName(t *testing.T) {
	ds := newEndpointDataSource(serviceEndpointKubernetesSpec())
	validators := ds.ConfigValidators(context.Background())
	require.NotEmpty(t, validators)
	for cfg, wantErr := range map[string]map[string]string{
		"both":    {"project_id": "p", "service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "n"},
		"neither": {"project_id": "p"},
		"id":      {"project_id": "p", "service_endpoint_id": importTestEndpointID.String()},
	} {
		resp := &datasource.ValidateConfigResponse{}
		validators[0].ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: dataSourceConfig(t, ds, wantErr)}, resp)
		assert.Equal(t, cfg != "id", resp.Diagnostics.HasError(), cfg)
	}
}

func TestKubernetes_UpdateOmitsAnAzureSecretTheServiceAlreadyHolds(t *testing.T) {
	block := func(key, token string) []seKubernetesAzureSubModel {
		return []seKubernetesAzureSubModel{{
			AzureEnvironment: types.StringValue("AzureCloud"), ClusterName: types.StringValue("c"),
			SubscriptionID: types.StringValue("s"), SubscriptionName: types.StringValue("n"),
			TenantID: types.StringValue("t"), ResourceGroupID: types.StringValue("rg"),
			Namespace: types.StringValue("default"), ClusterAdmin: types.BoolValue(false),
			SPNKey: types.StringValue(key), AzureAccessToken: types.StringValue(token),
		}}
	}
	prior := kubeBaseModel("AzureSubscription")
	prior.AzureSubscription = block("key-1", "token-1")

	unchanged := kubeBaseModel("AzureSubscription")
	unchanged.AzureSubscription = block("key-1", "token-1")
	ep, err := seKubernetesBuildEndpointFrom(unchanged, &prior)
	require.NoError(t, err)
	assert.NotContains(t, *ep.Authorization.Parameters, "spnKey", "an unchanged secret is not sent")
	assert.NotContains(t, *ep.Authorization.Parameters, "azureAccessToken")

	changed := kubeBaseModel("AzureSubscription")
	changed.AzureSubscription = block("key-2", "token-1")
	ep, err = seKubernetesBuildEndpointFrom(changed, &prior)
	require.NoError(t, err)
	assert.Equal(t, "key-2", (*ep.Authorization.Parameters)["spnKey"], "a changed secret is sent")
	assert.NotContains(t, *ep.Authorization.Parameters, "azureAccessToken")

	ep, err = seKubernetesBuildEndpoint(unchanged)
	require.NoError(t, err)
	assert.Equal(t, "key-1", (*ep.Authorization.Parameters)["spnKey"], "a create always sends the secret")
	assert.Equal(t, "token-1", (*ep.Authorization.Parameters)["azureAccessToken"])
}

// The service cannot update the authorization data or the data of an Azure
// subscription endpoint: every attribute of the block but the two secrets
// replaces the endpoint when it changes.
func TestKubernetes_AzureSubscriptionChangesReplaceTheEndpoint(t *testing.T) {
	sResp, _ := resourceSchemaAndType(t, kubeResource(nil))
	block, ok := sResp.Schema.Blocks["azure_subscription"].(rschema.ListNestedBlock)
	require.True(t, ok, "azure_subscription is a list block: defaults inside a set block are overwritten when planning")

	for name, a := range block.NestedObject.Attributes {
		var replaces bool
		switch attr := a.(type) {
		case rschema.StringAttribute:
			for _, m := range attr.PlanModifiers {
				resp := &planmodifier.StringResponse{}
				m.PlanModifyString(context.Background(), planmodifier.StringRequest{
					State: tfsdk.State{Raw: tftypes.NewValue(tftypes.String, "x")}, Plan: tfsdk.Plan{Raw: tftypes.NewValue(tftypes.String, "y")},
					StateValue: types.StringValue("old"), PlanValue: types.StringValue("new"), ConfigValue: types.StringValue("new"),
				}, resp)
				replaces = replaces || resp.RequiresReplace
			}
		case rschema.BoolAttribute:
			for _, m := range attr.PlanModifiers {
				resp := &planmodifier.BoolResponse{}
				m.PlanModifyBool(context.Background(), planmodifier.BoolRequest{
					State: tfsdk.State{Raw: tftypes.NewValue(tftypes.String, "x")}, Plan: tfsdk.Plan{Raw: tftypes.NewValue(tftypes.String, "y")},
					StateValue: types.BoolValue(false), PlanValue: types.BoolValue(true), ConfigValue: types.BoolValue(true),
				}, resp)
				replaces = replaces || resp.RequiresReplace
			}
		}
		wantReplace := name != "spn_key" && name != "azure_access_token"
		assert.Equal(t, wantReplace, replaces, "azure_subscription.%s", name)
	}
}

// An update the service answers without a body leaves what was sent: the planned names and cluster_context stay.
func TestKubernetes_UpdateWithAnEmptyBodyKeepsThePlannedValues(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).Return(nil, nil)

	prior := kubeBaseModel("Kubeconfig")
	prior.ServiceAccountName = types.StringValue("old-sa")
	prior.SecretName = types.StringValue("old-secret")
	prior.Kubeconfig = []seKubernetesKubeconfigModel{{
		KubeConfig: types.StringValue("cfg"), ClusterContext: types.StringValue("ctx-1"), AcceptUntrustedCerts: types.BoolValue(true),
	}}
	plan := prior
	plan.Authorization = types.MapUnknown(types.StringType)
	plan.ServiceAccountName = types.StringUnknown()
	plan.SecretName = types.StringUnknown()
	plan.RoleBindingName = types.StringUnknown()
	sResp, typ := resourceSchemaAndType(t, kubeResource(nil))
	planState := tfsdk.Plan{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}
	require.False(t, planState.Set(context.Background(), &plan).HasError())

	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	kubeResource(agg).Update(context.Background(), resource.UpdateRequest{Plan: planState, State: kubeStateFromModel(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	m := kubeModel(t, resp.State)
	assert.Equal(t, "ctx-1", m.Kubeconfig[0].ClusterContext.ValueString())
	assert.Equal(t, "old-sa", m.ServiceAccountName.ValueString())
	assert.Equal(t, "old-secret", m.SecretName.ValueString())
	assert.Equal(t, "Kubernetes", m.Authorization.Elements()["scheme"].(types.String).ValueString())
}
