package work

import (
	"encoding/json"
	"fmt"
	"strings"
)

// The plan service serialises the PlanUserPermissions flags enum as its numeric
// value (for example 15), while the generated model declares a string. This
// file lets the type decode either form.

const (
	planUserPermissionsFlagView   = 1
	planUserPermissionsFlagEdit   = 2
	planUserPermissionsFlagDelete = 4
	planUserPermissionsFlagManage = 8
	planUserPermissionsFlagAll    = planUserPermissionsFlagView | planUserPermissionsFlagEdit |
		planUserPermissionsFlagDelete | planUserPermissionsFlagManage
)

// UnmarshalJSON accepts the flag value as a number, as the service sends it, or
// as a string, as the generated model declares it. A number becomes the same
// text the service's own enum formatter would produce: "none", "allPermissions"
// or the set flags joined by ", " (for example "view, edit").
func (p *PlanUserPermissions) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		*p = PlanUserPermissions(text)
		return nil
	}
	var flags int
	if err := json.Unmarshal(data, &flags); err != nil {
		return fmt.Errorf("plan user permissions must be a string or a number, got %s", string(data))
	}
	*p = planUserPermissionsFromFlags(flags)
	return nil
}

func planUserPermissionsFromFlags(flags int) PlanUserPermissions {
	switch {
	case flags == 0:
		return PlanUserPermissionsValues.None
	case flags&planUserPermissionsFlagAll == planUserPermissionsFlagAll:
		return PlanUserPermissionsValues.AllPermissions
	}
	names := make([]string, 0, 4)
	if flags&planUserPermissionsFlagView != 0 {
		names = append(names, string(PlanUserPermissionsValues.View))
	}
	if flags&planUserPermissionsFlagEdit != 0 {
		names = append(names, string(PlanUserPermissionsValues.Edit))
	}
	if flags&planUserPermissionsFlagDelete != 0 {
		names = append(names, string(PlanUserPermissionsValues.Delete))
	}
	if flags&planUserPermissionsFlagManage != 0 {
		names = append(names, string(PlanUserPermissionsValues.Manage))
	}
	return PlanUserPermissions(strings.Join(names, ", "))
}
