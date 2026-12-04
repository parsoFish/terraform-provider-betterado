package taskagent

// resource_variable_group_common.go — helpers and plan modifiers shared by the
// betterado_variable_group resource and data source.

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	// variableGroupTypeVsts is the type of an ordinary variable group.
	variableGroupTypeVsts = "Vsts"
)

// identityDisplayName returns the display name of an identity reference, or ""
// when the service did not return one.
func identityDisplayName(ref *webapi.IdentityRef) string {
	if ref == nil || ref.DisplayName == nil {
		return ""
	}
	return *ref.DisplayName
}

// timeString renders a service timestamp as RFC 3339, or "" when absent.
func timeString(t *azuredevops.Time) string {
	if t == nil {
		return ""
	}
	return t.Time.UTC().Format(time.RFC3339Nano)
}

// variableGroupTypeFromKeyVault is the type the service assigns: AzureKeyVault
// when the group is Key Vault backed, Vsts otherwise.
func variableGroupTypeFromKeyVault(hasKeyVault bool) string {
	if hasKeyVault {
		return azureKeyVaultType
	}
	return variableGroupTypeVsts
}

// variableGroupTypePlanModifier plans the computed `type` from the planned
// key_vault block, so adding or removing key_vault shows the new type at plan
// time instead of an unknown (or a stale state value).
type variableGroupTypePlanModifier struct{}

var _ planmodifier.String = variableGroupTypePlanModifier{}

func (variableGroupTypePlanModifier) Description(_ context.Context) string {
	return "Plans the group type from whether key_vault is configured."
}

func (m variableGroupTypePlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (variableGroupTypePlanModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	var keyVault types.List
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("key_vault"), &keyVault)...)
	if resp.Diagnostics.HasError() || keyVault.IsUnknown() {
		return
	}
	resp.PlanValue = types.StringValue(variableGroupTypeFromKeyVault(!keyVault.IsNull() && len(keyVault.Elements()) > 0))
}

// mergeProjectReferences returns the project references to send on an update:
// the owning project's reference carries the new name and description, and every
// reference to another project is passed through unchanged, so the update does
// not unshare the group from them.
func mergeProjectReferences(existing []taskagent.VariableGroupProjectReference, owner uuid.UUID, name, description string) *[]taskagent.VariableGroupProjectReference {
	merged := make([]taskagent.VariableGroupProjectReference, 0, len(existing)+1)
	ownerSeen := false
	for _, ref := range existing {
		if ref.ProjectReference != nil && ref.ProjectReference.Id != nil && *ref.ProjectReference.Id == owner {
			if ownerSeen {
				continue
			}
			ownerSeen = true
			merged = append(merged, ownerProjectReference(owner, name, description))
			continue
		}
		merged = append(merged, ref)
	}
	if !ownerSeen {
		merged = append(merged, ownerProjectReference(owner, name, description))
	}
	return &merged
}

func ownerProjectReference(owner uuid.UUID, name, description string) taskagent.VariableGroupProjectReference {
	return taskagent.VariableGroupProjectReference{
		Description:      &description,
		Name:             &name,
		ProjectReference: &taskagent.ProjectReference{Id: &owner},
	}
}

// variableGroupMeta is the server-computed metadata of a variable group.
type variableGroupMeta struct {
	Type       string
	IsShared   bool
	CreatedBy  string
	CreatedOn  string
	ModifiedBy string
	ModifiedOn string
}

// flattenVariableGroupMeta reads the metadata shared by the resource and the
// data source. The service omits type for an ordinary group, which is Vsts.
func flattenVariableGroupMeta(vg *taskagent.VariableGroup) variableGroupMeta {
	return variableGroupMeta{
		Type:       converter.ToString(vg.Type, variableGroupTypeVsts),
		IsShared:   converter.ToBool(vg.IsShared, false),
		CreatedBy:  identityDisplayName(vg.CreatedBy),
		CreatedOn:  timeString(vg.CreatedOn),
		ModifiedBy: identityDisplayName(vg.ModifiedBy),
		ModifiedOn: timeString(vg.ModifiedOn),
	}
}

// flattenVariable converts one API variable into the state model. The service
// never returns a secret's value, so priorSecret (from state or plan) is used.
func flattenVariable(name string, raw interface{}, isKeyVault bool, priorSecret string) (variableModel, error) {
	rawJSON, err := json.Marshal(raw)
	if err != nil {
		return variableModel{}, fmt.Errorf("marshaling variable %q: %w", name, err)
	}

	if isKeyVault {
		var kvVar taskagent.AzureKeyVaultVariableValue
		if err := json.Unmarshal(rawJSON, &kvVar); err != nil {
			return variableModel{}, fmt.Errorf("unmarshaling key vault variable %q: %w", name, err)
		}
		vm := variableModel{
			Name:        types.StringValue(name),
			Value:       types.StringValue(""),
			SecretValue: types.StringValue(""),
			IsSecret:    types.BoolValue(false),
			IsReadOnly:  types.BoolValue(false),
			ContentType: types.StringValue(converter.ToString(kvVar.ContentType, "")),
			Enabled:     types.BoolValue(converter.ToBool(kvVar.Enabled, false)),
			Expires:     types.StringValue(""),
		}
		if kvVar.Expires != nil {
			vm.Expires = types.StringValue(kvVar.Expires.String())
		}
		return vm, nil
	}

	var apiVar struct {
		Value      *string `json:"value"`
		IsSecret   *bool   `json:"isSecret"`
		IsReadOnly *bool   `json:"isReadOnly"`
	}
	if err := json.Unmarshal(rawJSON, &apiVar); err != nil {
		return variableModel{}, fmt.Errorf("unmarshaling variable %q: %w", name, err)
	}
	isSecret := apiVar.IsSecret != nil && *apiVar.IsSecret
	value, secretValue := "", ""
	if isSecret {
		secretValue = priorSecret
	} else if apiVar.Value != nil {
		value = *apiVar.Value
	}
	return variableModel{
		Name:        types.StringValue(name),
		Value:       types.StringValue(value),
		SecretValue: types.StringValue(secretValue),
		IsSecret:    types.BoolValue(isSecret),
		IsReadOnly:  types.BoolValue(apiVar.IsReadOnly != nil && *apiVar.IsReadOnly),
		ContentType: types.StringValue(""),
		Enabled:     types.BoolValue(false),
		Expires:     types.StringValue(""),
	}, nil
}
