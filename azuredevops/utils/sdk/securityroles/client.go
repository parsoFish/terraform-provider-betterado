// --------------------------------------------------------------------------------------------
// Copyright (c) Microsoft Corporation. All rights reserved.
// Licensed under the MIT License.
// --------------------------------------------------------------------------------------------
// Generated file, DO NOT EDIT
// Changes may cause incorrect behavior and will be lost if the code is regenerated.
// --------------------------------------------------------------------------------------------

package securityroles

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

type Client interface {
	DeleteSecurityRoleAssignment(ctx context.Context, args *DeleteSecurityRoleAssignmentArgs) error
	ListSecurityRoleDefinitions(ctx context.Context, args *ListSecurityRoleDefinitionsArgs) (*[]SecurityRoleDefinition, error)
	ListSecurityRoleAssignments(ctx context.Context, args *ListSecurityRoleAssignmentsArgs) (*[]SecurityRoleAssignment, error)
	GetSecurityRoleAssignment(ctx context.Context, args *GetSecurityRoleAssignmentArgs) (*SecurityRoleAssignment, error)
	SetSecurityRoleAssignment(ctx context.Context, args *SetSecurityRoleAssignmentArgs) error
}

type ClientImpl struct {
	Client azuredevops.Client
}

func NewClient(ctx context.Context, connection *azuredevops.Connection) Client {
	client := connection.GetClientByUrl(connection.BaseUrl)
	return &ClientImpl{
		Client: *client,
	}
}

// Arguments for the ListSecurityRoleDefinitions function
type ListSecurityRoleDefinitionsArgs struct {
	Scope *string
}

func (client *ClientImpl) ListSecurityRoleDefinitions(ctx context.Context, args *ListSecurityRoleDefinitionsArgs) (*[]SecurityRoleDefinition, error) {
	routeValues := make(map[string]string)
	if args == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	if args.Scope == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Scope"}
	}
	routeValues["scopeId"] = *args.Scope

	queryParams := url.Values{}

	locationId := uuid.MustParse("f4cc9a86-453c-48d2-b44d-d3bd5c105f4f")
	resp, err := client.Client.Send(ctx, http.MethodGet, locationId, "7.1-preview.1", routeValues, queryParams, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue []SecurityRoleDefinition
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}

// Arguments for the ListSecurityRoleAssignmentsArgs function
type ListSecurityRoleAssignmentsArgs struct {
	Scope      *string
	ResourceId *string
}

func (client *ClientImpl) ListSecurityRoleAssignments(ctx context.Context, args *ListSecurityRoleAssignmentsArgs) (*[]SecurityRoleAssignment, error) {
	routeValues := make(map[string]string)
	if args == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	if args.Scope == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Scope"}
	}
	if args.ResourceId == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.ResourceId"}
	}

	routeValues["scopeId"] = *args.Scope
	routeValues["resource"] = "roleassignments"
	routeValues["resourceId"] = *args.ResourceId

	queryParams := url.Values{}

	locationId := uuid.MustParse("9461c234-c84c-4ed2-b918-2f0f92ad0a35")
	resp, err := client.Client.Send(ctx, http.MethodGet, locationId, "7.1-preview.1", routeValues, queryParams, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue []SecurityRoleAssignment
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)

	return &responseValue, err
}

// Arguments for the GetSecurityRoleAssignmentArgs function
type GetSecurityRoleAssignmentArgs struct {
	Scope      *string
	ResourceId *string
	IdentityId *uuid.UUID
}

// GetSecurityRoleAssignment returns the role assignment of one identity on a
// resource. The service's per-identity route does not filter (it returns the
// full list whatever identity is given), so the resource's assignments are
// listed and matched on identity id (case-insensitively; an explicit assignment
// wins over an inherited row). When the identity has no assignment the error
// wraps ErrAssignmentNotFound.
func (client *ClientImpl) GetSecurityRoleAssignment(ctx context.Context, args *GetSecurityRoleAssignmentArgs) (*SecurityRoleAssignment, error) {
	if args == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	if args.Scope == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Scope"}
	}
	if args.ResourceId == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.ResourceId"}
	}
	if args.IdentityId == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.IdentityId"}
	}

	assignments, err := client.ListSecurityRoleAssignments(ctx, &ListSecurityRoleAssignmentsArgs{
		Scope:      args.Scope,
		ResourceId: args.ResourceId,
	})
	if err != nil {
		return nil, err
	}

	var picked *SecurityRoleAssignment
	if assignments != nil {
		picked = pickAssignment(*assignments, *args.IdentityId)
	}
	if picked == nil {
		return nil, fmt.Errorf("%w: scope=%s resource_id=%s identity_id=%s", ErrAssignmentNotFound, *args.Scope, *args.ResourceId, args.IdentityId.String())
	}
	return picked, nil
}

