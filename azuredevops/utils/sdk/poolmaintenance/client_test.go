//go:build all || resource_agent_pool_maintenance_definition

package poolmaintenance

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const poolMaintenanceLocations = `{"count":1,"value":[{"id":"80572e16-58f0-4419-ac07-d19fde32195c","area":"distributedtask","resourceName":"maintenancedefinitions","routeTemplate":"_apis/{area}/pools/{poolId}/{resource}/{definitionId}","resourceVersion":1,"minVersion":"3.2","maxVersion":"7.2","releasedVersion":"0.0"}]}`

type poolMaintenanceRequest struct {
	method, path, body string
}

// newPoolMaintenanceTestClient serves the location document and answers every
// other request with status and body, recording the requests.
func newPoolMaintenanceTestClient(t *testing.T, status int, body string) (Client, *[]poolMaintenanceRequest) {
	t.Helper()
	var seen []poolMaintenanceRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(poolMaintenanceLocations))
			return
		}
		raw, _ := io.ReadAll(r.Body)
		seen = append(seen, poolMaintenanceRequest{method: r.Method, path: r.URL.Path, body: string(raw)})
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL)), &seen
}

func TestPoolMaintenanceClient_ListGetAddUpdateDelete(t *testing.T) {
	ctx := context.Background()

	c, seen := newPoolMaintenanceTestClient(t, http.StatusOK, `{"count":1,"value":[{"id":4,"enabled":true}]}`)
	list, err := c.ListMaintenanceDefinitions(ctx, 7)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, 4, *list[0].Id)
	assert.Equal(t, http.MethodGet, (*seen)[0].method)
	assert.True(t, strings.HasSuffix((*seen)[0].path, "/pools/7/maintenancedefinitions"), (*seen)[0].path)

	c, seen = newPoolMaintenanceTestClient(t, http.StatusOK, `{"id":4,"enabled":true,"jobTimeoutInMinutes":30,"scheduleSetting":{"daysToBuild":"monday, friday","startHours":3,"timeZoneId":"UTC"}}`)
	got, err := c.GetMaintenanceDefinition(ctx, 7, 4)
	require.NoError(t, err)
	assert.Equal(t, 30, *got.JobTimeoutInMinutes)
	assert.Equal(t, Monday|Friday, *got.ScheduleSetting.DaysToBuild)
	assert.True(t, strings.HasSuffix((*seen)[0].path, "/pools/7/maintenancedefinitions/4"), (*seen)[0].path)

	enabled := true
	c, seen = newPoolMaintenanceTestClient(t, http.StatusOK, `{"id":5,"enabled":true}`)
	added, err := c.AddMaintenanceDefinition(ctx, 7, &Definition{Enabled: &enabled})
	require.NoError(t, err)
	assert.Equal(t, 5, *added.Id)
	assert.Equal(t, http.MethodPost, (*seen)[0].method)
	assert.JSONEq(t, `{"enabled":true}`, (*seen)[0].body)

	c, seen = newPoolMaintenanceTestClient(t, http.StatusOK, `{"id":5,"enabled":true}`)
	updated, err := c.UpdateMaintenanceDefinition(ctx, 7, 5, &Definition{Enabled: &enabled})
	require.NoError(t, err)
	assert.Equal(t, 5, *updated.Id)
	assert.Equal(t, http.MethodPut, (*seen)[0].method)
	assert.True(t, strings.HasSuffix((*seen)[0].path, "/pools/7/maintenancedefinitions/5"), (*seen)[0].path)

	c, seen = newPoolMaintenanceTestClient(t, http.StatusNoContent, ``)
	require.NoError(t, c.DeleteMaintenanceDefinition(ctx, 7, 5))
	assert.Equal(t, http.MethodDelete, (*seen)[0].method)
}

func TestPoolMaintenanceClient_NilDefinitionIsRejected(t *testing.T) {
	c, _ := newPoolMaintenanceTestClient(t, http.StatusOK, `{}`)
	_, err := c.AddMaintenanceDefinition(context.Background(), 7, nil)
	assert.Error(t, err)
	_, err = c.UpdateMaintenanceDefinition(context.Background(), 7, 5, nil)
	assert.Error(t, err)
}

func TestPoolMaintenanceClient_NullBodyIsNotFound(t *testing.T) {
	// The service answers an unknown definition id with 200 and a null body.
	c, _ := newPoolMaintenanceTestClient(t, http.StatusOK, `null`)
	_, err := c.GetMaintenanceDefinition(context.Background(), 7, 4)
	require.Error(t, err)
	assert.True(t, IsNotFound(err))
	assert.ErrorIs(t, err, ErrNotFound)
}

func TestPoolMaintenanceClient_NotFoundIsRecognised(t *testing.T) {
	c, _ := newPoolMaintenanceTestClient(t, http.StatusNotFound, `{"message":"gone"}`)
	_, err := c.GetMaintenanceDefinition(context.Background(), 7, 4)
	require.Error(t, err)
	assert.True(t, IsNotFound(err))

	c, _ = newPoolMaintenanceTestClient(t, http.StatusBadRequest, `{"message":"bad"}`)
	_, err = c.GetMaintenanceDefinition(context.Background(), 7, 4)
	require.Error(t, err)
	assert.False(t, IsNotFound(err))
}

func TestPoolMaintenanceDays_JSON(t *testing.T) {
	cases := map[string]struct {
		json string
		want Days
		fail bool
	}{
		"number":      {json: `18`, want: Tuesday | Friday},
		"zero":        {json: `0`, want: 0},
		"all":         {json: `127`, want: AllDays},
		"string":      {json: `"monday, friday"`, want: Monday | Friday},
		"string all":  {json: `"all"`, want: AllDays},
		"string none": {json: `"none"`, want: 0},
		"too big":     {json: `128`, fail: true},
		"negative":    {json: `-1`, fail: true},
		"bad name":    {json: `"monday, someday"`, fail: true},
		"bad type":    {json: `true`, fail: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var got Days
			err := json.Unmarshal([]byte(tc.json), &got)
			if tc.fail {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
	out, err := json.Marshal(Monday | Sunday)
	require.NoError(t, err)
	assert.Equal(t, `65`, string(out), "flags are written as a number")
}

func TestPoolMaintenanceDays_Names(t *testing.T) {
	assert.Equal(t, []string{}, Days(0).Names())
	assert.Equal(t, DayNames, AllDays.Names())
	assert.Equal(t, []string{"monday", "friday"}, (Monday | Friday).Names())

	days, err := DaysFromNames([]string{"Sunday", "monday", "monday"})
	require.NoError(t, err)
	assert.Equal(t, Sunday|Monday, days)
	_, err = DaysFromNames([]string{"someday"})
	assert.Error(t, err)
}
