package serviceendpoint

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// NewServiceEndpointKubernetesResource returns the betterado_serviceendpoint_kubernetes resource.
func NewServiceEndpointKubernetesResource() resource.Resource {
	return newEndpointResource(serviceEndpointKubernetesSpec())
}

// NewServiceEndpointKubernetesDataSource returns the betterado_serviceendpoint_kubernetes data source.
func NewServiceEndpointKubernetesDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointKubernetesSpec())
}

func serviceEndpointKubernetesSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "kubernetes",
		EndpointType:    seKubernetesType,
		URLAttr:         "apiserver_url",
		Description:     "Manages a Kubernetes Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Kubernetes Service Connection within Azure DevOps. Secrets (kubeconfig, token, certificate, service principal key) are never returned by the API and are not exposed.",
		Style:           endpointStyle{NoIDDetail: "the API returned no service endpoint ID"},
		Attributes: map[string]rschema.Attribute{
			"apiserver_url": rschema.StringAttribute{
				Required:    true,
				Description: "URL to Kubernetes API-Server.",
			},
			"authorization_type": rschema.StringAttribute{
				Required:    true,
				Description: "Type of credentials to use (AzureSubscription, Kubeconfig, ServiceAccount). The block of the same kind (azure_subscription, kubeconfig, service_account) must be configured.",
				Validators: []validator.String{
					stringvalidator.OneOf(
						seKubernetesAuthAzureSubscription,
						seKubernetesAuthKubeconfig,
						seKubernetesAuthServiceAccount,
					),
				},
			},
			"service_account_name": rschema.StringAttribute{
				Computed:    true,
				Description: "The name of the service account the server created in the cluster; set only when the server provisioned one.",
			},
			"secret_name": rschema.StringAttribute{
				Computed:    true,
				Description: "The name of the secret the server created in the cluster; set only when the server provisioned one.",
			},
			"role_binding_name": rschema.StringAttribute{
				Computed:    true,
				Description: "The name of the role binding the server created in the cluster; set only when the server provisioned one.",
			},
		},
		Blocks: map[string]rschema.Block{
			"azure_subscription": rschema.ListNestedBlock{
				Description: "AzureSubscription-type of configuration. The service cannot update any of these values on an existing endpoint, so changing one replaces the service connection.",
				NestedObject: rschema.NestedBlockObject{
					Attributes: map[string]rschema.Attribute{
						"azure_environment": rschema.StringAttribute{
							PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
							Optional:      true,
							Computed:      true,
							Default:       stringdefault.StaticString("AzureCloud"),
							Description:   "Type of azure cloud.",
						},
						"cluster_name": rschema.StringAttribute{
							PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
							Required:      true,
							Description:   "Name of AKS resource.",
						},
						"subscription_id": rschema.StringAttribute{
							PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
							Required:      true,
							Description:   "ID of azure subscription.",
						},
						"subscription_name": rschema.StringAttribute{
							PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
							Required:      true,
							Description:   "Name of azure subscription.",
						},
						"tenant_id": rschema.StringAttribute{
							PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
							Required:      true,
							Description:   "ID of AAD tenant.",
						},
						"resourcegroup_id": rschema.StringAttribute{
							PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
							Required:      true,
							Description:   "ID of resource group.",
						},
						"namespace": rschema.StringAttribute{
							PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
							Optional:      true,
							Computed:      true,
							Default:       stringdefault.StaticString("default"),
							Description:   "Accessed namespace.",
						},
						"cluster_admin": rschema.BoolAttribute{
							PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
							Optional:      true,
							Computed:      true,
							Default:       booldefault.StaticBool(false),
							Description:   "Enable Cluster Admin.",
						},
						"spn_id": rschema.StringAttribute{
							PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
							Optional:      true,
							Description:   "Client ID of the service principal the endpoint uses to reach the cluster.",
						},
						"spn_key": rschema.StringAttribute{
							Optional:    true,
							Sensitive:   true,
							Description: "Secret of the service principal. Never returned by the API.",
						},
						"spn_creation_method": rschema.StringAttribute{
							PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
							Optional:      true,
							Description:   "How the service principal was created (the catalogue's spnCreationMethod, for example Manual).",
						},
						"azure_access_token": rschema.StringAttribute{
							Optional:    true,
							Sensitive:   true,
							Description: "Azure access token used by the on-behalf-of flow. Never returned by the API.",
						},
						"azure_access_token_fetching_method": rschema.StringAttribute{
							PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
							Optional:      true,
							Description:   "How the Azure access token is fetched (the catalogue's accessTokenFetchingMethod).",
						},
						"create_namespace": rschema.BoolAttribute{
							PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
							Optional:      true,
							Description:   "Ask the server to create the namespace on save (the catalogue's operation.createNamespace).",
						},
						"create_or_reuse_namespace": rschema.BoolAttribute{
							PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
							Optional:      true,
							Description:   "Ask the server to create the namespace on save when it does not exist (the catalogue's operation.createOrReuseNamespace).",
						},
						"operation_type": rschema.StringAttribute{
							PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
							Optional:      true,
							Description:   "The operation the server performs in the endpoint job (the catalogue's operation.type).",
						},
					},
				},
			},
			"kubeconfig": rschema.ListNestedBlock{
				Description: "Kubeconfig-type of configuration.",
				NestedObject: rschema.NestedBlockObject{
					Attributes: map[string]rschema.Attribute{
						"kube_config": rschema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "Content of the kubeconfig file.",
						},
						"cluster_context": rschema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Description: "Context of the cluster.",
						},
						"accept_untrusted_certs": rschema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     booldefault.StaticBool(true),
							Description: "Enable this if your authentication uses untrusted certificates.",
						},
					},
				},
			},
			"service_account": rschema.ListNestedBlock{
				Description: "ServiceAccount-type of configuration.",
				NestedObject: rschema.NestedBlockObject{
					Attributes: map[string]rschema.Attribute{
						"ca_cert": rschema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "Secret cert.",
						},
						"token": rschema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "Secret token.",
						},
						"accept_untrusted_certs": rschema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     booldefault.StaticBool(false),
							Description: "Enable this if authentication uses untrusted certificates.",
						},
						"is_created_from_secret_yaml": rschema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     booldefault.StaticBool(false),
							Description: "Whether the token and certificate were taken from a secret YAML.",
						},
					},
				},
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"description":          dataString("The Service Endpoint description."),
			"apiserver_url":        dataString("URL to Kubernetes API-Server."),
			"authorization_type":   dataString("Type of credentials in use (AzureSubscription, Kubeconfig, ServiceAccount)."),
			"service_account_name": dataString("The name of the service account the server created in the cluster."),
			"secret_name":          dataString("The name of the secret the server created in the cluster."),
			"role_binding_name":    dataString("The name of the role binding the server created in the cluster."),
			"azure_subscription": dschema.ListNestedAttribute{
				Computed:    true,
				Description: "AzureSubscription-type of configuration; empty for the other authorization types.",
				NestedObject: dschema.NestedAttributeObject{Attributes: map[string]dschema.Attribute{
					"azure_environment":                  dataString("Type of azure cloud."),
					"cluster_name":                       dataString("Name of AKS resource."),
					"subscription_id":                    dataString("ID of azure subscription."),
					"subscription_name":                  dataString("Name of azure subscription."),
					"tenant_id":                          dataString("ID of AAD tenant."),
					"resourcegroup_id":                   dataString("ID of resource group."),
					"namespace":                          dataString("Accessed namespace."),
					"cluster_admin":                      dataBool("Whether Cluster Admin is enabled."),
					"spn_id":                             dataString("Client ID of the service principal."),
					"spn_creation_method":                dataString("How the service principal was created."),
					"azure_access_token_fetching_method": dataString("How the Azure access token is fetched."),
				}},
			},
			"kubeconfig": dschema.ListNestedAttribute{
				Computed:    true,
				Description: "Kubeconfig-type of configuration; empty for the other authorization types.",
				NestedObject: dschema.NestedAttributeObject{Attributes: map[string]dschema.Attribute{
					"cluster_context":        dataString("Context of the cluster."),
					"accept_untrusted_certs": dataBool("Whether untrusted certificates are accepted."),
				}},
			},
			"service_account": dschema.ListNestedAttribute{
				Computed:    true,
				Description: "ServiceAccount-type of configuration; empty for the other authorization types.",
				NestedObject: dschema.NestedAttributeObject{Attributes: map[string]dschema.Attribute{
					"accept_untrusted_certs":      dataBool("Whether untrusted certificates are accepted."),
					"is_created_from_secret_yaml": dataBool("Whether the token and certificate were taken from a secret YAML."),
				}},
			},
		},
		ConfigValidators: func() []resource.ConfigValidator {
			return []resource.ConfigValidator{seKubernetesAuthBlockValidator{}}
		},
		ExpandWithPrior: func(ctx context.Context, plan, prior endpointValues) (endpointWire, diag.Diagnostics) {
			attrTypes := serviceEndpointKubernetesSpec().resourceAttrTypes()
			planModel, diags := modelOf[serviceEndpointKubernetesModel](ctx, attrTypes, plan)
			if diags.HasError() {
				return endpointWire{}, diags
			}
			var ep *serviceendpoint.ServiceEndpoint
			var err error
			if prior == nil {
				ep, err = seKubernetesBuildEndpoint(planModel)
			} else {
				priorModel, d := modelOf[serviceEndpointKubernetesModel](ctx, attrTypes, prior)
				diags.Append(d...)
				ep, err = seKubernetesBuildEndpointFrom(planModel, &priorModel)
			}
			if err != nil {
				diags.Append(expandError(err)...)
				return endpointWire{}, diags
			}
			return wireOfEndpoint(ep), diags
		},
		WriteState: func(ctx context.Context, plan, prior endpointValues, written *serviceendpoint.ServiceEndpoint, wire endpointWire) (endpointValues, error) {
			attrTypes := serviceEndpointKubernetesSpec().resourceAttrTypes()
			model, diags := modelOf[serviceEndpointKubernetesModel](ctx, attrTypes, plan)
			if diags.HasError() {
				return plan, fmt.Errorf("%s", diags.Errors()[0].Detail())
			}
			var priorModel serviceEndpointKubernetesModel
			if prior != nil {
				priorModel, diags = modelOf[serviceEndpointKubernetesModel](ctx, attrTypes, prior)
				if diags.HasError() {
					return plan, fmt.Errorf("%s", diags.Errors()[0].Detail())
				}
			}
			sent := &serviceendpoint.ServiceEndpoint{Authorization: &serviceendpoint.EndpointAuthorization{Scheme: converter.String(wire.Scheme)}}
			seKubernetesApplyResult(ctx, &model, sent, written, priorModel)
			values, diags := valuesOf(ctx, attrTypes, model)
			if diags.HasError() {
				return plan, fmt.Errorf("%s", diags.Errors()[0].Detail())
			}
			return values, nil
		},
		Refresh: func(ctx context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			attrTypes := serviceEndpointKubernetesSpec().resourceAttrTypes()
			model, diags := modelOf[serviceEndpointKubernetesModel](ctx, attrTypes, state)
			if diags.HasError() {
				return state, diags
			}
			if ep.Data != nil {
				if v, ok := (*ep.Data)[seKubKeyAuthorizationType]; ok {
					model.AuthorizationType = types.StringValue(v)
				}
			}
			model.ServiceAccountName, model.SecretName, model.RoleBindingName = seKubernetesServerNames(ep, model)
			seKubernetesFlattenBlocks(ep, &model)
			values, d := valuesOf(ctx, attrTypes, model)
			diags.Append(d...)
			return values, diags
		},
		AfterWrite: func(ctx context.Context, c *client.AggregatedClient, op idOp, state endpointValues, _, written *serviceendpoint.ServiceEndpoint) diag.Diagnostics {
			var diags diag.Diagnostics
			if op != opCreate {
				return diags
			}
			opState, opMessage, opErr := seKubernetesAwaitOperation(ctx, c.ServiceEndpointClient, *written.Id, state.str(attrEndpointProj).ValueString(), written.OperationStatus)
			switch {
			case opErr != nil:
				diags.AddWarning("Service endpoint verification not confirmed", opErr.Error())
			case opState == seKubernetesOperationFailed:
				diags.AddWarning("Service endpoint verification failed", opMessage)
			}
			return diags
		},
		DataFill: func(ctx context.Context, base endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			attrTypes := serviceEndpointKubernetesSpec().dataAttrTypes()
			config, diags := modelOf[serviceEndpointKubernetesDataModel](ctx, attrTypes, base)
			if diags.HasError() {
				return base, diags
			}
			config.AuthorizationType = endpointDataValue(ep, seKubKeyAuthorizationType)
			config.Authorization = serviceEndpointAuthMap(ctx, ep)
			for _, name := range []struct {
				key string
				dst *types.String
			}{
				{seKubKeyServiceAccountName, &config.ServiceAccountName},
				{seKubKeySecretName, &config.SecretName},
				{seKubKeyRoleBindingName, &config.RoleBindingName},
			} {
				if v, ok := seKubernetesEndpointValue(ep, name.key); ok {
					*name.dst = types.StringValue(v)
				} else {
					*name.dst = types.StringValue("")
				}
			}

			state := serviceEndpointKubernetesModel{AuthorizationType: config.AuthorizationType}
			seKubernetesFlattenBlocks(ep, &state)
			config.AzureSubscription = make([]seKubernetesAzureSubData, 0, len(state.AzureSubscription))
			for _, s := range state.AzureSubscription {
				config.AzureSubscription = append(config.AzureSubscription, seKubernetesAzureSubData{
					AzureEnvironment: s.AzureEnvironment, ClusterName: s.ClusterName, SubscriptionID: s.SubscriptionID,
					SubscriptionName: s.SubscriptionName, TenantID: s.TenantID, ResourceGroupID: s.ResourceGroupID,
					Namespace: s.Namespace, ClusterAdmin: s.ClusterAdmin, SPNID: seKubernetesNullToEmpty(s.SPNID),
					SPNCreationMethod:              seKubernetesNullToEmpty(s.SPNCreationMethod),
					AzureAccessTokenFetchingMethod: seKubernetesNullToEmpty(s.AzureAccessTokenFetchingMethod),
				})
			}
			config.Kubeconfig = make([]seKubernetesKubeconfigData, 0, len(state.Kubeconfig))
			for _, k := range state.Kubeconfig {
				config.Kubeconfig = append(config.Kubeconfig, seKubernetesKubeconfigData{
					ClusterContext: k.ClusterContext, AcceptUntrustedCerts: k.AcceptUntrustedCerts,
				})
			}
			config.ServiceAccount = make([]seKubernetesServiceAcctData, 0, len(state.ServiceAccount))
			for _, a := range state.ServiceAccount {
				config.ServiceAccount = append(config.ServiceAccount, seKubernetesServiceAcctData{
					AcceptUntrustedCerts: a.AcceptUntrustedCerts, IsCreatedFromSecretYaml: a.IsCreatedFromSecretYaml,
				})
			}
			values, d := valuesOf(ctx, attrTypes, config)
			diags.Append(d...)
			return values, diags
		},
	}
}

