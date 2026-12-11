---
name: acceptance-test
description: Write a live acceptance test (TestAcc*) for a betterado resource or data source and run it safely against the real organisation through make testacc. Use whenever a change adds or alters what a type does against Azure DevOps, or when asked to run, scope or interpret the live suite.
---

# acceptance-test

A unit test with a mock cannot see what only the service does (a field it renames, a key it adds, a
list it joins). The acceptance test is the proof; rules 7, 9, 10 and 11 of `AGENTS.md` govern it.

## Shape of a test

Files live in `azuredevops/internal/acceptancetests/`: `resource_<name>_test.go` or `data_<name>_test.go`,
package `acceptancetests`, first line `//go:build (all || resource_<name>) && !exclude_resource_<name>`
(a helper shared by several tagged files goes in a file carrying the union of their tags, as in
`group_helpers_test.go`, or `make lint` reports it `unused`). The model to copy is
`resource_build_folder_test.go`; for a fixture project and a prior value to restore, `resource_board_card_settings_test.go`.

```go
func TestAccThing_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkThingDestroyed,
		Steps: []resource.TestStep{ /* apply + read back, import, update */ },
	})
}
```

1. Non-default values for every field, so a read-back proves the value travelled and is not a default.
   Names come from `testutils.GenerateResourceName()`; nothing is hardcoded.
2. Apply, then read back through the API (a direct client: `testutils.GetDirectClient()`), not only the
   state: `resource.TestCheckResourceAttr` for the attributes, an API GET for what the service holds.
   The framework re-plans after every apply and fails on a non-empty plan: that is the perpetual-diff check;
   `ExpectNonEmptyPlan` stays false.
3. An update step that changes values, then import with `ImportState: true`, `ImportStateVerify: true`
   (`ImportStateVerifyIgnore` only for what the service rewrites, with a comment saying which and why;
   `testutils.ComputeProjectQualifiedResourceImportID` for `<project_id>/<id>` import IDs).
4. `CheckDestroy` asserts the object is gone, looked up through the API inside `testutils.EventuallyGone`.
5. A test that cannot run skips with `t.Skipf` naming what it needs; the item is then "not live-verified".
   A skip is never a pass.

## The project rules (rule 9)

- Project-level fixtures go in `betterado-standing-demo`: `SharedFixtureProjectID(t)` or
  `ResolveFixtureProjectID(t)` give its ID, and both fail loudly rather than substitute another project.
  `SharedReleaseFixture(t)` builds a release definition with its prerequisites in it and tears down what it made.
- A test that needs its own project declares `resource "betterado_project"` with Git and Agile (both may be left
  unset) and a name from `testutils.GenerateResourceName()`. `make testacc` sets `AZDO_TEST_PROJECT_POOL=1`, so the
  provider leases `betterado-acc-pool-NN` instead of creating one and gives it back by rename
  (`testutils/project_pool.go` describes it). With the pool on, nothing creates, restores or deletes a project:
  with no standing project free a lease waits, then fails, and the maintainer enlarges the range by hand. A leased
  project is not pristine: assert only on what the test made. A project the pool did not lease (an imported
  `betterado-standing-demo`) is never renamed or deleted by the provider the tests serve: its Update and Delete are
  refused with an error and no call.
- A test whose project the pool cannot lease (version_control Tfvc, a work item template other than Agile, a name
  that is not a generated one) calls `testutils.SkipIfProjectPoolCannotServe(t, "<what it needs>")` first, and its
  parity row says "not live-verified" with the reason.
- The `TestAccProject_*` tests and `TestAccWorkitemtrackingprocessProcess_Projects` prove real project creation.
  They skip under the pool (`testutils.SkipIfProjectPoolEnabled`), and `make testacc` always runs with the pool
  on, whatever the env file says. They run only by hand, with the credentials of an organisation that is not the
  live one exported and no `AZDO_TEST_PROJECT_POOL` (`TF_ACC=1 go test -tags all -run '^TestAccProject_'
  ./azuredevops/internal/acceptancetests/`), because the real provider then creates and deletes projects. Never
  run them against the live organisation.
