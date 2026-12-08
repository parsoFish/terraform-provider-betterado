//go:build all || serviceendpoint || serviceendpoint_typed || serviceendpoint_envelope || serviceendpoint_generic_v2 || serviceendpoint_github

package serviceendpoint

// The state models of the typed endpoints that their tests build plans from and decode state into. Production
// code does not use them: the base reads and writes values by attribute name (endpointValues).

import (
	"github.com/hashicorp/terraform-plugin-framework/types"
)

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
