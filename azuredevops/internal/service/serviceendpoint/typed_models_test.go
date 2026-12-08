//go:build all || serviceendpoint || serviceendpoint_typed || serviceendpoint_envelope || serviceendpoint_generic_v2 || serviceendpoint_github

package serviceendpoint

// The state models of the typed endpoints that their tests build plans from and decode state into. Production
// code does not use them: the base reads and writes values by attribute name (endpointValues).

import (
	"github.com/hashicorp/terraform-plugin-framework/types"
)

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
