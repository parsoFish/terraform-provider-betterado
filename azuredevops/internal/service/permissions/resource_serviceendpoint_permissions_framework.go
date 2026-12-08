package permissions

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// NewServiceEndpointPermissionsResource returns a new framework resource for betterado_serviceendpoint_permissions.
func NewServiceEndpointPermissionsResource() resource.Resource {
	return newACLPermissionsResource(serviceendpointPermissionsSpec())
}

// NewServiceEndpointPermissionsDataSource returns the framework data source for betterado_serviceendpoint_permissions.
func NewServiceEndpointPermissionsDataSource() datasource.DataSource {
	return newACLPermissionsDataSource(serviceendpointPermissionsSpec())
}

func serviceendpointPermissionsSpec() aclPermissionsSpec {
	return aclPermissionsSpec{
		TypeSuffix:      "serviceendpoint_permissions",
		Description:     "Manages service endpoint ACL permissions in Azure DevOps.",
		DataDescription: "Reads the service endpoint permissions of a principal on a project or one service endpoint: the ones set on that token, the ones it inherits and the effective result.",
		Words: aclWords{
			On: "this token", Of: "this token", Parent: "token",
			DataOf: "the token", DataNull: "the token", DataSetOn: "the token",
		},
		Scope: []aclScope{
			aclProjectIDScope(true, "The ID of the project."),
			{
				Name: "serviceendpoint_id",
				Attribute: schema.StringAttribute{
					Optional:      true,
					Description:   "The ID of the service endpoint. Without it the permissions apply to every service endpoint of the project.",
					PlanModifiers: []planmodifier.String{ppRequiresReplaceString()},
					Validators:    []validator.String{validate.UUIDStringCanonical()},
				},
				DataAttribute: datasourceschema.StringAttribute{
					Optional:    true,
					Description: "The ID of the service endpoint. Without it the project-wide token is read.",
					Validators:  []validator.String{validate.UUIDStringCanonical()},
				},
				NullWhenEmpty: true,
			},
		},
		Namespace: func(_ context.Context, c *client.AggregatedClient, scope map[string]string) (*securityhelper.SecurityNamespace, error) {
			return newServiceEndpointPermissionsNamespace(c, scope["project_id"], scope["serviceendpoint_id"])
		},
		ACEGone:       utils.ResponseWasNotFound,
		ImportKeepsID: true,
		ParseImport: func(id string) (aclImportID, error) {
			token, principal, err := parseServiceEndpointPermissionsID(id)
			if err != nil {
				return aclImportID{}, err
			}
			projectID, serviceEndpointID, err := parseServiceEndpointPermissionsToken(token)
			if err != nil {
				return aclImportID{}, err
			}
			return aclImportID{Scope: map[string]string{"project_id": projectID, "serviceendpoint_id": serviceEndpointID}, Principal: principal, Token: token}, nil
		},
	}
}
