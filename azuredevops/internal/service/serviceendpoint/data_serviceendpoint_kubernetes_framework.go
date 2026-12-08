package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = (*ServiceEndpointKubernetesDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointKubernetesDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointKubernetesDataSource)(nil)
)

// NewServiceEndpointKubernetesDataSource is the constructor for the framework provider.
func NewServiceEndpointKubernetesDataSource() datasource.DataSource {
	return &ServiceEndpointKubernetesDataSource{}
}

// ServiceEndpointKubernetesDataSource is the terraform-plugin-framework implementation
// of the betterado_serviceendpoint_kubernetes data source.
type ServiceEndpointKubernetesDataSource struct {
	client *client.AggregatedClient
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

func (d *ServiceEndpointKubernetesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_kubernetes"
}

func (d *ServiceEndpointKubernetesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: desc}
	}
	boolean := func(desc string) schema.BoolAttribute {
		return schema.BoolAttribute{Computed: true, Description: desc}
	}
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing Kubernetes Service Connection within Azure DevOps. Secrets (kubeconfig, token, certificate, service principal key) are never returned by the API and are not exposed.",
		Attributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The project ID or project name.",
			},
			"service_endpoint_id": schema.StringAttribute{
				Optional:    true,
				Validators:  []validator.String{validate.UUIDStringOrEmpty()},
				Computed:    true,
				Description: "The service endpoint ID. Exactly one of service_endpoint_id or service_endpoint_name must be set.",
			},
			"service_endpoint_name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The service endpoint name. Exactly one of service_endpoint_id or service_endpoint_name must be set.",
			},
			"description":          str("The Service Endpoint description."),
			"apiserver_url":        str("URL to Kubernetes API-Server."),
			"authorization_type":   str("Type of credentials in use (AzureSubscription, Kubeconfig, ServiceAccount)."),
			"service_account_name": str("The name of the service account the server created in the cluster."),
			"secret_name":          str("The name of the secret the server created in the cluster."),
			"role_binding_name":    str("The name of the role binding the server created in the cluster."),
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme.",
			},
			"azure_subscription": schema.ListNestedAttribute{
				Computed:    true,
				Description: "AzureSubscription-type of configuration; empty for the other authorization types.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"azure_environment":                  str("Type of azure cloud."),
					"cluster_name":                       str("Name of AKS resource."),
					"subscription_id":                    str("ID of azure subscription."),
					"subscription_name":                  str("Name of azure subscription."),
					"tenant_id":                          str("ID of AAD tenant."),
					"resourcegroup_id":                   str("ID of resource group."),
					"namespace":                          str("Accessed namespace."),
					"cluster_admin":                      boolean("Whether Cluster Admin is enabled."),
					"spn_id":                             str("Client ID of the service principal."),
					"spn_creation_method":                str("How the service principal was created."),
					"azure_access_token_fetching_method": str("How the Azure access token is fetched."),
				}},
			},
			"kubeconfig": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Kubeconfig-type of configuration; empty for the other authorization types.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"cluster_context":        str("Context of the cluster."),
					"accept_untrusted_certs": boolean("Whether untrusted certificates are accepted."),
				}},
			},
			"service_account": schema.ListNestedAttribute{
				Computed:    true,
				Description: "ServiceAccount-type of configuration; empty for the other authorization types.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"accept_untrusted_certs":      boolean("Whether untrusted certificates are accepted."),
					"is_created_from_secret_yaml": boolean("Whether the token and certificate were taken from a secret YAML."),
				}},
			},
		},
	}
}

func (d *ServiceEndpointKubernetesDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointKubernetesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointKubernetesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointKubernetesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ep, err := lookupServiceEndpointOfType(ctx, d.client, config.ProjectID.ValueString(),
		config.ServiceEndpointID, config.ServiceEndpointName, seKubernetesType)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}

	config.ServiceEndpointID = types.StringValue(ep.Id.String())
	config.ServiceEndpointName = endpointString(ep.Name)
	config.Description = endpointString(ep.Description)
	config.ApiserverURL = endpointString(ep.Url)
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

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

// seKubernetesNullToEmpty returns "" for a null string, as the typed data sources do for
// values the endpoint does not carry.
func seKubernetesNullToEmpty(v types.String) types.String {
	if v.IsNull() || v.IsUnknown() {
		return types.StringValue("")
	}
	return v
}
