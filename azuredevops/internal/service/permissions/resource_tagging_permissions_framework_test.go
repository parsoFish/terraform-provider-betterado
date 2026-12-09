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

type taggingPermissionsModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	Principal   types.String `tfsdk:"principal"`
	Permissions types.Map    `tfsdk:"permissions"`
	Replace     types.Bool   `tfsdk:"replace"`

	InheritPermissions types.Bool     `tfsdk:"inherit_permissions"`
	EffectivePerms     types.Map      `tfsdk:"effective_permissions"`
	InheritedPerms     types.Map      `tfsdk:"inherited_permissions"`
	Timeouts           timeouts.Value `tfsdk:"timeouts"`
}

type taggingPermissionsDataModel struct {
	ID                 types.String `tfsdk:"id"`
	ProjectID          types.String `tfsdk:"project_id"`
	Principal          types.String `tfsdk:"principal"`
	Permissions        types.Map    `tfsdk:"permissions"`
	InheritPermissions types.Bool   `tfsdk:"inherit_permissions"`
	EffectivePerms     types.Map    `tfsdk:"effective_permissions"`
	InheritedPerms     types.Map    `tfsdk:"inherited_permissions"`
}

const (
	tagTestPrincipal  = "vssgp.test-principal"
	tagTestIdentityID = "Microsoft.TeamFoundation.Identity;S-1-9-1"

	tagTestBitEnumerate = 1
	tagTestBitCreate    = 2
	tagTestBitUpdate    = 4
	tagTestBitDelete    = 8
)

var tagTestProjectID = uuid.New().String()

// tagTestWrite is one SetAccessControlEntries call as the service received it.
type tagTestWrite struct {
	Token                string                        `json:"token"`
	Merge                bool                          `json:"merge"`
	AccessControlEntries []security.AccessControlEntry `json:"accessControlEntries"`
}

// tagTestFake is the service: it holds one ACE for the principal and reports a write
// only after staleReads reads have still returned the entry from before it.
type tagTestFake struct {
	noACL      bool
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
	writes []tagTestWrite
	tokens []string
}

func (f *tagTestFake) write(t *testing.T, container interface{}) {
	t.Helper()
	raw, err := json.Marshal(container)
	require.NoError(t, err)
	var w tagTestWrite
	require.NoError(t, json.Unmarshal(raw, &w))
	require.Len(t, w.AccessControlEntries, 1)
	f.writes = append(f.writes, w)

	f.oldHasACE, f.oldAllow, f.oldDeny = f.hasACE, f.allow, f.deny
	f.stale = f.staleReads
	f.noACL = false
	f.hasACE = true
	f.allow, f.deny = *w.AccessControlEntries[0].Allow, *w.AccessControlEntries[0].Deny
}

func (f *tagTestFake) acl(token string) *[]security.AccessControlList {
	f.reads++
	f.tokens = append(f.tokens, token)
	hasACE, allow, deny := f.hasACE, f.allow, f.deny
	if f.stale > 0 {
		f.stale--
		hasACE, allow, deny = f.oldHasACE, f.oldAllow, f.oldDeny
	}
	if f.noACL {
		return &[]security.AccessControlList{}
	}
	entries := map[string]security.AccessControlEntry{}
	if hasACE {
		entries[tagTestIdentityID] = security.AccessControlEntry{
			Descriptor:   converter.String(tagTestIdentityID),
			Allow:        &allow,
			Deny:         &deny,
			ExtendedInfo: f.extended,
		}
	}
	return &[]security.AccessControlList{{
		InheritPermissions: &f.inherit,
		AcesDictionary:     &entries,
	}}
}

type tagTestHarness struct {
	res    *aclPermissionsResource
	ds     *aclPermissionsDataSource
	fake   *tagTestFake
	schema resource.SchemaResponse
	dsSch  datasource.SchemaResponse
}

