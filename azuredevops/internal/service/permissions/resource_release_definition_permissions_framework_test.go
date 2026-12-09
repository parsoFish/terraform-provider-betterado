//go:build all || permissions

package permissions

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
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

func init() {
	// Keep the sync-loop unit tests fast.
	aclPermissionsPollInterval = time.Millisecond
}

type releaseDefinitionPermissionsModel struct {
	ID                  types.String   `tfsdk:"id"`
	ProjectID           types.String   `tfsdk:"project_id"`
	Principal           types.String   `tfsdk:"principal"`
	ReleaseDefinitionID types.Int64    `tfsdk:"release_definition_id"`
	Permissions         types.Map      `tfsdk:"permissions"`
	Replace             types.Bool     `tfsdk:"replace"`
	InheritPermissions  types.Bool     `tfsdk:"inherit_permissions"`
	EffectivePerms      types.Map      `tfsdk:"effective_permissions"`
	InheritedPerms      types.Map      `tfsdk:"inherited_permissions"`
	Timeouts            timeouts.Value `tfsdk:"timeouts"`
}

type releaseDefinitionPermissionsDataSourceModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	Principal           types.String `tfsdk:"principal"`
	ReleaseDefinitionID types.Int64  `tfsdk:"release_definition_id"`
	Permissions         types.Map    `tfsdk:"permissions"`
	InheritPermissions  types.Bool   `tfsdk:"inherit_permissions"`
	EffectivePerms      types.Map    `tfsdk:"effective_permissions"`
	InheritedPerms      types.Map    `tfsdk:"inherited_permissions"`
}

const (
	rdpTestPrincipal  = "vssgp.test-principal"
	rdpTestIdentityID = "Microsoft.TeamFoundation.Identity;S-1-9-1"

	rdpTestBitView   = 1
	rdpTestBitEdit   = 2
	rdpTestBitDelete = 4
	rdpTestBitCreate = 8
)

// rdpTestWrite is one SetAccessControlEntries call as the service received it.
type rdpTestWrite struct {
	Token                string                        `json:"token"`
	Merge                bool                          `json:"merge"`
	AccessControlEntries []security.AccessControlEntry `json:"accessControlEntries"`
}

// rdpTestFake is the service: it holds one ACE for the principal and reports a write
// only after staleReads reads have still returned the entry from before it.
type rdpTestFake struct {
	hasACE     bool
	allow      int
	deny       int
	extended   *security.AceExtendedInformation
	inherit    bool
	staleReads int

	oldHasACE bool
	oldAllow  int
	oldDeny   int
	stale     int

	reads  int
	writes []rdpTestWrite
}

func (f *rdpTestFake) write(t *testing.T, container interface{}) {
	t.Helper()
	raw, err := json.Marshal(container)
	require.NoError(t, err)
	var w rdpTestWrite
	require.NoError(t, json.Unmarshal(raw, &w))
	require.Len(t, w.AccessControlEntries, 1)
	f.writes = append(f.writes, w)

	f.oldHasACE, f.oldAllow, f.oldDeny = f.hasACE, f.allow, f.deny
	f.stale = f.staleReads
	f.hasACE = true
	f.allow, f.deny = *w.AccessControlEntries[0].Allow, *w.AccessControlEntries[0].Deny
}

func (f *rdpTestFake) acl() *[]security.AccessControlList {
	f.reads++
	hasACE, allow, deny := f.hasACE, f.allow, f.deny
	if f.stale > 0 {
		f.stale--
		hasACE, allow, deny = f.oldHasACE, f.oldAllow, f.oldDeny
	}
	if !hasACE {
		return &[]security.AccessControlList{}
	}
	ace := security.AccessControlEntry{
		Descriptor:   converter.String(rdpTestIdentityID),
		Allow:        &allow,
		Deny:         &deny,
		ExtendedInfo: f.extended,
	}
	return &[]security.AccessControlList{{
		InheritPermissions: &f.inherit,
		AcesDictionary:     &map[string]security.AccessControlEntry{rdpTestIdentityID: ace},
	}}
}

type rdpTestHarness struct {
	res    *aclPermissionsResource
	ds     *aclPermissionsDataSource
	fake   *rdpTestFake
	schema resource.SchemaResponse
	dsSch  datasource.SchemaResponse
}

