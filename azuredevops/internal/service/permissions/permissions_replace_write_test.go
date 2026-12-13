//go:build all || permissions

package permissions

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// permissionsReplaceService is the principal's entry on one token as the service keeps it. A write
// replaces the entry with the one posted; a read answers with the entry as it was before the write
// for the first staleReads reads after it.
type permissionsReplaceService struct {
	mu         sync.Mutex
	allow      int
	deny       int
	stale      *security.AccessControlEntry
	staleReads int
	// what the last write posted
	posted security.AccessControlEntry
	merge  bool
	writes int
	// reads counts the reads made after the last write
	readsAfterWrite int
}

func (s *permissionsReplaceService) entry() (int, int) {
	if s.stale != nil && s.staleReads > 0 {
		s.staleReads--
		return *s.stale.Allow, *s.stale.Deny
	}
	return s.allow, s.deny
}

// serve scripts the fakes to behave as permissionsReplaceService does.
func (f *permissionsReplaceFakes) serve(allow, deny, staleReads int) *permissionsReplaceService {
	service := &permissionsReplaceService{allow: allow, deny: deny, staleReads: staleReads}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ security.QueryAccessControlListsArgs) (*[]security.AccessControlList, error) {
			service.mu.Lock()
			defer service.mu.Unlock()
			service.readsAfterWrite++
			a, d := service.entry()
			return &[]security.AccessControlList{{AcesDictionary: &map[string]security.AccessControlEntry{
				permissionsReplaceTestDescriptor: {Descriptor: converter.String(permissionsReplaceTestDescriptor), Allow: &a, Deny: &d},
			}}}, nil
		}).AnyTimes()
	f.security.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, args security.SetAccessControlEntriesArgs) (*[]security.AccessControlEntry, error) {
			container := args.Container.(struct {
				Token                *string                        `json:"token,omitempty"`
				Merge                *bool                          `json:"merge,omitempty"`
				AccessControlEntries *[]security.AccessControlEntry `json:"accessControlEntries,omitempty"`
			})
			service.mu.Lock()
			defer service.mu.Unlock()
			// the entry before the write stays readable for the stale reads
			before := security.AccessControlEntry{Allow: converter.Int(service.allow), Deny: converter.Int(service.deny)}
			if service.staleReads > 0 {
				service.stale = &before
			}
			service.posted = (*container.AccessControlEntries)[0]
			service.merge = *container.Merge
			service.writes++
			service.readsAfterWrite = 0
			service.allow, service.deny = *service.posted.Allow, *service.posted.Deny
			return &[]security.AccessControlEntry{}, nil
		}).AnyTimes()
	return service
}

// permissionsReplaceWriters are the six resources that kept the principal's unnamed permissions with
// replace = true in 2.0.2. The scope is the token's attributes; a write must not need a lookup.
func permissionsReplaceWriters() []struct {
	name  string
	build func(c *client.AggregatedClient) resource.Resource
	scope map[string]attr.Value
} {
	project := types.StringValue(permissionsReplaceTestProject)
	return []struct {
		name  string
		build func(c *client.AggregatedClient) resource.Resource
		scope map[string]attr.Value
	}{
		{"secure_file", func(c *client.AggregatedClient) resource.Resource {
			return &scopedPermissionsResource{spec: secureFilePermissionsSpec(), client: c, pollInterval: time.Millisecond, pollTimeout: 5 * time.Second}
		}, map[string]attr.Value{"project_id": project, "secure_file_id": types.StringValue(permissionsReplaceTestUUID)}},
		{"task_group", func(c *client.AggregatedClient) resource.Resource {
			return &scopedPermissionsResource{spec: taskGroupPermissionsSpec(), client: c, pollInterval: time.Millisecond, pollTimeout: 5 * time.Second}
		}, map[string]attr.Value{"project_id": project, "task_group_id": types.StringValue(permissionsReplaceTestUUID)}},
		{"tfvc", func(c *client.AggregatedClient) resource.Resource {
			return &scopedPermissionsResource{spec: tfvcPermissionsSpec(), client: c}
		}, map[string]attr.Value{"project_id": project}},
		{"release_folder", func(c *client.AggregatedClient) resource.Resource {
			return &scopedPermissionsResource{spec: releaseFolderPermissionsSpec(), client: c, pollInterval: time.Millisecond, pollTimeout: 5 * time.Second}
		}, map[string]attr.Value{"project_id": project, "path": types.StringValue(releaseFolderPermissionsRootPath)}},
		{"environment", func(c *client.AggregatedClient) resource.Resource {
			r := NewEnvironmentPermissionsResource()
			permissionsReplaceConfigureQuietly(r, c)
			return r
		}, map[string]attr.Value{"project_id": project}},
		{"agent_pool", func(c *client.AggregatedClient) resource.Resource {
			r := NewAgentPoolPermissionsResource()
			permissionsReplaceConfigureQuietly(r, c)
			return r
		}, map[string]attr.Value{"project_id": project}},
	}
}

