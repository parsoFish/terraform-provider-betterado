package serviceendpoint

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// The kubernetes endpoint type, its three authorization types and the keys the
// catalogue uses for the values (authorization parameters or endpoint data).
const (
	seKubernetesType = "kubernetes"

	seKubernetesAuthAzureSubscription = "AzureSubscription"
	seKubernetesAuthKubeconfig        = "Kubeconfig"
	seKubernetesAuthServiceAccount    = "ServiceAccount"

	seKubernetesSchemeKubernetes = "Kubernetes"
	seKubernetesSchemeToken      = "Token"

	seKubKeyAuthorizationType   = "authorizationType"
	seKubKeyAcceptUntrustedCert = "acceptUntrustedCerts"

	seKubKeyAzureEnvironment   = "azureEnvironment"
	seKubKeyAzureTenantID      = "azureTenantId"
	seKubKeySubscriptionID     = "azureSubscriptionId"
	seKubKeySubscriptionName   = "azureSubscriptionName"
	seKubKeyClusterID          = "clusterId"
	seKubKeyNamespace          = "namespace"
	seKubKeyClusterAdmin       = "clusterAdmin"
	seKubKeySPNID              = "spnId"
	seKubKeySPNKey             = "spnKey"
	seKubKeySPNCreationMethod  = "spnCreationMethod"
	seKubKeyAzureAccessToken   = "azureAccessToken"
	seKubKeyAccessTokenMethod  = "accessTokenFetchingMethod"
	seKubKeyCreateNamespace    = "operation.createNamespace"
	seKubKeyCreateOrReuseNS    = "operation.createOrReuseNamespace"
	seKubKeyOperationType      = "operation.type"
	seKubKeyKubeconfig         = "kubeconfig"
	seKubKeyClusterContext     = "clusterContext"
	seKubKeyAPIToken           = "apiToken"
	seKubKeyServiceAccountCert = "serviceAccountCertificate"
	seKubKeyIsFromSecretYaml   = "isCreatedFromSecretYaml"

	// Names the server records when it provisions a service account in the cluster.
	seKubKeyServiceAccountName = "serviceAccountName"
	seKubKeySecretName         = "secretName"
	seKubKeyRoleBindingName    = "roleBindingName"
)

// seKubernetesBuildEndpoint expands the plan into the API object for a create.
func seKubernetesBuildEndpoint(plan serviceEndpointKubernetesModel) (*serviceendpoint.ServiceEndpoint, error) {
	return seKubernetesBuildEndpointFrom(plan, nil)
}

