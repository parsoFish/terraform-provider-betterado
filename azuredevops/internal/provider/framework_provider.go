package provider

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/accounts"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/advancedsecurity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/approvalsandchecks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/audit"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/build"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/collection"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/commerce"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/delegatedauthorization"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/extension"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/extensionmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/featuremanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/filecontainer"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/licensing"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/location"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/locationlookup"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/oauthwhitelist"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/organizationaccount"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/organizationpolicy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/orgsettingsreads"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/personalaccesstokens"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/pipelines"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/pipelinesapproval"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/branch"
	policyconfiguration "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/configuration"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policytype"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/repository"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/profile"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/release"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/reporting"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/security"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/securityroles"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/servicedefinition"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/servicehook"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/settings"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/tenantpolicy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/testplan"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/tfvc"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/tokenrevocation"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/wiki"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/workitemtrackingprocess"
)

// BetteradoFrameworkProvider is the terraform-plugin-framework provider
// implementation. It registers all framework resources and data sources and
// handles provider configuration using the pure framework credential resolver.
type BetteradoFrameworkProvider struct {
	version string
}

// providerTypeName is the provider's type name, the prefix of every resource
// and data source type.
const providerTypeName = "betterado"

// NewFrameworkProvider returns a provider.Provider backed entirely by
// terraform-plugin-framework.
func NewFrameworkProvider(version string) provider.Provider {
	return &BetteradoFrameworkProvider{version: version}
}

func (p *BetteradoFrameworkProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = providerTypeName
	resp.Version = p.version
}

// Schema declares all 19 provider-level attributes. Configure() reads these
// values and, with env-var fallbacks, resolves the appropriate credential
// method via resolveFrameworkAuthProvider.
func (p *BetteradoFrameworkProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"org_service_url": schema.StringAttribute{
				Optional:    true,
				Description: "The url of the Azure DevOps instance which should be used.",
			},
			"personal_access_token": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The personal access token which should be used.",
			},
			"client_id": schema.StringAttribute{
				Optional:    true,
				Description: "The service principal client id which should be used for AAD auth.",
			},
			"client_id_file_path": schema.StringAttribute{
				Optional:    true,
				Description: "The path to a file containing the Client ID which should be used.",
			},
			"tenant_id": schema.StringAttribute{
				Optional:    true,
				Description: "The service principal tenant id which should be used for AAD auth.",
			},
			"auxiliary_tenant_ids": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "List of auxiliary Tenant IDs required for multi-tenancy and cross-tenant scenarios.",
			},
			"client_certificate_path": schema.StringAttribute{
				Optional:    true,
				Description: "Path to a certificate to use to authenticate to the service principal.",
			},
			"client_certificate": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "Base64 encoded certificate to use to authenticate to the service principal.",
			},
			"client_certificate_password": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "Password for a client certificate password.",
			},
			"client_secret": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "Client secret for authenticating to  a service principal.",
			},
			"client_secret_path": schema.StringAttribute{
				Optional:    true,
				Description: "Path to a file containing a client secret for authenticating to  a service principal.",
			},
			"oidc_request_token": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The bearer token for the request to the OIDC provider. For use when authenticating as a Service Principal using OpenID Connect.",
			},
			"oidc_request_url": schema.StringAttribute{
				Optional:    true,
				Description: "The URL for the OIDC provider from which to request an ID token. For use when authenticating as a Service Principal using OpenID Connect.",
			},
			"oidc_token": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "OIDC token to authenticate as a service principal.",
			},
			"oidc_token_file_path": schema.StringAttribute{
				Optional:    true,
				Description: "OIDC token from file to authenticate as a service principal.",
			},
			"oidc_azure_service_connection_id": schema.StringAttribute{
				Optional:    true,
				Description: "The Azure Pipelines Service Connection ID to use for authentication.",
			},
			"use_oidc": schema.BoolAttribute{
				Optional:    true,
				Description: "Use an OIDC token to authenticate to a service principal. Defaults to `false`.",
			},
			"use_cli": schema.BoolAttribute{
				Optional:    true,
				Description: "Use Azure CLI to authenticate. Defaults to `true`.",
			},
			"use_msi": schema.BoolAttribute{
				Optional:    true,
				Description: "Use an Azure Managed Service Identity. Defaults to `false`.",
			},
		},
	}
}

// Configure decodes the HCL provider block, resolves credentials via
// resolveFrameworkAuthProvider, builds an AggregatedClient, and stores it as
// resp.ResourceData / resp.DataSourceData so framework resources can retrieve
// it via ConfigureRequest.ProviderData.
//
// Credential priority (highest to lowest):
//  1. personal_access_token (or AZDO_PERSONAL_ACCESS_TOKEN env var)
//  2. AAD: client_secret, client_certificate, OIDC, MSI, or Azure CLI
//
// If no usable credential is found an error diagnostic is added and Configure
// returns without building a client.
func (p *BetteradoFrameworkProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	// Decode all 19 credential attributes from the HCL provider block.
	// GetAttribute returns "" / false when an attribute is null or unknown.
	var (
		orgURLCfg                     types.String
		patCfg                        types.String
		clientIDCfg                   types.String
		clientIDFilePathCfg           types.String
		tenantIDCfg                   types.String
		auxiliaryTenantIDsCfg         types.List
		clientCertPathCfg             types.String
		clientCertCfg                 types.String
		clientCertPasswordCfg         types.String
		clientSecretCfg               types.String
		clientSecretPathCfg           types.String
		oidcRequestTokenCfg           types.String
		oidcRequestURLCfg             types.String
		oidcTokenCfg                  types.String
		oidcTokenFilePathCfg          types.String
		oidcAzureServiceConnectionCfg types.String
		useOIDCCfg                    types.Bool
		useCLICfg                     types.Bool
		useMSICfg                     types.Bool
	)

	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("org_service_url"), &orgURLCfg)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("personal_access_token"), &patCfg)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("client_id"), &clientIDCfg)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("client_id_file_path"), &clientIDFilePathCfg)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("tenant_id"), &tenantIDCfg)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("auxiliary_tenant_ids"), &auxiliaryTenantIDsCfg)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("client_certificate_path"), &clientCertPathCfg)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("client_certificate"), &clientCertCfg)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("client_certificate_password"), &clientCertPasswordCfg)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("client_secret"), &clientSecretCfg)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("client_secret_path"), &clientSecretPathCfg)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("oidc_request_token"), &oidcRequestTokenCfg)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("oidc_request_url"), &oidcRequestURLCfg)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("oidc_token"), &oidcTokenCfg)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("oidc_token_file_path"), &oidcTokenFilePathCfg)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("oidc_azure_service_connection_id"), &oidcAzureServiceConnectionCfg)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("use_oidc"), &useOIDCCfg)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("use_cli"), &useCLICfg)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("use_msi"), &useMSICfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Decode auxiliary_tenant_ids list into []string.
	var auxTenantIDs []string
	if !auxiliaryTenantIDsCfg.IsNull() && !auxiliaryTenantIDsCfg.IsUnknown() {
		elements := auxiliaryTenantIDsCfg.Elements()
		for _, el := range elements {
			if sv, ok := el.(types.String); ok {
				auxTenantIDs = append(auxTenantIDs, sv.ValueString())
			}
		}
	}

	// Thread the null vs explicit-false distinction for use_cli.
	// useCLICfg.IsNull() means the attribute was absent in HCL (→ nil *bool).
	// useCLICfg.ValueBool() on a null types.Bool returns false, collapsing the
	// distinction — so we check IsNull() first.
	var useCLIPtr *bool
	if !useCLICfg.IsNull() && !useCLICfg.IsUnknown() {
		v := useCLICfg.ValueBool()
		useCLIPtr = &v
	}

	cfg := FrameworkAuthConfig{
		OrgServiceURL:                orgURLCfg.ValueString(),
		PersonalAccessToken:          patCfg.ValueString(),
		ClientID:                     clientIDCfg.ValueString(),
		ClientIDFilePath:             clientIDFilePathCfg.ValueString(),
		TenantID:                     tenantIDCfg.ValueString(),
		AuxiliaryTenantIDs:           auxTenantIDs,
		ClientCertificatePath:        clientCertPathCfg.ValueString(),
		ClientCertificate:            clientCertCfg.ValueString(),
		ClientCertificatePassword:    clientCertPasswordCfg.ValueString(),
		ClientSecret:                 clientSecretCfg.ValueString(),
		ClientSecretPath:             clientSecretPathCfg.ValueString(),
		OIDCRequestToken:             oidcRequestTokenCfg.ValueString(),
		OIDCRequestURL:               oidcRequestURLCfg.ValueString(),
		OIDCToken:                    oidcTokenCfg.ValueString(),
		OIDCTokenFilePath:            oidcTokenFilePathCfg.ValueString(),
		OIDCAzureServiceConnectionID: oidcAzureServiceConnectionCfg.ValueString(),
		UseOIDC:                      useOIDCCfg.ValueBool(),
		UseCLI:                       useCLIPtr,
		UseMSI:                       useMSICfg.ValueBool(),
	}

	// Apply env-var fallback for org_service_url before credential resolution.
	if cfg.OrgServiceURL == "" {
		cfg.OrgServiceURL = os.Getenv("AZDO_ORG_SERVICE_URL")
	}

	authProvider, warnings, err := resolveFrameworkAuthProvider(ctx, cfg)
	// Surface any env-var parse warnings (e.g. malformed boolean values) as
	// provider diagnostics before checking for a hard error.
	for _, w := range warnings {
		resp.Diagnostics.AddWarning("Provider env-var configuration warning", w)
	}
	if err != nil {
		resp.Diagnostics.AddError(
			"Provider configuration error — no credential method resolved",
			"Set personal_access_token (or AZDO_PERSONAL_ACCESS_TOKEN), or configure one of: use_cli=true, use_msi=true, use_oidc=true with an OIDC token, or client_secret+tenant_id+client_id for service principal auth.",
		)
		return
	}

	agg, err := client.GetAzdoClient(authProvider, cfg.OrgServiceURL)
	if err != nil {
		resp.Diagnostics.AddError(
			"Failed to configure Azure DevOps client",
			err.Error(),
		)
		return
	}

	resp.ResourceData = agg
	resp.DataSourceData = agg
}