func newRdpTestHarness(t *testing.T, fake *rdpTestFake) *rdpTestHarness {
	t.Helper()
	ctrl := gomock.NewController(t)
	secMock := azdosdkmocks.NewMockSecurityClient(ctrl)
	idMock := azdosdkmocks.NewMockIdentityClient(ctrl)

	nsID := uuid.New()
	secMock.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).Return(&[]security.SecurityNamespaceDescription{{
		NamespaceId: &nsID,
		Actions: &[]security.ActionDefinition{
			{Name: converter.String("ViewReleases"), Bit: converter.Int(rdpTestBitView)},
			{Name: converter.String("EditReleaseEnvironment"), Bit: converter.Int(rdpTestBitEdit)},
			{Name: converter.String("DeleteReleases"), Bit: converter.Int(rdpTestBitDelete)},
			{Name: converter.String("CreateReleases"), Bit: converter.Int(rdpTestBitCreate)},
		},
	}}, nil).AnyTimes()
	secMock.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, security.QueryAccessControlListsArgs) (*[]security.AccessControlList, error) {
			return fake.acl(), nil
		},
	).AnyTimes()
	secMock.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a security.SetAccessControlEntriesArgs) (*[]security.AccessControlEntry, error) {
			fake.write(t, a.Container)
			return &[]security.AccessControlEntry{}, nil
		},
	).AnyTimes()
	idMock.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{{
		Descriptor:        converter.String(rdpTestIdentityID),
		SubjectDescriptor: converter.String(rdpTestPrincipal),
	}}, nil).AnyTimes()

	c := &client.AggregatedClient{SecurityClient: secMock, IdentityClient: idMock, Ctx: context.Background()}
	h := &rdpTestHarness{
		res:  &aclPermissionsResource{spec: releaseDefinitionPermissionsSpec(), client: c},
		ds:   &aclPermissionsDataSource{spec: releaseDefinitionPermissionsSpec(), client: c},
		fake: fake,
	}
	h.res.Schema(context.Background(), resource.SchemaRequest{}, &h.schema)
	h.ds.Schema(context.Background(), datasource.SchemaRequest{}, &h.dsSch)
	return h
}

var rdpTestProjectID = uuid.New().String()

func rdpTestTimeouts(create string) timeouts.Value {
	attrTypes := map[string]attr.Type{"create": types.StringType, "update": types.StringType}
	if create == "" {
		return timeouts.Value{Object: types.ObjectNull(attrTypes)}
	}
	return timeouts.Value{Object: types.ObjectValueMust(attrTypes, map[string]attr.Value{
		"create": types.StringValue(create),
		"update": types.StringValue(create),
	})}
}

// rdpTestModel is a plan: the computed attributes are unknown, as Terraform plans them.
func rdpTestModel(perms map[string]string, replace bool, definitionID int64) releaseDefinitionPermissionsModel {
	permMap, _ := types.MapValueFrom(context.Background(), types.StringType, perms)
	m := releaseDefinitionPermissionsModel{
		ID:                  types.StringUnknown(),
		ProjectID:           types.StringValue(rdpTestProjectID),
		Principal:           types.StringValue(rdpTestPrincipal),
		ReleaseDefinitionID: types.Int64Value(definitionID),
		Permissions:         permMap,
		Replace:             types.BoolValue(replace),
		InheritPermissions:  types.BoolUnknown(),
		EffectivePerms:      types.MapUnknown(types.StringType),
		InheritedPerms:      types.MapUnknown(types.StringType),
		Timeouts:            rdpTestTimeouts(""),
	}
	return m
}