// seKubernetesBuildEndpointFrom expands the plan into the API object. prior is
// the state before an update (nil on create): the service rejects an update of
// an Azure subscription endpoint that passes a secret it already holds, since
// it never returns secrets and so sees them as changed. An unchanged secret is
// therefore sent empty, which keeps the stored value.
func seKubernetesBuildEndpointFrom(plan serviceEndpointKubernetesModel, prior *serviceEndpointKubernetesModel) (*serviceendpoint.ServiceEndpoint, error) {
	ep := &serviceendpoint.ServiceEndpoint{
		Name:        converter.String(plan.ServiceEndpointName.ValueString()),
		Owner:       converter.String("library"),
		Description: converter.String(plan.Description.ValueString()),
		Type:        converter.String(seKubernetesType),
		Url:         converter.String(plan.ApiserverURL.ValueString()),
	}

	switch plan.AuthorizationType.ValueString() {
	case seKubernetesAuthAzureSubscription:
		if len(plan.AzureSubscription) == 0 {
			return nil, fmt.Errorf("azure_subscription block is required when authorization_type is AzureSubscription")
		}
		sub := plan.AzureSubscription[0]
		clusterID := fmt.Sprintf(
			"/subscriptions/%s/resourcegroups/%s/providers/Microsoft.ContainerService/managedClusters/%s",
			sub.SubscriptionID.ValueString(),
			sub.ResourceGroupID.ValueString(),
			sub.ClusterName.ValueString(),
		)
		params := map[string]string{
			seKubKeyAzureEnvironment: sub.AzureEnvironment.ValueString(),
			seKubKeyAzureTenantID:    sub.TenantID.ValueString(),
		}
		putString(params, seKubKeySPNID, sub.SPNID)
		var priorSub seKubernetesAzureSubModel
		hasPrior := prior != nil && len(prior.AzureSubscription) > 0
		if hasPrior {
			priorSub = prior.AzureSubscription[0]
		}
		putSecret(params, seKubKeySPNKey, sub.SPNKey, hasPrior, priorSub.SPNKey)
		putString(params, seKubKeySPNCreationMethod, sub.SPNCreationMethod)
		putSecret(params, seKubKeyAzureAccessToken, sub.AzureAccessToken, hasPrior, priorSub.AzureAccessToken)
		putString(params, seKubKeyAccessTokenMethod, sub.AzureAccessTokenFetchingMethod)
		ep.Authorization = &serviceendpoint.EndpointAuthorization{
			Parameters: &params,
			Scheme:     converter.String(seKubernetesSchemeKubernetes),
		}
		data := map[string]string{
			seKubKeyAuthorizationType: seKubernetesAuthAzureSubscription,
			seKubKeySubscriptionID:    sub.SubscriptionID.ValueString(),
			seKubKeySubscriptionName:  sub.SubscriptionName.ValueString(),
			seKubKeyClusterID:         clusterID,
			seKubKeyNamespace:         sub.Namespace.ValueString(),
			seKubKeyClusterAdmin:      strconv.FormatBool(sub.ClusterAdmin.ValueBool()),
		}
		putBool(data, seKubKeyCreateNamespace, sub.CreateNamespace)
		putBool(data, seKubKeyCreateOrReuseNS, sub.CreateOrReuseNamespace)
		putString(data, seKubKeyOperationType, sub.OperationType)
		ep.Data = &data

	case seKubernetesAuthKubeconfig:
		if len(plan.Kubeconfig) == 0 {
			return nil, fmt.Errorf("kubeconfig block is required when authorization_type is Kubeconfig")
		}
		kc := plan.Kubeconfig[0]
		ep.Authorization = &serviceendpoint.EndpointAuthorization{
			Parameters: &map[string]string{
				seKubKeyClusterContext: kc.ClusterContext.ValueString(),
				seKubKeyKubeconfig:     kc.KubeConfig.ValueString(),
			},
			Scheme: converter.String(seKubernetesSchemeKubernetes),
		}
		ep.Data = &map[string]string{
			seKubKeyAuthorizationType:   seKubernetesAuthKubeconfig,
			seKubKeyAcceptUntrustedCert: strconv.FormatBool(kc.AcceptUntrustedCerts.ValueBool()),
		}

	case seKubernetesAuthServiceAccount:
		if len(plan.ServiceAccount) == 0 {
			return nil, fmt.Errorf("service_account block is required when authorization_type is ServiceAccount")
		}
		sa := plan.ServiceAccount[0]
		params := map[string]string{
			seKubKeyAPIToken:           sa.Token.ValueString(),
			seKubKeyServiceAccountCert: sa.CACert.ValueString(),
		}
		putBool(params, seKubKeyIsFromSecretYaml, sa.IsCreatedFromSecretYaml)
		ep.Authorization = &serviceendpoint.EndpointAuthorization{
			Parameters: &params,
			Scheme:     converter.String(seKubernetesSchemeToken),
		}
		ep.Data = &map[string]string{
			seKubKeyAcceptUntrustedCert: strconv.FormatBool(sa.AcceptUntrustedCerts.ValueBool()),
			seKubKeyAuthorizationType:   seKubernetesAuthServiceAccount,
		}

	default:
		return nil, fmt.Errorf("unsupported authorization_type: %s", plan.AuthorizationType.ValueString())
	}

	return ep, nil
}

// putString stores v under key when it is a known, non-null value.
func putString(m map[string]string, key string, v types.String) {
	if v.IsNull() || v.IsUnknown() {
		return
	}
	m[key] = v.ValueString()
}

// putSecret stores a secret under key. On an update where the value is the one
// already held (hasPrior and equal to prior) it is sent empty, see
// seKubernetesBuildEndpointFrom.
func putSecret(m map[string]string, key string, v types.String, hasPrior bool, prior types.String) {
	if v.IsNull() || v.IsUnknown() {
		return
	}
	if hasPrior && v.Equal(prior) {
		m[key] = ""
		return
	}
	m[key] = v.ValueString()
}

// putBool stores v under key when it is a known, non-null value.
func putBool(m map[string]string, key string, v types.Bool) {
	if v.IsNull() || v.IsUnknown() {
		return
	}
	m[key] = strconv.FormatBool(v.ValueBool())
}

func seKubernetesBuildAuthMap(ctx context.Context, scheme string) types.Map {
	elems := map[string]string{"scheme": scheme}
	m, _ := types.MapValueFrom(ctx, types.StringType, elems)
	return m
}