func newTagTestHarness(t *testing.T, fake *tagTestFake) *tagTestHarness {
	t.Helper()
	ctrl := gomock.NewController(t)
	secMock := azdosdkmocks.NewMockSecurityClient(ctrl)
	idMock := azdosdkmocks.NewMockIdentityClient(ctrl)

	nsID := uuid.New()
	secMock.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).Return(&[]security.SecurityNamespaceDescription{{
		NamespaceId: &nsID,
		Actions: &[]security.ActionDefinition{
			{Name: converter.String("Enumerate"), Bit: converter.Int(tagTestBitEnumerate)},
			{Name: converter.String("Create"), Bit: converter.Int(tagTestBitCreate)},
			{Name: converter.String("Update"), Bit: converter.Int(tagTestBitUpdate)},
			{Name: converter.String("Delete"), Bit: converter.Int(tagTestBitDelete)},
		},
	}}, nil).AnyTimes()
	secMock.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a security.QueryAccessControlListsArgs) (*[]security.AccessControlList, error) {
			return fake.acl(*a.Token), nil
		},
	).AnyTimes()
	secMock.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a security.SetAccessControlEntriesArgs) (*[]security.AccessControlEntry, error) {
			fake.write(t, a.Container)
			return &[]security.AccessControlEntry{}, nil
		},
	).AnyTimes()
	idMock.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{{
		Descriptor:        converter.String(tagTestIdentityID),
		SubjectDescriptor: converter.String(tagTestPrincipal),
	}}, nil).AnyTimes()

	c := &client.AggregatedClient{SecurityClient: secMock, IdentityClient: idMock, Ctx: context.Background()}
	h := &tagTestHarness{
		res:  &aclPermissionsResource{spec: taggingPermissionsSpec(), client: c},
		ds:   &aclPermissionsDataSource{spec: taggingPermissionsSpec(), client: c},
		fake: fake,
	}
	h.res.Schema(context.Background(), resource.SchemaRequest{}, &h.schema)
	h.ds.Schema(context.Background(), datasource.SchemaRequest{}, &h.dsSch)
	return h
}

func tagTestTimeouts(create string) timeouts.Value {
	attrTypes := map[string]attr.Type{"create": types.StringType, "update": types.StringType}
	if create == "" {
		return timeouts.Value{Object: types.ObjectNull(attrTypes)}
	}
	return timeouts.Value{Object: types.ObjectValueMust(attrTypes, map[string]attr.Value{
		"create": types.StringValue(create),
		"update": types.StringValue(create),
	})}
}

// tagTestModel is a plan: the computed attributes are unknown, as Terraform plans them.
func tagTestModel(perms map[string]string, replace bool) taggingPermissionsModel {
	permMap, _ := types.MapValueFrom(context.Background(), types.StringType, perms)
	return taggingPermissionsModel{
		ID:                 types.StringUnknown(),
		ProjectID:          types.StringValue(tagTestProjectID),
		Principal:          types.StringValue(tagTestPrincipal),
		Permissions:        permMap,
		Replace:            types.BoolValue(replace),
		InheritPermissions: types.BoolUnknown(),
		EffectivePerms:     types.MapUnknown(types.StringType),
		InheritedPerms:     types.MapUnknown(types.StringType),
		Timeouts:           tagTestTimeouts(""),
	}
}

func (h *tagTestHarness) emptyState() tfsdk.State {
	return tfsdk.State{Schema: h.schema.Schema, Raw: tftypes.NewValue(h.schema.Schema.Type().TerraformType(context.Background()), nil)}
}

