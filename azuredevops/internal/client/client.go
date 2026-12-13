package client

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/accounts"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/cix"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/elastic"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/featureavailability"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/featuremanagement"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensingrule"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/oauthwhitelist"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/operations"
	adoorganizationpolicy "github.com/microsoft/azure-devops-go-api/azuredevops/v7/organizationpolicy"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinepermissions"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinesapproval"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelineschecks"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/profile"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/settings"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testresults"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tfvc"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tokenadmin"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocesstemplate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/httptimeout"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/advancedsecurity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/agentcapabilities"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/agentpackages"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/auditstreams"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/buildrunextras"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/buildstagetimeline"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/cargo"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/commercereads"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/coreextras"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/dashboardextras"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/dashboardgroup"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/entitlementreads"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/environmentvm"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmanagementextras"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmgmtdata"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmgmtreads"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/feedpackages"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/feedpackagestate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/feedpypi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/filecontainers"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/gitextras"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/gittemplates"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/graphavatar"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/graphmembers"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/groupentitlementmembers"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/licensingreads"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/oauthappregistration"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/oauthauthorizations"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/oauthconfiguration"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/oauthconfigurationlist"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/oauthhostauthorization"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organization"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organizationaccount"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organizationpolicy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/orgsettingsreads"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/packagepromotion"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/packageupstreaming"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/permissionsreport"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/poolmaintenance"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/poolmetadata"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/projecthistory"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/projectproperties"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseenvtemplate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseinstancereads"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseorgsettings"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasereads"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseruntimereads"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasesettings"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasetracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseworkitems"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/reportingchart"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/securefiles"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/securityroles"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/tagging"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentlibrary"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentorgextras"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentusage"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/tenantpolicyvalues"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/testextensionfields"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/testflakysettings"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/testlookups"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/testplanrecyclebin"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/testrecyclebin"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/testsettings"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/testsettingslist"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/tokenrevocationrules"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/universalpackages"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/witcoloricon"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/witprocessfield"
	"github.com/parsoFish/terraform-provider-betterado/version"
)