func permissionsReplaceConfigureQuietly(r resource.Resource, c *client.AggregatedClient) {
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(), resource.ConfigureRequest{ProviderData: c}, &resp)
}

// permissionsReplaceFastPolling shortens the wait loops that are package variables.
func permissionsReplaceFastPolling(t *testing.T) {
	t.Helper()
	oldTfvcInterval, oldTfvcTimeout := tfvcPermissionsPollInterval, tfvcPermissionsSyncTimeout
	oldScopedInterval, oldScopedTimeout := scopedPermissionsPollInterval, scopedPermissionsPollTimeout
	tfvcPermissionsPollInterval, tfvcPermissionsSyncTimeout = time.Millisecond, 5*time.Second
	scopedPermissionsPollInterval, scopedPermissionsPollTimeout = time.Millisecond, 5*time.Second
	t.Cleanup(func() {
		tfvcPermissionsPollInterval, tfvcPermissionsSyncTimeout = oldTfvcInterval, oldTfvcTimeout
		scopedPermissionsPollInterval, scopedPermissionsPollTimeout = oldScopedInterval, oldScopedTimeout
	})
}

func permissionsReplaceCreate(t *testing.T, r resource.Resource, scope map[string]attr.Value, replace bool, perms map[string]string) *resource.CreateResponse {
	t.Helper()
	sch := permissionsReplaceSchemaOf(t, r)
	elems := map[string]attr.Value{}
	for action, value := range perms {
		elems[action] = types.StringValue(value)
	}
	values := map[string]attr.Value{
		"principal":   types.StringValue(permissionsReplaceTestPrincipal),
		"permissions": types.MapValueMust(types.StringType, elems),
		"replace":     types.BoolValue(replace),
		"id":          types.StringUnknown(),
	}
	for name, value := range scope {
		values[name] = value
	}
	plan := permissionsReplacePlanOf(t, sch, values)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sch, Raw: permissionsReplaceNullState(sch).Raw}}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	return resp
}

// With replace = true the write starts from nothing, so the permissions the configuration does not name
// are cleared; with replace = false it starts from the entry the principal holds and keeps them.
func TestPermissionsReplaceWrite_theSixResourcesClearWhatTheConfigurationDoesNotName(t *testing.T) {
	permissionsReplaceFastPolling(t)
	for _, tc := range permissionsReplaceWriters() {
		t.Run(tc.name+"/replace clears", func(t *testing.T) {
			f := newPermissionsReplaceFakes(t)
			// the principal holds READ (named) and WRITE (not named)
			service := f.serve(permissionsReplaceBitRead|permissionsReplaceBitWrite, 0, 0)

			resp := permissionsReplaceCreate(t, tc.build(f.client), tc.scope, true, map[string]string{"GENERIC_READ": "allow"})

			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, 1, service.writes)
			assert.Equal(t, permissionsReplaceBitRead, *service.posted.Allow, "the unnamed permission is not in the entry that is written")
			assert.Equal(t, 0, *service.posted.Deny)
			assert.False(t, service.merge, "replace = true does not merge")
		})
		t.Run(tc.name+"/merge keeps", func(t *testing.T) {
			f := newPermissionsReplaceFakes(t)
			service := f.serve(permissionsReplaceBitRead|permissionsReplaceBitWrite, 0, 0)

			resp := permissionsReplaceCreate(t, tc.build(f.client), tc.scope, false, map[string]string{"GENERIC_READ": "allow"})

			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, permissionsReplaceBitRead|permissionsReplaceBitWrite, *service.posted.Allow, "the unnamed permission stays")
			assert.True(t, service.merge, "replace = false merges")
		})
	}
}