// pickAssignment returns the assignment of an identity from a list, or nil when
// the identity has none. Identity ids are compared case-insensitively and rows
// without an identity are skipped: the API may return either casing and a
// partial row. An explicit assignment wins over an inherited row for the same
// identity.
func pickAssignment(assignments []SecurityRoleAssignment, identityID uuid.UUID) *SecurityRoleAssignment {
	var inherited *SecurityRoleAssignment
	for i := range assignments {
		assignment := assignments[i]
		if assignment.Identity == nil || assignment.Identity.ID == nil ||
			!strings.EqualFold(*assignment.Identity.ID, identityID.String()) {
			continue
		}
		if assignment.Access == nil || !strings.EqualFold(*assignment.Access, "inherited") {
			return &assignment
		}
		if inherited == nil {
			inherited = &assignment
		}
	}
	return inherited
}

// Arguments for the SetSecurityRoleAssignment function
type SetSecurityRoleAssignmentArgs struct {
	Scope      *string
	ResourceId *string
	IdentityId *uuid.UUID
	RoleName   *string
}

func (client *ClientImpl) SetSecurityRoleAssignment(ctx context.Context, args *SetSecurityRoleAssignmentArgs) error {
	if args == nil {
		return &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	if args.Scope == nil {
		return &azuredevops.ArgumentNilError{ArgumentName: "args.Scope"}
	}
	if args.ResourceId == nil {
		return &azuredevops.ArgumentNilError{ArgumentName: "args.ResourceId"}
	}
	if args.IdentityId == nil {
		return &azuredevops.ArgumentNilError{ArgumentName: "args.IdentityId"}
	}
	routeValues := make(map[string]string)
	resId := args.ResourceId

	routeValues["scopeId"] = *args.Scope
	routeValues["resource"] = "roleassignments"
	routeValues["resourceId"] = *resId

	bodyParams := []SetRoleAssignmentPayload{}
	bodyParams = append(bodyParams, SetRoleAssignmentPayload{
		UserID:   args.IdentityId,
		RoleName: args.RoleName,
	})

	body, marshalErr := json.Marshal(bodyParams)
	if marshalErr != nil {
		return marshalErr
	}

	locationId := uuid.MustParse("9461c234-c84c-4ed2-b918-2f0f92ad0a35")
	_, err := client.Client.Send(ctx, http.MethodPut, locationId, "7.1-preview.1", routeValues, nil, bytes.NewReader(body), "application/json", "", nil)
	if err != nil {
		return err
	}

	return nil
}

// Arguments for the SetSecurityRoleAssignment function
type DeleteSecurityRoleAssignmentArgs struct {
	Scope      *string
	ResourceId *string
	IdentityId *uuid.UUID
}

func (client *ClientImpl) DeleteSecurityRoleAssignment(ctx context.Context, args *DeleteSecurityRoleAssignmentArgs) error {
	if args == nil {
		return &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	if args.Scope == nil {
		return &azuredevops.ArgumentNilError{ArgumentName: "args.Scope"}
	}
	if args.ResourceId == nil {
		return &azuredevops.ArgumentNilError{ArgumentName: "args.ResourceId"}
	}
	if args.IdentityId == nil {
		return &azuredevops.ArgumentNilError{ArgumentName: "args.IdentityId"}
	}
	routeValues := make(map[string]string)
	resId := args.ResourceId

	routeValues["scopeId"] = *args.Scope
	routeValues["resource"] = "roleassignments"
	routeValues["resourceId"] = *resId

	bodyParams := []string{args.IdentityId.String()}

	body, marshalErr := json.Marshal(bodyParams)
	if marshalErr != nil {
		return marshalErr
	}

	locationId := uuid.MustParse("9461c234-c84c-4ed2-b918-2f0f92ad0a35")
	_, err := client.Client.Send(ctx, http.MethodPatch, locationId, "7.1-preview.1", routeValues, nil, bytes.NewReader(body), "application/json", "", nil)
	if err != nil {
		return err
	}

	return nil
}