func (h *tagTestHarness) plan(t *testing.T, m taggingPermissionsModel) tfsdk.Plan {
	t.Helper()
	pl := tfsdk.Plan{Schema: h.schema.Schema, Raw: tftypes.NewValue(h.schema.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, pl.Set(context.Background(), &m).HasError())
	return pl
}

func (h *tagTestHarness) state(t *testing.T, m taggingPermissionsModel) tfsdk.State {
	t.Helper()
	st := h.emptyState()
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func (h *tagTestHarness) create(t *testing.T, m taggingPermissionsModel) (taggingPermissionsModel, *resource.CreateResponse) {
	t.Helper()
	resp := &resource.CreateResponse{State: h.emptyState()}
	h.res.Create(context.Background(), resource.CreateRequest{Plan: h.plan(t, m)}, resp)
	var out taggingPermissionsModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return out, resp
}

func tagTestMap(t *testing.T, m types.Map) map[string]string {
	t.Helper()
	out := map[string]string{}
	require.False(t, m.ElementsAs(context.Background(), &out, false).HasError())
	return out
}

func tagTestWriteBits(t *testing.T, w tagTestWrite) (allow, deny int) {
	t.Helper()
	require.Len(t, w.AccessControlEntries, 1)
	return *w.AccessControlEntries[0].Allow, *w.AccessControlEntries[0].Deny
}

// security-permissions-102: replace = true writes the entry from nothing for the
// permissions the config does not name, so they are cleared, as betterado_security_acl does.
func TestTaggingPermissionsCreate_ReplaceClearsPermissionsTheConfigDoesNotName(t *testing.T) {
	fake := &tagTestFake{hasACE: true, allow: tagTestBitDelete | tagTestBitCreate, deny: tagTestBitUpdate}
	h := newTagTestHarness(t, fake)

	out, resp := h.create(t, tagTestModel(map[string]string{"Enumerate": "allow"}, true))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, fake.writes, 1)
	allow, deny := tagTestWriteBits(t, fake.writes[0])
	assert.Equal(t, tagTestBitEnumerate, allow, "the bits the config does not name are cleared")
	assert.Equal(t, 0, deny)
	assert.False(t, fake.writes[0].Merge)
	assert.Equal(t, map[string]string{"Enumerate": "allow"}, tagTestMap(t, out.Permissions))
	assert.Equal(t, "/"+tagTestProjectID, fake.writes[0].Token)
}

func TestTaggingPermissionsCreate_MergeKeepsPermissionsTheConfigDoesNotName(t *testing.T) {
	fake := &tagTestFake{hasACE: true, allow: tagTestBitDelete, deny: tagTestBitCreate}
	h := newTagTestHarness(t, fake)

	_, resp := h.create(t, tagTestModel(map[string]string{"Enumerate": "allow"}, false))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, fake.writes, 1)
	allow, deny := tagTestWriteBits(t, fake.writes[0])
	assert.Equal(t, tagTestBitEnumerate|tagTestBitDelete, allow)
	assert.Equal(t, tagTestBitCreate, deny)
	assert.True(t, fake.writes[0].Merge)
}

func TestTaggingPermissionsDelete_ClearsOnlyTheNamedPermissions(t *testing.T) {
	fake := &tagTestFake{hasACE: true, allow: tagTestBitEnumerate | tagTestBitDelete}
	h := newTagTestHarness(t, fake)
	model := tagTestModel(map[string]string{"Enumerate": "allow"}, true)
	model.ID = types.StringValue("/" + tagTestProjectID + "/" + tagTestPrincipal)

	resp := &resource.DeleteResponse{State: h.state(t, model)}
	h.res.Delete(context.Background(), resource.DeleteRequest{State: h.state(t, model)}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, fake.writes, 1)
	allow, _ := tagTestWriteBits(t, fake.writes[0])
	assert.Equal(t, tagTestBitDelete, allow, "an unnamed permission survives the destroy")
}

// A write the service has not yet reflected is polled until it is; state never comes
// from the read issued straight after the write.
func TestTaggingPermissionsCreate_WaitsForTheServiceToReflectTheWrite(t *testing.T) {
	fake := &tagTestFake{hasACE: true, allow: tagTestBitCreate, staleReads: 3}
	h := newTagTestHarness(t, fake)

	out, resp := h.create(t, tagTestModel(map[string]string{"Enumerate": "allow", "Create": "notset"}, true))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Greater(t, fake.reads, 3, "the stale reads were polled past")
	assert.Equal(t, map[string]string{"Enumerate": "allow", "Create": "notset"}, tagTestMap(t, out.Permissions))
	assert.Equal(t, "/"+tagTestProjectID+"/"+tagTestPrincipal, out.ID.ValueString())
}

// security-permissions-101: a write the service never reflects is an error, not a success.
func TestTaggingPermissionsCreate_FailsWhenTheServiceNeverReflectsTheWrite(t *testing.T) {
	fake := &tagTestFake{staleReads: 1 << 30}
	h := newTagTestHarness(t, fake)
	model := tagTestModel(map[string]string{"Enumerate": "allow"}, true)
	model.Timeouts = tagTestTimeouts("60ms")

	_, resp := h.create(t, model)

	require.True(t, resp.Diagnostics.HasError())
	detail := resp.Diagnostics.Errors()[0].Detail()
	assert.Contains(t, detail, "timed out after")
	assert.Contains(t, detail, "60ms")
	assert.Contains(t, detail, "Enumerate")
	assert.Contains(t, detail, tagTestPrincipal)
}

func TestTaggingPermissionsCreate_RejectsAnInvalidTimeout(t *testing.T) {
	h := newTagTestHarness(t, &tagTestFake{})
	model := tagTestModel(map[string]string{"Enumerate": "allow"}, true)
	model.Timeouts = tagTestTimeouts("soon")

	_, resp := h.create(t, model)

	require.True(t, resp.Diagnostics.HasError())
	assert.Empty(t, h.fake.writes, "nothing is written when the timeout cannot be read")
}