type serviceEndpointKubernetesModel struct {
	ID                  types.String                      `tfsdk:"id"`
	ProjectID           types.String                      `tfsdk:"project_id"`
	ServiceEndpointName types.String                      `tfsdk:"service_endpoint_name"`
	Description         types.String                      `tfsdk:"description"`
	ApiserverURL        types.String                      `tfsdk:"apiserver_url"`
	AuthorizationType   types.String                      `tfsdk:"authorization_type"`
	Authorization       types.Map                         `tfsdk:"authorization"`
	ServiceAccountName  types.String                      `tfsdk:"service_account_name"`
	SecretName          types.String                      `tfsdk:"secret_name"`
	RoleBindingName     types.String                      `tfsdk:"role_binding_name"`
	AzureSubscription   []seKubernetesAzureSubModel       `tfsdk:"azure_subscription"`
	Kubeconfig          []seKubernetesKubeconfigModel     `tfsdk:"kubeconfig"`
	ServiceAccount      []seKubernetesServiceAccountModel `tfsdk:"service_account"`
}

type seKubernetesAzureSubModel struct {
	AzureEnvironment types.String `tfsdk:"azure_environment"`
	ClusterName      types.String `tfsdk:"cluster_name"`
	SubscriptionID   types.String `tfsdk:"subscription_id"`
	SubscriptionName types.String `tfsdk:"subscription_name"`
	TenantID         types.String `tfsdk:"tenant_id"`
	ResourceGroupID  types.String `tfsdk:"resourcegroup_id"`
	Namespace        types.String `tfsdk:"namespace"`
	ClusterAdmin     types.Bool   `tfsdk:"cluster_admin"`

	SPNID                          types.String `tfsdk:"spn_id"`
	SPNKey                         types.String `tfsdk:"spn_key"`
	SPNCreationMethod              types.String `tfsdk:"spn_creation_method"`
	AzureAccessToken               types.String `tfsdk:"azure_access_token"`
	AzureAccessTokenFetchingMethod types.String `tfsdk:"azure_access_token_fetching_method"`
	CreateNamespace                types.Bool   `tfsdk:"create_namespace"`
	CreateOrReuseNamespace         types.Bool   `tfsdk:"create_or_reuse_namespace"`
	OperationType                  types.String `tfsdk:"operation_type"`
}

