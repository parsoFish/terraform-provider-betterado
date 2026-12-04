//go:build all || dashboardgroup

package dashboardgroup

import (
	"context"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRouteValuesFor(t *testing.T) {
	project, team, empty := "p", "t", ""

	values, err := routeValuesFor(&project, &team)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"project": "p", "team": "t"}, values)

	for name, args := range map[string][2]*string{
		"no project":    {nil, &team},
		"empty project": {&empty, &team},
		"no team":       {&project, nil},
		"empty team":    {&project, &empty},
	} {
		_, err := routeValuesFor(args[0], args[1])
		assert.Error(t, err, name)
	}
}

func TestReplaceDashboardGroupRejectsNilGroupBeforeAnyRequest(t *testing.T) {
	project, team := "p", "t"
	c := &ClientImpl{}

	_, err := c.ReplaceDashboardGroup(context.Background(), ReplaceDashboardGroupArgs{Project: &project, Team: &team})
	require.Error(t, err)

	_, err = c.ReplaceDashboardGroup(context.Background(), ReplaceDashboardGroupArgs{Group: &dashboard.DashboardGroup{}, Team: &team})
	require.Error(t, err)

	_, err = c.GetDashboardGroup(context.Background(), GetDashboardGroupArgs{Project: &project})
	require.Error(t, err)
}