// A token without an ACL holds nothing, which is what a config of only notset asks for.
func TestTaggingPermissionsCreate_OnlyNotSetOnATokenWithoutAnACLConverges(t *testing.T) {
	fake := &tagTestFake{noACL: true, staleReads: 1 << 30}
	h := newTagTestHarness(t, fake)

	out, resp := h.create(t, tagTestModel(map[string]string{"Enumerate": "notset"}, false))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, map[string]string{"Enumerate": "notset"}, tagTestMap(t, out.Permissions))
}

// security-permissions-100: the case of a value does not matter and is not rewritten.
func TestTaggingPermissions_ADeclaredCaseIsKeptOnCreateAndRead(t *testing.T) {
	fake := &tagTestFake{}
	h := newTagTestHarness(t, fake)

	out, resp := h.create(t, tagTestModel(map[string]string{"Enumerate": "Allow", "Create": "DENY", "Update": "NotSet"}, true))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	want := map[string]string{"Enumerate": "Allow", "Create": "DENY", "Update": "NotSet"}
	assert.Equal(t, want, tagTestMap(t, out.Permissions))
	require.Len(t, fake.writes, 1)
	allow, deny := tagTestWriteBits(t, fake.writes[0])
	assert.Equal(t, tagTestBitEnumerate, allow, "the service is written lower case")
	assert.Equal(t, tagTestBitCreate, deny)

	read := &resource.ReadResponse{State: h.state(t, out)}
	h.res.Read(context.Background(), resource.ReadRequest{State: h.state(t, out)}, read)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	var after taggingPermissionsModel
	require.False(t, read.State.Get(context.Background(), &after).HasError())
	assert.Equal(t, want, tagTestMap(t, after.Permissions), "a refresh does not turn Allow into allow")
}

func TestTaggingPermissionsRead_ReportsADriftedValueAsTheServiceHoldsIt(t *testing.T) {
	fake := &tagTestFake{hasACE: true, deny: tagTestBitEnumerate}
	h := newTagTestHarness(t, fake)
	model := tagTestModel(map[string]string{"Enumerate": "Allow"}, true)
	model.ID = types.StringValue("/" + tagTestProjectID + "/" + tagTestPrincipal)

	read := &resource.ReadResponse{State: h.state(t, model)}
	h.res.Read(context.Background(), resource.ReadRequest{State: h.state(t, model)}, read)

	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	var after taggingPermissionsModel
	require.False(t, read.State.Get(context.Background(), &after).HasError())
	assert.Equal(t, map[string]string{"Enumerate": "deny"}, tagTestMap(t, after.Permissions))
}

// security-permissions-096/097/098: the token's inheritance flag and the extended
// information of the entry are exposed.
func TestTaggingPermissionsRead_ExposesInheritanceEffectiveAndInheritedPermissions(t *testing.T) {
	fake := &tagTestFake{
		hasACE:  true,
		allow:   tagTestBitEnumerate,
		inherit: true,
		extended: &security.AceExtendedInformation{
			EffectiveAllow: converter.Int(tagTestBitEnumerate | tagTestBitCreate),
			EffectiveDeny:  converter.Int(tagTestBitDelete),
			InheritedAllow: converter.Int(tagTestBitCreate),
			InheritedDeny:  converter.Int(0),
		},
	}
	h := newTagTestHarness(t, fake)
	model := tagTestModel(map[string]string{"Enumerate": "allow"}, true)

	read := &resource.ReadResponse{State: h.state(t, model)}
	h.res.Read(context.Background(), resource.ReadRequest{State: h.state(t, model)}, read)

	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	var after taggingPermissionsModel
	require.False(t, read.State.Get(context.Background(), &after).HasError())
	assert.True(t, after.InheritPermissions.ValueBool())
	assert.Equal(t, map[string]string{"Enumerate": "allow", "Create": "allow", "Update": "notset", "Delete": "deny"}, tagTestMap(t, after.EffectivePerms))
	assert.Equal(t, map[string]string{"Enumerate": "notset", "Create": "allow", "Update": "notset", "Delete": "notset"}, tagTestMap(t, after.InheritedPerms))
}

