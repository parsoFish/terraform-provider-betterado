//go:build all || core

package core

import (
	"context"
	"testing"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func projectTemplateLookupWindow(t *testing.T, window time.Duration) {
	t.Helper()
	previous := projectProcessTemplateLookupTimeout
	projectProcessTemplateLookupTimeout = window
	t.Cleanup(func() { projectProcessTemplateLookupTimeout = previous })
}

// A process created a moment ago (a custom process of the work item tracking
// process resource) is not always in the list yet: the lookup waits for it.
func TestProjectProcessTemplateLookup_WaitsForANewProcess(t *testing.T) {
	r, m := newProjectResource(t)
	projectTemplateLookupWindow(t, 30*time.Second)

	agile, custom := "Agile", "test-acc-custom"
	gomock.InOrder(
		m.core.EXPECT().GetProcesses(gomock.Any(), gomock.Any()).
			Return(&[]core.Process{{Id: &testProcessID, Name: &agile}}, nil),
		m.core.EXPECT().GetProcesses(gomock.Any(), gomock.Any()).
			Return(&[]core.Process{{Id: &testProcessID, Name: &agile}, {Id: &testOperation, Name: &custom}}, nil),
	)

	id, err := lookupProcessTemplateID(context.Background(), r.client, "TEST-ACC-CUSTOM")
	require.NoError(t, err)
	assert.Equal(t, testOperation.String(), id)
}

// A name that never appears is an error, not an endless wait.
func TestProjectProcessTemplateLookup_UnknownNameFailsAfterTheWindow(t *testing.T) {
	r, m := newProjectResource(t)
	projectTemplateLookupWindow(t, 50*time.Millisecond)

	agile := "Agile"
	m.core.EXPECT().GetProcesses(gomock.Any(), gomock.Any()).
		Return(&[]core.Process{{Id: &testProcessID, Name: &agile}}, nil).MinTimes(1)

	_, err := lookupProcessTemplateID(context.Background(), r.client, "Missing")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "No process template found")
}

// A failure of the list call itself is returned at once.
func TestProjectProcessTemplateLookup_ListErrorIsNotRetried(t *testing.T) {
	r, m := newProjectResource(t)
	projectTemplateLookupWindow(t, 30*time.Second)

	m.core.EXPECT().GetProcesses(gomock.Any(), gomock.Any()).Return(nil, assert.AnError).Times(1)

	_, err := lookupProcessTemplateID(context.Background(), r.client, "Agile")
	require.ErrorIs(t, err, assert.AnError)
}
