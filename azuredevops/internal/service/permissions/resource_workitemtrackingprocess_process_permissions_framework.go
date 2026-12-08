package permissions

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// NewWorkItemTrackingProcessPermissionsResource returns a new framework resource for betterado_workitemtrackingprocess_process_permissions.
func NewWorkItemTrackingProcessPermissionsResource() resource.Resource {
	return newACLPermissionsResource(witProcessPermissionsSpec())
}

// NewWorkItemTrackingProcessPermissionsDataSource returns the framework data source for betterado_workitemtrackingprocess_process_permissions.
func NewWorkItemTrackingProcessPermissionsDataSource() datasource.DataSource {
	return newACLPermissionsDataSource(witProcessPermissionsSpec())
}

func witProcessPermissionsSpec() aclPermissionsSpec {
	return aclPermissionsSpec{
		TypeSuffix:      "workitemtrackingprocess_process_permissions",
		Description:     "Manages work item tracking process ACL permissions in Azure DevOps.",
		DataDescription: "Reads the permissions of a principal on a work item tracking process: the ones set on the process token, the ones it inherits and the effective result.",
		IDDescription:   "`<acl token>/<principal>`; the ACL token is `$PROCESS:<process id>:` or, for a process that inherits from another, `$PROCESS:<parent id>:<process id>:`.",
		Words: aclWords{
			On: "this process", Of: "this process token", Parent: "token",
			DataOf: "the process token", DataNull: "the token", DataSetOn: "the process token",
		},
		Scope: []aclScope{{
			Name: "process_id",
			Attribute: schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the process.",
				PlanModifiers: []planmodifier.String{ppRequiresReplaceString()},
				Validators:    []validator.String{validate.UUIDStringCanonical()},
			},
			DataAttribute: datasourceschema.StringAttribute{
				Required:    true,
				Description: "The ID of the process.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
		}},
		Namespace: func(ctx context.Context, c *client.AggregatedClient, scope map[string]string) (*securityhelper.SecurityNamespace, error) {
			return newWitProcessPermissionsNamespace(ctx, c, scope["process_id"])
		},
		Gone: func(err error) bool { return errors.Is(err, errWitProcessPermissionsProcessGone) },
		GoneMessage: func(scope map[string]string) string {
			return fmt.Sprintf("process %s does not exist", scope["process_id"])
		},
		ImportKeepsID: true,
		ParseImport: func(id string) (aclImportID, error) {
			token, principal, processID, err := parseWitProcessPermissionsID(id)
			if err != nil {
				return aclImportID{}, err
			}
			return aclImportID{Scope: map[string]string{"process_id": processID}, Principal: principal, Token: token}, nil
		},
		ImportCheck: func(scope map[string]string, id aclImportID, sn *securityhelper.SecurityNamespace) error {
			if sn.GetToken() != id.Token {
				return fmt.Errorf("the ACL token of process %s is %q, not %q", scope["process_id"], sn.GetToken(), id.Token)
			}
			return nil
		},
	}
}
