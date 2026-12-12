//go:build all || permissions

package permissions

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

type projectPermissionsModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	Principal   types.String `tfsdk:"principal"`
	Permissions types.Map    `tfsdk:"permissions"`
	Replace     types.Bool   `tfsdk:"replace"`

	InheritPermissions   types.Bool     `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map      `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map      `tfsdk:"inherited_permissions"`
	Timeouts             timeouts.Value `tfsdk:"timeouts"`
}

type projectPermissionsDataModel struct {
	ID                   types.String `tfsdk:"id"`
	ProjectID            types.String `tfsdk:"project_id"`
	Principal            types.String `tfsdk:"principal"`
	Permissions          types.Map    `tfsdk:"permissions"`
	InheritPermissions   types.Bool   `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map    `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map    `tfsdk:"inherited_permissions"`
}

const (
	ppTestProjectID = "11111111-2222-4333-8444-555555555555"
	ppTestPrincipal = "vssgp.Uy0xLTktMTIzNDU2"
	ppTestACEKey    = "Microsoft.TeamFoundation.Identity;S-1-9-1234"
	ppTestTokenPfx  = "$PROJECT:vstfs:///Classification/TeamProject/"

	ppBitRead   = 1
	ppBitWrite  = 2
	ppBitDelete = 4
	ppBitAdmin  = 8
)

// ppFakeServer is an in-memory Project ACL behind the mocked security client. A
// write becomes visible only after staleReads reads that still show the old entry.
func init() {
	// Keep the sync-loop unit tests fast.
	aclPermissionsPollInterval = time.Millisecond
}

type ppFakeServer struct {
	aclExists    bool
	allow, deny  int
	inheritedAll int // inherited allow mask reported in the extended info
	inherit      bool
	// staleAfterWrite is how many reads after a write still show the old entry.
	staleAfterWrite int
	staleReads      int
	staleAllow      int
	staleDeny       int
	// staleEffectiveAfterWrite is how many reads after a write already show the written entry but still
	// report the inheritance-resolved result as nothing set (the replicas compute it later).
	staleEffectiveAfterWrite int
	staleEffectiveReads      int

	writes []ppWrite
}

type ppWrite struct {
	Token                string
	Merge                bool
	AccessControlEntries []struct {
		Allow      int
		Deny       int
		Descriptor string
	}
}

func ppNewResource(t *testing.T, srv *ppFakeServer) *aclPermissionsResource {
	t.Helper()
	return &aclPermissionsResource{spec: projectPermissionsSpec(), client: ppNewClient(t, srv)}
}

