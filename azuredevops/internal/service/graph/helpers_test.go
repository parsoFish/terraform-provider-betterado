//go:build all || graph

package graph

import (
	"context"
	"errors"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	domainOrgGroup     = "vstfs:///Framework/IdentityDomain/aaaa"
	domainGenericGroup = "vstfs:///Framework/Generic/aaaa"
	domainProjectGroup = "vstfs:///Classification/TeamProject/bbbb"
	domainEntraGroup   = "11111111-aaaa-bbbb-cccc-222222222222"
	domainADGroup      = "S-1-5-21-1-2-3"
)

func groupInDomain(name string, domain *string) graph.GraphGroup {
	return graph.GraphGroup{
		DisplayName: converter.String(name),
		Descriptor:  converter.String("vssgp." + name),
		Domain:      domain,
	}
}

func listing(t *testing.T, groups ...graph.GraphGroup) (*client.AggregatedClient, *azdosdkmocks.MockGraphClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockGraphClient(gomock.NewController(t))
	mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(&graph.PagedGraphGroups{GraphGroups: &groups}, nil)
	return &client.AggregatedClient{GraphClient: mock}, mock
}

func names(groups *[]graph.GraphGroup) []string {
	out := []string{}
	for _, g := range *groups {
		out = append(out, *g.DisplayName)
	}
	return out
}

// graph-025: organisation-scope listing keeps every group that is not a project
// group, whatever its origin.
func TestGetGroupsForDescriptor_OrgScopeKeepsExternalGroups(t *testing.T) {
	c, _ := listing(
		t,
		groupInDomain("org", converter.String(domainOrgGroup)),
		groupInDomain("generic", converter.String(domainGenericGroup)),
		groupInDomain("entra", converter.String(domainEntraGroup)),
		groupInDomain("ad", converter.String(domainADGroup)),
		groupInDomain("project", converter.String(domainProjectGroup)),
	)

	groups, err := getGroupsForDescriptor(context.Background(), c, "")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"org", "generic", "entra", "ad"}, names(groups))
}

func TestGetGroupsForDescriptor_ProjectScopeKeepsOnlyProjectGroups(t *testing.T) {
	c, _ := listing(
		t,
		groupInDomain("org", converter.String(domainOrgGroup)),
		groupInDomain("entra", converter.String(domainEntraGroup)),
		groupInDomain("project", converter.String(domainProjectGroup)),
	)

	groups, err := getGroupsForDescriptor(context.Background(), c, "vssgp.project-scope")
	require.NoError(t, err)
	assert.Equal(t, []string{"project"}, names(groups))
}

// graph-024: a group without a domain is skipped in both scopes instead of
// panicking on the dereference.
func TestGetGroupsForDescriptor_NilDomainIsSkipped(t *testing.T) {
	for _, scope := range []string{"", "vssgp.project-scope"} {
		c, _ := listing(
			t,
			groupInDomain("no-domain", nil),
			groupInDomain("project", converter.String(domainProjectGroup)),
			groupInDomain("org", converter.String(domainOrgGroup)),
		)
		require.NotPanics(t, func() {
			groups, err := getGroupsForDescriptor(context.Background(), c, scope)
			require.NoError(t, err)
			assert.NotContains(t, names(groups), "no-domain", "scope %q", scope)
		}, "scope %q", scope)
	}
}

func TestGetGroupsForDescriptor_FollowsContinuationTokens(t *testing.T) {
	mock := azdosdkmocks.NewMockGraphClient(gomock.NewController(t))
	first := []graph.GraphGroup{groupInDomain("a", converter.String(domainOrgGroup))}
	second := []graph.GraphGroup{groupInDomain("b", converter.String(domainEntraGroup))}
	gomock.InOrder(
		mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(&graph.PagedGraphGroups{GraphGroups: &first, ContinuationToken: &[]string{"next"}}, nil),
		mock.EXPECT().ListGroups(gomock.Any(), graph.ListGroupsArgs{ContinuationToken: converter.String("next")}).Return(&graph.PagedGraphGroups{GraphGroups: &second}, nil),
	)
	c := &client.AggregatedClient{GraphClient: mock}

	groups, err := getGroupsForDescriptor(context.Background(), c, "")
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b"}, names(groups))
}

func TestGetGroupsForDescriptor_ListErrorIsReturned(t *testing.T) {
	mock := azdosdkmocks.NewMockGraphClient(gomock.NewController(t))
	mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(nil, errors.New("list failed"))
	c := &client.AggregatedClient{GraphClient: mock}

	_, err := getGroupsForDescriptor(context.Background(), c, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "list failed")
}

// graph-024: selectGroup tolerates groups without a display name.
func TestSelectGroup(t *testing.T) {
	groups := []graph.GraphGroup{
		{Descriptor: converter.String("vssgp.nameless")},
		groupInDomain("Readers", converter.String(domainOrgGroup)),
	}

	require.NotPanics(t, func() {
		got := selectGroup(&groups, "readers")
		require.NotNil(t, got)
		assert.Equal(t, "vssgp.Readers", *got.Descriptor, "match is case-insensitive and skips the nameless group")
	})
	assert.Nil(t, selectGroup(&groups, "missing"))
	assert.Nil(t, selectGroup(nil, "Readers"))
}

func TestGroupInScope(t *testing.T) {
	cases := []struct {
		name    string
		domain  *string
		project string
		want    bool
	}{
		{"nil domain, org", nil, "", false},
		{"nil domain, project", nil, "p", false},
		{"identity domain, org", converter.String(domainOrgGroup), "", true},
		{"entra, org", converter.String(domainEntraGroup), "", true},
		{"project group, org", converter.String(domainProjectGroup), "", false},
		{"project group, project", converter.String(domainProjectGroup), "p", true},
		{"project group, mixed case, project", converter.String("VSTFS:///CLASSIFICATION/TEAMPROJECT/x"), "p", true},
		{"identity domain, project", converter.String(domainOrgGroup), "p", false},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, groupInScope(groupInDomain("g", c.domain), c.project), c.name)
	}
}

func TestGroupReadParents(t *testing.T) {
	mock := azdosdkmocks.NewMockGraphClient(gomock.NewController(t))
	mock.EXPECT().ListMemberships(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graph.ListMembershipsArgs) (*[]graph.GraphMembership, error) {
			assert.Equal(t, graph.GraphTraversalDirectionValues.Up, *args.Direction)
			assert.Equal(t, 1, *args.Depth)
			return &[]graph.GraphMembership{
				{ContainerDescriptor: converter.String("vssgp.a")},
				{MemberDescriptor: converter.String("vssgp.no-container")},
			}, nil
		},
	)
	c := &client.AggregatedClient{GraphClient: mock}

	parents, err := groupReadParents(context.Background(), "vssgp.child", c)
	require.NoError(t, err)
	assert.Equal(t, []string{"vssgp.a"}, parents)

	mock.EXPECT().ListMemberships(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	_, err = groupReadParents(context.Background(), "vssgp.child", c)
	require.Error(t, err)
}