type seKubernetesKubeconfigModel struct {
	KubeConfig           types.String `tfsdk:"kube_config"`
	ClusterContext       types.String `tfsdk:"cluster_context"`
	AcceptUntrustedCerts types.Bool   `tfsdk:"accept_untrusted_certs"`
}

type seKubernetesServiceAccountModel struct {
	CACert               types.String `tfsdk:"ca_cert"`
	Token                types.String `tfsdk:"token"`
	AcceptUntrustedCerts types.Bool   `tfsdk:"accept_untrusted_certs"`

	IsCreatedFromSecretYaml types.Bool `tfsdk:"is_created_from_secret_yaml"`
}

type serviceEndpointKubernetesDataModel struct {
	ProjectID           types.String                  `tfsdk:"project_id"`
	ServiceEndpointID   types.String                  `tfsdk:"service_endpoint_id"`
	ServiceEndpointName types.String                  `tfsdk:"service_endpoint_name"`
	Description         types.String                  `tfsdk:"description"`
	ApiserverURL        types.String                  `tfsdk:"apiserver_url"`
	AuthorizationType   types.String                  `tfsdk:"authorization_type"`
	Authorization       types.Map                     `tfsdk:"authorization"`
	ServiceAccountName  types.String                  `tfsdk:"service_account_name"`
	SecretName          types.String                  `tfsdk:"secret_name"`
	RoleBindingName     types.String                  `tfsdk:"role_binding_name"`
	AzureSubscription   []seKubernetesAzureSubData    `tfsdk:"azure_subscription"`
	Kubeconfig          []seKubernetesKubeconfigData  `tfsdk:"kubeconfig"`
	ServiceAccount      []seKubernetesServiceAcctData `tfsdk:"service_account"`
}