// AggregatedClient aggregates all of the underlying clients into a single data
// type. Each client is ready to use and fully configured with the correct
// AzDO PAT/organization
//
// AggregatedClient uses interfaces derived from the underlying client structs to
// allow for mocking to support unit testing of the funcs that invoke the
// Azure DevOps client.
type AggregatedClient struct {
	OrganizationURL string
	// BasicAuth is the Authorization header value the provider's AuthProvider
	// returned when it was configured: "Basic <base64>" for a personal access
	// token, "Bearer <token>" for an Azure AD credential, which is not renewed
	// here. It is stored here so that data sources
	// that must call VSSPS endpoints (accounts, profile) can build their own
	// HTTP requests without going through the SDK's location-service discovery,
	// which may return 401 when the PAT is scoped to a single org.
	BasicAuth      string
	AccountsClient accounts.Client
	// VSSPSHostClient builds accounts and profile clients for the VSSPS host of
	// the organisation (the global app.vssps host is AccountsClient/ProfileClient).
	VSSPSHostClient               VSSPSHostClientFactory
	CoreClient                    core.Client
	CoreExtrasClient              coreextras.Client
	BuildClient                   build.Client
	BuildStageTimelineClient      buildstagetimeline.Client
	BuildRunExtrasClient          buildrunextras.Client
	DashboardClient               dashboard.Client
	DashboardClientExtra          dashboardextras.Client
	DashboardGroupClient          dashboardgroup.Client
	PipelinesClient               pipelines.Client
	CixClient                     cix.Client
	GitReposClient                git.Client
	GraphClient                   graph.Client
	OAuthAppRegistrationClient    oauthappregistration.Client
	OAuthConfigurationListClient  oauthconfigurationlist.Client
	GraphAvatarClient             graphavatar.Client
	OperationsClient              operations.Client
	OrganizationClient            organization.Client
	OAuthWhitelistClient          oauthwhitelist.Client
	OrganizationPolicyClient      adoorganizationpolicy.Client
	ProjectPropertiesClient       projectproperties.Client
	PipelinesChecksClient         pipelineschecks.Client
	PipelinePermissionsClient     pipelinepermissions.Client
	PipelinesChecksClientExtras   pipelineschecksextras.Client
	PipelinesApprovalClient       pipelinesapproval.Client
	PolicyClient                  policy.Client
	ProfileClient                 profile.Client
	ElasticClient                 elastic.Client
	EntitlementReadsClient        entitlementreads.Client
	ExtensionManagementClient     extensionmanagement.Client
	ExtensionManagementExtras     extensionmanagementextras.Client
	ExtensionMgmtDataClient       extensionmgmtdata.Client
	ExtensionMgmtReadsClient      extensionmgmtreads.Client
	ReleaseClient                 release.Client
	ReleaseEnvTemplateClient      releaseenvtemplate.Client // stage templates on the release (vsrm) host
	ReleaseSettingsClient         releasesettings.Client
	ReleaseInstanceReadsClient    releaseinstancereads.Client // agent artifacts and approval history of a release (vsrm host)
	ReleaseReadsClient            releasereads.Client         // read-only release routes the SDK lacks (vsrm host)
	ReleaseTrackingClient         releasetracking.Client      // release definition tags, source branches, deployment resources and environment tasks on the release (vsrm) host
	ReleaseRuntimeReadsClient     releaseruntimereads.Client
	ReleaseWorkItemsClient        releaseworkitems.Client // work items linked to a release (vsrm host)
	ServiceEndpointClient         serviceendpoint.Client
	TaskAgentClient               taskagent.Client
	TestClient                    test.Client
	TestPlanClient                testplan.Client
	TestFlakySettingsClient       testflakysettings.Client
	TestSettingsClient            testsettings.Client
	TestLookupsClient             testlookups.Client
	TestPlanRecycleBinClient      testplanrecyclebin.Client
	TestSettingsListClient        testsettingslist.Client
	MemberEntitleManagementClient memberentitlementmanagement.Client
	LicensingClient               licensing.Client
	GroupEntitlementMembersClient groupentitlementmembers.Client
	LicensingReadsClient          licensingreads.Client
	CommerceReadsClient           commercereads.Client
	LicensingRuleClient           licensingrule.Client
	NotificationClient            notification.Client
	FeatureAvailabilityClient     featureavailability.Client
	FeatureManagementClient       featuremanagement.Client
	// FeatureManagementHostClient builds a feature management client for another
	// service host of the organisation (vsrm, feeds, vsaex, ...).
	FeatureManagementHostClient FeatureManagementHostClientFactory
	// LocationHostClient builds a location service client for a service host of
	// the organisation (dev, vssps, vsrm, ...); it serves the resource area lists.
	LocationHostClient LocationHostClientFactory
	// AuditActionsClient lists the auditable actions on the auditservice host of the organisation.
	AuditActionsClient            AuditActionsLister
	FeedClient                    feed.Client
	FeedPackageStateClient        feedpackagestate.Client
	FeedPyPiClient                feedpypi.Client
	SecurityClient                security.Client
	SettingsClient                settings.Client
	IdentityClient                identity.Client
	WikiClient                    wiki.Client
	WorkClient                    work.Client
	WorkItemTrackingClient        workitemtracking.Client
	WorkItemTrackingProcessClient workitemtrackingprocess.Client
	WitProcessTemplateClient      workitemtrackingprocesstemplate.Client
	ServiceHooksClient            servicehooks.Client
	ServiceHooksReleaseClient     servicehooks.Client // service hooks on the release (vsrm) host
	SecureFilesClient             securefiles.Client
	ReleaseOrgSettingsClient      releaseorgsettings.Client // org release pipeline settings, on the release (vsrm) host
	SecurityRolesClient           securityroles.Client
	OrganizationAccountClient     organizationaccount.Client // Organizations/Me
	TaskAgentLibraryClient        taskagentlibrary.Client
	FeedPackagesClient            feedpackages.Client
	UniversalPackagesClient       universalpackages.Client
	GitExtrasClient               gitextras.Client
	GitTemplatesClient            gittemplates.Client
	PoolMaintenanceClient         poolmaintenance.Client
	PoolMetadataClient            poolmetadata.Client
	AgentCapabilitiesClient       agentcapabilities.Client
	AgentPackagesClient           agentpackages.Client
	EnvironmentVMClient           environmentvm.Client
	TaskAgentOrgExtrasClient      taskagentorgextras.Client
	TaskAgentUsageClient          taskagentusage.Client
	ProjectHistoryClient          projecthistory.Client
	PermissionsReportClient       permissionsreport.Client
	TaggingClient                 tagging.Client
	PackagePromotionClient        packagepromotion.Client
	WitProcessFieldClient         witprocessfield.Client
	OAuthConfigurationClient      oauthconfiguration.Client
	OrgPolicyValuesClient         organizationpolicy.Client
	TenantPolicyValuesClient      tenantpolicyvalues.Client
	CargoClient                   cargo.Client
	PackageUpstreamingClient      packageupstreaming.Client
	WitColorIconClient            witcoloricon.Client
	GraphMembersClient            graphmembers.Client
	// AdvancedSecurityClient talks to the advsec host of the organisation.
	AdvancedSecurityClient advancedsecurity.Client
	// FileContainersClient reads file containers and their items.
	FileContainersClient filecontainers.Client
	// TokenRevocationRulesClient talks to the vssps host of the organisation.
	TokenRevocationRulesClient tokenrevocationrules.Client
	// TokenAdminClient lists the personal access tokens of a user on the vssps host.
	TokenAdminClient          tokenadmin.Client
	LocationClient            location.Client
	TfvcClient                tfvc.Client
	ReportingChartClient      reportingchart.Client
	TestResultsClient         testresults.Client
	TestRecycleBinClient      testrecyclebin.Client
	TestExtensionFieldsClient testextensionfields.Client
	// AuditStreamsClient talks to the auditservice host of the organisation.
	AuditStreamsClient auditstreams.Client
	// OAuthAuthorizationsClient talks to the vssps host of the organisation.
	OAuthAuthorizationsClient oauthauthorizations.Client
	// OAuthHostAuthorizationClient talks to the vssps host of the organisation.
	OAuthHostAuthorizationClient oauthhostauthorization.Client
	// OrgSettingsReadsClient reads the audit streams, the OAuth application
	// registrations, the Entra app info and the policy information of the
	// organisation.
	OrgSettingsReadsClient orgsettingsreads.Client
}