func ppNewClient(t *testing.T, srv *ppFakeServer) *client.AggregatedClient {
	t.Helper()
	ctrl := gomock.NewController(t)
	sec := azdosdkmocks.NewMockSecurityClient(ctrl)
	idc := azdosdkmocks.NewMockIdentityClient(ctrl)

	actions := []security.ActionDefinition{
		{Name: converter.String("READ"), Bit: converter.Int(ppBitRead)},
		{Name: converter.String("WRITE"), Bit: converter.Int(ppBitWrite)},
		{Name: converter.String("DELETE"), Bit: converter.Int(ppBitDelete)},
		{Name: converter.String("ADMIN"), Bit: converter.Int(ppBitAdmin)},
	}
	sec.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).
		Return(&[]security.SecurityNamespaceDescription{{Actions: &actions}}, nil).AnyTimes()

	idc.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args identity.ReadIdentitiesArgs) (*[]identity.Identity, error) {
			if args.SubjectDescriptors != nil && *args.SubjectDescriptors == "vssgp.unknown" {
				return &[]identity.Identity{}, nil
			}
			return &[]identity.Identity{{
				Descriptor:        converter.String(ppTestACEKey),
				SubjectDescriptor: converter.String(ppTestPrincipal),
				IsActive:          converter.Bool(true),
			}}, nil
		},
	).AnyTimes()

	sec.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _ security.QueryAccessControlListsArgs) (*[]security.AccessControlList, error) {
			if !srv.aclExists {
				return &[]security.AccessControlList{}, nil
			}
			allow, deny := srv.allow, srv.deny
			if srv.staleReads > 0 {
				srv.staleReads--
				allow, deny = srv.staleAllow, srv.staleDeny
			}
			effectiveAllow, effectiveDeny := allow|srv.inheritedAll, deny
			if srv.staleEffectiveReads > 0 {
				srv.staleEffectiveReads--
				effectiveAllow, effectiveDeny = 0, 0
			}
			aces := map[string]security.AccessControlEntry{
				ppTestACEKey: {
					Allow:      converter.Int(allow),
					Deny:       converter.Int(deny),
					Descriptor: converter.String(ppTestACEKey),
					ExtendedInfo: &security.AceExtendedInformation{
						EffectiveAllow: converter.Int(effectiveAllow),
						EffectiveDeny:  converter.Int(effectiveDeny),
						InheritedAllow: converter.Int(srv.inheritedAll),
						InheritedDeny:  converter.Int(0),
					},
				},
			}
			return &[]security.AccessControlList{{
				AcesDictionary:     &aces,
				InheritPermissions: converter.Bool(srv.inherit),
			}}, nil
		},
	).AnyTimes()

	sec.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args security.SetAccessControlEntriesArgs) (*[]security.AccessControlEntry, error) {
			raw, err := json.Marshal(args.Container)
			require.NoError(t, err)
			var w ppWrite
			var wire struct {
				Token                string `json:"token"`
				Merge                bool   `json:"merge"`
				AccessControlEntries []struct {
					Allow      int    `json:"allow"`
					Deny       int    `json:"deny"`
					Descriptor string `json:"descriptor"`
				} `json:"accessControlEntries"`
			}
			require.NoError(t, json.Unmarshal(raw, &wire))
			w.Token, w.Merge = wire.Token, wire.Merge
			for _, e := range wire.AccessControlEntries {
				w.AccessControlEntries = append(w.AccessControlEntries, struct {
					Allow      int
					Deny       int
					Descriptor string
				}{e.Allow, e.Deny, e.Descriptor})
			}
			srv.writes = append(srv.writes, w)
			require.Len(t, wire.AccessControlEntries, 1)
			srv.staleAllow, srv.staleDeny = srv.allow, srv.deny
			srv.allow, srv.deny = wire.AccessControlEntries[0].Allow, wire.AccessControlEntries[0].Deny
			srv.aclExists = true
			srv.staleReads = srv.staleAfterWrite
			srv.staleEffectiveReads = srv.staleEffectiveAfterWrite
			return &[]security.AccessControlEntry{}, nil
		},
	).AnyTimes()

	return &client.AggregatedClient{SecurityClient: sec, IdentityClient: idc}
}

func ppTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewProjectPermissionsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func ppNullTimeouts() timeouts.Value {
	return timeouts.Value{Object: types.ObjectNull(map[string]attr.Type{
		"create": types.StringType,
		"update": types.StringType,
	})}
}

func ppModel(t *testing.T, perms map[string]string, replace bool) projectPermissionsModel {
	t.Helper()
	m, diags := types.MapValueFrom(context.Background(), types.StringType, perms)
	require.False(t, diags.HasError())
	return projectPermissionsModel{
		ID:                   types.StringUnknown(),
		ProjectID:            types.StringValue(ppTestProjectID),
		Principal:            types.StringValue(ppTestPrincipal),
		Permissions:          m,
		Replace:              types.BoolValue(replace),
		InheritPermissions:   types.BoolUnknown(),
		EffectivePermissions: types.MapUnknown(types.StringType),
		InheritedPermissions: types.MapUnknown(types.StringType),
		Timeouts:             ppNullTimeouts(),
	}
}

