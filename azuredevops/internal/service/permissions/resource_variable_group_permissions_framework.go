package permissions

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// NewVariableGroupPermissionsResource returns a new framework resource for betterado_variable_group_permissions.
func NewVariableGroupPermissionsResource() resource.Resource {
	return newACLPermissionsResource(variableGroupPermissionsSpec())
}

// NewVariableGroupPermissionsDataSource returns the framework data source for betterado_variable_group_permissions.
func NewVariableGroupPermissionsDataSource() datasource.DataSource {
	return newACLPermissionsDataSource(variableGroupPermissionsSpec())
}

func variableGroupPermissionsSpec() aclPermissionsSpec {
	return aclPermissionsSpec{
		TypeSuffix:      "variable_group_permissions",
		Description:     "Manages the ACL permissions of a principal on a variable group in Azure DevOps.",
		DataDescription: "Reads the permissions of a principal on a variable group: the ones set on the variable group's token, the ones it inherits and the effective result.",
		IDDescription:   "`<acl token>/<principal>`, for example `Library/<project id>/VariableGroup/<variable group id>/<principal descriptor>`; it is also the import ID.",
		Words: aclWords{
			On: "the variable group", Of: "the variable group token", Parent: "token",
			DataOf: "the variable group token", DataNull: "the token", DataSetOn: "the variable group token",
		},
		Scope: []aclScope{
			aclProjectIDScope(true, "The ID of the project."),
			{
				Name: "variable_group_id",
				Attribute: schema.StringAttribute{
					Required:      true,
					PlanModifiers: []planmodifier.String{ppRequiresReplaceString()},
				},
				DataAttribute: datasourceschema.StringAttribute{Required: true, Description: "The ID of the variable group."},
			},
		},
		Namespace: func(_ context.Context, c *client.AggregatedClient, scope map[string]string) (*securityhelper.SecurityNamespace, error) {
			return newVariableGroupPermissionsNamespace(c, scope["project_id"], scope["variable_group_id"])
		},
		Absent: aclAbsentKeepsNotSet,
		Wait:   aclWaitAcceptsNotSet,
		ParseImport: func(id string) (aclImportID, error) {
			token, principal, err := parseVariableGroupPermissionsID(id)
			if err != nil {
				return aclImportID{}, err
			}
			projectID, variableGroupID, err := variableGroupPermissionsFromToken(token)
			if err != nil {
				return aclImportID{}, err
			}
			return aclImportID{Scope: map[string]string{"project_id": projectID, "variable_group_id": variableGroupID}, Principal: principal}, nil
		},
	}
}