- Never write to, fetch or name any other project of the organisation; the pool lists project names only to find
  its own and filters them in memory.

## Opt-in and restorable (rule 10)

- A test that adds a user, group, service principal or licence, or touches billing, skips unless its variable is
  set: `AZDO_TEST_AAD_USER_EMAIL`, `AZDO_TEST_AAD_GROUP_ID`, `AZDO_TEST_AAD_SERVICE_PRINCIPAL_OBJECT_ID`,
  `AZDO_TEST_TESTPLAN_LICENCE`, `AZDO_TEST_ADVSEC_BILLING_OK`. Copy `userEntitlementOptIn` in
  `resource_user_entitlement_test.go`.
- An organisation-wide setting is changed only if the test records the prior value and puts it back; the
  destroy check reads the prior value back through the API (see `board_chart_helpers_test.go`).
- Further variables gate or steer a live test, each named in the test that reads it. A gated test skips, naming
  the variable, while it is unset.

| Variable | What it enables | Cost or change |
|---|---|---|
| `AZDO_TEST_ORG_WRITE_<WHAT>` (`COLLECTION`, `ORG_LOGO`, `PROFILE`, `PROFILE_AVATAR`) | The organisation-settings and profile write tests. | Writes to the organisation or the token owner's profile; each test records the prior value and puts it back. |
| `AZDO_TEST_AZURECR_TENANT_ID`, `AZDO_TEST_AZURECR_SERVICE_PRINCIPAL_ID`, `AZDO_TEST_AZURECR_SERVICE_PRINCIPAL_KEY` | `TestAccServiceEndpointAzureCR_manualServicePrincipal`: a service principal connection the service checks against Entra. | Needs a real service principal; creates and removes one connection. |
| `AZDO_TEST_AZURECR_SERVICE_PRINCIPAL_KEY_2`, `AZDO_TEST_AZURECR_SERVICE_PRINCIPAL_CERTIFICATE` | Optional steps of that test: rotating the key and switching to a certificate. | As above. |
| `AZDO_TEST_WORKLOAD_IDENTITY_OBJECT_ID`, `AZDO_TEST_WORKLOAD_IDENTITY_CLIENT_ID`, `AZDO_TEST_WORKLOAD_IDENTITY_TENANT_ID` | `TestAccServiceEndpointAzureDevOpsWorkloadIdentity_importAndDataSource`. | Needs a workload identity in a Microsoft Entra tenant; creates and removes one connection. |
| `AZDO_TEST_GITHUB_REPO`, `AZDO_GITHUB_SERVICE_CONNECTION_PAT` | `TestAccPipeline_gitHub`: a YAML pipeline on a GitHub repository. | Needs a repository and a token; creates and removes a GitHub connection and a pipeline. |
| `AZDO_TEST_GITHUB_YAML_PATH` | Optional: the YAML file in that repository (default `azure-pipelines.yml`). | None. |
| `AZDO_TEST_GROUP_ENTITLEMENT_ID` | Optional: the group entitlement `TestAccGroupEntitlementMembersDataSource_basic` reads. Without it the test uses the first one the organisation has and skips when there is none. | None; the test creates no group entitlement because that adds a licence rule. |
| `AZDO_TEST_FEATURE_FLAG_NAME` | Optional: the feature flag the feature availability tests use (default `Packaging.Feed.NewArtifactsWeb`). | The tests write only the state the flag already evaluates to and put it back to undefined. |
| `AZDO_TEST_SERVICEBUS_CONNECTION_STRING`, `AZDO_TEST_SERVICEBUS_NOTIFICATION_HUB` | Optional: a real Service Bus namespace and notification hub for the service hook consumer action tests, which otherwise use a placeholder connection string. | The subscription can deliver to that namespace. |
| `AZDO_TEST_AGENT_CLOUD_TYPE` | Optional: the agent cloud type `TestAccAgentCloud_basic` creates (default `betterado-acceptance-cloud`). | None. |