// The data source's blocks carry the non-secret values only.
type seKubernetesAzureSubData struct {
	AzureEnvironment               types.String `tfsdk:"azure_environment"`
	ClusterName                    types.String `tfsdk:"cluster_name"`
	SubscriptionID                 types.String `tfsdk:"subscription_id"`
	SubscriptionName               types.String `tfsdk:"subscription_name"`
	TenantID                       types.String `tfsdk:"tenant_id"`
	ResourceGroupID                types.String `tfsdk:"resourcegroup_id"`
	Namespace                      types.String `tfsdk:"namespace"`
	ClusterAdmin                   types.Bool   `tfsdk:"cluster_admin"`
	SPNID                          types.String `tfsdk:"spn_id"`
	SPNCreationMethod              types.String `tfsdk:"spn_creation_method"`
	AzureAccessTokenFetchingMethod types.String `tfsdk:"azure_access_token_fetching_method"`
}

type seKubernetesKubeconfigData struct {
	ClusterContext       types.String `tfsdk:"cluster_context"`
	AcceptUntrustedCerts types.Bool   `tfsdk:"accept_untrusted_certs"`
}

type seKubernetesServiceAcctData struct {
	AcceptUntrustedCerts    types.Bool `tfsdk:"accept_untrusted_certs"`
	IsCreatedFromSecretYaml types.Bool `tfsdk:"is_created_from_secret_yaml"`
}

// seKubernetesNullToEmpty returns "" for a null string, as the typed data sources do for
// values the endpoint does not carry.
func seKubernetesNullToEmpty(v types.String) types.String {
	if v.IsNull() || v.IsUnknown() {
		return types.StringValue("")
	}
	return v
}
