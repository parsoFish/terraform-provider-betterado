package utils

import (
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
)

// PrincipalACEDetails is what one ACL says about one principal: the ACL's
// inheritance flag, the permissions set explicitly on the token and, when the
// service returned extended information, the inheritance-resolved ones.
// Every map holds every action of the namespace.
type PrincipalACEDetails struct {
	// PrincipalFound is false when the service knows no active identity for the principal.
	PrincipalFound bool
	// ACLExists is false when the token has no ACL at all; every other field then
	// describes an empty ACL (nothing set, nothing known about inheritance).
	ACLExists bool
	// InheritPermissions is the ACL's inheritance flag; nil when the service did not return it.
	InheritPermissions *bool
	// Explicit are the permissions set by the principal's own ACE on the token.
	Explicit map[ActionName]PermissionType
	// ExplicitAllow and ExplicitDeny are the raw bit masks of the principal's own ACE, which also hold
	// any bit the namespace has no action name for.
	ExplicitAllow, ExplicitDeny int
	// Effective are the explicit and inherited permissions combined; nil without extended information.
	Effective map[ActionName]PermissionType
	// Inherited are the permissions inherited from parent tokens; nil without extended information.
	Inherited map[ActionName]PermissionType
}

// GetPrincipalACEDetails reads the ACL of the namespace token for one principal
// (a subject descriptor). A token without an ACL, or whose ACL holds no ACE for
// the principal, yields every action as not set.
func (sn *SecurityNamespace) GetPrincipalACEDetails(principal string) (*PrincipalACEDetails, error) {
	actions, err := sn.GetActionDefinitions()
	if err != nil {
		return nil, err
	}
	idList, err := sn.tryGetIdentitiesFromSubjects(&[]string{principal})
	if err != nil {
		return nil, err
	}
	if len(*idList) == 0 {
		// The service knows no active identity for the principal: there is no entry to look for.
		return &PrincipalACEDetails{Explicit: principalACEBits(actions, 0, 0)}, nil
	}
	var descriptors []string
	for _, id := range *idList {
		if id.Descriptor != nil {
			descriptors = append(descriptors, *id.Descriptor)
		}
	}
	acl, err := sn.GetAccessControlList(&descriptors)
	if err != nil {
		return nil, err
	}
	if acl == nil {
		return &PrincipalACEDetails{PrincipalFound: len(*idList) > 0, Explicit: principalACEBits(actions, 0, 0)}, nil
	}

	details := &PrincipalACEDetails{
		PrincipalFound:     len(*idList) > 0,
		ACLExists:          true,
		InheritPermissions: acl.InheritPermissions,
		Explicit:           principalACEBits(actions, 0, 0),
	}
	ace := principalACEFor(acl, *idList)
	if ace == nil {
		return details, nil
	}
	details.ExplicitAllow, details.ExplicitDeny = principalACEInt(ace.Allow), principalACEInt(ace.Deny)
	details.Explicit = principalACEBits(actions, details.ExplicitAllow, details.ExplicitDeny)
	if ext := ace.ExtendedInfo; ext != nil {
		details.Effective = principalACEBits(actions, principalACEInt(ext.EffectiveAllow), principalACEInt(ext.EffectiveDeny))
		details.Inherited = principalACEBits(actions, principalACEInt(ext.InheritedAllow), principalACEInt(ext.InheritedDeny))
	}
	return details, nil
}

// principalACEFor finds the ACE of the identity in an ACL. The key the service
// files an ACE under can differ from the descriptor that was asked for, so an ACL
// that holds exactly one ACE answers for the one principal that was asked about.
func principalACEFor(acl *security.AccessControlList, ids []identity.Identity) *security.AccessControlEntry {
	if acl.AcesDictionary == nil || len(*acl.AcesDictionary) == 0 {
		return nil
	}
	aces := *acl.AcesDictionary
	for _, id := range ids {
		if id.Descriptor == nil {
			continue
		}
		if ace, ok := aces[*id.Descriptor]; ok {
			return &ace
		}
	}
	if len(aces) == 1 {
		for _, ace := range aces {
			return &ace
		}
	}
	return nil
}

func principalACEBits(actions *map[string]security.ActionDefinition, allow, deny int) map[ActionName]PermissionType {
	out := make(map[ActionName]PermissionType, len(*actions))
	for name, def := range *actions {
		bit := principalACEInt(def.Bit)
		// An explicit deny wins over an allow; an action without a bit is never set.
		switch {
		case bit != 0 && deny&bit != 0:
			out[ActionName(name)] = PermissionTypeValues.Deny
		case bit != 0 && allow&bit != 0:
			out[ActionName(name)] = PermissionTypeValues.Allow
		default:
			out[ActionName(name)] = PermissionTypeValues.NotSet
		}
	}
	return out
}

func principalACEInt(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}