func (h *rdpTestHarness) plan(t *testing.T, m releaseDefinitionPermissionsModel) tfsdk.Plan {
	t.Helper()
	pl := tfsdk.Plan{Schema: h.schema.Schema, Raw: tftypes.NewValue(h.schema.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, pl.Set(context.Background(), &m).HasError())
	return pl
}

func (h *rdpTestHarness) state(t *testing.T, m releaseDefinitionPermissionsModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema, Raw: tftypes.NewValue(h.schema.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func (h *rdpTestHarness) create(t *testing.T, m releaseDefinitionPermissionsModel) (releaseDefinitionPermissionsModel, *resource.CreateResponse) {
	t.Helper()
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema.Schema, Raw: tftypes.NewValue(h.schema.Schema.Type().TerraformType(context.Background()), nil)}}
	h.res.Create(context.Background(), resource.CreateRequest{Plan: h.plan(t, m)}, resp)
	var out releaseDefinitionPermissionsModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return out, resp
}

func rdpTestMap(t *testing.T, m types.Map) map[string]string {
	t.Helper()
	out := map[string]string{}
	require.False(t, m.ElementsAs(context.Background(), &out, false).HasError())
	return out
}

func rdpTestWriteBits(t *testing.T, w rdpTestWrite) (allow, deny int) {
	t.Helper()
	require.Len(t, w.AccessControlEntries, 1)
	return *w.AccessControlEntries[0].Allow, *w.AccessControlEntries[0].Deny
}

// security-permissions-078: replace = true writes the entry from nothing, so a
// permission the config does not list is cleared, as betterado_security_acl does.
func TestReleaseDefinitionPermissionsCreate_ReplaceClearsPermissionsTheConfigDoesNotList(t *testing.T) {
	fake := &rdpTestFake{hasACE: true, allow: rdpTestBitDelete | rdpTestBitCreate}
	h := newRdpTestHarness(t, fake)

	out, resp := h.create(t, rdpTestModel(map[string]string{"ViewReleases": "allow"}, true, 7))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, fake.writes, 1)
	allow, deny := rdpTestWriteBits(t, fake.writes[0])
	assert.Equal(t, rdpTestBitView, allow, "the delete and create bits the config does not list are cleared")
	assert.Equal(t, 0, deny)
	assert.False(t, fake.writes[0].Merge)
	assert.Equal(t, map[string]string{"ViewReleases": "allow"}, rdpTestMap(t, out.Permissions))
}

func TestReleaseDefinitionPermissionsCreate_MergeKeepsPermissionsTheConfigDoesNotList(t *testing.T) {
	fake := &rdpTestFake{hasACE: true, allow: rdpTestBitDelete, deny: rdpTestBitCreate}
	h := newRdpTestHarness(t, fake)

	_, resp := h.create(t, rdpTestModel(map[string]string{"ViewReleases": "allow"}, false, 7))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, fake.writes, 1)
	allow, deny := rdpTestWriteBits(t, fake.writes[0])
	assert.Equal(t, rdpTestBitView|rdpTestBitDelete, allow)
	assert.Equal(t, rdpTestBitCreate, deny)
	assert.True(t, fake.writes[0].Merge)
}

func TestReleaseDefinitionPermissionsDelete_ClearsOnlyTheListedPermissions(t *testing.T) {
	fake := &rdpTestFake{hasACE: true, allow: rdpTestBitView | rdpTestBitDelete}
	h := newRdpTestHarness(t, fake)
	model := rdpTestModel(map[string]string{"ViewReleases": "allow"}, true, 7)
	model.ID = types.StringValue(rdpTestProjectID + "/7/" + rdpTestPrincipal)

	resp := &resource.DeleteResponse{State: h.state(t, model)}
	h.res.Delete(context.Background(), resource.DeleteRequest{State: h.state(t, model)}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, fake.writes, 1)
	allow, _ := rdpTestWriteBits(t, fake.writes[0])
	assert.Equal(t, rdpTestBitDelete, allow, "an unlisted permission survives the destroy")
}

// A write the service has not yet reflected is polled until it is; state never comes
// from the read issued straight after the write.
func TestReleaseDefinitionPermissionsCreate_WaitsForTheServiceToReflectTheWrite(t *testing.T) {
	fake := &rdpTestFake{hasACE: true, allow: rdpTestBitEdit, staleReads: 3}
	h := newRdpTestHarness(t, fake)

	out, resp := h.create(t, rdpTestModel(map[string]string{"ViewReleases": "allow", "EditReleaseEnvironment": "notset"}, true, 7))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Greater(t, fake.reads, 3, "the stale reads were polled past")
	assert.Equal(t, map[string]string{"ViewReleases": "allow", "EditReleaseEnvironment": "notset"}, rdpTestMap(t, out.Permissions))
	assert.Equal(t, rdpTestProjectID+"/7/"+rdpTestPrincipal, out.ID.ValueString())
}

// security-permissions-077: a write the service never reflects is an error, not a success.
func TestReleaseDefinitionPermissionsCreate_FailsWhenTheServiceNeverReflectsTheWrite(t *testing.T) {
	fake := &rdpTestFake{staleReads: 1 << 30}
	h := newRdpTestHarness(t, fake)
	model := rdpTestModel(map[string]string{"ViewReleases": "allow"}, true, 7)
	model.Timeouts = rdpTestTimeouts("60ms")

	_, resp := h.create(t, model)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out after 60ms")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), rdpTestPrincipal)
}