func ppPlan(t *testing.T, m projectPermissionsModel) tfsdk.Plan {
	t.Helper()
	sch := ppTestSchema(t).Schema
	pl := tfsdk.Plan{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
	require.False(t, pl.Set(context.Background(), m).HasError())
	return pl
}

func ppState(t *testing.T, m projectPermissionsModel) tfsdk.State {
	t.Helper()
	sch := ppTestSchema(t).Schema
	st := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

func ppEmptyState(t *testing.T) tfsdk.State {
	t.Helper()
	sch := ppTestSchema(t).Schema
	return tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
}

func ppCreate(t *testing.T, r *aclPermissionsResource, m projectPermissionsModel) (*resource.CreateResponse, projectPermissionsModel) {
	t.Helper()
	resp := &resource.CreateResponse{State: ppEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: ppPlan(t, m)}, resp)
	var out projectPermissionsModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func ppMapOf(t *testing.T, m types.Map) map[string]string {
	t.Helper()
	out := map[string]string{}
	require.False(t, m.ElementsAs(context.Background(), &out, false).HasError())
	return out
}

// ── schema ────────────────────────────────────────────────────────────────────

func TestProjectPermissions_PermissionValuesAreCaseInsensitive(t *testing.T) {
	mapAttr, ok := ppTestSchema(t).Schema.Attributes["permissions"].(rschema.MapAttribute)
	require.True(t, ok)
	require.NotEmpty(t, mapAttr.Validators)

	accepted := func(values map[string]string) bool {
		m, diags := types.MapValueFrom(context.Background(), types.StringType, values)
		require.False(t, diags.HasError())
		resp := &validator.MapResponse{}
		for _, v := range mapAttr.Validators {
			v.ValidateMap(context.Background(), validator.MapRequest{Path: path.Root("permissions"), ConfigValue: m}, resp)
		}
		return !resp.Diagnostics.HasError()
	}

	for _, ok := range []string{"allow", "Allow", "DENY", "NotSet", "notset"} {
		assert.True(t, accepted(map[string]string{"READ": ok}), "%q must be accepted", ok)
	}
	for _, bad := range []string{"", "maybe", "allowed", "not set"} {
		assert.False(t, accepted(map[string]string{"READ": bad}), "%q must be rejected", bad)
	}
}

// ── helpers ───────────────────────────────────────────────────────────────────

func TestProjectPermissions_ParseID(t *testing.T) {
	good := ppTestTokenPfx + ppTestProjectID + "/" + ppTestPrincipal
	projectID, principal, err := projectPermissionsParseID(good)
	require.NoError(t, err)
	assert.Equal(t, ppTestProjectID, projectID)
	assert.Equal(t, ppTestPrincipal, principal)
	assert.Equal(t, good, projectPermissionsID(ppTestProjectID, ppTestPrincipal))

	for name, id := range map[string]string{
		"no token":      ppTestPrincipal,
		"wrong token":   "repoV2/" + ppTestProjectID + "/" + ppTestPrincipal,
		"not a UUID":    ppTestTokenPfx + "not-a-uuid/" + ppTestPrincipal,
		"no principal":  ppTestTokenPfx + ppTestProjectID + "/",
		"only a token":  ppTestTokenPfx + ppTestProjectID,
		"blank":         "",
		"space princip": ppTestTokenPfx + ppTestProjectID + "/ ",
	} {
		_, _, err := projectPermissionsParseID(id)
		assert.Error(t, err, name)
	}
}

// ── Create / Update / Read / Import ───────────────────────────────────────────

func TestProjectPermissions_Create_ReplaceClearsUnmanagedBits(t *testing.T) {
	srv := &ppFakeServer{aclExists: true, allow: ppBitDelete | ppBitAdmin, inheritedAll: ppBitWrite, inherit: true}
	r := ppNewResource(t, srv)

	resp, out := ppCreate(t, r, ppModel(t, map[string]string{"READ": "Allow", "WRITE": "NotSet"}, true))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, srv.writes, 1)
	assert.False(t, srv.writes[0].Merge, "replace=true sends merge=false")
	assert.Equal(t, ppTestTokenPfx+ppTestProjectID, srv.writes[0].Token)
	assert.Equal(t, ppBitRead, srv.writes[0].AccessControlEntries[0].Allow, "DELETE and ADMIN, which the config does not name, are dropped")
	assert.Equal(t, 0, srv.writes[0].AccessControlEntries[0].Deny)

	assert.Equal(t, ppTestTokenPfx+ppTestProjectID+"/"+ppTestPrincipal, out.ID.ValueString())
	assert.Equal(t, map[string]string{"READ": "Allow", "WRITE": "NotSet"}, ppMapOf(t, out.Permissions), "state keeps the configured spelling")
	assert.True(t, out.InheritPermissions.ValueBool())
	assert.Equal(t, map[string]string{"READ": "allow", "WRITE": "allow", "DELETE": "notset", "ADMIN": "notset"}, ppMapOf(t, out.EffectivePermissions))
	assert.Equal(t, map[string]string{"READ": "notset", "WRITE": "allow", "DELETE": "notset", "ADMIN": "notset"}, ppMapOf(t, out.InheritedPermissions))
}

func TestProjectPermissions_Create_MergeKeepsUnmanagedBits(t *testing.T) {
	srv := &ppFakeServer{aclExists: true, allow: ppBitDelete, deny: ppBitAdmin}
	r := ppNewResource(t, srv)

	resp, _ := ppCreate(t, r, ppModel(t, map[string]string{"READ": "allow"}, false))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, srv.writes, 1)
	assert.True(t, srv.writes[0].Merge)
	assert.Equal(t, ppBitRead|ppBitDelete, srv.writes[0].AccessControlEntries[0].Allow)
	assert.Equal(t, ppBitAdmin, srv.writes[0].AccessControlEntries[0].Deny)
}

