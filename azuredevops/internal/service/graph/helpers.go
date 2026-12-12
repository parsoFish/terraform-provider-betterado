// Package graph provides Azure DevOps Graph API resources and data sources.
// This file contains shared helper functions of the graph resources and data sources.
package graph

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// ---------------------------------------------------------------------------
// Group lookup helpers
// ---------------------------------------------------------------------------

// getProjectDescriptor returns the graph descriptor for a project by its UUID.
// If projectID is empty, an empty string is returned (indicating collection scope).
func getProjectDescriptor(ctx context.Context, clients *client.AggregatedClient, projectID string) (string, error) {
	if projectID == "" {
		return "", nil
	}

	projectUUID, err := uuid.Parse(projectID)
	if err != nil {
		return "", err
	}

	descriptor, err := clients.GraphClient.GetDescriptor(ctx, graph.GetDescriptorArgs{StorageKey: &projectUUID})
	if err != nil {
		return "", err
	}

	return *descriptor.Value, nil
}

// getGroupsForDescriptor fetches all groups under the given project descriptor
// (or all collection-level groups when projectDescriptor is empty).
func getGroupsForDescriptor(ctx context.Context, clients *client.AggregatedClient, projectDescriptor string) (*[]graph.GraphGroup, error) {
	return getGroupsForDescriptorOfTypes(ctx, clients, projectDescriptor, nil)
}

// getGroupsForDescriptorOfTypes is getGroupsForDescriptor restricted to the
// given subject types (nil: every type). The service applies the filter after
// it pages, so a page can be empty and still carry a continuation token; every
// page is requested with the same filter.
func getGroupsForDescriptorOfTypes(ctx context.Context, clients *client.AggregatedClient, projectDescriptor string, subjectTypes *[]string) (*[]graph.GraphGroup, error) {
	var groups []graph.GraphGroup
	var currentToken string

	for hasMore := true; hasMore; {
		newGroups, latestToken, err := getGroupsWithContinuationToken(ctx, clients, projectDescriptor, subjectTypes, currentToken)
		currentToken = latestToken
		if err != nil {
			return nil, err
		}

		if newGroups != nil {
			for _, grp := range *newGroups {
				if groupInScope(grp, projectDescriptor) {
					groups = append(groups, grp)
				}
			}
		}
		hasMore = currentToken != ""
	}

	return &groups, nil
}

// teamProjectDomainPrefix is the (lower-case) domain prefix of every group that
// belongs to a project.
const teamProjectDomainPrefix = "vstfs:///classification/teamproject/"

// groupInScope reports whether grp belongs to the scope being listed. With a
// project descriptor only project groups qualify. With none (organisation
// scope) every group that is not a project group qualifies, whatever its
// origin: the domain of an AAD group is the tenant id and the domain of an AD
// group is the AD domain, so they cannot be recognised by a vstfs prefix.
func groupInScope(grp graph.GraphGroup, projectDescriptor string) bool {
	if grp.Domain == nil {
		return false
	}
	isProjectGroup := strings.HasPrefix(strings.ToLower(*grp.Domain), teamProjectDomainPrefix)
	if projectDescriptor == "" {
		return !isProjectGroup
	}
	return isProjectGroup
}

// getGroupsWithContinuationToken fetches one page of groups from the API.
func getGroupsWithContinuationToken(ctx context.Context, clients *client.AggregatedClient, projectDescriptor string, subjectTypes *[]string, continuationToken string) (*[]graph.GraphGroup, string, error) {
	args := graph.ListGroupsArgs{SubjectTypes: subjectTypes}
	if projectDescriptor != "" {
		args.ScopeDescriptor = &projectDescriptor
	}
	if continuationToken != "" {
		args.ContinuationToken = &continuationToken
	}

	response, err := clients.GraphClient.ListGroups(ctx, args)
	if err != nil {
		return nil, "", err
	}

	if response.ContinuationToken != nil && len(*response.ContinuationToken) > 1 {
		return nil, "", fmt.Errorf("Expected at most 1 continuation token, but found %d", len(*response.ContinuationToken))
	}

	var newToken string
	if response.ContinuationToken != nil && len(*response.ContinuationToken) > 0 {
		newToken = (*response.ContinuationToken)[0]
	}

	return response.GraphGroups, newToken, nil
}