func TestReleaseDefinitionPermissionsCreate_RejectsAnInvalidTimeout(t *testing.T) {
	h := newRdpTestHarness(t, &rdpTestFake{})
	model := rdpTestModel(map[string]string{"ViewReleases": "allow"}, true, 7)
	model.Timeouts = rdpTestTimeouts("soon")

	_, resp := h.create(t, model)

	require.True(t, resp.Diagnostics.HasError())
	assert.Empty(t, h.fake.writes, "nothing is written when the timeout cannot be read")
}

// A principal with no entry holds nothing, which is what a config of only notset asks for.
func TestReleaseDefinitionPermissionsCreate_OnlyNotSetOnATokenWithoutAnEntryConverges(t *testing.T) {
	fake := &rdpTestFake{}
	h := newRdpTestHarness(t, fake)

	out, resp := h.create(t, rdpTestModel(map[string]string{"ViewReleases": "notset"}, false, 7))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, map[string]string{"ViewReleases": "notset"}, rdpTestMap(t, out.Permissions))
}

// security-permissions-076: the case of a value does not matter and is not rewritten.
func TestReleaseDefinitionPermissions_ADeclaredCaseIsKeptOnCreateAndRead(t *testing.T) {
	fake := &rdpTestFake{}
	h := newRdpTestHarness(t, fake)

	out, resp := h.create(t, rdpTestModel(map[string]string{"ViewReleases": "Allow", "CreateReleases": "DENY"}, true, 7))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, map[string]string{"ViewReleases": "Allow", "CreateReleases": "DENY"}, rdpTestMap(t, out.Permissions))

	st := h.state(t, out)
	read := &resource.ReadResponse{State: st}
	h.res.Read(context.Background(), resource.ReadRequest{State: st}, read)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	var after releaseDefinitionPermissionsModel
	require.False(t, read.State.Get(context.Background(), &after).HasError())
	assert.Equal(t, map[string]string{"ViewReleases": "Allow", "CreateReleases": "DENY"}, rdpTestMap(t, after.Permissions), "a refresh does not turn Allow into allow")
}

func TestReleaseDefinitionPermissions_ADriftedValueIsReportedAsTheServiceHasIt(t *testing.T) {
	fake := &rdpTestFake{hasACE: true, deny: rdpTestBitView}
	h := newRdpTestHarness(t, fake)
	model := rdpTestModel(map[string]string{"ViewReleases": "Allow"}, true, 7)
	model.ID = types.StringValue(rdpTestProjectID + "/7/" + rdpTestPrincipal)

	st := h.state(t, model)
	read := &resource.ReadResponse{State: st}
	h.res.Read(context.Background(), resource.ReadRequest{State: st}, read)

	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	var after releaseDefinitionPermissionsModel
	require.False(t, read.State.Get(context.Background(), &after).HasError())
	assert.Equal(t, map[string]string{"ViewReleases": "deny"}, rdpTestMap(t, after.Permissions))
}