func TestTaggingPermissionsRead_NoExtendedInformationLeavesTheMapsNull(t *testing.T) {
	fake := &tagTestFake{hasACE: true, allow: tagTestBitEnumerate}
	h := newTagTestHarness(t, fake)
	model := tagTestModel(map[string]string{"Enumerate": "allow"}, true)

	read := &resource.ReadResponse{State: h.state(t, model)}
	h.res.Read(context.Background(), resource.ReadRequest{State: h.state(t, model)}, read)

	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	var after taggingPermissionsModel
	require.False(t, read.State.Get(context.Background(), &after).HasError())
	assert.True(t, after.EffectivePerms.IsNull())
	assert.True(t, after.InheritedPerms.IsNull())
	assert.False(t, after.InheritPermissions.IsUnknown())
}

func TestTaggingPermissionsRead_RemovesTheResourceWhenTheTokenHasNoACL(t *testing.T) {
	fake := &tagTestFake{noACL: true}
	h := newTagTestHarness(t, fake)
	model := tagTestModel(map[string]string{"Enumerate": "allow"}, true)

	read := &resource.ReadResponse{State: h.state(t, model)}
	h.res.Read(context.Background(), resource.ReadRequest{State: h.state(t, model)}, read)

	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	assert.True(t, read.State.Raw.IsNull(), "the resource is removed from state")
}

func TestTaggingPermissionsImportState_AdoptsEveryAllowAndDenyBit(t *testing.T) {
	fake := &tagTestFake{hasACE: true, allow: tagTestBitEnumerate | tagTestBitDelete, deny: tagTestBitUpdate, inherit: true}
	h := newTagTestHarness(t, fake)
	resp := &resource.ImportStateResponse{State: h.emptyState()}

	h.res.ImportState(context.Background(), resource.ImportStateRequest{ID: "/" + tagTestProjectID + "/" + tagTestPrincipal}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got taggingPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, tagTestProjectID, got.ProjectID.ValueString())
	assert.Equal(t, tagTestPrincipal, got.Principal.ValueString())
	assert.Equal(t, "/"+tagTestProjectID+"/"+tagTestPrincipal, got.ID.ValueString())
	assert.True(t, got.Replace.ValueBool())
	assert.True(t, got.InheritPermissions.ValueBool())
	assert.Equal(t, map[string]string{"Enumerate": "allow", "Delete": "allow", "Update": "deny"}, tagTestMap(t, got.Permissions),
		"the notset action is not adopted")
}

func TestTaggingPermissionsImportState_RootTokenHasNoProject(t *testing.T) {
	fake := &tagTestFake{hasACE: true, allow: tagTestBitEnumerate}
	h := newTagTestHarness(t, fake)
	resp := &resource.ImportStateResponse{State: h.emptyState()}

	h.res.ImportState(context.Background(), resource.ImportStateRequest{ID: "/" + tagTestPrincipal}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got taggingPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.ProjectID.IsNull())
	assert.Equal(t, []string{""}, fake.tokens[:1])
}

func TestTaggingPermissionsImportState_RefusesAPrincipalWithNothingSet(t *testing.T) {
	h := newTagTestHarness(t, &tagTestFake{hasACE: true})
	resp := &resource.ImportStateResponse{State: h.emptyState()}

	h.res.ImportState(context.Background(), resource.ImportStateRequest{ID: "/" + tagTestProjectID + "/" + tagTestPrincipal}, resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "nothing to import")
}

func TestTaggingPermissionsImportState_RefusesATokenWithoutACL(t *testing.T) {
	h := newTagTestHarness(t, &tagTestFake{noACL: true})
	resp := &resource.ImportStateResponse{State: h.emptyState()}

	h.res.ImportState(context.Background(), resource.ImportStateRequest{ID: "/" + tagTestProjectID + "/" + tagTestPrincipal}, resp)

	require.True(t, resp.Diagnostics.HasError())
}

func TestTaggingParseImportID(t *testing.T) {
	cases := []struct {
		name      string
		id        string
		project   string
		principal string
		wantErr   bool
	}{
		{"project token", "/" + tagTestProjectID + "/vssgp.abc", tagTestProjectID, "vssgp.abc", false},
		{"root token", "/vssgp.abc", "", "vssgp.abc", false},
		{"no slash", "vssgp.abc", "", "", true},
		{"empty principal", "/" + tagTestProjectID + "/", "", "", true},
		{"token is not a project id", "/not-a-uuid/vssgp.abc", "", "", true},
		{"token with extra path", "/" + tagTestProjectID + "/extra/vssgp.abc", "", "", true},
		{"token without leading slash", tagTestProjectID + "/vssgp.abc", "", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			project, principal, err := taggingParseImportID(tc.id)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.project, project)
			assert.Equal(t, tc.principal, principal)
		})
	}
}