// FRAMEWORK EXTENSION POINT
//
// To register a new terraform-plugin-framework resource, add it to the slice
// returned by Resources() below:
//
//	func (p *BetteradoFrameworkProvider) Resources(_ context.Context) []func() resource.Resource {
//	    return []func() resource.Resource{
//	        newMyFrameworkResource,   // ← add here
//	    }
//	}
//
// To register a new framework data source, add it to DataSources():
//
//	func (p *BetteradoFrameworkProvider) DataSources(_ context.Context) []func() datasource.DataSource {
//	    return []func() datasource.DataSource{
//	        newMyFrameworkDataSource, // ← add here
//	    }
//	}
//
// No changes to main.go are needed to add new resources or data sources here.

func (p *BetteradoFrameworkProvider) Resources(_ context.Context) []func() resource.Resource {
	// Every service endpoint resource carries the shared envelope attributes.
	return serviceendpoint.WithEnvelopeResources(providerTypeName, p.resources())
}

func (p *BetteradoFrameworkProvider) resources() []func() resource.Resource {
	return []func() resource.Resource{
		organizationaccount.NewOrganizationAccountResource,
		accounts.NewOrganizationPropertiesResource,
		dashboard.NewDashboardResource,
		profile.NewProfileResource,
		work.NewBoardCardSettingsResource,
		organizationpolicy.NewOrganizationPolicyResource,
		delegatedauthorization.NewOAuthHostAuthorizationResource,
		settings.NewSettingsEntryResource,
		tenantpolicy.NewTenantPolicyResource,
		identity.NewIdentityScopeResource,
		identity.NewIdentityClaimsResource,
		dashboard.NewDashboardWidgetResource,
		dashboard.NewDashboardGroupResource,
		work.NewBoardCardRulesResource,
		extension.NewExtensionResource,
		taskagent.NewTaskGroupResource,
		release.NewReleaseDefinitionResource,
		release.NewReleaseEnvTemplateResource,
		release.NewReleaseFolderResource,
		release.NewReleaseSettingsResource,
		release.NewReleaseOrganizationPipelineSettingsResource,
		permissions.NewReleaseDefinitionPermissionsResource,
		permissions.NewReleaseFolderPermissionsResource,
		build.NewBuildFolderResource,
		build.NewBuildDefinitionResource,
		build.NewBuildSettingsResource,
		build.NewPipelineAuthorizationResource,
		build.NewResourceAuthorizationResource,
		build.NewBuildDefinitionTemplateResource,
		build.NewBuildRetentionLeaseResource,
		build.NewBuildRetentionSettingsResource,
		memberentitlementmanagement.NewUserEntitlementResource,
		memberentitlementmanagement.NewGroupEntitlementResource,
		memberentitlementmanagement.NewServicePrincipalEntitlementResource,
		featuremanagement.NewFeatureFlagResource,
		featuremanagement.NewFeatureAvailabilityFlagResource,
		git.NewGitRepositoryResource,
		git.NewGitRepositoryBranchResource,
		git.NewGitRepositoryFileResource,
		git.NewGitPullRequestReviewerResource,
		servicehook.NewServicehookAzureServiceBusServiceBusTopicSendResource,
		servicehook.NewServicehookBambooQueueBuildResource,
		servicehook.NewServicehookAppveyorTriggerBuildResource,
		servicehook.NewServicehookAzuquaPostEventToFloResource,
		servicehook.NewServicehookAzureAppServiceDeployWebAppResource,
		servicehook.NewServicehookAzureServiceBusServiceBusNotificationHubSendResource,
		servicehook.NewServicehookAzureServiceBusServiceBusQueueSendResource,
		servicehook.NewServicehookDatadogPostEventInDatadogResource,
		servicehook.NewServicehookGrafanaAddAnnotationResource,
		servicehook.NewServicehookJenkinsTriggerGenericBuildResource,
		servicehook.NewServicehookJenkinsTriggerGitBuildResource,
		servicehook.NewServicehookMobileCenterSendNotificationResource,
		servicehook.NewServicehookMygetPublishPackageResource,
		servicehook.NewServicehookMygetTriggerBuildResource,
		servicehook.NewServicehookOffice365PostMessageToGroupResource,
		servicehook.NewServicehookSlackPostMessageToChannelResource,
		git.NewGitPullRequestResource,
		git.NewGitPullRequestStatusResource,
		git.NewGitRepositoryTagResource,
		git.NewGitRepositoryLimitedRefCriteriaResource,
		git.NewGitPullRequestIterationStatusResource,
		servicehook.NewServicehookStorageQueuePipelinesResource,
		servicehook.NewServicehookTrelloCreateListResource,
		servicehook.NewServicehookUservoiceSendLinkedWorkItemEventResource,
		servicehook.NewServicehookVsoSimulateAcrPushResource,
		servicehook.NewServicehookVsoSimulateBuildCompletionResource,
		servicehook.NewServicehookVsoSimulateCodePushResource,
		servicehook.NewServicehookVsoSimulateCommentResource,
		servicehook.NewServicehookVsoSimulateDockerPushResource,
		servicehook.NewServicehookVsoSimulatePullRequestResource,
		servicehook.NewServicehookWorkplaceMessagingAppsHTTPRequestResource,
		servicehook.NewServicehookZapierSendNotificationResource,
		servicehook.NewServicehookZendeskCreatePrivateCommentResource,
		servicehook.NewServicehookSubscriptionResource,
		servicehook.NewServicehookTeamsPostMessageToTeamResource,
		servicehook.NewServicehookTrelloCreateCardResource,
		servicehook.NewServicehookWebhookTfsResource,
		servicehook.NewServicehookSubscriptionDiagnosticsResource,
		wiki.NewWikiResource,
		work.NewTeamSettingsResource,
		work.NewTeamIterationResource,
		work.NewTeamFieldValuesResource,
		work.NewBoardRowsResource,
		wiki.NewWikiPageResource,
		wiki.NewWikiAttachmentResource,
		work.NewDeliveryPlanResource,
		work.NewTaskboardColumnsResource,
		work.NewBoardOptionsResource,
		work.NewTeamIterationCapacityResource,
		advancedsecurity.NewOrganizationEnablementResource,
		advancedsecurity.NewProjectEnablementResource,
		work.NewBoardChartResource,
		work.NewTeamIterationDaysOffResource,
		advancedsecurity.NewRepositoryEnablementResource,
		tfvc.NewTfvcFileResource,
		servicedefinition.NewServiceDefinitionResource,
		work.NewTeamMemberCapacityResource,
		serviceendpoint.NewServiceEndpointArgoCDResource,
		serviceendpoint.NewServiceEndpointArtifactoryResource,
		serviceendpoint.NewServiceEndpointAppCenterResource,
		serviceendpoint.NewServiceEndpointAwsResource,
		serviceendpoint.NewServiceEndpointAwsTerraformResource,
		serviceendpoint.NewServiceEndpointAzureServiceBusResource,
		serviceendpoint.NewServiceEndpointAzureClassicResource,
		serviceendpoint.NewServiceEndpointAzureCRResource,
		serviceendpoint.NewServiceEndpointAzureDevOpsResource,
		serviceendpoint.NewServiceEndpointAzureDevOpsWorkloadIdentityResource,
		serviceendpoint.NewServiceEndpointAzureRMResource,
		serviceendpoint.NewServiceEndpointBitBucketResource,
		serviceendpoint.NewServiceEndpointBlackDuckResource,
		serviceendpoint.NewServiceEndpointCargoResource,
		serviceendpoint.NewServiceEndpointCheckMarxOneResource,
		serviceendpoint.NewServiceEndpointCheckMarxSASTResource,
		serviceendpoint.NewServiceEndpointCheckMarxSCAResource,
		serviceendpoint.NewServiceEndpointDockerRegistryResource,
		serviceendpoint.NewServiceEndpointDynamicsLifecycleServicesResource,
		serviceendpoint.NewServiceEndpointExternalTFSResource,
		serviceendpoint.NewServiceEndpointGcpTerraformResource,
		serviceendpoint.NewServiceEndpointGenericResource,
		serviceendpoint.NewServiceEndpointGenericGitResource,
		serviceendpoint.NewServiceEndpointGenericV2Resource,
		serviceendpoint.NewServiceEndpointGitHubEnterpriseResource,
		serviceendpoint.NewServiceEndpointGitHubResource,
		serviceendpoint.NewServiceEndpointGitLabResource,
		serviceendpoint.NewServiceEndpointIncomingWebhookResource,
		serviceendpoint.NewServiceEndpointJenkinsResource,
		serviceendpoint.NewServiceEndpointJFrogArtifactoryV2Resource,
		serviceendpoint.NewServiceEndpointJFrogDistributionV2Resource,
		serviceendpoint.NewServiceEndpointJFrogPlatformV2Resource,
		serviceendpoint.NewServiceEndpointJFrogXRayV2Resource,
		serviceendpoint.NewServiceEndpointKubernetesResource,
		serviceendpoint.NewServiceEndpointChefResource,
		serviceendpoint.NewServiceEndpointDockerhostResource,
		serviceendpoint.NewServiceEndpointGitHubEnterpriseCloudResource,
		serviceendpoint.NewServiceEndpointMavenResource,
		serviceendpoint.NewServiceEndpointNexusResource,
		serviceendpoint.NewServiceEndpointNuGetResource,
		serviceendpoint.NewServiceEndpointNpmResource,
		serviceendpoint.NewServiceEndpointOctopusDeployResource,
		serviceendpoint.NewServiceEndpointOAuthConfigurationResource,
		delegatedauthorization.NewOAuthAppRegistrationResource,
		audit.NewAuditStreamResource,
		serviceendpoint.NewServiceEndpointOpenshiftResource,
		serviceendpoint.NewServiceEndpointOCITerraformResource,
		serviceendpoint.NewServiceEndpointPythonDownloadResource,
		serviceendpoint.NewServiceEndpointPythonUploadResource,
		serviceendpoint.NewServiceEndpointRunPipelineResource,
		serviceendpoint.NewServiceEndpointServiceFabricResource,
		serviceendpoint.NewServiceEndpointShareResource,
		serviceendpoint.NewServiceEndpointSnykResource,
		serviceendpoint.NewServiceEndpointSonarCloudResource,
		serviceendpoint.NewServiceEndpointSonarQubeResource,
		serviceendpoint.NewServiceEndpointSSHResource,
		serviceendpoint.NewServiceEndpointSubversionResource,
		serviceendpoint.NewServiceEndpointVisualStudioMarketplaceResource,
		feed.NewFeedCargoPackageVersionYankResource,
		feed.NewFeedPackageUpstreamingBehaviorResource,
		feed.NewFeedViewResource,
		feed.NewFeedGlobalPermissionResource,
		feed.NewFeedResource,
		feed.NewFeedPackageVersionDeprecationResource,
		feed.NewFeedPackageVersionListingResource,
		feed.NewFeedPermissionResource,
		feed.NewFeedRetentionPolicyResource,
		feed.NewFeedPackageVersionPromotionResource,
		feed.NewFeedNpmPackageDistTagResource,
		graph.NewGroupResource,
		identity.NewIdentityResource,
		graph.NewGroupMembershipResource,
		identity.NewIdentityServiceResource,
		graph.NewServicePrincipalResource,
		graph.NewUserResource,
		graph.NewGraphAvatarResource,
		workitemtracking.NewWorkItemResource,
		workitemtracking.NewAreaResource,
		workitemtracking.NewFieldResource,
		workitemtracking.NewWorkItemQueryResource,
		workitemtracking.NewWorkItemQueryFolderResource,
		workitemtracking.NewIterationResource,
		workitemtracking.NewBoardsGithubConnectionReposResource,
		work.NewBoardColumnsResource,
		workitemtracking.NewWorkItemTemplateResource,
		workitemtracking.NewWorkItemTagResource,
		notification.NewNotificationSubscriptionResource,
		notification.NewNotificationSubscriptionDiagnosticsResource,
		notification.NewNotificationSubscriberResource,
		notification.NewNotificationSubscriptionUserSettingsResource,
		notification.NewNotificationSettingsResource,
		pipelines.NewPipelineResource,
		branch.NewAutoReviewersResource,
		branch.NewBuildValidationResource,
		branch.NewCommentResolutionResource,
		branch.NewMergeTypesResource,
		branch.NewMinReviewersResource,
		branch.NewStatusCheckResource,
		branch.NewWorkItemLinkingResource,
		branch.NewCopilotCodeReviewResource,
		branch.NewProofOfPresenceResource,
		repository.NewAuthorEmailPatternsResource,
		repository.NewFilePathPatternsResource,
		repository.NewEnforceConsistentCaseResource,
		repository.NewCheckCredentialsResource,
		repository.NewReservedNamesResource,
		repository.NewMaxPathLengthResource,
		repository.NewMaxFileSizeResource,
		repository.NewSecretsScanningResource,
		repository.NewSecretsScanningAltResource,
		approvalsandchecks.NewApprovalResource,
		approvalsandchecks.NewBranchControlResource,
		approvalsandchecks.NewBusinessHoursResource,
		approvalsandchecks.NewExclusiveLockResource,
		approvalsandchecks.NewRequiredTemplateResource,
		approvalsandchecks.NewRestAPIResource,
		approvalsandchecks.NewTaskCheckResource,
		approvalsandchecks.NewAzureFunctionCheckResource,
		approvalsandchecks.NewAzureMonitorCheckResource,
		approvalsandchecks.NewEvaluateArtifactCheckResource,
		build.NewPipelinePermissionsResource,
		permissions.NewAreaPermissionsResource,
		permissions.NewBuildDefinitionPermissionsResource,
		permissions.NewBuildFolderPermissionsResource,
		permissions.NewGitPermissionsResource,
		permissions.NewIterationPermissionsResource,
		permissions.NewLibraryPermissionsResource,
		permissions.NewServiceEndpointPermissionsResource,
		permissions.NewServiceHookPermissionsResource,
		permissions.NewTaggingPermissionsResource,
		permissions.NewTaskGroupPermissionsResource,
		permissions.NewTfvcPermissionsResource,
		permissions.NewVariableGroupPermissionsResource,
		permissions.NewSecureFilePermissionsResource,
		permissions.NewWorkItemQueryPermissionsResource,
		permissions.NewWorkItemTrackingProcessPermissionsResource,
		permissions.NewProjectPermissionsResource,
		security.NewSecurityPermissionsResource,
		security.NewSecurityACLResource,
		permissions.NewEnvironmentPermissionsResource,
		permissions.NewAgentPoolPermissionsResource,
		securityroles.NewSecurityRoleAssignmentResource,
		testplan.NewTestPlanResource,
		testplan.NewTestSuiteResource,
		testplan.NewTestConfigurationResource,
		testplan.NewTestVariableResource,
		testplan.NewTestResultRetentionSettingsResource,
		testplan.NewTestFlakySettingsResource,
		testplan.NewTestSettingsResource,
		testplan.NewTestSuiteTestCaseResource,
		testplan.NewTestPointTesterResource,
		testplan.NewTestSuiteEntryOrderResource,
		pipelinesapproval.NewPipelineApprovalResource,
		extensionmanagement.NewExtensionInstallResource,
		extensionmanagement.NewExtensionDataDocumentResource,
		core.NewProjectResource,
		core.NewProjectFeaturesResource,
		core.NewProjectPipelineSettingsResource,
		core.NewProjectTagsResource,
		core.NewProjectPropertiesResource,
		core.NewConnectedServiceResource,
		core.NewProjectAvatarResource,
		core.NewProxyResource,
		core.NewTagDefinitionResource,
		profile.NewProfileAvatarResource,
		core.NewTeamResource,
		core.NewTeamAdministratorsResource,
		core.NewTeamMembersResource,
		workitemtrackingprocess.NewProcessResource,
		workitemtrackingprocess.NewWorkItemTypeResource,
		workitemtrackingprocess.NewInheritedWorkItemTypeResource,
		workitemtrackingprocess.NewStateResource,
		workitemtrackingprocess.NewWorkItemTypeBehaviorResource,
		workitemtrackingprocess.NewInheritedStateResource,
		workitemtrackingprocess.NewPageResource,
		workitemtrackingprocess.NewInheritedPageResource,
		workitemtrackingprocess.NewGroupResource,
		workitemtrackingprocess.NewControlResource,
		workitemtrackingprocess.NewInheritedControlResource,
		workitemtrackingprocess.NewSystemControlResource,
		workitemtrackingprocess.NewListResource,
		workitemtrackingprocess.NewFieldResource,
		workitemtrackingprocess.NewRuleResource,
		workitemtrackingprocess.NewBehaviorResource,
		taskagent.NewAgentPoolResource,
		taskagent.NewAgentResource,
		taskagent.NewAgentCloudResource,
		taskagent.NewAgentPoolMaintenanceDefinitionResource,
		taskagent.NewAgentQueueResource,
		taskagent.NewSecureFileResource,
		taskagent.NewEnvironmentResource,
		taskagent.NewEnvironmentResourceKubernetesResource,
		taskagent.NewEnvironmentVirtualMachineGroupResource,
		taskagent.NewEnvironmentResourceVirtualMachineResource,
		taskagent.NewDeploymentGroupResource,
		taskagent.NewDeploymentTargetResource,
		taskagent.NewElasticPoolResource,
		taskagent.NewVariableGroupResource,
		taskagent.NewVariableGroupVariableResource,
		taskagent.NewTaskDefinitionResource,
		taskagent.NewTaskHubLicenseResource,
		taskagent.NewVariableGroupProjectShareResource,
		licensing.NewExtensionAssignmentResource,
		location.NewServiceDefinitionResource,
		tfvc.NewBranchResource,
		reporting.NewChartConfigurationResource,
		testplan.NewTestFailureTypeResource,
		testplan.NewTestExtensionFieldResource,
		collection.NewCollectionResource,
		collection.NewCollectionAvatarResource,
		collection.NewCollectionPropertiesResource,
		work.NewTaskboardCardSettingsResource,
		work.NewTaskboardCardRulesResource,
		tokenrevocation.NewTokenRevocationRuleResource,
		oauthwhitelist.NewOAuthWhitelistEntryResource,
	}
}