func TestReleaseDefinitionPermissions_PermissionValueValidator(t *testing.T) {
	h := newRdpTestHarness(t, &rdpTestFake{})
	run := func(value string) bool {
		attribute := rdpTestPermissionsAttribute(t, h)
		mapValue := types.MapValueMust(types.StringType, map[string]attr.Value{"ViewReleases": types.StringValue(value)})
		failed := false
		for _, v := range attribute {
			var resp validator.MapResponse
			v.ValidateMap(context.Background(), validator.MapRequest{Path: path.Root("permissions"), ConfigValue: mapValue}, &resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return !failed
	}

	for _, ok := range []string{"allow", "deny", "notset", "Allow", "DENY", "NotSet"} {
		assert.True(t, run(ok), "%q is accepted", ok)
	}
	for _, bad := range []string{"", "maybe", "allowed", "not set", "inherit"} {
		assert.False(t, run(bad), "%q is rejected", bad)
	}
}

func rdpTestPermissionsAttribute(t *testing.T, h *rdpTestHarness) []validator.Map {
	t.Helper()
	attribute, ok := h.schema.Schema.Attributes["permissions"]
	require.True(t, ok)
	withValidators, ok := attribute.(interface{ MapValidators() []validator.Map })
	require.True(t, ok, "permissions is a map attribute")
	return withValidators.MapValidators()
}

// security-permissions-072/073/074: the token's inheritance flag and the effective and
// inherited permissions come from the same read that confirmed the write.
func TestReleaseDefinitionPermissionsCreate_ExposesInheritanceEffectiveAndInheritedPermissions(t *testing.T) {
	fake := &rdpTestFake{
		inherit: true,
		extended: &security.AceExtendedInformation{
			EffectiveAllow: converter.Int(rdpTestBitView | rdpTestBitEdit),
			EffectiveDeny:  converter.Int(rdpTestBitCreate),
			InheritedAllow: converter.Int(rdpTestBitEdit),
			InheritedDeny:  converter.Int(0),
		},
	}
	h := newRdpTestHarness(t, fake)

	out, resp := h.create(t, rdpTestModel(map[string]string{"ViewReleases": "allow", "EditReleaseEnvironment": "notset", "CreateReleases": "notset"}, true, 7))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, out.InheritPermissions.ValueBool())
	assert.Equal(t, map[string]string{"ViewReleases": "allow", "EditReleaseEnvironment": "allow", "CreateReleases": "deny", "DeleteReleases": "notset"}, rdpTestMap(t, out.EffectivePerms))
	assert.Equal(t, map[string]string{"ViewReleases": "notset", "EditReleaseEnvironment": "allow", "CreateReleases": "notset", "DeleteReleases": "notset"}, rdpTestMap(t, out.InheritedPerms))
}

func TestReleaseDefinitionPermissionsCreate_ServiceWithoutExtendedInformationLeavesThoseMapsNull(t *testing.T) {
	h := newRdpTestHarness(t, &rdpTestFake{})

	out, resp := h.create(t, rdpTestModel(map[string]string{"ViewReleases": "allow"}, true, 7))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, out.InheritPermissions.IsNull())
	assert.False(t, out.InheritPermissions.ValueBool())
	assert.True(t, out.EffectivePerms.IsNull())
	assert.True(t, out.InheritedPerms.IsNull())
}

// security-permissions-075: the ID is <token>/<principal> and the token holds slashes.
func TestReleaseDefinitionPermissionsParseID(t *testing.T) {
	project := "5bd4cbc3-0e4f-4b6e-bd5b-3e3f2c6f9a11"
	cases := []struct {
		name      string
		id        string
		project   string
		def       int64
		principal string
		wantErr   bool
	}{
		{name: "definition token", id: project + "/42/vssgp.Uy1xyz", project: project, def: 42, principal: "vssgp.Uy1xyz"},
		{name: "project token", id: project + "/vssgp.Uy1xyz", project: project, principal: "vssgp.Uy1xyz"},
		{name: "no separator", id: "vssgp.Uy1xyz", wantErr: true},
		{name: "empty principal", id: project + "/42/", wantErr: true},
		{name: "empty token", id: "/vssgp.Uy1xyz", wantErr: true},
		{name: "project is not a UUID", id: "Fabrikam/42/vssgp.Uy1xyz", wantErr: true},
		{name: "definition is not a number", id: project + "/abc/vssgp.Uy1xyz", wantErr: true},
		{name: "definition is not positive", id: project + "/0/vssgp.Uy1xyz", wantErr: true},
		{name: "too many token parts", id: project + "/1/2/vssgp.Uy1xyz", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			project, def, principal, err := releaseDefinitionPermissionsParseID(tc.id)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.project, project)
			assert.Equal(t, tc.principal, principal)
			if tc.def == 0 {
				assert.Nil(t, def)
			} else {
				require.NotNil(t, def)
				assert.Equal(t, tc.def, *def)
			}
		})
	}
}

func rdpTestImport(t *testing.T, h *rdpTestHarness, id string) (releaseDefinitionPermissionsModel, *resource.ImportStateResponse) {
	t.Helper()
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: h.schema.Schema, Raw: tftypes.NewValue(h.schema.Schema.Type().TerraformType(context.Background()), nil)}}
	h.res.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
	var out releaseDefinitionPermissionsModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return out, resp
}

func TestReleaseDefinitionPermissionsImportState_AdoptsEverySetPermission(t *testing.T) {
	fake := &rdpTestFake{hasACE: true, allow: rdpTestBitView | rdpTestBitDelete, deny: rdpTestBitCreate, inherit: true}
	h := newRdpTestHarness(t, fake)
	id := rdpTestProjectID + "/7/" + rdpTestPrincipal

	out, resp := rdpTestImport(t, h, id)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, id, out.ID.ValueString())
	assert.Equal(t, rdpTestProjectID, out.ProjectID.ValueString())
	assert.Equal(t, rdpTestPrincipal, out.Principal.ValueString())
	assert.Equal(t, int64(7), out.ReleaseDefinitionID.ValueInt64())
	assert.True(t, out.Replace.ValueBool())
	assert.True(t, out.InheritPermissions.ValueBool())
	assert.Equal(t, map[string]string{"ViewReleases": "allow", "DeleteReleases": "allow", "CreateReleases": "deny"}, rdpTestMap(t, out.Permissions), "the permission that is not set is left out")
	assert.Empty(t, fake.writes, "an import writes nothing")
}

