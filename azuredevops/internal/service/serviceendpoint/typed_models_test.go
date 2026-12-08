//go:build all || serviceendpoint || serviceendpoint_typed || serviceendpoint_envelope || serviceendpoint_generic_v2 || serviceendpoint_github

package serviceendpoint

// The state models of the typed endpoints that their tests build plans from and decode state into. Production
// code does not use them: the base reads and writes values by attribute name (endpointValues).

import (
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type serviceEndpointBitBucketModel struct {
	ID                   types.String `tfsdk:"id"`
	ProjectID            types.String `tfsdk:"project_id"`
	ServiceEndpointName  types.String `tfsdk:"service_endpoint_name"`
	Description          types.String `tfsdk:"description"`
	Username             types.String `tfsdk:"username"`
	Password             types.String `tfsdk:"password"`
	Email                types.String `tfsdk:"email"`
	APIToken             types.String `tfsdk:"api_token"`
	OAuthConfigurationID types.String `tfsdk:"oauth_configuration_id"`
	DisplayName          types.String `tfsdk:"display_name"`
	AvatarURL            types.String `tfsdk:"avatar_url"`
	Authorization        types.Map    `tfsdk:"authorization"`
}

type serviceEndpointExternalTFSAuthPersonalModel struct {
	PersonalAccessToken types.String `tfsdk:"personal_access_token"`
}

type serviceEndpointExternalTFSAuthBasicModel struct {
	Username types.String `tfsdk:"username"`
	Password types.String `tfsdk:"password"`
}

type serviceEndpointExternalTFSModel struct {
	ID                  types.String                                  `tfsdk:"id"`
	ProjectID           types.String                                  `tfsdk:"project_id"`
	ServiceEndpointName types.String                                  `tfsdk:"service_endpoint_name"`
	Description         types.String                                  `tfsdk:"description"`
	ConnectionURL       types.String                                  `tfsdk:"connection_url"`
	AuthPersonal        []serviceEndpointExternalTFSAuthPersonalModel `tfsdk:"auth_personal"`
	AuthBasic           []serviceEndpointExternalTFSAuthBasicModel    `tfsdk:"auth_basic"`
	Authorization       types.Map                                     `tfsdk:"authorization"`
}

type serviceEndpointGitHubModel struct {
	ID                   types.String `tfsdk:"id"`
	ProjectID            types.String `tfsdk:"project_id"`
	ServiceEndpointName  types.String `tfsdk:"service_endpoint_name"`
	Description          types.String `tfsdk:"description"`
	PersonalAccessToken  types.String `tfsdk:"personal_access_token"`
	OAuthConfigurationID types.String `tfsdk:"oauth_configuration_id"`
	InstallationName     types.String `tfsdk:"installation_name"`
	AppConfigurationID   types.String `tfsdk:"app_configuration_id"`
	Authorization        types.Map    `tfsdk:"authorization"`

	AuthPersonal []seGitHubAuthPersonalModel `tfsdk:"auth_personal"`
	AuthOAuth    []seGitHubAuthOAuthModel    `tfsdk:"auth_oauth"`
}

type seGitHubAuthPersonalModel struct {
	PersonalAccessToken types.String `tfsdk:"personal_access_token"`
}

type seGitHubAuthOAuthModel struct {
	OAuthConfigurationID types.String `tfsdk:"oauth_configuration_id"`
}

type serviceEndpointOpenshiftModel struct {
	ID                       types.String            `tfsdk:"id"`
	ProjectID                types.String            `tfsdk:"project_id"`
	ServiceEndpointName      types.String            `tfsdk:"service_endpoint_name"`
	Description              types.String            `tfsdk:"description"`
	ServerURL                types.String            `tfsdk:"server_url"`
	AcceptUntrustedCerts     types.Bool              `tfsdk:"accept_untrusted_certs"`
	CertificateAuthorityFile types.String            `tfsdk:"certificate_authority_file"`
	Authorization            types.Map               `tfsdk:"authorization"`
	AuthBasic                []seOpenshiftBasicModel `tfsdk:"auth_basic"`
	AuthToken                []seOpenshiftTokenModel `tfsdk:"auth_token"`
	AuthNone                 []seOpenshiftNoneModel  `tfsdk:"auth_none"`
}

type seOpenshiftBasicModel struct {
	Username types.String `tfsdk:"username"`
	Password types.String `tfsdk:"password"`
}

type seOpenshiftTokenModel struct {
	Token types.String `tfsdk:"token"`
}

type seOpenshiftNoneModel struct {
	KubeConfig types.String `tfsdk:"kube_config"`
}

type serviceEndpointRunPipelineModel struct {
	ID                  types.String            `tfsdk:"id"`
	ProjectID           types.String            `tfsdk:"project_id"`
	ServiceEndpointName types.String            `tfsdk:"service_endpoint_name"`
	Description         types.String            `tfsdk:"description"`
	OrganizationName    types.String            `tfsdk:"organization_name"`
	Authorization       types.Map               `tfsdk:"authorization"`
	AuthPersonal        []seRunPipelinePATModel `tfsdk:"auth_personal"`
}

type seRunPipelinePATModel struct {
	PAT types.String `tfsdk:"personal_access_token"`
}

type serviceEndpointServiceFabricModel struct {
	ID                   types.String               `tfsdk:"id"`
	ProjectID            types.String               `tfsdk:"project_id"`
	ServiceEndpointName  types.String               `tfsdk:"service_endpoint_name"`
	Description          types.String               `tfsdk:"description"`
	ClusterEndpoint      types.String               `tfsdk:"cluster_endpoint"`
	Authorization        types.Map                  `tfsdk:"authorization"`
	Certificate          []seServiceFabricCertModel `tfsdk:"certificate"`
	AzureActiveDirectory []seServiceFabricAADModel  `tfsdk:"azure_active_directory"`
	None                 []seServiceFabricNoneModel `tfsdk:"none"`
}

type seServiceFabricCertModel struct {
	ServerCertificateLookup     types.String `tfsdk:"server_certificate_lookup"`
	ServerCertificateThumbprint types.String `tfsdk:"server_certificate_thumbprint"`
	ServerCertificateCommonName types.String `tfsdk:"server_certificate_common_name"`
	ClientCertificate           types.String `tfsdk:"client_certificate"`
	ClientCertificatePassword   types.String `tfsdk:"client_certificate_password"`
}

type seServiceFabricAADModel struct {
	ServerCertificateLookup     types.String `tfsdk:"server_certificate_lookup"`
	ServerCertificateThumbprint types.String `tfsdk:"server_certificate_thumbprint"`
	ServerCertificateCommonName types.String `tfsdk:"server_certificate_common_name"`
	Username                    types.String `tfsdk:"username"`
	Password                    types.String `tfsdk:"password"`
}

type seServiceFabricNoneModel struct {
	Unsecured  types.Bool   `tfsdk:"unsecured"`
	ClusterSPN types.String `tfsdk:"cluster_spn"`
}

type serviceEndpointSonarCloudModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	Token               types.String `tfsdk:"token"`
	Authorization       types.Map    `tfsdk:"authorization"`
}
