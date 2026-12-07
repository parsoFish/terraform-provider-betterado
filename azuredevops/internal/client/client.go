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
	// BasicAuth is the pre-computed "Basic <base64>" Authorization header value
	// for the configured credentials. It is stored here so that data sources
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
	Ctx                           context.Context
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

// GetAzdoClient builds and provides a connection to the Azure DevOps API
func GetAzdoClient(authProvider azuredevops.AuthProvider, organizationURL string) (*AggregatedClient, error) {
	ctx := context.Background()

	if strings.EqualFold(organizationURL, "") {
		return nil, fmt.Errorf("the url of the Azure DevOps is required")
	}

	connection := &azuredevops.Connection{
		AuthProvider:            authProvider,
		BaseUrl:                 strings.ToLower(strings.TrimRight(organizationURL, "/")),
		SuppressFedAuthRedirect: true,
	}

	setUserAgent(connection)

	// Pre-compute the Basic auth header so that data sources making direct
	// HTTP calls to VSSPS endpoints (accounts, profile) can authenticate
	// without going through the SDK's location-service discovery.
	basicAuth := ""
	if authProvider != nil {
		if authHeader, authErr := authProvider.GetAuth(ctx); authErr == nil {
			basicAuth = authHeader
		}
	}

	// The Profile and Accounts APIs are hosted on the global VSSPS endpoint.
	// Their resource area IDs (8ccfef3d-... and 0d55247a-...) are NOT
	// registered on org-scoped URLs (https://dev.azure.com/<org>); the
	// discovery call to GetResourceAreas returns a 404/empty result for them
	// there. A separate connection to https://app.vssps.visualstudio.com is
	// required so that GetClientByResourceAreaId can resolve their locations.
	//
	// We use GetClientByUrl (not GetClientByResourceAreaId / accounts.NewClient)
	// to avoid resource-area discovery HTTP calls during provider Configure —
	// those calls can fail with 401 when the PAT scope is restricted to a
	// single org and poisons the whole provider Configure step. Location-service
	// discovery is deferred to the first real API call (GetAccounts / GetProfile)
	// when proper user-facing errors can be surfaced from the data source Read.
	vsspsConnection := &azuredevops.Connection{
		AuthProvider:            authProvider,
		BaseUrl:                 "https://app.vssps.visualstudio.com",
		SuppressFedAuthRedirect: true,
	}
	setUserAgent(vsspsConnection)

	vssspsSdkClient := vsspsConnection.GetClientByUrl("https://app.vssps.visualstudio.com")
	accountsClient := &accounts.ClientImpl{Client: *vssspsSdkClient}

	coreClient, err := core.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): core.NewClient failed.")
		return nil, err
	}

	buildClient, err := build.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): build.NewClient failed.")
		return nil, err
	}

	operationsClient := operations.NewClient(ctx, connection)

	organizationClient := organization.NewClient(ctx, connection)
	oauthWhitelistClient := oauthwhitelist.NewClient(connection)
	organizationPolicyClient := adoorganizationpolicy.NewClient(connection)

	projectPropertiesClient := projectproperties.NewClient(ctx, connection)

	elasticClient := elastic.NewClient(ctx, connection)

	extensionManagementClient, err := extensionmanagement.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): extensionmanagement.NewClient failed.")
		return nil, err
	}

	extensionManagementExtras, err := extensionmanagementextras.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): extensionmanagementextras.NewClient failed.")
		return nil, err
	}

	extensionMgmtDataClient, err := extensionmgmtdata.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): extensionmgmtdata.NewClient failed.")
		return nil, err
	}

	extensionMgmtReadsClient, err := extensionmgmtreads.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): extensionmgmtreads.NewClient failed.")
		return nil, err
	}

	dashboardClient, err := dashboard.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): dashboardClient.NewClient failed.")
		return nil, err
	}

	dashboardClientExtra, err := dashboardextras.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): dashboardClientExtra.NewClient failed.")
		return nil, err
	}

	dashboardGroupClient, err := dashboardgroup.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): dashboardgroup.NewClient failed.")
		return nil, err
	}

	entitlementReadsClient, err := entitlementreads.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): entitlementreads.NewClient failed.")
		return nil, err
	}

	serviceEndpointClient, err := serviceendpoint.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): serviceendpoint.NewClient failed.")
		return nil, err
	}

	taskagentClient, err := taskagent.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): taskagent.NewClient failed.")
		return nil, err
	}

	testplanClient := testplan.NewClient(ctx, connection)

	testClient, err := test.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): test.NewClient failed.")
		return nil, err
	}

	gitReposClient, err := git.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): git.NewClient failed.")
		return nil, err
	}

	graphClient, err := graph.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): graph.NewClient failed.")
		return nil, err
	}

	graphAvatarClient, err := graphavatar.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): graphavatar.NewClient failed.")
		return nil, err
	}

	memberentitlementmanagementClient, err := memberentitlementmanagement.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): memberentitlementmanagement.NewClient failed.")
		return nil, err
	}

	licensingClient, err := licensing.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): licensing.NewClient failed.")
		return nil, err
	}

	groupEntitlementMembersClient, err := groupentitlementmembers.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): groupentitlementmembers.NewClient failed.")
		return nil, err
	}

	licensingReadsClient, err := licensingreads.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): licensingreads.NewClient failed.")
		return nil, err
	}

	commerceReadsClient, err := commercereads.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): commercereads.NewClient failed.")
		return nil, err
	}

	licensingRuleClient, err := licensingrule.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): licensingrule.NewClient failed.")
		return nil, err
	}

	notificationClient := notification.NewClient(ctx, connection)

	policyClient, err := policy.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): policy.NewClient failed.")
		return nil, err
	}

	// profile.NewClient also uses GetClientByResourceAreaId; bypass it for the
	// same reason as accounts above (deferred location-service discovery).
	profileClient := &profile.ClientImpl{Client: *vssspsSdkClient}

	releaseReadsClient, err := releasereads.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): releasereads.NewClient failed.")
		return nil, err
	}

	releaseClient, err := release.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): release.NewClient failed.")
		return nil, err
	}

	releaseEnvTemplateClient, err := releaseenvtemplate.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): releaseenvtemplate.NewClient failed.")
		return nil, err
	}

	releaseSettingsClient, err := releasesettings.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): releasesettings.NewClient failed.")
		return nil, err
	}

	releaseInstanceReadsClient, err := releaseinstancereads.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): releaseinstancereads.NewClient failed.")
		return nil, err
	}

	releaseTrackingClient, err := releasetracking.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): releasetracking.NewClient failed.")
		return nil, err
	}

	releaseRuntimeReadsClient, err := releaseruntimereads.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): releaseruntimereads.NewClient failed.")
		return nil, err
	}

	securityClient := security.NewClient(ctx, connection)
	settingsClient := settings.NewClient(ctx, connection)
	identityClient, err := identity.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): identity.NewClient failed.")
		return nil, err
	}

	wikiClient, err := wiki.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): wiki.NewClient failed.")
		return nil, err
	}

	featureavailabilityClient := featureavailability.NewClient(ctx, connection)
	featuremanagementClient := featuremanagement.NewClient(ctx, connection)

	feedClient, err := feed.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): feed.NewClient failed.")
		return nil, err
	}

	workClient, err := work.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): work.NewClient failed.")
		return nil, err
	}

	workitemtrackingClient, err := workitemtracking.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): workitemtracking.NewClient failed.")
		return nil, err
	}

	workitemtrackingprocessClient, err := workitemtrackingprocess.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): workitemtrackingprocess.NewClient failed.")
		return nil, err
	}

	witProcessTemplateClient, err := workitemtrackingprocesstemplate.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): workitemtrackingprocesstemplate.NewClient failed.")
		return nil, err
	}

	pipelines := pipelines.NewClient(ctx, connection)

	pipelinesChecksClient, err := pipelineschecks.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): pipelineschecks.NewClient failed.")
		return nil, err
	}

	pipelinepermissionsClient, err := pipelinepermissions.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): pipelineschecks.NewClient failed.")
		return nil, err
	}

	pipelinesChecksClientExtras, err := pipelineschecksextras.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): pipelineschecksextras.NewClient failed.")
		return nil, err
	}

	pipelinesApprovalClient, err := pipelinesapproval.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): pipelinesapproval.NewClient failed.")
		return nil, err
	}

	serviceHooksClient := servicehooks.NewClient(ctx, connection)

	oauthConfigurationListClient := oauthconfigurationlist.NewClient(ctx, connection)
	serviceHooksReleaseClient, err := newServiceHooksReleaseClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): newServiceHooksReleaseClient failed.")
		return nil, err
	}
	releaseOrgSettingsClient, err := releaseorgsettings.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): releaseorgsettings.NewClient failed.")
		return nil, err
	}
	feedPackageStateClient := feedpackagestate.NewClient(connection)

	secureFilesClient := securefiles.NewClient(ctx, connection)
	securityRolesClient := securityroles.NewClient(ctx, connection)
	organizationAccountClient := organizationaccount.NewClient(ctx, connection)
	taskAgentLibraryClient := taskagentlibrary.NewClient(ctx, connection)
	cargoClient := cargo.NewClient(connection)
	packageUpstreamingClient := packageupstreaming.NewClient(connection, cargoClient)

	feedPackagesClient := feedpackages.NewClient(connection)

	universalPackagesClient := universalpackages.NewClient(connection)

	gitExtrasClient := gitextras.NewClient(ctx, connection)

	gitTemplatesClient := gittemplates.NewClient(ctx, connection)
	poolMaintenanceClient := poolmaintenance.NewClient(ctx, connection)
	testFlakySettingsClient := testflakysettings.NewClient(ctx, connection)
	testSettingsClient := testsettings.NewClient(ctx, connection)

	testLookupsClient := testlookups.NewClient(ctx, connection)
	testPlanRecycleBinClient := testplanrecyclebin.NewClient(ctx, connection)

	testSettingsListClient := testsettingslist.NewClient(ctx, connection)

	poolMetadataClient := poolmetadata.NewClient(ctx, connection)
	taskAgentOrgExtrasClient := taskagentorgextras.NewClient(ctx, connection)
	taskAgentUsageClient := taskagentusage.NewClient(ctx, connection)
	oauthConfigurationClient := oauthconfiguration.NewClient(ctx, connection)
	tenantPolicyValuesClient := tenantpolicyvalues.NewClient(connection)
	agentCapabilitiesClient := agentcapabilities.NewClient(ctx, connection)
	agentPackagesClient := agentpackages.NewClient(ctx, connection)
	environmentVMClient := environmentvm.NewClient(ctx, connection)
	oauthAppRegistrationClient := oauthappregistration.NewClient(connection)
	orgPolicyValuesClient := organizationpolicy.NewClient(connection)
	coreExtrasClient := coreextras.NewClient(ctx, connection)

	projectHistoryClient := projecthistory.NewClient(ctx, connection)
	releaseWorkItemsClient := releaseworkitems.NewClient(connection)
	permissionsReportClient := permissionsreport.NewClient(ctx, connection)
	taggingClient := tagging.NewClient(ctx, connection)
	packagePromotionClient := packagepromotion.NewClient(connection)

	witProcessFieldClient := witprocessfield.NewClient(ctx, connection)
	witColorIconClient := witcoloricon.NewClient(ctx, connection)
	locationClient := location.NewClient(ctx, connection)
	reportingChartClient := reportingchart.NewClient(ctx, connection)
	// tfvc.NewClient would look the resource area up while the provider is
	// configured; TFVC is a legacy source control type most organisations do not
	// use, so the lookup is left to the first call.
	tfvcClient := &tfvc.ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl)}

	graphMembersClient, err := graphmembers.NewAreaClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): graphmembers.NewAreaClient failed.")
		return nil, err
	}
	buildStageTimelineClient := buildstagetimeline.NewClient(ctx, connection)
	buildRunExtrasClient := buildrunextras.NewClient(ctx, connection)
	advancedSecurityClient := newAdvancedSecurityClient(authProvider, organizationURL)
	tokenRevocationRulesClient := newTokenRevocationRulesClient(authProvider, organizationURL)
	tokenAdminClient := newTokenAdminClient(authProvider, organizationURL)
	auditStreamsClient := newAuditStreamsClient(authProvider, organizationURL)
	oauthHostAuthorizationClient := newOAuthHostAuthorizationClient(authProvider, organizationURL, connection)
	fileContainersClient := filecontainers.NewClient(ctx, connection)
	oauthAuthorizationsClient := newOAuthAuthorizationsClient(authProvider, organizationURL)

	testResultsClient, err := testresults.NewClient(ctx, connection)
	if err != nil {
		log.Printf("getAzdoClient(): testresults.NewClient failed.")
		return nil, err
	}
	testRecycleBinClient := testrecyclebin.NewClient(ctx, connection)
	testExtensionFieldsClient := testextensionfields.NewClient(ctx, connection)
	orgSettingsReadsClient := newOrgSettingsReadsClient(authProvider, organizationURL)

	aggregatedClient := &AggregatedClient{
		OrganizationURL:               organizationURL,
		BasicAuth:                     basicAuth,
		AccountsClient:                accountsClient,
		VSSPSHostClient:               newVSSPSHostClientFactory(authProvider),
		CoreClient:                    coreClient,
		BuildClient:                   buildClient,
		BuildStageTimelineClient:      buildStageTimelineClient,
		BuildRunExtrasClient:          buildRunExtrasClient,
		DashboardClient:               dashboardClient,
		DashboardClientExtra:          dashboardClientExtra,
		DashboardGroupClient:          dashboardGroupClient,
		ElasticClient:                 elasticClient,
		EntitlementReadsClient:        entitlementReadsClient,
		ExtensionManagementClient:     extensionManagementClient,
		ExtensionManagementExtras:     extensionManagementExtras,
		ExtensionMgmtDataClient:       extensionMgmtDataClient,
		ExtensionMgmtReadsClient:      extensionMgmtReadsClient,
		GitReposClient:                gitReposClient,
		GraphClient:                   graphClient,
		OAuthAppRegistrationClient:    oauthAppRegistrationClient,
		OAuthConfigurationListClient:  oauthConfigurationListClient,
		GraphAvatarClient:             graphAvatarClient,
		OperationsClient:              operationsClient,
		OrganizationClient:            organizationClient,
		OAuthWhitelistClient:          oauthWhitelistClient,
		OrganizationPolicyClient:      organizationPolicyClient,
		OrganizationAccountClient:     organizationAccountClient,
		ProjectPropertiesClient:       projectPropertiesClient,
		PipelinesClient:               pipelines,
		CixClient:                     cix.NewClient(ctx, connection),
		PipelinesChecksClient:         pipelinesChecksClient,
		PipelinePermissionsClient:     pipelinepermissionsClient,
		PipelinesChecksClientExtras:   pipelinesChecksClientExtras,
		PipelinesApprovalClient:       pipelinesApprovalClient,
		PolicyClient:                  policyClient,
		ProfileClient:                 profileClient,
		ReleaseClient:                 releaseClient,
		ReleaseEnvTemplateClient:      releaseEnvTemplateClient,
		ReleaseSettingsClient:         releaseSettingsClient,
		ReleaseInstanceReadsClient:    releaseInstanceReadsClient,
		ReleaseReadsClient:            releaseReadsClient,
		ReleaseTrackingClient:         releaseTrackingClient,
		ReleaseRuntimeReadsClient:     releaseRuntimeReadsClient,
		ReleaseWorkItemsClient:        releaseWorkItemsClient,
		ServiceEndpointClient:         serviceEndpointClient,
		TaskAgentClient:               taskagentClient,
		TestClient:                    testClient,
		TestPlanClient:                testplanClient,
		TestFlakySettingsClient:       testFlakySettingsClient,
		TestSettingsClient:            testSettingsClient,
		TestLookupsClient:             testLookupsClient,
		TestPlanRecycleBinClient:      testPlanRecycleBinClient,
		TestSettingsListClient:        testSettingsListClient,
		MemberEntitleManagementClient: memberentitlementmanagementClient,
		LicensingClient:               licensingClient,
		GroupEntitlementMembersClient: groupEntitlementMembersClient,
		LicensingReadsClient:          licensingReadsClient,
		CommerceReadsClient:           commerceReadsClient,
		LicensingRuleClient:           licensingRuleClient,
		NotificationClient:            notificationClient,
		FeatureAvailabilityClient:     featureavailabilityClient,
		LocationClient:                locationClient,
		FeatureManagementClient:       featuremanagementClient,
		FeatureManagementHostClient:   newFeatureManagementHostClientFactory(authProvider, organizationURL),
		LocationHostClient:            newLocationHostClientFactory(authProvider, organizationURL),
		AuditActionsClient:            newAuditActionsClient(authProvider, organizationURL),
		FeedClient:                    feedClient,
		FeedPyPiClient:                feedpypi.NewClient(connection),
		SecurityClient:                securityClient,
		SettingsClient:                settingsClient,
		IdentityClient:                identityClient,
		WikiClient:                    wikiClient,
		WorkClient:                    workClient,
		WorkItemTrackingClient:        workitemtrackingClient,
		WorkItemTrackingProcessClient: workitemtrackingprocessClient,
		WitProcessTemplateClient:      witProcessTemplateClient,
		ServiceHooksClient:            serviceHooksClient,
		ServiceHooksReleaseClient:     serviceHooksReleaseClient,
		FeedPackageStateClient:        feedPackageStateClient,
		SecureFilesClient:             secureFilesClient,
		ReleaseOrgSettingsClient:      releaseOrgSettingsClient,
		SecurityRolesClient:           securityRolesClient,
		TaskAgentLibraryClient:        taskAgentLibraryClient,
		FeedPackagesClient:            feedPackagesClient,
		UniversalPackagesClient:       universalPackagesClient,
		GitExtrasClient:               gitExtrasClient,
		GitTemplatesClient:            gitTemplatesClient,
		PoolMaintenanceClient:         poolMaintenanceClient,
		PoolMetadataClient:            poolMetadataClient,
		TaskAgentOrgExtrasClient:      taskAgentOrgExtrasClient,
		TaskAgentUsageClient:          taskAgentUsageClient,
		OAuthConfigurationClient:      oauthConfigurationClient,
		TenantPolicyValuesClient:      tenantPolicyValuesClient,
		AgentCapabilitiesClient:       agentCapabilitiesClient,
		AgentPackagesClient:           agentPackagesClient,
		EnvironmentVMClient:           environmentVMClient,
		OrgPolicyValuesClient:         orgPolicyValuesClient,
		CoreExtrasClient:              coreExtrasClient,
		ProjectHistoryClient:          projectHistoryClient,
		PermissionsReportClient:       permissionsReportClient,
		TaggingClient:                 taggingClient,
		PackagePromotionClient:        packagePromotionClient,
		WitProcessFieldClient:         witProcessFieldClient,
		CargoClient:                   cargoClient,
		PackageUpstreamingClient:      packageUpstreamingClient,
		WitColorIconClient:            witColorIconClient,
		GraphMembersClient:            graphMembersClient,
		AdvancedSecurityClient:        advancedSecurityClient,
		FileContainersClient:          fileContainersClient,
		TokenRevocationRulesClient:    tokenRevocationRulesClient,
		TokenAdminClient:              tokenAdminClient,
		AuditStreamsClient:            auditStreamsClient,
		OAuthHostAuthorizationClient:  oauthHostAuthorizationClient,
		TfvcClient:                    tfvcClient,
		ReportingChartClient:          reportingChartClient,
		TestResultsClient:             testResultsClient,
		TestRecycleBinClient:          testRecycleBinClient,
		TestExtensionFieldsClient:     testExtensionFieldsClient,
		OAuthAuthorizationsClient:     oauthAuthorizationsClient,
		OrgSettingsReadsClient:        orgSettingsReadsClient,
		Ctx:                           ctx,
	}

	log.Printf("getAzdoClient(): Created core, build, operations, and serviceendpoint clients successfully!")
	return aggregatedClient, nil
}

// setUserAgent set UserAgent for http headers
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