More variables read by the tests, by area. Each test skips naming its variable while the variable is unset; "needs" is what the operator supplies, and the tests create and remove what they make unless the row says otherwise.

| Variable | What it enables | Needs, or what it changes |
|---|---|---|
| `AZDO_TEST_AAD_USER_EMAIL` (see above), `AZDO_TEST_AAD_USER_PRINCIPAL_NAME`, `AZDO_TEST_AAD_USER_ORIGIN_ID` with `AZDO_TEST_AAD_USER_ORIGIN`, `AZDO_TEST_AAD_USER_MAPPING_ORIGIN_ID` | The `betterado_user` tests: create by principal name, create by origin and origin id, update the mapping (the last needs the e-mail and the mapping origin id, two identities). | Each names a real person who is not yet a user of the organisation; the test adds the user and destroy removes it. |
| `AZDO_TEST_AAD_GROUP_NAME` | `TestAccGroupDataSource_externalGroup`: finds an Entra group by name. | An organisation connected to Entra with that group already materialised in it. Read only. |
| `AZDO_TEST_AAD_MEMBER_DESCRIPTOR` | The graph members data source test for an Entra member. | The descriptor of such a member. Read only. |
| `AZDO_TEST_MSDN_USER_EMAIL` | The `betterado_user_entitlement` test with the `msdn` licensing source. | An identity holding a Visual Studio subscription; adds a user and a licence, destroy removes them. |
| `AZDO_TEST_ENTRA_TENANT` | The `betterado_branch_policy_proof_of_presence` tests. | An organisation connected to an Entra tenant; the service refuses the policy otherwise. Any non-empty value. |
| `AZDO_TEST_IDENTITY_DOMAIN_ID` | `TestAccIdentityUsersDataSource_basic`: lists the user ids of an Entra tenant. | The tenant id; an Entra-backed organisation and a caller allowed to read identities across the domain (the standing organisation answers 403). |
| `AZDO_TEST_IDENTITY_ID` | The `betterado_identity` tests: custom display name and properties. | An identity the operator lets the test change (a user or service identity, not a project group); the test updates it and removes what it set. |
| `AZDO_TEST_IDENTITY_CLAIMS_SOURCE_DESCRIPTOR`, `AZDO_TEST_IDENTITY_CLAIMS_ACCOUNT` (optional) | `TestAccIdentityClaimsResource_basic`: binds a claims identity. | The source identity descriptor. The API has no delete, so destroy only drops state and the binding stays. |
| `AZDO_TEST_IDENTITY_SERVICE_CREATE` | `TestAccIdentityServiceResource_basic`: creates a framework identity. | Host-level permission to create framework identities. Any non-empty value. A framework identity cannot be deleted, so it stays. |
| `AZDO_TEST_FEATURE_FLAG_WRITE` | The `betterado_feature_flag` write tests and the feature availability tests that set a flag. | The Edit Feature Flags permission. Any non-empty value; the flag is put back. |
| `AZDO_TEST_FEATURE_FLAG_APPLICATION_LEVEL` | `TestAccFeatureAvailabilityFlag_applicationLevel`. | Writes the flag at application level, beyond the organisation. Any non-empty value. |
| `AZDO_TEST_FEATURE_FLAG_USER_EMAIL`, `AZDO_TEST_FEATURE_FLAGS_USER_EMAIL` | The user-scoped flag test and the user part of the flag list data source test. | A real user of the organisation; the first sets a flag for that user and puts the user's explicit state back. |
| `AZDO_TEST_FEATURE_FLAGS_LIST` | The feature flag list data source test. | The View All Feature Flags permission. Any non-empty value. Read only. |
| `AZDO_TEST_LOCATION_SERVICE_DEFINITION_WRITE` | The `betterado_location_service_definition` tests. | The ModifyLocationDataInHosted permission; writes service definitions. Any non-empty value. |
| `AZDO_TEST_TASK_HUB_LICENSE_WRITE` | The `betterado_task_hub_license` test. | Writes the purchased parallel jobs of the release hub, which changes what the organisation is billed. Any non-empty value. |
| `AZDO_TEST_TESTPLANS_WRITE` | The test data source tests that need a test plan. | A Basic + Test Plans licence; creates a test plan. Any non-empty value. |
| `AZDO_TEST_RELEASE_ORG_PIPELINE_SETTINGS` | The organisation release pipeline settings resource test. | An organisation whose release settings route answers. Any non-empty value. |
| `AZDO_TEST_PIPELINE_SETTINGS_UNPINNED_ORG`, `AZDO_TEST_PIPELINE_SETTINGS_COMBINED_CLASSIC`, `AZDO_TEST_PIPELINE_SETTINGS_AUDIT_SETTABLE_VAR` | The gated `betterado_project_pipeline_settings` tests: an organisation that does not pin `disable_classic_build_pipeline_creation` and `enforce_even_stricter_job_auth_scope_in_run_related_apis`; one where the combined `disable_classic_pipeline_creation` flag is writable; one whose general settings API serves `auditEnforceSettableVar`. | They run on a throwaway project; the resource restores the project's settings on destroy. Any non-empty value. |
| `AZDO_TEST_PIPELINE_SETTINGS_FORK_BUILDS`, `AZDO_TEST_PIPELINE_SETTINGS_FORK_PROTECTION` | The same tests for pull-request builds from forks, and for the fork protections (that one uses the project named by `AZDO_TEST_EXISTING_PROJECT`). | A project where those settings can be changed (the live organisation's private projects ignore the fork protections). Any non-empty value. |
| `AZDO_TEST_EXISTING_PROJECT` | Overrides the fixture project the project features and fork protection tests use. | The name of an existing project; the tests change its settings and restore them. |
| `AZDO_TEST_CLASSIC_PIPELINES` | The tests that create a classic build definition template or a deployment group. | An organisation that allows classic pipelines. Any non-empty value. |
| `AZDO_TEST_DEPLOYMENT_POOL_ID` | The security role assignment test on a deployment pool. | The id of an existing deployment pool. |
| `AZDO_TEST_DEPLOYMENT_GROUP_ID` with `AZDO_TEST_DEPLOYMENT_TARGET_ID` | The `betterado_deployment_target` resource test. | A registered, disposable deployment target and its group; the test changes it. |
| `AZDO_TEST_DEPLOYMENT_READ_GROUP_ID` with `AZDO_TEST_DEPLOYMENT_READ_TARGET_ID` | The deployment target data source test. | A registered deployment target, distinct from the resource test's. Read only. |
| `AZDO_TEST_DEPLOYMENT_TARGET_GROUP_ID` | The deployment targets list data source test. | The id of a deployment group that has targets. Read only. |
| `AZDO_TEST_RELEASE_DEPLOYMENT_RESOURCE_ID` | `TestAccDataReleaseDeploymentResource_Basic`. | The numeric id of a deployment resource of the fixture project (a deployment group target registered with a release pipeline). Read only. |
| `AZDO_TEST_ELASTIC_POOL_ID` | The elastic nodes data source test. | An elastic pool backed by an Azure virtual machine scale set. Read only. |
| `AZDO_TEST_AGENT_CLOUD_ID` | The `agent_cloud_id` test of `betterado_agent_pool`. | The id of a registered agent cloud. |
| `AZDO_TEST_ENVELOPE_AGENTCLOUD_OWNER` | The `owner = "agentcloud"` endpoint test. | The run must authenticate as a service principal with agent cloud rights (a personal access token is refused). Any non-empty value. |
| `AZDO_TEST_SERVICE_MANAGEMENT_REFERENCE`, `AZDO_TEST_SERVICE_MANAGEMENT_REFERENCE_UPDATE` | The `service_management_reference` endpoint tests. | An organisation that persists Service Tree ids, and two ids to switch between. |
| `AZDO_TEST_ENTERPRISE_POLICY` | `TestAccBranchPolicyStatusCheck_enterpriseManaged`: `is_enterprise_managed` set to its non-default value. | The Manage Enterprise Policies permission. Any non-empty value. |
| `AZDO_TEST_CONNECTED_SERVICE_PROJECT` | `TestAccConnectedService_basic`. | The name of a disposable project: Azure DevOps has no delete for a connected service, so what the test creates stays until the project is deleted. |
| `AZDO_TEST_SERVICEENDPOINT_SHARE_PROJECT` | The service endpoint sharing test. | The name of a second, existing project to share into. |
| `AZDO_TEST_VARIABLE_GROUP_SHARING` | The variable group sharing tests (also needs `AZDO_TEST_OWN_PROJECT`). | An organisation that allows sharing a variable group across projects. Any non-empty value. |
| `AZDO_TEST_SECURE_FILE_ID` | `TestAccPipelineAuthorization_allPipeline_securefile`. | The id of an existing secure file of the fixture project. |
| `AZDO_TEST_AKS_SUBSCRIPTION_ID`, `AZDO_TEST_AKS_SUBSCRIPTION_NAME`, `AZDO_TEST_AKS_TENANT_ID`, `AZDO_TEST_AKS_RESOURCE_GROUP`, `AZDO_TEST_AKS_CLUSTER_NAME`, `AZDO_TEST_AKS_API_URL`, `AZDO_TEST_AKS_SPN_ID`, `AZDO_TEST_AKS_SPN_KEY` | The `betterado_serviceendpoint_kubernetes` tests with Azure subscription authorisation. | A reachable AKS cluster and a service principal for it; creates and removes connections. |
| `AZDO_TEST_AKS_ACCESS_TOKEN` | The same endpoint with an access token. | An Entra access token for the cluster. |
| `AZDO_TEST_AZURECR_ACCESS_TOKEN` | The manual access-token tests of `betterado_serviceendpoint_azurecr`. | Also the `TEST_ARM_*` variables those tests list (subscription, tenant, resource group, registry name). |
| `AZDO_TEST_AZURERM_TENANT_ID`, `AZDO_TEST_AZURERM_SUBSCRIPTION_NAME`, `AZDO_TEST_AZURERM_PUBLISH_PROFILE`, `AZDO_TEST_AZURERM_WEBAPP_RESOURCE_ID` | The `PublishProfile` scheme test of `betterado_serviceendpoint_azurerm`. | A tenant, a subscription name, a web app and its publish profile (the service validates the profile against the web app); creates and removes one connection. |
| `AZDO_TEST_AZURERM_SUBSCRIPTION_ID`, `AZDO_TEST_AZURERM_ACCESS_TOKEN` (with the tenant and subscription name above) | `TestAccServiceEndpointAzureRm_Automatic`: a connection the service provisions itself (a service principal and its role assignment) from an on-behalf-of access token. | An Entra tenant and a token minted for it; creates and removes one connection and the service principal. |
| `AZDO_TEST_BITBUCKET_EMAIL`, `AZDO_TEST_BITBUCKET_API_TOKEN` | `TestAccServiceEndpointBitBucket_tokenOwnerMetadata`. | A real Atlassian e-mail and API token; creates and removes one connection. |
| `AZDO_TEST_BITBUCKET_OAUTH_CONFIGURATION_ID` | `TestAccServiceEndpointBitBucket_oauth`. | The id of an existing Bitbucket OAuth configuration of the organisation. |
| `AZDO_TEST_GITHUB_APP_INSTALLATION_NAME`, `AZDO_TEST_GITHUB_APP_CONFIGURATION_ID` | The GitHub App authentication test of `betterado_serviceendpoint_github`. | The Azure Pipelines GitHub App installed on a GitHub account. |
| `AZDO_TEST_GITHUB_PAT` (with `AZDO_TEST_GITHUB_REPO`) | The build definition tests that read or write a pull request trigger or a GitHub repository. | A real GitHub token and an `owner/repo` it can read; the service accepts the trigger only for repositories outside Azure Repos. |
| `AZDO_TEST_GITHUB_CONNECTION_ID`, `AZDO_TEST_BITBUCKET_CONNECTION_ID`, `AZDO_TEST_BITBUCKET_REPO` (with `AZDO_TEST_GITHUB_REPO`) | The GitHub and Bitbucket service hook subscription tests and the simulate code push, comment and pull request actions. | A real repository and its service connection; the service rejects a subscription whose connection does not exist. |
| `AZDO_TEST_JENKINS_CONNECTION_ID`, `AZDO_TEST_JENKINS_JOB`, `AZDO_TEST_JENKINS_JOB_RESULT` | `TestAccServicehookSubscription_jenkinsBuildCompleted`. | A Jenkins service connection, a job name and the job result to match. |
| `AZDO_TEST_ACR_REGISTRY`, `AZDO_TEST_ACR_LOCATION`, `AZDO_TEST_ACR_REPOSITORY`, `AZDO_TEST_ACR_CONNECTION_ID` | The Azure Container Registry push service hook tests (subscription and simulate action). | A real registry, its location, a repository and its service connection. |
| `AZDO_TEST_DOCKERHUB_REPO`, `AZDO_TEST_DOCKERHUB_CONNECTION_ID` | The Docker Hub push service hook tests (subscription and simulate action). | A real Docker Hub repository and its service connection. |
| `AZDO_TEST_TRELLO_USER_TOKEN`, `AZDO_TEST_TRELLO_BOARD_ID`, `AZDO_TEST_TRELLO_LIST_ID` | The Trello create card service hook test. | A Trello user token, board and list; the subscription can create cards there. |
| `AZDO_TEST_BUILD_WEBHOOK_SERVICE_ENDPOINT_ID`, `AZDO_TEST_BUILD_WEBHOOK_REPOSITORY`, `AZDO_TEST_BUILD_WEBHOOK_PROVIDER` | `TestAccDataBuildSourceWebhooks_external`: lists the webhooks of a repository on an external provider. | A service connection to that provider, the repository and the provider name. Read only. |
| `AZDO_TEST_BUILD_CI_TRIGGER` | `TestAccBuildChangesDataSource_range`. | An organisation that queues a CI run for a push made through the REST API; the test pushes a second commit. Any non-empty value. |
| `AZDO_TEST_BUILD_ID` | `TestAccTestResultDataSource_build`. | The id of a completed build of the fixture project (the service accepts a build reference only for a build it knows). |
| `AZDO_TEST_PIPELINE_ANALYSIS_BUILD_ID` | The build pipeline analysis data source test. | The id of a run that has pipeline failure analysis. Read only. |
| `AZDO_TEST_SUBRESULT_PROJECT`, `AZDO_TEST_SUBRESULT_RUN_ID`, `AZDO_TEST_SUBRESULT_RESULT_ID`, `AZDO_TEST_SUBRESULT_SUB_RESULT_ID` | The test sub result attachments data source test. | A sub result that has an attachment. Read only. |
| `AZDO_TEST_DASHBOARD_GLOBAL_PARAMETERS_ID` | `TestAccDashboard_globalParametersConfig`. | The id of a dashboard of the fixture project configured in the portal with global parameters. Read only. |
| `AZDO_TEST_DECLINE_PULL_REQUEST` | `TestAccGitPullRequestReviewer_declined`. | `<project_id>/<repository_id>/<pull_request_id>/<reviewer_id>` of an open pull request that someone else created, with the identity running the test as reviewer (not yet one); the test declines it, undoes that and removes the reviewer. |
| `AZDO_TEST_TFVC_PROJECT_CREATE` | `TestAccResourceTfvcFile_basic`. | The project pool off, an organisation that is not the live one and can still create a TFVC project; it creates a project and checks in permanent changesets. |
| `AZDO_TEST_TFVC_PROJECT`, `AZDO_TEST_TFVC_SOURCE_BRANCH` | The `betterado_tfvc_branch` test. | An existing TFVC project and a branch in it. |
| `AZDO_TEST_TFVC_PROJECT_NAME`, `AZDO_TEST_TFVC_PATH` | `TestAccGitRepository_tfvcImport`. | A project with TFVC source control and a path in it. |
| `AZDO_TEST_TFVC_PROJECT_ID`, `AZDO_TEST_TFVC_REPO_ID` | The build definition tests with a TFVC repository. | A TFVC project that still allows classic pipelines, and its repository id. |
| `AZDO_TEST_UPACK_FEED_ID`, `AZDO_TEST_UPACK_PACKAGE`, `AZDO_TEST_UPACK_VERSION`, `AZDO_TEST_UPACK_PROJECT_ID` (optional) | The universal package data source tests and the package version promotion test. | A feed holding a Universal Package, the package and one of its versions; the project id when the feed is a project feed, otherwise an organisation feed. |
| `AZDO_TEST_FEED_ALLOW_UPSTREAM_NAME_CONFLICT`, `AZDO_TEST_FEED_DISABLING` | The feed settings tests for `allow_upstream_name_conflict` and for disabling a feed. | The `Packaging.Feed.Npm.AllowUpstreamNameConflict` and `Packaging.Feed.AllowDisablingFeeds` feature flags on the organisation. Any non-empty value. |
| `AZDO_TEST_FEED_INTERNAL_UPSTREAM`, `AZDO_TEST_FEED_INTERNAL_UPSTREAM_COLLECTION_ID` | The feed test with an internal upstream source. | An organisation that accepts internal upstream sources, and its id. |
| `AZDO_TEST_FEED_UPSTREAM_SERVICE_ENDPOINT` | The feed test with a service endpoint on an upstream source. | An organisation whose feeds support it. Any non-empty value. |
| `AZDO_TEST_BOARDS_GITHUB_CONNECTION_ID`, `AZDO_TEST_BOARDS_GITHUB_REPO_URL`, `AZDO_TEST_BOARDS_GITHUB_REPO_URL_2` | The Boards GitHub connection data sources and `betterado_boards_github_connection_repos`. | The id of a Boards GitHub connection made in the portal, and the URL of one GitHub repository it can attach (a second one for the update test). |
| `AZDO_TEST_BOARD_OPTIONS`, `AZDO_TEST_BOARD_OPTIONS_UPDATED` | The `betterado_board_options` test. | Two JSON objects of string values to write; they cannot be read back or undone from the test. |
| `AZDO_TEST_WIT_GROUP_CONTRIBUTION_ID`, `AZDO_TEST_WIT_PAGE_CONTRIBUTION_ID` | The work item process group and page tests for a contributed control or page. | The full contribution id from an installed extension that contributes a form group or page. |
| `AZDO_TEST_EXTENSION_SCOPES_ID`, `AZDO_TEST_EXTENSION_SCOPES_NAME` | The extension scopes data source tests. | An extension id, or `publisher/extension/version`; the route needs an extension app token, so a PAT answers 401. |
| `AZDO_TEST_DIAGNOSTICS_SUBSCRIPTION_ID` | `TestAccServicehookSubscriptionDiagnosticsDataSource_reportedCounts`. | The id of a subscription that has delivery results retention and tracing on and has recorded deliveries. Read only. |
| `AZDO_TEST_PROFILE_APPLICATION_CONTAINER`, `AZDO_TEST_PROFILE_ATTRIBUTE_REVISION` | Two `data.betterado_profile` tests for values the service does not always return. | The profile (application container) or attribute revision to ask for; the skip message names the variable. Read only. |
| `AZDO_TEST_TEAMS_ORG_FIXTURE_ONLY` | The organisation-wide `data.betterado_teams` test. | The operator states the organisation holds fixture projects only: the unscoped read walks every team of every project. |
| `AZDO_TEST_ARGOCD_EXTENSION`, `AZDO_TEST_ARTIFACTORY_EXTENSION`, `AZDO_TEST_BLACK_DUCK_EXTENSION`, `AZDO_TEST_CHECKMARX_ONE_EXTENSION`, `AZDO_TEST_CHECKMARX_SAST_EXTENSION`, `AZDO_TEST_CHECKMARX_SCA_EXTENSION`, `AZDO_TEST_DYNAMICS_LCS_EXTENSION`, `AZDO_TEST_GITLAB_EXTENSION`, `AZDO_TEST_JFROG_ARTIFACTORY_EXTENSION`, `AZDO_TEST_JFROG_DISTRIBUTION_EXTENSION`, `AZDO_TEST_JFROG_PLATFORM_EXTENSION`, `AZDO_TEST_JFROG_XRAY_EXTENSION`, `AZDO_TEST_MARKETPLACE_PUBLISHING_EXTENSION`, `AZDO_TEST_NEXUS_EXTENSION`, `AZDO_TEST_OCTOPUS_EXTENSION`, `AZDO_TEST_OPENSHIFT_EXTENSION`, `AZDO_TEST_RUNPIPELINE_EXTENSION`, `AZDO_TEST_SNYK_EXTENSION`, `AZDO_TEST_SONARCLOUD_EXTENSION`, `AZDO_TEST_SONARQUBE_EXTENSION` | The tests of the service endpoint type the named Marketplace extension contributes (ArgoCD, Artifactory, Black Duck, Checkmarx, Dynamics LCS, GitLab, JFrog, Visual Studio Marketplace, Nexus, Octopus, OpenShift, run pipeline, Snyk, SonarCloud, SonarQube). | The extension installed in the organisation (the tests never install one); any non-empty value says it is. Each test creates and removes endpoints. |
| `AZDO_TEST_PROJECT_POOL_SIZE` | How many standing projects the pool holds (1 to 99, default 24). | An invalid value is an error. |
| `AZDO_TEST_PROJECT_POOL_STATE` | A directory for the pool's state files. | When set, the pool records rejected project ids there and avoids them for 30 minutes; unset, it reads and writes nothing. |
| `AZDO_TEST_PROJECT_POOL_STATUS` | `TestAccProjectPoolStatus`. | Set to `1`; logs the counts of the standing range and changes nothing. |

## Run it: only through `make testacc`

```bash
make testacc ARGS=--plan RUN='^TestAccBuildFolder_'    # batches only; needs no credentials: confirms the test is picked up
git add <explicit paths> && git commit -m "test: ..."   # the run is evidence only on a clean committed tree
make testacc RUN='^TestAccBuildFolder_'                 # live; TAG=x, JOBS=n, PARALLEL=n, ACC_ENV_FILE=file are the other settings
```

`go test` with `TF_ACC=1` by hand is not a way to run it: it skips the pool and the run tag, so a project test
would create a real project. The script reads the credentials file itself (`./secrets.env` or `ACC_ENV_FILE`);
if it is missing, say so and stop. Never read it. There is no retry: a test that fails once is a failure. Results
are counted from the `--- PASS|FAIL|SKIP` lines; logs are in `acc-logs/<tag>/`; the summary lists failed tests
with their log file and groups skips by the prerequisite they name. Report skips as skips. `RUN` runs the
scoped tests in one batch; the whole suite is for when the work closes.
