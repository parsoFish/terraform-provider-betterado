//go:build all || securityroles

package securityroles

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func str(s string) *string { return &s }

func row(id, role, access string) SecurityRoleAssignment {
	return SecurityRoleAssignment{
		Identity: &SecurityRoleIdentity{ID: str(id)},
		Role:     &SecurityRoleDefinition{Name: str(role)},
		Access:   str(access),
	}
}

func TestPickAssignment(t *testing.T) {
	id := uuid.MustParse("1b1c1d1e-aaaa-4bbb-8ccc-0123456789ab")

	t.Run("none", func(t *testing.T) {
		assert.Nil(t, pickAssignment(nil, id))
		assert.Nil(t, pickAssignment([]SecurityRoleAssignment{row("2b1c1d1e-aaaa-4bbb-8ccc-0123456789ab", "Reader", "assigned")}, id))
	})

	t.Run("rows without an identity are skipped, not dereferenced", func(t *testing.T) {
		rows := []SecurityRoleAssignment{{}, {Identity: &SecurityRoleIdentity{}}, row(id.String(), "Reader", "assigned")}
		got := pickAssignment(rows, id)
		require.NotNil(t, got)
		assert.Equal(t, "Reader", *got.Role.Name)
	})

	t.Run("identity id is matched case-insensitively", func(t *testing.T) {
		got := pickAssignment([]SecurityRoleAssignment{row("1B1C1D1E-AAAA-4BBB-8CCC-0123456789AB", "Reader", "assigned")}, id)
		assert.NotNil(t, got)
	})

	t.Run("explicit wins over inherited in either order", func(t *testing.T) {
		for _, rows := range [][]SecurityRoleAssignment{
			{row(id.String(), "Reader", "inherited"), row(id.String(), "User", "assigned")},
			{row(id.String(), "User", "assigned"), row(id.String(), "Reader", "inherited")},
		} {
			got := pickAssignment(rows, id)
			require.NotNil(t, got)
			assert.Equal(t, "User", *got.Role.Name)
		}
	})

	t.Run("inherited alone is returned so the caller can tell", func(t *testing.T) {
		got := pickAssignment([]SecurityRoleAssignment{row(id.String(), "Reader", "inherited")}, id)
		require.NotNil(t, got)
		assert.Equal(t, "inherited", *got.Access)
	})
}
