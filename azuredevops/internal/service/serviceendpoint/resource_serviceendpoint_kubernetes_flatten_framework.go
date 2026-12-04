package serviceendpoint

import (
	"context"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
)

// seKubernetesEndpointValue returns the value stored under key, looking in the endpoint's
// authorization parameters first and its data second. ok is false when the
// key is absent or empty.
func seKubernetesEndpointValue(ep *serviceendpoint.ServiceEndpoint, key string) (string, bool) {
	if ep == nil {
		return "", false
	}
	if ep.Authorization != nil && ep.Authorization.Parameters != nil {
		if v, found := (*ep.Authorization.Parameters)[key]; found && v != "" {
			return v, true
		}
	}
	if ep.Data != nil {
		if v, found := (*ep.Data)[key]; found && v != "" {
			return v, true
		}
	}
	return "", false
}

// seKubernetesEndpointBool is seKubernetesEndpointValue parsed as a boolean.
func seKubernetesEndpointBool(ep *serviceendpoint.ServiceEndpoint, key string) (bool, bool) {
	v, ok := seKubernetesEndpointValue(ep, key)
	if !ok {
		return false, false
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, false
	}
	return b, true
}

// parseKubernetesClusterID extracts the subscription, resource group and AKS
// cluster name from an ARM resource ID (segment names are case-insensitive).
func parseKubernetesClusterID(id string) (subscription, resourceGroup, cluster string) {
	segs := strings.Split(strings.Trim(id, "/"), "/")
	for i := 0; i+1 < len(segs); i += 2 {
		switch strings.ToLower(segs[i]) {
		case "subscriptions":
			subscription = segs[i+1]
		case "resourcegroups":
			resourceGroup = segs[i+1]
		case "managedclusters":
			cluster = segs[i+1]
		}
	}
	return subscription, resourceGroup, cluster
}

// seKubernetesStringOrPrior keeps a Required or defaulted attribute stable:
// the API's value when present, else the prior value, else the fallback.
func seKubernetesStringOrPrior(ep *serviceendpoint.ServiceEndpoint, key string, prior types.String, fallback string) types.String {
	if v, ok := seKubernetesEndpointValue(ep, key); ok {
		return types.StringValue(v)
	}
	if !prior.IsNull() && !prior.IsUnknown() {
		return prior
	}
	return types.StringValue(fallback)
}

// seKubernetesOptionalString reads an Optional attribute the server may
// default or drop. With prior state the configuration decides whether the
// attribute is managed: null stays null, so a server default is not a diff.
// Without prior state (import) the API's value is used.
func seKubernetesOptionalString(v string, ok bool, prior types.String, hasPrior bool) types.String {
	if hasPrior {
		if prior.IsNull() || prior.IsUnknown() {
			return types.StringNull()
		}
		if ok {
			return types.StringValue(v)
		}
		return prior
	}
	if ok {
		return types.StringValue(v)
	}
	return types.StringNull()
}

// seKubernetesOptionalBool is seKubernetesOptionalString for booleans.
func seKubernetesOptionalBool(v, ok bool, prior types.Bool, hasPrior bool) types.Bool {
	if hasPrior {
		if prior.IsNull() || prior.IsUnknown() {
			return types.BoolNull()
		}
		if ok {
			return types.BoolValue(v)
		}
		return prior
	}
	if ok {
		return types.BoolValue(v)
	}
	return types.BoolNull()
}

