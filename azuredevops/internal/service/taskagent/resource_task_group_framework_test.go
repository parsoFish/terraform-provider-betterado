//go:build all || resource_task_group_framework

package taskagent

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTaskGroupFramework_UpgradeState verifies that UpgradeState() returns a map with
// exactly one entry keyed at version 0.
func TestTaskGroupFramework_UpgradeState(t *testing.T) {
	ctx := context.Background()
	r := &TaskGroupResource{}

	upgraders := r.UpgradeState(ctx)
	require.Len(t, upgraders, 1, "UpgradeState must return exactly one upgrader")
	_, ok := upgraders[0]
	assert.True(t, ok, "UpgradeState map must contain key 0")
}

// TestTaskGroupFramework_SchemaVersion verifies that Schema() declares Version 1.
func TestTaskGroupFramework_SchemaVersion(t *testing.T) {
	ctx := context.Background()
	r := &TaskGroupResource{}

	resp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError(), "Schema() must not error: %s", resp.Diagnostics)
	assert.Equal(t, int64(1), resp.Schema.Version, "Schema.Version must be 1")
}