func TestProjectPermissions_Create_WaitsForStaleReads(t *testing.T) {
	srv := &ppFakeServer{staleAfterWrite: 3}
	r := ppNewResource(t, srv)

	resp, out := ppCreate(t, r, ppModel(t, map[string]string{"READ": "deny"}, true))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, map[string]string{"READ": "deny"}, ppMapOf(t, out.Permissions))
	assert.Equal(t, map[string]string{"READ": "deny", "WRITE": "notset", "DELETE": "notset", "ADMIN": "notset"}, ppMapOf(t, out.EffectivePermissions), "built from the converged read, not from a stale one")
	assert.Zero(t, srv.staleReads, "every stale read was consumed before the resource reported success")
}

// The service can report the written entry while the inheritance-resolved result still reads as nothing set.
// The state written after apply must hold the settled result, or the next refresh differs from it.
func TestProjectPermissions_Create_SettlesTheEffectivePermissionsAfterTheEntryShows(t *testing.T) {
	srv := &ppFakeServer{staleEffectiveAfterWrite: 4}
	r := ppNewResource(t, srv)

	resp, out := ppCreate(t, r, ppModel(t, map[string]string{"READ": "deny", "WRITE": "allow"}, true))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, map[string]string{"READ": "deny", "WRITE": "allow", "DELETE": "notset", "ADMIN": "notset"}, ppMapOf(t, out.EffectivePermissions), "built from the settled read, not from one whose effective result lagged")
	assert.Zero(t, srv.staleEffectiveReads, "every lagging read was consumed before the resource reported success")
}

func TestProjectPermissions_Create_TimesOutInsteadOfSucceedingSilently(t *testing.T) {
	srv := &ppFakeServer{staleAfterWrite: 1_000_000}
	r := ppNewResource(t, srv)

	cfg := ppModel(t, map[string]string{"READ": "allow"}, true)
	cfg.Timeouts = timeouts.Value{Object: types.ObjectValueMust(
		map[string]attr.Type{"create": types.StringType, "update": types.StringType},
		map[string]attr.Value{"create": types.StringValue("50ms"), "update": types.StringNull()},
	)}
	resp := &resource.CreateResponse{State: ppEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: ppPlan(t, cfg)}, resp)

	require.True(t, resp.Diagnostics.HasError(), "a write that never reads back must not report success")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "READ")
}