// selectGroup finds the first group whose display name case-insensitively matches groupName.
func selectGroup(groups *[]graph.GraphGroup, groupName string) *graph.GraphGroup {
	if groups == nil {
		return nil
	}
	for i := range *groups {
		group := &(*groups)[i]
		if group.DisplayName != nil && strings.EqualFold(*group.DisplayName, groupName) {
			return group
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Group membership helpers
// ---------------------------------------------------------------------------

// applyMembershipUpdate applies a membership delta: removes memberships first,
// then adds new ones.
func applyMembershipUpdate(ctx context.Context, clients *client.AggregatedClient, toAdd *[]graph.GraphMembership, toRemove *[]graph.GraphMembership) error {
	if toRemove != nil && len(*toRemove) > 0 {
		err := removeMembers(ctx, clients, toRemove)
		if err != nil {
			return fmt.Errorf("Removing group memberships during update: %+v", err)
		}
	}

	if toAdd != nil && len(*toAdd) > 0 {
		err := addMembers(ctx, clients, toAdd)
		if err != nil {
			return fmt.Errorf("Adding group memberships during update: %+v", err)
		}
	}
	return nil
}

// addMembers adds each membership to a group via the AzDO REST API.
func addMembers(ctx context.Context, clients *client.AggregatedClient, memberships *[]graph.GraphMembership) error {
	if memberships != nil {
		for _, membership := range *memberships {
			_, err := clients.GraphClient.AddMembership(ctx, graph.AddMembershipArgs{
				SubjectDescriptor:   membership.MemberDescriptor,
				ContainerDescriptor: membership.ContainerDescriptor,
			})
			if err != nil {
				return fmt.Errorf("Error adding member %s to group %s: %+v",
					converter.ToString(membership.MemberDescriptor, "nil"),
					converter.ToString(membership.ContainerDescriptor, "nil"),
					err)
			}
		}
	}
	return nil
}

// removeMembers removes each membership from a group via the AzDO REST API.
func removeMembers(ctx context.Context, clients *client.AggregatedClient, memberships *[]graph.GraphMembership) error {
	if memberships != nil {
		for _, membership := range *memberships {
			err := clients.GraphClient.RemoveMembership(ctx, graph.RemoveMembershipArgs{
				SubjectDescriptor:   membership.MemberDescriptor,
				ContainerDescriptor: membership.ContainerDescriptor,
			})
			if err != nil {
				return fmt.Errorf("Error removing member from group: %+v", err)
			}
		}
	}
	return nil
}

// getGroupMemberships returns the current direct memberships of a group.
func getGroupMemberships(ctx context.Context, clients *client.AggregatedClient, groupDescriptor string) (*[]graph.GraphMembership, error) {
	return clients.GraphClient.ListMemberships(ctx, graph.ListMembershipsArgs{
		SubjectDescriptor: &groupDescriptor,
		Direction:         &graph.GraphTraversalDirectionValues.Down,
		Depth:             converter.Int(1),
	})
}

// ---------------------------------------------------------------------------
// Group resource helpers
// ---------------------------------------------------------------------------

// groupReadMembers returns the current direct members of a group, returned as
// GraphMembership entries with ContainerDescriptor set.
func groupReadMembers(ctx context.Context, groupDescriptor string, clients *client.AggregatedClient) (*[]graph.GraphMembership, error) {
	actualMembers, err := clients.GraphClient.ListMemberships(ctx, graph.ListMembershipsArgs{
		SubjectDescriptor: &groupDescriptor,
		Direction:         &graph.GraphTraversalDirectionValues.Down,
		Depth:             converter.Int(1),
	})
	if err != nil {
		return nil, fmt.Errorf("Reading group memberships: %+v", err)
	}

	members := make([]graph.GraphMembership, len(*actualMembers))
	for i, membership := range *actualMembers {
		members[i] = graph.GraphMembership{
			ContainerDescriptor: &groupDescriptor,
			MemberDescriptor:    membership.MemberDescriptor,
		}
	}

	return &members, nil
}

// groupReadParents returns the descriptors of the groups the given group is a
// direct member of.
func groupReadParents(ctx context.Context, groupDescriptor string, clients *client.AggregatedClient) ([]string, error) {
	memberships, err := clients.GraphClient.ListMemberships(ctx, graph.ListMembershipsArgs{
		SubjectDescriptor: &groupDescriptor,
		Direction:         &graph.GraphTraversalDirectionValues.Up,
		Depth:             converter.Int(1),
	})
	if err != nil {
		return nil, fmt.Errorf("Reading parent group memberships: %+v", err)
	}
	parents := []string{}
	if memberships == nil {
		return parents, nil
	}
	for _, membership := range *memberships {
		if membership.ContainerDescriptor != nil {
			parents = append(parents, *membership.ContainerDescriptor)
		}
	}
	return parents, nil
}

// domain2ProjectID extracts the project UUID from an AzDO domain string.
// Returns empty string if the domain is not a TeamProject domain.
func domain2ProjectID(domain string) (projectID string) {
	if domain == "" {
		return ""
	}
	if !strings.HasPrefix(domain, "vstfs:///Classification/TeamProject") {
		return ""
	}
	return domain[36:]
}

// ---------------------------------------------------------------------------
// Service principal helpers
// ---------------------------------------------------------------------------

// getIdentityServicePrincipalsWithFilterValue fetches identity service principals
// matching the given search filter and filter value.
func getIdentityServicePrincipalsWithFilterValue(ctx context.Context, clients *client.AggregatedClient, searchFilter *string, filterValue string) (*[]identity.Identity, error) {
	return clients.IdentityClient.ReadIdentities(ctx, identity.ReadIdentitiesArgs{
		SearchFilter: searchFilter,
		FilterValue:  &filterValue,
	})
}

// flattenIdentityServicePrincipals reduces identity results to the fields needed
// for service principal selection.
func flattenIdentityServicePrincipals(servicePrincipals *[]identity.Identity) (*[]identity.Identity, error) {
	if servicePrincipals == nil || len(*servicePrincipals) == 0 {
		return nil, fmt.Errorf("Input Service Principals Parameter is nil")
	}
	results := make([]identity.Identity, 0)
	for _, servicePrincipal := range *servicePrincipals {
		if servicePrincipal.Descriptor == nil {
			return nil, fmt.Errorf("User Object does not contain an id")
		}
		results = append(results, identity.Identity{
			Id:                  servicePrincipal.Id,
			Descriptor:          servicePrincipal.Descriptor,
			ProviderDisplayName: servicePrincipal.ProviderDisplayName,
			SubjectDescriptor:   servicePrincipal.SubjectDescriptor,
		})
	}
	return &results, nil
}

// validateIdentityServicePrincipal selects the service principal named
// displayName. An identity whose ProviderDisplayName equals displayName
// (case-insensitive) wins over one that merely contains it, so "app" binds to
// "app" and not to an earlier "my-app-2"; only when no name matches exactly is
// the first identity whose name contains displayName returned.
func validateIdentityServicePrincipal(servicePrincipals *[]identity.Identity, displayName string) *identity.Identity {
	if servicePrincipals == nil || len(*servicePrincipals) == 0 {
		return nil
	}
	want := strings.ToLower(displayName)
	partial := -1
	for i, servicePrincipal := range *servicePrincipals {
		if servicePrincipal.ProviderDisplayName == nil {
			continue
		}
		name := strings.ToLower(*servicePrincipal.ProviderDisplayName)
		if name == want {
			return &(*servicePrincipals)[i]
		}
		if partial < 0 && strings.Contains(name, want) {
			partial = i
		}
	}
	if partial >= 0 {
		return &(*servicePrincipals)[partial]
	}
	return nil
}

// getServicePrincipal fetches a graph service principal by its descriptor.
func getServicePrincipal(ctx context.Context, clients *client.AggregatedClient, servicePrincipalDescriptor *string) (*graph.GraphServicePrincipal, error) {
	return clients.GraphClient.GetServicePrincipal(ctx, graph.GetServicePrincipalArgs{
		ServicePrincipalDescriptor: servicePrincipalDescriptor,
	})
}

// ---------------------------------------------------------------------------
// User helpers
// ---------------------------------------------------------------------------

// getUsersWithContinuationToken fetches one page of graph users, returning
// the users and the next continuation token (empty string when exhausted).
// scopeDescriptor, when not empty, lists the users of a project or collection
// scope instead of the default one.
func getUsersWithContinuationToken(ctx context.Context, clients *client.AggregatedClient, subjectTypes *[]string, scopeDescriptor, continuationToken string) ([]graph.GraphUser, string, error) {
	args := graph.ListUsersArgs{
		SubjectTypes: subjectTypes,
	}
	if scopeDescriptor != "" {
		args.ScopeDescriptor = &scopeDescriptor
	}
	if continuationToken != "" {
		args.ContinuationToken = &continuationToken
	}
	response, err := clients.GraphClient.ListUsers(ctx, args)
	if err != nil {
		return nil, "", fmt.Errorf("Listing users: %q", err)
	}
	if response == nil {
		return nil, "", nil
	}

	// The service signals "no more pages" with an absent, empty or blank token.
	nextToken := ""
	if response.ContinuationToken != nil && len(*response.ContinuationToken) > 0 {
		nextToken = (*response.ContinuationToken)[0]
	}

	if response.GraphUsers == nil {
		return nil, nextToken, nil
	}
	return *response.GraphUsers, nextToken, nil
}
