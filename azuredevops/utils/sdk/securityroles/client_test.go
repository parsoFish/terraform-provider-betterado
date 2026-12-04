//go:build all || securityroles

package securityroles

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testAssignmentsBody = `{"count":3,"value":[
	  {"identity":{"id":"AAAAAAAA-0000-0000-0000-000000000001","displayName":"one","uniqueName":"one@x"},"role":{"name":"Reader","scope":"s"},"access":"assigned","accessDisplayName":"Assigned"},
	  {"role":{"name":"Orphan"},"access":"inherited"},
	  {"identity":{"displayName":"no id"},"role":{"name":"NoId"}}
	]}`
	locationsBody = `{"count":1,"value":[{"id":"9461c234-c84c-4ed2-b918-2f0f92ad0a35","area":"securityroles","resourceName":"roleassignments","routeTemplate":"_apis/{area}/scopes/{scopeId}/{resource}/resources/{resourceId}/{identityId}","resourceVersion":1,"minVersion":"2.2","maxVersion":"7.2","releasedVersion":"0.0"}]}`
)

// newTestClient serves the resource-location document plus a fixed assignments
// body and returns a Client talking to it.
func newTestClient(t *testing.T, assignmentsBody string) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodOptions:
			_, _ = w.Write([]byte(locationsBody))
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/roleassignments/resources/"):
			_, _ = w.Write([]byte(assignmentsBody))
		default:
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusTeapot)
		}
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL))
}

func getArgs(id string) *GetSecurityRoleAssignmentArgs {
	scope, res := "distributedtask.serviceendpointrole", "proj"
	u := uuid.MustParse(id)
	return &GetSecurityRoleAssignmentArgs{Scope: &scope, ResourceId: &res, IdentityId: &u}
}

func TestGetSecurityRoleAssignment_MatchesIdentityCaseInsensitively(t *testing.T) {
	c := newTestClient(t, testAssignmentsBody)
	got, err := c.GetSecurityRoleAssignment(context.Background(), getArgs("aaaaaaaa-0000-0000-0000-000000000001"))
	require.NoError(t, err)
	require.NotNil(t, got.Role)
	assert.Equal(t, "Reader", *got.Role.Name)
}

// Entries with a missing identity or identity id must be skipped, not
// dereferenced (previously a nil-pointer panic).
func TestGetSecurityRoleAssignment_SkipsEntriesWithoutIdentity(t *testing.T) {
	c := newTestClient(t, testAssignmentsBody)
	assert.NotPanics(t, func() {
		_, err := c.GetSecurityRoleAssignment(context.Background(), getArgs("bbbbbbbb-0000-0000-0000-000000000002"))
		assert.Error(t, err)
	})
}

// No matching identity must be an explicit not-found signal, not a zero value.
func TestGetSecurityRoleAssignment_NotFound(t *testing.T) {
	for name, body := range map[string]string{
		"other identities only": testAssignmentsBody,
		"empty list":            `{"count":0,"value":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			c := newTestClient(t, body)
			got, err := c.GetSecurityRoleAssignment(context.Background(), getArgs("bbbbbbbb-0000-0000-0000-000000000002"))
			assert.Nil(t, got)
			require.Error(t, err)
			assert.True(t, errors.Is(err, ErrAssignmentNotFound), "got %v", err)
		})
	}
}

func TestGetSecurityRoleAssignment_RejectsNilArguments(t *testing.T) {
	c := newTestClient(t, testAssignmentsBody)
	full := getArgs("aaaaaaaa-0000-0000-0000-000000000001")
	cases := map[string]*GetSecurityRoleAssignmentArgs{
		"args":        nil,
		"scope":       {ResourceId: full.ResourceId, IdentityId: full.IdentityId},
		"resource id": {Scope: full.Scope, IdentityId: full.IdentityId},
		"identity id": {Scope: full.Scope, ResourceId: full.ResourceId},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			assert.NotPanics(t, func() {
				_, err := c.GetSecurityRoleAssignment(context.Background(), args)
				var nilErr *azuredevops.ArgumentNilError
				assert.True(t, errors.As(err, &nilErr), "got %v", err)
			})
		})
	}
}

func TestListSecurityRoleAssignments_RejectsNilArguments(t *testing.T) {
	c := newTestClient(t, testAssignmentsBody)
	scope := "s"
	for name, args := range map[string]*ListSecurityRoleAssignmentsArgs{
		"args":        nil,
		"scope":       {ResourceId: &scope},
		"resource id": {Scope: &scope},
	} {
		t.Run(name, func(t *testing.T) {
			assert.NotPanics(t, func() {
				_, err := c.ListSecurityRoleAssignments(context.Background(), args)
				assert.Error(t, err)
			})
		})
	}
}

func TestListSecurityRoleDefinitions_RejectsNilScope(t *testing.T) {
	c := newTestClient(t, testAssignmentsBody)
	assert.NotPanics(t, func() {
		_, err := c.ListSecurityRoleDefinitions(context.Background(), &ListSecurityRoleDefinitionsArgs{})
		assert.Error(t, err)
	})
}

func TestSetAndDeleteSecurityRoleAssignment_RejectNilArguments(t *testing.T) {
	c := newTestClient(t, testAssignmentsBody)
	scope, res := "s", "r"
	assert.NotPanics(t, func() {
		assert.Error(t, c.SetSecurityRoleAssignment(context.Background(), nil))
		assert.Error(t, c.SetSecurityRoleAssignment(context.Background(), &SetSecurityRoleAssignmentArgs{Scope: &scope, ResourceId: &res}))
		assert.Error(t, c.DeleteSecurityRoleAssignment(context.Background(), nil))
		assert.Error(t, c.DeleteSecurityRoleAssignment(context.Background(), &DeleteSecurityRoleAssignmentArgs{Scope: &scope, ResourceId: &res}))
	})
}