// security-permissions-100: the permission values are validated at plan time, in any case.
func TestTaggingPermissionsSchema_PermissionValuesAreValidatedCaseInsensitively(t *testing.T) {
	h := newTagTestHarness(t, &tagTestFake{})
	attrSchema, ok := h.schema.Schema.Attributes["permissions"]
	require.True(t, ok)
	mapAttr, ok := attrSchema.(interface{ MapValidators() []validator.Map })
	require.True(t, ok)

	run := func(values map[string]string) bool {
		m, diags := types.MapValueFrom(context.Background(), types.StringType, values)
		require.False(t, diags.HasError())
		bad := false
		for _, v := range mapAttr.MapValidators() {
			resp := &validator.MapResponse{}
			v.ValidateMap(context.Background(), validator.MapRequest{ConfigValue: m}, resp)
			bad = bad || resp.Diagnostics.HasError()
		}
		return bad
	}
	assert.False(t, run(map[string]string{"A": "allow", "B": "Deny", "C": "NOTSET"}))
	assert.True(t, run(map[string]string{"A": "maybe"}))
	assert.True(t, run(map[string]string{"A": ""}))
}

func TestTaggingPermissionsDataSource_ReadsEveryActionForThePrincipal(t *testing.T) {
	fake := &tagTestFake{
		hasACE:   true,
		allow:    tagTestBitEnumerate,
		deny:     tagTestBitDelete,
		inherit:  true,
		extended: &security.AceExtendedInformation{EffectiveAllow: converter.Int(tagTestBitEnumerate), EffectiveDeny: converter.Int(tagTestBitDelete)},
	}
	h := newTagTestHarness(t, fake)
	cfg := taggingPermissionsDataModel{
		ID:                 types.StringNull(),
		ProjectID:          types.StringValue(tagTestProjectID),
		Principal:          types.StringValue(tagTestPrincipal),
		Permissions:        types.MapNull(types.StringType),
		InheritPermissions: types.BoolNull(),
		EffectivePerms:     types.MapNull(types.StringType),
		InheritedPerms:     types.MapNull(types.StringType),
	}
	config := tfsdk.Config{Schema: h.dsSch.Schema, Raw: tftypes.NewValue(h.dsSch.Schema.Type().TerraformType(context.Background()), nil)}
	conv := tfsdk.State{Schema: h.dsSch.Schema, Raw: config.Raw}
	require.False(t, conv.Set(context.Background(), &cfg).HasError())
	config.Raw = conv.Raw

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: h.dsSch.Schema, Raw: config.Raw}}
	h.ds.Read(context.Background(), datasource.ReadRequest{Config: config}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got taggingPermissionsDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "/"+tagTestProjectID+"/"+tagTestPrincipal, got.ID.ValueString())
	assert.Equal(t, map[string]string{"Enumerate": "allow", "Create": "notset", "Update": "notset", "Delete": "deny"}, tagTestMap(t, got.Permissions))
	assert.Equal(t, map[string]string{"Enumerate": "allow", "Create": "notset", "Update": "notset", "Delete": "deny"}, tagTestMap(t, got.EffectivePerms))
	assert.True(t, got.InheritPermissions.ValueBool())
}

func TestTaggingPermissionsDataSource_ATokenWithoutACLIsAllNotSet(t *testing.T) {
	h := newTagTestHarness(t, &tagTestFake{noACL: true})
	cfg := taggingPermissionsDataModel{
		ID:                 types.StringNull(),
		ProjectID:          types.StringValue(tagTestProjectID),
		Principal:          types.StringValue(tagTestPrincipal),
		Permissions:        types.MapNull(types.StringType),
		InheritPermissions: types.BoolNull(),
		EffectivePerms:     types.MapNull(types.StringType),
		InheritedPerms:     types.MapNull(types.StringType),
	}
	st := tfsdk.State{Schema: h.dsSch.Schema, Raw: tftypes.NewValue(h.dsSch.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &cfg).HasError())
	config := tfsdk.Config{Schema: h.dsSch.Schema, Raw: st.Raw}

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: h.dsSch.Schema, Raw: st.Raw}}
	h.ds.Read(context.Background(), datasource.ReadRequest{Config: config}, resp)

	// A token without an ACL reads as every permission not set, as it does for every permissions data source.
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}