func TestProjectPermissions_Read(t *testing.T) {
	read := func(t *testing.T, srv *ppFakeServer, perms map[string]string) (*resource.ReadResponse, projectPermissionsModel) {
		t.Helper()
		r := ppNewResource(t, srv)
		m := ppModel(t, perms, true)
		m.ID = types.StringValue(projectPermissionsID(ppTestProjectID, ppTestPrincipal))
		m.InheritPermissions = types.BoolNull()
		m.EffectivePermissions = types.MapNull(types.StringType)
		m.InheritedPermissions = types.MapNull(types.StringType)
		resp := &resource.ReadResponse{State: ppState(t, m)}
		r.Read(context.Background(), resource.ReadRequest{State: ppState(t, m)}, resp)
		var out projectPermissionsModel
		if !resp.State.Raw.IsNull() {
			require.False(t, resp.State.Get(context.Background(), &out).HasError())
		}
		return resp, out
	}

	t.Run("reports declared keys, keeps their spelling, fills the computed ones", func(t *testing.T) {
		srv := &ppFakeServer{aclExists: true, allow: ppBitRead | ppBitDelete, deny: ppBitWrite, inherit: true}
		resp, out := read(t, srv, map[string]string{"READ": "Allow", "WRITE": "Allow"})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, map[string]string{"READ": "Allow", "WRITE": "deny"}, ppMapOf(t, out.Permissions), "DELETE is not declared, so it is not reported")
		assert.Equal(t, map[string]string{"READ": "allow", "WRITE": "deny", "DELETE": "allow", "ADMIN": "notset"}, ppMapOf(t, out.EffectivePermissions))
		assert.True(t, out.InheritPermissions.ValueBool())
	})

	t.Run("settles a first read whose effective result lags the entry", func(t *testing.T) {
		srv := &ppFakeServer{aclExists: true, allow: ppBitRead, deny: ppBitWrite, staleEffectiveReads: 3}
		resp, out := read(t, srv, map[string]string{"READ": "allow", "WRITE": "deny"})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, map[string]string{"READ": "allow", "WRITE": "deny", "DELETE": "notset", "ADMIN": "notset"}, ppMapOf(t, out.EffectivePermissions), "a refresh does not report an effective result that lagged")
		assert.Zero(t, srv.staleEffectiveReads, "every lagging read was consumed before Read answered")
	})

	t.Run("removes the resource when the token has no ACL", func(t *testing.T) {
		resp, _ := read(t, &ppFakeServer{}, map[string]string{"READ": "allow"})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("keeps a resource whose declared permissions are all notset", func(t *testing.T) {
		resp, out := read(t, &ppFakeServer{}, map[string]string{"READ": "notset"})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, map[string]string{"READ": "notset"}, ppMapOf(t, out.Permissions))
	})
}

func TestProjectPermissions_ImportState(t *testing.T) {
	srv := &ppFakeServer{aclExists: true, allow: ppBitRead | ppBitAdmin, deny: ppBitDelete, inherit: true}
	r := ppNewResource(t, srv)

	resp := &resource.ImportStateResponse{State: ppEmptyState(t)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: ppTestTokenPfx + ppTestProjectID + "/" + ppTestPrincipal}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var out projectPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())
	assert.Equal(t, ppTestProjectID, out.ProjectID.ValueString())
	assert.Equal(t, ppTestPrincipal, out.Principal.ValueString())
	assert.True(t, out.Replace.ValueBool())
	assert.Equal(t, map[string]string{"READ": "allow", "ADMIN": "allow", "DELETE": "deny"}, ppMapOf(t, out.Permissions),
		"every bit the entry sets, none of the notset ones")
}

// An import adopts what it reads, so it must not adopt an effective result that still lags the entry.
func TestProjectPermissions_ImportState_SettlesTheEffectivePermissions(t *testing.T) {
	srv := &ppFakeServer{aclExists: true, allow: ppBitRead, deny: ppBitWrite, staleEffectiveReads: 3}
	r := ppNewResource(t, srv)

	resp := &resource.ImportStateResponse{State: ppEmptyState(t)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: ppTestTokenPfx + ppTestProjectID + "/" + ppTestPrincipal}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var out projectPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())
	assert.Equal(t, map[string]string{"READ": "allow", "WRITE": "deny", "DELETE": "notset", "ADMIN": "notset"}, ppMapOf(t, out.EffectivePermissions))
	assert.Zero(t, srv.staleEffectiveReads, "every lagging read was consumed before the import answered")
}