func (p *BetteradoFrameworkProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	// Every service endpoint data source carries the shared envelope attributes.
	return serviceendpoint.WithEnvelopeDataSources(providerTypeName, p.dataSources())
}

func (p *BetteradoFrameworkProvider) dataSources() []func() datasource.DataSource {
	return []func() datasource.DataSource{
		approvalsandchecks.NewApprovalDataSource,
		dashboard.NewDashboardWidgetDataSource,
		dashboard.NewDashboardsDataSource,
		dashboard.NewDashboardWidgetsDataSource,
		dashboard.NewDashboardWidgetTypeDataSource,
		branch.NewMinReviewersDataSource,
		dashboard.NewDashboardWidgetTypesDataSource,
		memberentitlementmanagement.NewServicePrincipalEntitlementDataSource,
		location.NewConnectionDataDataSource,
		repository.NewFilePathPatternsDataSource,
		permissions.NewProjectPermissionsDataSource,
		policytype.NewPolicyConfigurationsDataSource,
		policytype.NewPolicyTypeDataSource,
		policytype.NewPolicyTypesDataSource,
		extension.NewExtensionDataSource,
		release.NewReleaseDefinitionDataSource,
		release.NewReleaseEnvTemplateDataSource,
		release.NewReleaseDefinitionHistoryDataSource,
		release.NewReleaseDefinitionRevisionDataSource,
		release.NewReleaseApprovalsDataSource,
		release.NewReleaseArtifactTypesDataSource,
		release.NewReleaseChangesDataSource,
		release.NewReleaseDefinitionEnvironmentTemplatesDataSource,
		release.NewReleaseDefinitionEnvironmentsDataSource,
		release.NewReleaseDefinitionSourceBranchesDataSource,
		release.NewReleaseDefinitionTagsDataSource,
		release.NewReleaseDeploymentResourceDataSource,
		release.NewReleaseDeploymentsDataSource,
		release.NewReleaseEnvironmentDataSource,
		release.NewReleaseEnvironmentTasksDataSource,
		release.NewReleaseHistoryDataSource,
		release.NewReleaseIssuesDataSource,
		release.NewReleaseManualInterventionDataSource,
		release.NewReleaseManualInterventionsDataSource,
		release.NewReleaseTagsDataSource,
		release.NewReleaseTaskAttachmentsDataSource,
		branch.NewMergeTypesDataSource,
		release.NewReleaseDefinitionsDataSource,
		release.NewReleaseFolderDataSource,
		release.NewReleaseSettingsDataSource,
		release.NewReleaseOrganizationPipelineSettingsDataSource,
		release.NewReleaseFoldersDataSource,
		release.NewReleaseDataSource,
		release.NewReleaseAgentArtifactsDataSource,
		release.NewReleaseWorkItemsDataSource,
		release.NewReleasesDataSource,
		release.NewReleaseApprovalHistoryDataSource,
		build.NewBuildDefinitionDataSource,
		build.NewBuildDataSource,
		build.NewBuildSettingsDataSource,
		build.NewBuildTimelineDataSource,
		build.NewBuildWorkItemsDataSource,
		build.NewBuildAttachmentsDataSource,
		build.NewBuildDefinitionRevisionsDataSource,
		build.NewBuildDefinitionsDataSource,
		build.NewBuildFoldersDataSource,
		build.NewBuildInformationNodesDataSource,
		build.NewBuildLogsDataSource,
		build.NewBuildOptionDefinitionsDataSource,
		build.NewBuildPipelineAnalysisDataSource,
		build.NewBuildRunPropertiesDataSource,
		build.NewBuildRunTagsDataSource,
		build.NewBuildSourceBranchesDataSource,
		build.NewBuildSourceProvidersDataSource,
		build.NewBuildSourcePullRequestDataSource,
		build.NewBuildSourceRepositoriesDataSource,
		build.NewBuildTagsDataSource,
		build.NewBuildsDataSource,
		build.NewBuildSourceWebhooksDataSource,
		build.NewPipelineAuthorizationDataSource,
		build.NewPipelinePermissionsDataSource,
		approvalsandchecks.NewTaskCheckDataSource,
		approvalsandchecks.NewAzureFunctionCheckDataSource,
		approvalsandchecks.NewAzureMonitorCheckDataSource,
		approvalsandchecks.NewEvaluateArtifactCheckDataSource,
		branch.NewBuildValidationDataSource,
		build.NewBuildFolderDataSource,
		build.NewBuildArtifactsDataSource,
		build.NewBuildChangesDataSource,
		build.NewBuildDefinitionTemplateDataSource,
		build.NewBuildRetentionLeaseDataSource,
		build.NewBuildRetentionSettingsDataSource,
		featuremanagement.NewFeatureFlagDataSource,
		servicehook.NewServicehookEventTypeDataSource,
		servicehook.NewServicehookEventTypesDataSource,
		servicehook.NewServicehookNotificationDataSource,
		servicehook.NewServicehookNotificationsDataSource,
		servicehook.NewServicehookNotificationsSummaryDataSource,
		servicehook.NewServicehookPublisherDataSource,
		servicehook.NewServicehookPublishersDataSource,
		permissions.NewServiceHookPermissionsDataSource,
		branch.NewStatusCheckDataSource,
		featuremanagement.NewFeatureDataSource,
		featuremanagement.NewFeatureAvailabilityFlagDataSource,
		featuremanagement.NewFeatureStatesDataSource,
		servicehook.NewServicehookSubscriptionDataSource,
		servicehook.NewServicehookSubscriptionsDataSource,
		servicehook.NewServicehookSubscriptionDiagnosticsDataSource,
		approvalsandchecks.NewExclusiveLockDataSource,
		wiki.NewWikisDataSource,
		approvalsandchecks.NewCheckConfigurationDataSource,
		approvalsandchecks.NewCheckConfigurationsDataSource,
		approvalsandchecks.NewCheckConfigurationsQueryDataSource,
		servicedefinition.NewServiceDefinitionDataSource,
		wiki.NewWikiPagesDataSource,
		serviceendpoint.NewServiceEndpointArgoCDDataSource,
		serviceendpoint.NewServiceEndpointAwsDataSource,
		featuremanagement.NewFeaturesDataSource,
		featuremanagement.NewFeatureAvailabilityFlagsDataSource,
		serviceendpoint.NewServiceEndpointAzureCRDataSource,
		serviceendpoint.NewServiceEndpointAzureServiceBusDataSource,
		serviceendpoint.NewServiceEndpointArtifactoryDataSource,
		serviceendpoint.NewServiceEndpointAzureDevOpsDataSource,
		serviceendpoint.NewServiceEndpointAzureRMDataSource,
		serviceendpoint.NewServiceEndpointBitBucketDataSource,
		serviceendpoint.NewServiceEndpointBlackDuckDataSource,
		serviceendpoint.NewServiceEndpointAppCenterDataSource,
		serviceendpoint.NewServiceEndpointAwsTerraformDataSource,
		serviceendpoint.NewServiceEndpointAzureClassicDataSource,
		serviceendpoint.NewServiceEndpointAzureDevOpsWorkloadIdentityDataSource,
		serviceendpoint.NewServiceEndpointCargoDataSource,
		serviceendpoint.NewServiceEndpointDockerRegistryDataSource,
		serviceendpoint.NewServiceEndpointCheckMarxOneDataSource,
		serviceendpoint.NewServiceEndpointCheckMarxSASTDataSource,
		serviceendpoint.NewServiceEndpointCheckMarxSCADataSource,
		serviceendpoint.NewServiceEndpointDynamicsLifecycleServicesDataSource,
		serviceendpoint.NewServiceEndpointExternalTFSDataSource,
		serviceendpoint.NewServiceEndpointGcpTerraformDataSource,
		serviceendpoint.NewServiceEndpointGenericDataSource,
		serviceendpoint.NewServiceEndpointGenericGitDataSource,
		serviceendpoint.NewServiceEndpointGenericV2DataSource,
		serviceendpoint.NewServiceEndpointOpenshiftDataSource,
		serviceendpoint.NewServiceEndpointRunPipelineDataSource,
		serviceendpoint.NewServiceEndpointGitHubDataSource,
		serviceendpoint.NewServiceEndpointNexusDataSource,
		serviceendpoint.NewServiceEndpointOctopusDeployDataSource,
		serviceendpoint.NewServiceEndpointKubernetesDataSource,
		serviceendpoint.NewServiceEndpointGitHubEnterpriseDataSource,
		serviceendpoint.NewServiceEndpointMavenDataSource,
		serviceendpoint.NewServiceEndpointJFrogArtifactoryV2DataSource,
		serviceendpoint.NewServiceEndpointJFrogDistributionV2DataSource,
		serviceendpoint.NewServiceEndpointGitLabDataSource,
		serviceendpoint.NewServiceEndpointIncomingWebhookDataSource,
		serviceendpoint.NewServiceEndpointJenkinsDataSource,
		serviceendpoint.NewServiceEndpointNpmDataSource,
		serviceendpoint.NewServiceEndpointServiceFabricDataSource,
		serviceendpoint.NewServiceEndpointNuGetDataSource,
		serviceendpoint.NewServiceEndpointJFrogPlatformV2DataSource,
		serviceendpoint.NewServiceEndpointJFrogXRayV2DataSource,
		serviceendpoint.NewServiceEndpointSnykDataSource,
		serviceendpoint.NewServiceEndpointSonarCloudDataSource,
		serviceendpoint.NewServiceEndpointSonarQubeDataSource,
		serviceendpoint.NewServiceEndpointSSHDataSource,
		serviceendpoint.NewServiceEndpointVisualStudioMarketplaceDataSource,
		serviceendpoint.NewServiceEndpointChefDataSource,
		serviceendpoint.NewServiceEndpointDockerhostDataSource,
		serviceendpoint.NewServiceEndpointGitHubEnterpriseCloudDataSource,
		serviceendpoint.NewServiceEndpointOAuthConfigurationDataSource,
		delegatedauthorization.NewOAuthAppRegistrationDataSource,
		audit.NewAuditStreamDataSource,
		serviceendpoint.NewServiceEndpointOCITerraformDataSource,
		serviceendpoint.NewServiceEndpointOAuthConfigurationsDataSource,
		serviceendpoint.NewServiceEndpointPythonDownloadDataSource,
		serviceendpoint.NewServiceEndpointPythonUploadDataSource,
		serviceendpoint.NewServiceEndpointSubversionDataSource,
		serviceendpoint.NewServiceEndpointTypesDataSource,
		serviceendpoint.NewServiceEndpointsDataSource,
		git.NewGitRepositoryDataSource,
		git.NewGitRepositoriesDataSource,
		git.NewGitRepositoryFileDataSource,
		git.NewGitPullRequestStatusesDataSource,
		git.NewGitPullRequestsDataSource,
		git.NewGitPushesDataSource,
		git.NewGitRepositoryBlobDataSource,
		git.NewGitRepositoryBranchesDataSource,
		feed.NewFeedPackageUpstreamingBehaviorDataSource,
		feed.NewFeedViewDataSource,
		feed.NewDeletedFeedsDataSource,
		feed.NewFeedGlobalPermissionsDataSource,
		permissions.NewTaggingPermissionsDataSource,
		git.NewGitPullRequestDataSource,
		git.NewGitRepositoryBranchDataSource,
		git.NewGitRepositoryTagDataSource,
		git.NewGitCommitDataSource,
		git.NewGitCommitChangesDataSource,
		git.NewGitCommitStatusesDataSource,
		git.NewGitRepositoryLimitedRefCriteriaDataSource,
		git.NewGitRepositoryForksDataSource,
		git.NewGitRepositoryItemsDataSource,
		git.NewGitRepositoryRefsDataSource,
		git.NewGitRepositoryTreeDataSource,
		git.NewGitTemplatesDataSource,
		git.NewGitCommitsDataSource,
		git.NewGitDeletedRepositoriesDataSource,
		git.NewGitMergeBasesDataSource,
		git.NewGitPullRequestIterationsDataSource,
		git.NewGitPullRequestReviewersDataSource,
		approvalsandchecks.NewRestAPIDataSource,
		feed.NewFeedDataSource,
		feed.NewFeedRetentionPolicyDataSource,
		feed.NewFeedIdsDataSource,
		work.NewBoardChartDataSource,
		work.NewTeamIterationDaysOffDataSource,
		work.NewBoardColumnSuggestedValuesDataSource,
		feed.NewFeedPackageDataSource,
		feed.NewFeedMavenPackageVersionDataSource,
		feed.NewFeedNpmPackageVersionDataSource,
		feed.NewFeedNugetPackageVersionDataSource,
		feed.NewFeedPackagesDataSource,
		feed.NewFeedPackageVersionDataSource,
		feed.NewFeedPackageVersionProvenanceDataSource,
		feed.NewFeedPackageVersionsDataSource,
		feed.NewFeedPermissionsDataSource,
		feed.NewFeedPyPiPackageVersionDataSource,
		feed.NewFeedRecycleBinPackageDataSource,
		feed.NewFeedRecycleBinPackageVersionDataSource,
		feed.NewFeedRecycleBinPackageVersionsDataSource,
		feed.NewFeedsDataSource,
		feed.NewFeedViewsDataSource,
		feed.NewFeedRecycleBinPackagesDataSource,
		feed.NewFeedUniversalPackageMetadataDataSource,
		feed.NewFeedUniversalPackageVersionDataSource,
		graph.NewDescriptorDataSource,
		graph.NewStorageKeyDataSource,
		graph.NewGroupDataSource,
		graph.NewGroupMembershipDataSource,
		graph.NewUserDataSource,
		graph.NewUsersDataSource,
		licensing.NewGroupEntitlementsDataSource,
		licensing.NewGroupLicensingRuleDataSource,
		licensing.NewGroupLicensingRulesDataSource,
		licensing.NewAccountAssignedExtensionsDataSource,
		licensing.NewAccountUsageDataSource,
		graph.NewGroupsDataSource,
		graph.NewServicePrincipalDataSource,
		identity.NewIdentityDataSource,
		memberentitlementmanagement.NewUserEntitlementDataSource,
		graph.NewGraphMembersDataSource,
		graph.NewGraphAvatarDataSource,
		graph.NewGraphSubjectDataSource,
		graph.NewGraphSubjectsDataSource,
		graph.NewServicePrincipalsDataSource,
		graph.NewMembershipStateDataSource,
		identity.NewIdentityGroupDataSource,
		identity.NewIdentityGroupsDataSource,
		identity.NewIdentityScopeDataSource,
		identity.NewIdentitiesDataSource,
		identity.NewIdentityUserDataSource,
		identity.NewIdentitySnapshotDataSource,
		identity.NewIdentityGroupMembersDataSource,
		identity.NewIdentityMemberOfDataSource,
		identity.NewIdentityUsersDataSource,
		identity.NewIdentityScopeIdentitiesDataSource,
		dashboard.NewDashboardGroupDataSource,
		workitemtracking.NewAreaDataSource,
		permissions.NewAreaPermissionsDataSource,
		workitemtracking.NewWorkItemDataSource,
		workitemtracking.NewIterationDataSource,
		permissions.NewIterationPermissionsDataSource,
		workitemtracking.NewWorkItemQueryDataSource,
		workitemtracking.NewWorkItemQueryFolderDataSource,
		permissions.NewWorkItemQueryPermissionsDataSource,
		workitemtracking.NewFieldDataSource,
		workitemtracking.NewBoardsGithubConnectionReposDataSource,
		workitemtracking.NewBoardsGithubConnectionsDataSource,
		work.NewBoardColumnsDataSource,
		workitemtracking.NewWorkItemArtifactLinkTypesDataSource,
		workitemtracking.NewClassificationNodesDataSource,
		workitemtracking.NewWorkItemTemplateDataSource,
		workitemtracking.NewWorkItemTagDataSource,
		workitemtracking.NewWorkItemIconsDataSource,
		workitemtracking.NewWorkItemRecyclebinDataSource,
		workitemtracking.NewWorkItemRelationTypesDataSource,
		workitemtracking.NewWorkItemTagsDataSource,
		workitemtracking.NewWorkItemTemplatesDataSource,
		workitemtracking.NewWorkItemTypeDataSource,
		workitemtracking.NewWorkItemTypesDataSource,
		workitemtracking.NewWorkItemTypeCategoriesDataSource,
		workitemtracking.NewWorkItemTypeCategoryDataSource,
		workitemtracking.NewWorkItemTypeStatesDataSource,
		workitemtracking.NewWorkItemTypeFieldsDataSource,
		workitemtracking.NewWorkItemTypeColorsIconsDataSource,
		workitemtracking.NewWorkItemQueriesDataSource,
		workitemtracking.NewWorkItemsDataSource,
		workitemtracking.NewFieldAllowedValuesDataSource,
		workitemtracking.NewFieldsDataSource,
		notification.NewNotificationSubscriptionDataSource,
		notification.NewNotificationEventTypeDataSource,
		notification.NewNotificationSubscriptionTemplatesDataSource,
		notification.NewNotificationSubscriptionDiagnosticsDataSource,
		notification.NewNotificationSubscriptionsDataSource,
		notification.NewNotificationSubscriberDataSource,
		notification.NewNotificationSubscriptionUserSettingsDataSource,
		notification.NewNotificationSettingsDataSource,
		notification.NewNotificationEventTypesDataSource,
		pipelines.NewPipelineDataSource,
		pipelines.NewPipelineRunDataSource,
		pipelines.NewPipelineRunLogsDataSource,
		pipelines.NewPipelineRunLogDataSource,
		pipelines.NewPipelineRunArtifactDataSource,
		pipelines.NewPipelineDetectedBuildFrameworksDataSource,
		pipelines.NewPipelineRepositoryConfigurationsDataSource,
		pipelines.NewPipelineRunsDataSource,
		pipelines.NewPipelinesDataSource,
		permissions.NewServiceEndpointPermissionsDataSource,
		permissions.NewBuildDefinitionPermissionsDataSource,
		security.NewSecurityNamespaceDataSource,
		security.NewSecurityNamespaceTokenDataSource,
		security.NewSecurityNamespacesDataSource,
		permissions.NewReleaseDefinitionPermissionsDataSource,
		security.NewSecurityAccessControlListsDataSource,
		permissions.NewLibraryPermissionsDataSource,
		permissions.NewVariableGroupPermissionsDataSource,
		security.NewSecurityPermissionDataSource,
		security.NewPermissionsReportsDataSource,
		securityroles.NewSecurityRoleDefinitionsDataSource,
		securityroles.NewSecurityRoleAssignmentsDataSource,
		accounts.NewAccountsDataSource,
		licensing.NewLicensingAccountEntitlementDataSource,
		licensing.NewLicensingAccountEntitlementsDataSource,
		commerce.NewCommercePackageDataSource,
		commerce.NewCommerceOfferMetersDataSource,
		commerce.NewCommerceOfferSubscriptionDataSource,
		memberentitlementmanagement.NewGroupEntitlementMembersDataSource,
		organizationaccount.NewOrganizationAccountDataSource,
		profile.NewProfileDataSource,
		approvalsandchecks.NewRequiredTemplateDataSource,
		profile.NewProfileAvatarDataSource,
		locationlookup.NewResourceAreaDataSource,
		locationlookup.NewServiceDefinitionsDataSource,
		branch.NewAutoReviewersDataSource,
		testplan.NewTestVariableDataSource,
		testplan.NewTestPlanDataSource,
		testplan.NewTestSuiteDataSource,
		testplan.NewTestPlansDataSource,
		testplan.NewTestPlansRecycleBinDataSource,
		testplan.NewTestPointsDataSource,
		testplan.NewTestFailureTypesDataSource,
		testplan.NewTestResolutionStatesDataSource,
		testplan.NewTestRunDataSource,
		testplan.NewTestResultDataSource,
		testplan.NewTestConfigurationDataSource,
		testplan.NewTestResultRetentionSettingsDataSource,
		testplan.NewTestFlakySettingsDataSource,
		testplan.NewTestSettingsDataSource,
		testplan.NewTestRunsDataSource,
		testplan.NewTestResultsDataSource,
		testplan.NewTestRunAttachmentsDataSource,
		testplan.NewTestResultAttachmentsDataSource,
		testplan.NewTestRunLogAttachmentsDataSource,
		testplan.NewTestSessionsDataSource,
		testplan.NewTestSettingsListDataSource,
		testplan.NewTestSubResultAttachmentsDataSource,
		testplan.NewTestSuiteEntriesDataSource,
		testplan.NewTestSuitesDataSource,
		testplan.NewTestVariablesDataSource,
		wiki.NewWikiPageDataSource,
		work.NewTeamIterationCapacityDataSource,
		pipelinesapproval.NewPipelineApprovalDataSource,
		pipelinesapproval.NewPipelineApprovalsDataSource,
		core.NewProjectDataSource,
		dashboard.NewDashboardDataSource,
		core.NewProjectPipelineSettingsDataSource,
		core.NewProjectFeaturesDataSource,
		core.NewProjectsDataSource,
		core.NewProjectTagsDataSource,
		core.NewProjectPropertiesDataSource,
		core.NewProjectsPropertiesDataSource,
		core.NewProjectSettingsDataSource,
		core.NewProjectCollectionDataSource,
		core.NewProjectCollectionsDataSource,
		core.NewConnectedServicesDataSource,
		core.NewProjectHistoryDataSource,
		core.NewProxiesDataSource,
		core.NewTagDefinitionsDataSource,
		core.NewTeamDataSource,
		core.NewTeamMembersDataSource,
		core.NewTeamsDataSource,
		work.NewBoardCardRulesDataSource,
		work.NewBoardCardSettingsDataSource,
		branch.NewWorkItemLinkingDataSource,
		wiki.NewWikiDataSource,
		work.NewDeliveryPlanDataSource,
		work.NewTaskboardColumnsDataSource,
		work.NewTeamIterationDataSource,
		work.NewTeamFieldValuesDataSource,
		work.NewBoardRowsDataSource,
		work.NewBoardChartsDataSource,
		work.NewBoardRowSuggestedValuesDataSource,
		work.NewBoardsDataSource,
		work.NewTeamIterationsDataSource,
		tfvc.NewTfvcChangesetsDataSource,
		tfvc.NewTfvcItemDataSource,
		tfvc.NewTfvcLabelsDataSource,
		tfvc.NewTfvcShelvesetsDataSource,
		work.NewTeamBacklogDataSource,
		work.NewBoardDataSource,
		work.NewTeamMemberCapacityDataSource,
		work.NewTeamSettingsDataSource,
		work.NewTeamBacklogConfigurationDataSource,
		service.NewClientConfigDataSource,
		workitemtrackingprocess.NewProcessDataSource,
		workitemtrackingprocess.NewProcessesDataSource,
		branch.NewCommentResolutionDataSource,
		workitemtrackingprocess.NewWorkItemTypeDataSource,
		workitemtrackingprocess.NewWorkItemTypesDataSource,
		workitemtrackingprocess.NewWorkItemTypeBehaviorDataSource,
		workitemtrackingprocess.NewListDataSource,
		work.NewProcessConfigurationDataSource,
		workitemtrackingprocess.NewListsDataSource,
		workitemtrackingprocess.NewRuleDataSource,
		workitemtrackingprocess.NewRulesDataSource,
		workitemtrackingprocess.NewStatesDataSource,
		workitemtrackingprocess.NewProcessFieldDataSource,
		workitemtrackingprocess.NewBehaviorDataSource,
		workitemtrackingprocess.NewBehaviorsDataSource,
		workitemtrackingprocess.NewFieldDataSource,
		workitemtrackingprocess.NewProcessFieldsDataSource,
		workitemtrackingprocess.NewStateDataSource,
		workitemtrackingprocess.NewLayoutDataSource,
		workitemtrackingprocess.NewFieldsDataSource,
		workitemtrackingprocess.NewSystemControlsDataSource,
		workitemtrackingprocess.NewWorkItemTypeBehaviorsDataSource,
		approvalsandchecks.NewBranchControlDataSource,
		permissions.NewWorkItemTrackingProcessPermissionsDataSource,
		taskagent.NewTaskGroupDataSource,
		taskagent.NewAgentPoolDataSource,
		taskagent.NewElasticPoolDataSource,
		taskagent.NewAgentCloudDataSource,
		taskagent.NewAgentPoolMaintenanceDefinitionDataSource,
		taskagent.NewAgentPoolsDataSource,
		taskagent.NewAgentDataSource,
		taskagent.NewDeploymentGroupDataSource,
		taskagent.NewAgentPackagesDataSource,
		taskagent.NewDeploymentTargetsDataSource,
		taskagent.NewAgentsDataSource,
		taskagent.NewDeploymentGroupsDataSource,
		taskagent.NewElasticPoolsDataSource,
		taskagent.NewElasticNodesDataSource,
		taskagent.NewHubLicenseDataSource,
		taskagent.NewResourceUsageDataSource,
		taskagent.NewAgentQueueDataSource,
		taskagent.NewSecureFileDataSource,
		taskagent.NewAgentQueuesDataSource,
		taskagent.NewDeploymentTargetDataSource,
		taskagent.NewEnvironmentDataSource,
		taskagent.NewEnvironmentResourceKubernetesDataSource,
		taskagent.NewEnvironmentVirtualMachineGroupDataSource,
		taskagent.NewEnvironmentResourceVirtualMachineDataSource,
		taskagent.NewAgentCloudTypesDataSource,
		taskagent.NewEnvironmentsDataSource,
		taskagent.NewVariableGroupDataSource,
		taskagent.NewVariableGroupsDataSource,
		taskagent.NewSecureFilesDataSource,
		taskagent.NewTaskDefinitionsDataSource,
		taskagent.NewTaskGroupRevisionsDataSource,
		policyconfiguration.NewPolicyConfigurationDataSource,
		policyconfiguration.NewPolicyConfigurationRevisionDataSource,
		policyconfiguration.NewPolicyConfigurationRevisionsDataSource,
		repository.NewSecretsScanningDataSource,
		repository.NewSecretsScanningAltDataSource,
		branch.NewCopilotCodeReviewDataSource,
		branch.NewProofOfPresenceDataSource,
		servicehook.NewServicehookConsumerActionDataSource,
		servicehook.NewServicehookConsumerActionsDataSource,
		servicehook.NewServicehookConsumerDataSource,
		servicehook.NewServicehookConsumersDataSource,
		taskagent.NewResourceLimitsDataSource,
		taskagent.NewTaskDefinitionDataSource,
		taskagent.NewTaskGroupsDataSource,
		taskagent.NewTaskHubLicenseDataSource,
		taskagent.NewAgentCloudsDataSource,
		taskagent.NewAgentPoolMaintenanceDefinitionsDataSource,
		repository.NewMaxFileSizeDataSource,
		repository.NewEnforceConsistentCaseDataSource,
		repository.NewAuthorEmailPatternsDataSource,
		repository.NewMaxPathLengthDataSource,
		repository.NewReservedNamesDataSource,
		extensionmanagement.NewExtensionDataDocumentDataSource,
		extensionmanagement.NewExtensionDataCollectionDataSource,
		extensionmanagement.NewExtensionAuditLogDataSource,
		extensionmanagement.NewExtensionAuthorizationDataSource,
		extensionmanagement.NewExtensionPolicyDataSource,
		extensionmanagement.NewExtensionRequestsDataSource,
		extensionmanagement.NewExtensionsDataSource,
		extensionmanagement.NewExtensionStatesDataSource,
		extensionmanagement.NewExtensionScopesDataSource,
		collection.NewCollectionAvatarDataSource,
		approvalsandchecks.NewBusinessHoursDataSource,
		memberentitlementmanagement.NewGroupEntitlementDataSource,
		memberentitlementmanagement.NewUserEntitlementsDataSource,
		memberentitlementmanagement.NewMemberEntitlementsDataSource,
		memberentitlementmanagement.NewUsersSummaryDataSource,
		memberentitlementmanagement.NewLicensingExtensionStatusDataSource,
		memberentitlementmanagement.NewLicensingUserExtensionEntitlementsDataSource,
		advancedsecurity.NewOrganizationEnablementDataSource,
		advancedsecurity.NewProjectEnablementDataSource,
		advancedsecurity.NewRepositoryEnablementDataSource,
		filecontainer.NewFileContainersDataSource,
		filecontainer.NewFileContainerItemsDataSource,
		tokenrevocation.NewTokenRevocationRulesDataSource,
		personalaccesstokens.NewPersonalAccessTokensDataSource,
		delegatedauthorization.NewOAuthAuthorizationsDataSource,
		organizationpolicy.NewOrganizationPolicyDataSource,
		delegatedauthorization.NewOAuthHostAuthorizationDataSource,
		audit.NewAuditActionsDataSource,
		tenantpolicy.NewTenantPolicyDataSource,
		orgsettingsreads.NewAuditStreamsDataSource,
		orgsettingsreads.NewOAuthAppRegistrationsDataSource,
		orgsettingsreads.NewEntraAppInfoDataSource,
		orgsettingsreads.NewOrganizationPolicyInformationDataSource,
		orgsettingsreads.NewTenantPolicyInformationDataSource,
		oauthwhitelist.NewOAuthWhitelistEntriesDataSource,
		organizationpolicy.NewOrganizationPoliciesDataSource,
		settings.NewSettingsEntriesDataSource,
		location.NewServiceDefinitionsDataSource,
		tfvc.NewBranchesDataSource,
		tfvc.NewChangesetDataSource,
		testplan.NewTestConfigurationsDataSource,
		testplan.NewTestCaseSuitesDataSource,
		testplan.NewTestCasesDataSource,
		testplan.NewTestSuitesRecycleBinDataSource,
		location.NewResourceAreasDataSource,
		work.NewIterationCapacitiesDataSource,
		work.NewDeliveryPlansDataSource,
		work.NewTeamBacklogsDataSource,
		permissions.NewGitPermissionsDataSource,
		permissions.NewBuildFolderPermissionsDataSource,
	}
}
