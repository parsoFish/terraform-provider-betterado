package workitemtrackingprocess

// workitemtype_behavior_shared.go — pieces shared by the
// betterado_workitemtrackingprocess_workitemtype_behavior resource and data
// source: the composite ID, the API call arguments and the flattening of the
// association the API returns.

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// witTypeBehaviorIDParts is the number of "/"-separated segments of the
// association ID: process_id/work_item_type_id/behavior_ref_name.
const witTypeBehaviorIDParts = 3

// witTypeBehaviorKey identifies one association between a work item type and a behavior.
type witTypeBehaviorKey struct {
	processID    string
	process      *uuid.UUID // processID parsed; set by the constructors, which fail on a malformed id
	workItemType string
	behavior     string
}

// witTypeBehaviorID is the Terraform ID (and import ID) of an association.
func witTypeBehaviorID(k witTypeBehaviorKey) string {
	return k.processID + "/" + k.workItemType + "/" + k.behavior
}

// parseWitTypeBehaviorID splits an import ID. No segment may be empty and the
// process ID must be a UUID.
func parseWitTypeBehaviorID(id string) (witTypeBehaviorKey, error) {
	parts := strings.SplitN(id, "/", witTypeBehaviorIDParts)
	if len(parts) != witTypeBehaviorIDParts {
		return witTypeBehaviorKey{}, fmt.Errorf("expected process_id/work_item_type_id/behavior_ref_name, got %q", id)
	}
	for _, p := range parts {
		if strings.TrimSpace(p) == "" {
			return witTypeBehaviorKey{}, fmt.Errorf("expected process_id/work_item_type_id/behavior_ref_name, got %q with an empty segment", id)
		}
	}
	process, err := validate.ParseUUIDPtr("process_id", parts[0])
	if err != nil {
		return witTypeBehaviorKey{}, err
	}
	return witTypeBehaviorKey{processID: parts[0], process: process, workItemType: parts[1], behavior: parts[2]}, nil
}

func (k witTypeBehaviorKey) getArgs() workitemtrackingprocess.GetBehaviorForWorkItemTypeArgs {
	return workitemtrackingprocess.GetBehaviorForWorkItemTypeArgs{
		ProcessId:              k.process,
		WitRefNameForBehaviors: converter.String(k.workItemType),
		BehaviorRefName:        converter.String(k.behavior),
	}
}

func (k witTypeBehaviorKey) removeArgs() workitemtrackingprocess.RemoveBehaviorFromWorkItemTypeArgs {
	return workitemtrackingprocess.RemoveBehaviorFromWorkItemTypeArgs{
		ProcessId:              k.process,
		WitRefNameForBehaviors: converter.String(k.workItemType),
		BehaviorRefName:        converter.String(k.behavior),
	}
}

// witTypeBehaviorValues is the flattened association.
type witTypeBehaviorValues struct {
	behaviorRefName types.String
	isDefault       types.Bool
	isLegacyDefault types.Bool
	url             types.String
}

// flattenWitTypeBehavior maps the API association to framework values. The
// behavior reference name falls back to the requested one when the response
// omits it, so state never loses the attribute that is part of the ID.
func flattenWitTypeBehavior(b *workitemtrackingprocess.WorkItemTypeBehavior, requested string) witTypeBehaviorValues {
	out := witTypeBehaviorValues{
		behaviorRefName: types.StringValue(requested),
		isDefault:       types.BoolValue(false),
		isLegacyDefault: types.BoolValue(false),
		url:             types.StringNull(),
	}
	if b == nil {
		return out
	}
	if b.Behavior != nil && b.Behavior.Id != nil && *b.Behavior.Id != "" {
		out.behaviorRefName = types.StringValue(*b.Behavior.Id)
	}
	if b.IsDefault != nil {
		out.isDefault = types.BoolValue(*b.IsDefault)
	}
	if b.IsLegacyDefault != nil {
		out.isLegacyDefault = types.BoolValue(*b.IsLegacyDefault)
	}
	out.url = optionalString(b.Url)
	return out
}