func TestProjectPermissions_ImportState_Errors(t *testing.T) {
	r := ppNewResource(t, &ppFakeServer{aclExists: true, allow: ppBitRead})

	for name, id := range map[string]string{
		"malformed id":        "nonsense",
		"principal not found": ppTestTokenPfx + ppTestProjectID + "/vssgp.unknown",
	} {
		resp := &resource.ImportStateResponse{State: ppEmptyState(t)}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		assert.True(t, resp.Diagnostics.HasError(), name)
	}

	noEntry := ppNewResource(t, &ppFakeServer{})
	resp := &resource.ImportStateResponse{State: ppEmptyState(t)}
	noEntry.ImportState(context.Background(), resource.ImportStateRequest{ID: ppTestTokenPfx + ppTestProjectID + "/" + ppTestPrincipal}, resp)
	assert.True(t, resp.Diagnostics.HasError(), "nothing to import when the project holds no entry")
}

// ── data source ───────────────────────────────────────────────────────────────

func TestProjectPermissionsDataSource_Read(t *testing.T) {
	srv := &ppFakeServer{aclExists: true, allow: ppBitRead, deny: ppBitDelete, inheritedAll: ppBitWrite, inherit: true}
	d := &aclPermissionsDataSource{spec: projectPermissionsSpec(), client: ppNewClient(t, srv)}

	var sch datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError())

	cfgModel := projectPermissionsDataModel{
		ID:                   types.StringNull(),
		ProjectID:            types.StringValue(ppTestProjectID),
		Principal:            types.StringValue(ppTestPrincipal),
		Permissions:          types.MapNull(types.StringType),
		InheritPermissions:   types.BoolNull(),
		EffectivePermissions: types.MapNull(types.StringType),
		InheritedPermissions: types.MapNull(types.StringType),
	}
	cfg := tfsdk.Config{Schema: sch.Schema, Raw: tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil)}
	st := tfsdk.State{Schema: sch.Schema, Raw: cfg.Raw}
	require.False(t, st.Set(context.Background(), cfgModel).HasError())
	cfg.Raw = st.Raw

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: cfg.Raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var out projectPermissionsDataModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())
	assert.Equal(t, ppTestTokenPfx+ppTestProjectID+"/"+ppTestPrincipal, out.ID.ValueString())
	assert.True(t, out.InheritPermissions.ValueBool())
	assert.Equal(t, map[string]string{"READ": "allow", "WRITE": "notset", "DELETE": "deny", "ADMIN": "notset"}, ppMapOf(t, out.Permissions))
	assert.Equal(t, map[string]string{"READ": "allow", "WRITE": "allow", "DELETE": "deny", "ADMIN": "notset"}, ppMapOf(t, out.EffectivePermissions))
	assert.Equal(t, map[string]string{"READ": "notset", "WRITE": "allow", "DELETE": "notset", "ADMIN": "notset"}, ppMapOf(t, out.InheritedPermissions))
}

// projectPermissionsID is the id of the permissions of a principal on a project.
func projectPermissionsID(projectID, principal string) string {
	return projectPermissionsTokenPrefix + projectID + "/" + principal
}

// replace = true rewrites the entry from nothing, so a bit the namespace gives no action name goes too.
func TestProjectPermissions_Create_ReplaceClearsABitWithNoActionName(t *testing.T) {
	const unnamedBit = 1 << 20
	srv := &ppFakeServer{aclExists: true, allow: ppBitRead | unnamedBit, inherit: true}
	r := ppNewResource(t, srv)

	resp, _ := ppCreate(t, r, ppModel(t, map[string]string{"READ": "Allow"}, true))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, srv.writes, 1)
	assert.False(t, srv.writes[0].Merge)
	assert.Equal(t, ppBitRead, srv.writes[0].AccessControlEntries[0].Allow, "the unnamed bit is not kept")
}
