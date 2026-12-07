package utils

import (
	"fmt"
	"sort"

	"github.com/ahmetb/go-linq"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// PrincipalACEInfo is one principal's entry on an ACL: the permissions set
// explicitly on the token, and, when the service reports them, the permissions
// the principal effectively holds there and the ones it inherits.
type PrincipalACEInfo struct {
	SubjectDescriptor string
	// Explicit holds every action of the namespace: allow, deny or notset.
	Explicit map[ActionName]PermissionType
	// Effective and Inherited are nil when the service sent no extended information.
	Effective map[ActionName]PermissionType
	Inherited map[ActionName]PermissionType
}

// ACLInfo is the ACL of a token, narrowed to the principals asked for.
type ACLInfo struct {
	// InheritPermissions is true when the token inherits permissions from its parent.
	// It is a property of the token, not of a principal.
	InheritPermissions bool
	Principals         []PrincipalACEInfo
	// Actions names every action of the namespace.
	Actions []ActionName
}

// GetPrincipalACLInfo reads the ACL of the namespace token for the given principals
// (subject descriptors) with the extended information the service keeps on each entry.
// It returns nil when the token has no ACL at all.
func (sn *SecurityNamespace) GetPrincipalACLInfo(principal *[]string) (*ACLInfo, error) {
	actions, err := sn.GetActionDefinitions()
	if err != nil {
		return nil, err
	}

	idList, err := sn.tryGetIdentitiesFromSubjects(principal)
	if err != nil {
		return nil, err
	}

	var descriptorList []string
	linq.From(*idList).
		SelectT(func(elem interface{}) string {
			return *elem.(identity.Identity).Descriptor
		}).
		ToSlice(&descriptorList)
	acl, err := sn.GetAccessControlList(&descriptorList)
	if err != nil {
		return nil, err
	}
	if acl == nil {
		return nil, nil
	}

	aces := map[string]security.AccessControlEntry{}
	if acl.AcesDictionary != nil {
		aces = *acl.AcesDictionary
	}

	idMap := map[string]identity.Identity{}
	linq.From(*idList).
		ToMapBy(&idMap,
			func(item interface{}) interface{} { return *item.(identity.Identity).Descriptor },
			func(item interface{}) interface{} { return item })

	// The descriptor from the ACL may be different from the original descriptor.
	// Resolve the ones the lookup above did not return.
	for descriptor := range aces {
		if _, ok := idMap[descriptor]; ok {
			continue
		}
		identityDetails, err := sn.identityClient.ReadIdentities(sn.context, identity.ReadIdentitiesArgs{
			Descriptors: converter.String(descriptor),
		})
		if err != nil {
			return nil, fmt.Errorf("unable to get identity details for descriptor [%s]: %w", descriptor, err)
		}
		if identityDetails == nil || len(*identityDetails) == 0 {
			return nil, fmt.Errorf("unable to get identity details for descriptor [%s]", descriptor)
		}
		idMap[descriptor] = (*identityDetails)[0]
	}

	info := &ACLInfo{
		InheritPermissions: acl.InheritPermissions != nil && *acl.InheritPermissions,
		Principals:         make([]PrincipalACEInfo, 0, len(aces)),
	}
	for actionName := range *actions {
		info.Actions = append(info.Actions, ActionName(actionName))
	}
	sort.Slice(info.Actions, func(i, j int) bool { return info.Actions[i] < info.Actions[j] })
	for descriptor, ace := range aces {
		subject := idMap[descriptor]
		if subject.SubjectDescriptor == nil {
			return nil, fmt.Errorf("identity %s does not contain a subject descriptor value", descriptor)
		}

		entry := PrincipalACEInfo{
			SubjectDescriptor: *subject.SubjectDescriptor,
			Explicit:          aclInfoPermissionsFromBits(actions, aclInfoIntOrZero(ace.Allow), aclInfoIntOrZero(ace.Deny)),
		}
		if ext := ace.ExtendedInfo; ext != nil {
			entry.Effective = aclInfoPermissionsFromBits(actions, aclInfoIntOrZero(ext.EffectiveAllow), aclInfoIntOrZero(ext.EffectiveDeny))
			entry.Inherited = aclInfoPermissionsFromBits(actions, aclInfoIntOrZero(ext.InheritedAllow), aclInfoIntOrZero(ext.InheritedDeny))
		}
		info.Principals = append(info.Principals, entry)
	}
	return info, nil
}

// aclInfoPermissionsFromBits names every action of the namespace allow, deny or notset
// from an allow and a deny bit mask. An allow bit wins over a deny bit, as it does
// in GetPrincipalPermissions.
func aclInfoPermissionsFromBits(actions *map[string]security.ActionDefinition, allow, deny int) map[ActionName]PermissionType {
	result := make(map[ActionName]PermissionType, len(*actions))
	for actionName, actionDef := range *actions {
		if actionDef.Bit == nil {
			continue
		}
		switch {
		case allow&(*actionDef.Bit) != 0:
			result[ActionName(actionName)] = PermissionTypeValues.Allow
		case deny&(*actionDef.Bit) != 0:
			result[ActionName(actionName)] = PermissionTypeValues.Deny
		default:
			result[ActionName(actionName)] = PermissionTypeValues.NotSet
		}
	}
	return result
}

func aclInfoIntOrZero(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}
