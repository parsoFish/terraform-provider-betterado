package permissions

// permissions_helpers.go holds shared helper functions used by the framework
// implementations of the migrated permissions resources.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/ahmetb/go-linq"
	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// transformPath converts a Windows-style backslash path to a forward-slash path
// and strips leading/trailing slashes.
func transformPath(path string) string {
	paths := strings.Split(path, "\\")
	transformedPath := strings.Join(paths, "/")

	// remove slash at front of string
	transformedPath = strings.TrimPrefix(transformedPath, "/")

	// remove slash at end of string
	transformedPath = strings.TrimSuffix(transformedPath, "/")

	return transformedPath
}

// errWorkItemQueryNotFound says that a query folder named in a path does not exist (any more).
var errWorkItemQueryNotFound = errors.New("Unable to find query")

// errWorkItemQueryAmbiguous says that a name in a path matches more than one query folder.
var errWorkItemQueryAmbiguous = errors.New("ambiguous query folder name")

// getQueryIDsFromPath resolves a path string to a list of query/folder IDs.
func getQueryIDsFromPath(ctx context.Context, wiqClient workitemtracking.Client, projectID string, path string) (*[]string, error) {
	var pathItems []string
	var err error
	var qry *workitemtracking.QueryHierarchyItem
	ret := []string{}

	path = strings.TrimSpace(path)
	linq.From(strings.Split(path, "/")).
		Where(func(elem interface{}) bool {
			return len(elem.(string)) > 0
		}).
		ToSlice(&pathItems)

	qry, err = wiqClient.GetQuery(ctx, workitemtracking.GetQueryArgs{
		Project: &projectID,
		Query:   converter.String("Shared Queries"),
		Depth:   converter.Int(1),
	})
	if err != nil {
		return nil, err
	}
	ret = append(ret, qry.Id.String())
	if len(pathItems) > 0 {
		for _, v := range pathItems {
			if qry.Children == nil || len(*qry.Children) == 0 {
				return nil, fmt.Errorf("%w [%s] in folder [%s] because it has no children", errWorkItemQueryNotFound, v, converter.ToString(qry.Name, qry.Id.String()))
			}

			segUUID, ok := uuid.Parse(v)
			chldIdx := -1
			matches := 0
			for idx, chldItem := range *qry.Children {
				if chldItem.IsDeleted != nil && *chldItem.IsDeleted {
					continue // a soft-deleted query is not a folder of the path
				}
				if (ok == nil && strings.EqualFold(segUUID.String(), chldItem.Id.String())) ||
					(chldItem.Name != nil && strings.EqualFold(*chldItem.Name, v)) {
					chldIdx = idx
					matches++
				}
			}
			if matches > 1 {
				return nil, fmt.Errorf("%w: several queries in folder [%s] are named [%s]; name the folder by its id", errWorkItemQueryAmbiguous, converter.ToString(qry.Name, qry.Id.String()), v)
			}

			if chldIdx < 0 {
				return nil, fmt.Errorf("%w [%s] in folder [%s]", errWorkItemQueryNotFound, v, converter.ToString(qry.Name, qry.Id.String()))
			}

			qry, err = wiqClient.GetQuery(ctx, workitemtracking.GetQueryArgs{
				Project: &projectID,
				Query:   converter.String((*qry.Children)[chldIdx].Id.String()),
				Depth:   converter.Int(1),
			})
			if err != nil {
				return nil, err
			}
			if qry.IsDeleted != nil && *qry.IsDeleted {
				return nil, fmt.Errorf("%w [%s] in folder [%s]: it is deleted", errWorkItemQueryNotFound, v, converter.ToString(qry.Name, qry.Id.String()))
			}
			ret = append(ret, qry.Id.String())
		}
	}
	return &ret, nil
}

// permissionsUnnamedStillSet lists, sorted, the actions that current shows as allowed or denied and that want does
// not name. After a write with replace = true none must be left: the write started from nothing.
func permissionsUnnamedStillSet(want, current map[string]string) []string {
	var left []string
	for action, value := range current {
		if _, named := want[action]; !named && !strings.EqualFold(value, "notset") {
			left = append(left, action)
		}
	}
	sort.Strings(left)
	return left
}

// permissionsValueKeepingCase is what a read puts in state for an action: the value state already holds when the
// service's value differs from it only in letter case ("Allow" against "allow"), so a configuration written in
// mixed case does not show a change on every plan; otherwise the service's value.
func permissionsValueKeepingCase(prior, read string) string {
	if strings.EqualFold(prior, read) {
		return prior
	}
	return read
}

// permissionsClearEntry sets the named permissions of the principal on the token back to "notset", the
// way every permissions resource that does not wait for it clears its entry on destroy.
func permissionsClearEntry(sn *securityhelper.SecurityNamespace, principal string, declared map[string]string) error {
	notset := make(map[securityhelper.ActionName]securityhelper.PermissionType, len(declared))
	for action := range declared {
		notset[securityhelper.ActionName(action)] = securityhelper.PermissionTypeValues.NotSet
	}
	return sn.SetPrincipalPermissions(&[]securityhelper.SetPrincipalPermission{{
		Replace: true,
		PrincipalPermission: securityhelper.PrincipalPermission{
			SubjectDescriptor: principal,
			Permissions:       notset,
		},
	}})
}