// A read straight after the write can still show the entry as it was: with replace = true the write is
// not trusted until the permissions the configuration does not name read as not set.
func TestPermissionsReplaceWrite_theSixResourcesWaitUntilTheUnnamedPermissionsAreGone(t *testing.T) {
	permissionsReplaceFastPolling(t)
	const staleReads = 3
	for _, tc := range permissionsReplaceWriters() {
		t.Run(tc.name, func(t *testing.T) {
			f := newPermissionsReplaceFakes(t)
			service := f.serve(permissionsReplaceBitRead|permissionsReplaceBitWrite, 0, staleReads)

			resp := permissionsReplaceCreate(t, tc.build(f.client), tc.scope, true, map[string]string{"GENERIC_READ": "allow"})

			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Greater(t, service.readsAfterWrite, staleReads, "the stale entry still holds the unnamed permission")
		})
	}
}

// Destroy keeps clearing only what the configuration named: the other permissions of the principal are not its.
func TestPermissionsReplaceWrite_aDeleteOnlyClearsTheNamedPermissions(t *testing.T) {
	permissionsReplaceFastPolling(t)
	for _, tc := range permissionsReplaceWriters() {
		t.Run(tc.name, func(t *testing.T) {
			f := newPermissionsReplaceFakes(t)
			service := f.serve(permissionsReplaceBitRead|permissionsReplaceBitWrite, 0, 0)
			r := tc.build(f.client)
			created := permissionsReplaceCreate(t, r, tc.scope, false, map[string]string{"GENERIC_READ": "allow"})
			require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)

			resp := resource.DeleteResponse{State: created.State}
			r.Delete(context.Background(), resource.DeleteRequest{State: created.State}, &resp)

			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, permissionsReplaceBitWrite, *service.posted.Allow, "only the named READ is cleared")
		})
	}
}

// secure_file, task_group and tfvc accept a value in any letter case; reading it back must not turn
// "Allow" into the service's "allow", or the plan shows a change on every run.
func TestPermissionsReplaceRead_aMixedCaseValueIsKeptOnRead(t *testing.T) {
	permissionsReplaceFastPolling(t)
	for _, tc := range permissionsReplaceWriters() {
		switch tc.name {
		case "secure_file", "task_group", "tfvc":
		default:
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			f := newPermissionsReplaceFakes(t)
			f.serve(0, 0, 0)
			r := tc.build(f.client)
			created := permissionsReplaceCreate(t, r, tc.scope, true, map[string]string{"GENERIC_READ": "Allow", "GENERIC_WRITE": "DENY"})
			require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)

			resp := resource.ReadResponse{State: created.State}
			r.Read(context.Background(), resource.ReadRequest{State: created.State}, &resp)

			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			var got types.Map
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("permissions"), &got).HasError())
			read := map[string]string{}
			require.False(t, got.ElementsAs(context.Background(), &read, false).HasError())
			assert.Equal(t, map[string]string{"GENERIC_READ": "Allow", "GENERIC_WRITE": "DENY"}, read)
		})
	}
}

// After an import there is no configuration to take the letter case from: the service's lower case is read.
func TestPermissionsReplaceRead_withoutAConfigurationTheServicesCaseIsRead(t *testing.T) {
	permissionsReplaceFastPolling(t)
	for _, tc := range permissionsReplaceWriters() {
		switch tc.name {
		case "secure_file", "task_group", "tfvc":
		default:
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			f := newPermissionsReplaceFakes(t)
			f.serve(permissionsReplaceBitRead, permissionsReplaceBitWrite, 0)
			r := tc.build(f.client)
			sch := permissionsReplaceSchemaOf(t, r)
			values := map[string]attr.Value{
				"id":        types.StringValue("x"),
				"principal": types.StringValue(permissionsReplaceTestPrincipal),
				"replace":   types.BoolValue(true),
			}
			for name, value := range tc.scope {
				values[name] = value
			}
			plan := permissionsReplacePlanOf(t, sch, values)
			state := tfsdk.State{Schema: sch, Raw: plan.Raw}

			resp := resource.ReadResponse{State: state}
			r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			var got types.Map
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("permissions"), &got).HasError())
			read := map[string]string{}
			require.False(t, got.ElementsAs(context.Background(), &read, false).HasError())
			assert.Equal(t, map[string]string{"GENERIC_READ": "allow", "GENERIC_WRITE": "deny"}, read)
		})
	}
}