// setUserAgent set UserAgent for http headers
// newConnection is the only way the provider builds a connection to a service host: it
// carries the credentials, the user agent and the per-request timeout of httptimeout, so
// no client built from it can wait for ever on a connection that stops answering.
func newConnection(authProvider azuredevops.AuthProvider, baseURL string) *azuredevops.Connection {
	connection := &azuredevops.Connection{
		AuthProvider:            authProvider,
		BaseUrl:                 baseURL,
		SuppressFedAuthRedirect: true,
	}
	setUserAgent(connection)
	httptimeout.Apply(connection)
	return connection
}

func setUserAgent(connection *azuredevops.Connection) {
	providerUserAgent := fmt.Sprintf("terraform-provider-betterado/%s", version.ProviderVersion)
	connection.UserAgent = strings.TrimSpace(fmt.Sprintf("%s %s", connection.UserAgent, providerUserAgent))

	// append the CloudShell version to the user agent if it exists
	if azureAgent := os.Getenv("AZURE_HTTP_USER_AGENT"); azureAgent != "" {
		connection.UserAgent = fmt.Sprintf("%s %s", connection.UserAgent, azureAgent)
	}

	log.Printf("[DEBUG] AzureRM Client User Agent: %s\n", connection.UserAgent)
}

// newServiceHooksReleaseClient binds a service hooks client to the host that
// serves the release resource area (vsrm.dev.azure.com on Azure DevOps
// Services). servicehooks.NewClient always uses the organisation host, which
// does not list the rm, azurecontainerregistry and dockerhub publishers.
func newServiceHooksReleaseClient(ctx context.Context, connection *azuredevops.Connection) (servicehooks.Client, error) {
	releaseHost, err := connection.GetClientByResourceAreaId(ctx, release.ResourceAreaId)
	if err != nil {
		return nil, err
	}
	return &servicehooks.ClientImpl{Client: *releaseHost}, nil
}