// seKubernetesFlattenAzureSubscription builds the azure_subscription element
// from the API object. prior is the element in state (nil on import); the
// secrets (spn_key, azure_access_token) are never returned and come from it.
func seKubernetesFlattenAzureSubscription(ep *serviceendpoint.ServiceEndpoint, prior *seKubernetesAzureSubModel) seKubernetesAzureSubModel {
	hasPrior := prior != nil
	var p seKubernetesAzureSubModel
	if hasPrior {
		p = *prior
	}

	out := seKubernetesAzureSubModel{
		AzureEnvironment: seKubernetesStringOrPrior(ep, seKubKeyAzureEnvironment, p.AzureEnvironment, "AzureCloud"),
		TenantID:         seKubernetesStringOrPrior(ep, seKubKeyAzureTenantID, p.TenantID, ""),
		SubscriptionName: seKubernetesStringOrPrior(ep, seKubKeySubscriptionName, p.SubscriptionName, ""),
		Namespace:        seKubernetesStringOrPrior(ep, seKubKeyNamespace, p.Namespace, "default"),
		SPNKey:           p.SPNKey,
		AzureAccessToken: p.AzureAccessToken,
	}

	clusterSub, clusterRG, clusterName := "", "", ""
	if id, ok := seKubernetesEndpointValue(ep, seKubKeyClusterID); ok {
		clusterSub, clusterRG, clusterName = parseKubernetesClusterID(id)
	}
	out.SubscriptionID = seKubernetesFirstNonEmpty(ep, seKubKeySubscriptionID, clusterSub, p.SubscriptionID)
	out.ResourceGroupID = seKubernetesValueOrPrior(clusterRG, p.ResourceGroupID)
	out.ClusterName = seKubernetesValueOrPrior(clusterName, p.ClusterName)

	if b, ok := seKubernetesEndpointBool(ep, seKubKeyClusterAdmin); ok {
		out.ClusterAdmin = types.BoolValue(b)
	} else if !p.ClusterAdmin.IsNull() && !p.ClusterAdmin.IsUnknown() {
		out.ClusterAdmin = p.ClusterAdmin
	} else {
		out.ClusterAdmin = types.BoolValue(false)
	}

	spnID, ok := seKubernetesEndpointValue(ep, seKubKeySPNID)
	out.SPNID = seKubernetesOptionalString(spnID, ok, p.SPNID, hasPrior)
	method, ok := seKubernetesEndpointValue(ep, seKubKeySPNCreationMethod)
	out.SPNCreationMethod = seKubernetesOptionalString(method, ok, p.SPNCreationMethod, hasPrior)
	fetch, ok := seKubernetesEndpointValue(ep, seKubKeyAccessTokenMethod)
	out.AzureAccessTokenFetchingMethod = seKubernetesOptionalString(fetch, ok, p.AzureAccessTokenFetchingMethod, hasPrior)
	opType, ok := seKubernetesEndpointValue(ep, seKubKeyOperationType)
	out.OperationType = seKubernetesOptionalString(opType, ok, p.OperationType, hasPrior)
	create, ok := seKubernetesEndpointBool(ep, seKubKeyCreateNamespace)
	out.CreateNamespace = seKubernetesOptionalBool(create, ok, p.CreateNamespace, hasPrior)
	reuse, ok := seKubernetesEndpointBool(ep, seKubKeyCreateOrReuseNS)
	out.CreateOrReuseNamespace = seKubernetesOptionalBool(reuse, ok, p.CreateOrReuseNamespace, hasPrior)
	return out
}

// seKubernetesFlattenKubeconfig builds the kubeconfig element; the kubeconfig
// content is a secret the API never returns and comes from prior state.
func seKubernetesFlattenKubeconfig(ep *serviceendpoint.ServiceEndpoint, prior *seKubernetesKubeconfigModel) seKubernetesKubeconfigModel {
	var p seKubernetesKubeconfigModel
	if prior != nil {
		p = *prior
	}
	out := seKubernetesKubeconfigModel{
		KubeConfig:     p.KubeConfig,
		ClusterContext: seKubernetesStringOrPrior(ep, seKubKeyClusterContext, p.ClusterContext, ""),
	}
	out.AcceptUntrustedCerts = seKubernetesBoolOrPrior(ep, seKubKeyAcceptUntrustedCert, p.AcceptUntrustedCerts, true)
	return out
}

// seKubernetesFlattenServiceAccount builds the service_account element; the
// token and CA certificate are secrets and come from prior state.
func seKubernetesFlattenServiceAccount(ep *serviceendpoint.ServiceEndpoint, prior *seKubernetesServiceAccountModel) seKubernetesServiceAccountModel {
	var p seKubernetesServiceAccountModel
	if prior != nil {
		p = *prior
	}
	return seKubernetesServiceAccountModel{
		CACert:                  p.CACert,
		Token:                   p.Token,
		AcceptUntrustedCerts:    seKubernetesBoolOrPrior(ep, seKubKeyAcceptUntrustedCert, p.AcceptUntrustedCerts, false),
		IsCreatedFromSecretYaml: seKubernetesBoolOrPrior(ep, seKubKeyIsFromSecretYaml, p.IsCreatedFromSecretYaml, false),
	}
}