func TestReleaseDefinitionPermissionsImportState_ProjectLevelTokenHasNoDefinition(t *testing.T) {
	fake := &rdpTestFake{hasACE: true, allow: rdpTestBitView}
	h := newRdpTestHarness(t, fake)

	out, resp := rdpTestImport(t, h, rdpTestProjectID+"/"+rdpTestPrincipal)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, out.ReleaseDefinitionID.IsNull())
}

func TestReleaseDefinitionPermissionsImportState_RefusesWhatItCannotAdopt(t *testing.T) {
	t.Run("a malformed ID", func(t *testing.T) {
		h := newRdpTestHarness(t, &rdpTestFake{})
		_, resp := rdpTestImport(t, h, "nonsense")
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Invalid import ID", resp.Diagnostics.Errors()[0].Summary())
	})
	t.Run("a principal with no entry", func(t *testing.T) {
		h := newRdpTestHarness(t, &rdpTestFake{})
		_, resp := rdpTestImport(t, h, rdpTestProjectID+"/7/"+rdpTestPrincipal)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "no access control list")
	})
	t.Run("an entry that sets nothing", func(t *testing.T) {
		h := newRdpTestHarness(t, &rdpTestFake{hasACE: true})
		_, resp := rdpTestImport(t, h, rdpTestProjectID+"/7/"+rdpTestPrincipal)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "nothing to import")
	})
}

// security-permissions-071: the data source reports every permission of the namespace.
func TestReleaseDefinitionPermissionsDataSource_ReadsEveryPermission(t *testing.T) {
	fake := &rdpTestFake{
		hasACE:  true,
		allow:   rdpTestBitView,
		deny:    rdpTestBitDelete,
		inherit: true,
		extended: &security.AceExtendedInformation{
			EffectiveAllow: converter.Int(rdpTestBitView | rdpTestBitEdit),
			EffectiveDeny:  converter.Int(rdpTestBitDelete),
			InheritedAllow: converter.Int(rdpTestBitEdit),
			InheritedDeny:  converter.Int(0),
		},
	}
	h := newRdpTestHarness(t, fake)

	config := releaseDefinitionPermissionsDataSourceModel{
		ID:                  types.StringNull(),
		ProjectID:           types.StringValue(rdpTestProjectID),
		Principal:           types.StringValue(rdpTestPrincipal),
		ReleaseDefinitionID: types.Int64Value(7),
		Permissions:         types.MapNull(types.StringType),
		InheritPermissions:  types.BoolNull(),
		EffectivePerms:      types.MapNull(types.StringType),
		InheritedPerms:      types.MapNull(types.StringType),
	}
	raw := tftypes.NewValue(h.dsSch.Schema.Type().TerraformType(context.Background()), nil)
	cfg := tfsdk.Config{Schema: h.dsSch.Schema, Raw: raw}
	st := tfsdk.State{Schema: h.dsSch.Schema, Raw: raw}
	require.False(t, st.Set(context.Background(), &config).HasError())
	cfg.Raw = st.Raw
	resp := &datasource.ReadResponse{State: st}

	h.ds.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var out releaseDefinitionPermissionsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())
	assert.Equal(t, rdpTestProjectID+"/7/"+rdpTestPrincipal, out.ID.ValueString())
	assert.True(t, out.InheritPermissions.ValueBool())
	assert.Equal(t, map[string]string{"ViewReleases": "allow", "EditReleaseEnvironment": "notset", "DeleteReleases": "deny", "CreateReleases": "notset"}, rdpTestMap(t, out.Permissions))
	assert.Equal(t, map[string]string{"ViewReleases": "allow", "EditReleaseEnvironment": "allow", "DeleteReleases": "deny", "CreateReleases": "notset"}, rdpTestMap(t, out.EffectivePerms))
	assert.Equal(t, map[string]string{"ViewReleases": "notset", "EditReleaseEnvironment": "allow", "DeleteReleases": "notset", "CreateReleases": "notset"}, rdpTestMap(t, out.InheritedPerms))
}