// seKubernetesServerNames returns the names the server recorded when it
// provisioned a service account: the API's value when present, else prior,
// else null.
func seKubernetesServerNames(ep *serviceendpoint.ServiceEndpoint, prior serviceEndpointKubernetesModel) (serviceAccountName, secretName, roleBindingName types.String) {
	pick := func(key string, prior types.String) types.String {
		if v, ok := seKubernetesEndpointValue(ep, key); ok {
			return types.StringValue(v)
		}
		if prior.IsNull() || prior.IsUnknown() {
			return types.StringNull()
		}
		return prior
	}
	return pick(seKubKeyServiceAccountName, prior.ServiceAccountName),
		pick(seKubKeySecretName, prior.SecretName),
		pick(seKubKeyRoleBindingName, prior.RoleBindingName)
}

func seKubernetesFirstNonEmpty(ep *serviceendpoint.ServiceEndpoint, key, fromCluster string, prior types.String) types.String {
	if v, ok := seKubernetesEndpointValue(ep, key); ok {
		return types.StringValue(v)
	}
	return seKubernetesValueOrPrior(fromCluster, prior)
}

func seKubernetesValueOrPrior(v string, prior types.String) types.String {
	if v != "" {
		return types.StringValue(v)
	}
	if prior.IsNull() || prior.IsUnknown() {
		return types.StringValue("")
	}
	return prior
}

func seKubernetesBoolOrPrior(ep *serviceendpoint.ServiceEndpoint, key string, prior types.Bool, fallback bool) types.Bool {
	if b, ok := seKubernetesEndpointBool(ep, key); ok {
		return types.BoolValue(b)
	}
	if !prior.IsNull() && !prior.IsUnknown() {
		return prior
	}
	return types.BoolValue(fallback)
}

// seKubernetesFlattenBlocks replaces the configuration blocks in state with
// what the API holds. Only the block for the endpoint's authorization type is
// populated; secrets are carried over from the prior state.
func seKubernetesFlattenBlocks(ep *serviceendpoint.ServiceEndpoint, state *serviceEndpointKubernetesModel) {
	azure := []seKubernetesAzureSubModel{}
	kubeconfig := []seKubernetesKubeconfigModel{}
	serviceAccount := []seKubernetesServiceAccountModel{}

	switch state.AuthorizationType.ValueString() {
	case seKubernetesAuthAzureSubscription:
		var prior *seKubernetesAzureSubModel
		if len(state.AzureSubscription) > 0 {
			prior = &state.AzureSubscription[0]
		}
		azure = append(azure, seKubernetesFlattenAzureSubscription(ep, prior))
	case seKubernetesAuthKubeconfig:
		var prior *seKubernetesKubeconfigModel
		if len(state.Kubeconfig) > 0 {
			prior = &state.Kubeconfig[0]
		}
		kubeconfig = append(kubeconfig, seKubernetesFlattenKubeconfig(ep, prior))
	case seKubernetesAuthServiceAccount:
		var prior *seKubernetesServiceAccountModel
		if len(state.ServiceAccount) > 0 {
			prior = &state.ServiceAccount[0]
		}
		serviceAccount = append(serviceAccount, seKubernetesFlattenServiceAccount(ep, prior))
	default:
		// An authorization type this provider does not know: keep what state holds.
		return
	}
	state.AzureSubscription = azure
	state.Kubeconfig = kubeconfig
	state.ServiceAccount = serviceAccount
}

// seKubernetesApplyResult fills the computed attributes of a plan after a
// write from the write's own response: the authorization scheme, the names the
// server recorded and a kubeconfig cluster_context the configuration left to
// the server. prior is the state before an update (zero on create). A nil
// response (an update that returns no body) falls back to what was sent.
func seKubernetesApplyResult(ctx context.Context, plan *serviceEndpointKubernetesModel, sent, written *serviceendpoint.ServiceEndpoint, prior serviceEndpointKubernetesModel) {
	result := written
	if result == nil {
		result = sent
	}
	scheme := ""
	switch {
	case result.Authorization != nil && result.Authorization.Scheme != nil:
		scheme = *result.Authorization.Scheme
	case sent.Authorization != nil && sent.Authorization.Scheme != nil:
		scheme = *sent.Authorization.Scheme
	}
	plan.Authorization = seKubernetesBuildAuthMap(ctx, scheme)
	plan.ServiceAccountName, plan.SecretName, plan.RoleBindingName = seKubernetesServerNames(result, prior)

	if len(plan.Kubeconfig) > 0 && plan.Kubeconfig[0].ClusterContext.IsUnknown() {
		resolved := make([]seKubernetesKubeconfigModel, len(plan.Kubeconfig))
		copy(resolved, plan.Kubeconfig)
		resolved[0].ClusterContext = seKubernetesStringOrPrior(result, seKubKeyClusterContext, types.StringNull(), "")
		plan.Kubeconfig = resolved
	}
}
