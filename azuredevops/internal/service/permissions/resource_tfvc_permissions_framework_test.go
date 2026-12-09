//go:build all || permissions || resource_tfvc_permissions

package permissions

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
)

type tfvcPermissionsModel struct {
	Timeouts    timeouts.Value `tfsdk:"timeouts"`
	ID          types.String   `tfsdk:"id"`
	ProjectID   types.String   `tfsdk:"project_id"`
	Path        types.String   `tfsdk:"path"`
	Principal   types.String   `tfsdk:"principal"`
	Permissions types.Map      `tfsdk:"permissions"`
	Replace     types.Bool     `tfsdk:"replace"`
}

const (
	tfvcPermsProject    = "7b3a1c52-8a1f-4a63-b4a5-0c2f1f0f6e11"
	tfvcPermsDescriptor = "Microsoft.TeamFoundation.Identity;S-1-9-1-1"
	tfvcPermsSubject    = "vssgp.Uy0xLTktMS0x"
)

func tfvcPermsStr(s string) *string { return &s }

func tfvcPermsInt(i int) *int { return &i }

// tfvcPermsSecurityFake is an in-memory version control ACL. A write becomes readable only after
// staleReads reads that still show the entry as it was before.
type tfvcPermsSecurityFake struct {
	security.Client

	mu         sync.Mutex
	acls       map[string]map[string]security.AccessControlEntry // token -> descriptor -> ACE
	staleReads int
	staleLeft  int
	pending    map[string]map[string]security.AccessControlEntry
	sets       []map[string]interface{}
	queryErr   error
	queries    int
}

func newTfvcPermsSecurityFake() *tfvcPermsSecurityFake {
	return &tfvcPermsSecurityFake{
		acls:    map[string]map[string]security.AccessControlEntry{},
		pending: map[string]map[string]security.AccessControlEntry{},
	}
}

func (f *tfvcPermsSecurityFake) QuerySecurityNamespaces(_ context.Context, _ security.QuerySecurityNamespacesArgs) (*[]security.SecurityNamespaceDescription, error) {
	return &[]security.SecurityNamespaceDescription{{Actions: &[]security.ActionDefinition{
		{Name: tfvcPermsStr("Read"), Bit: tfvcPermsInt(1)},
		{Name: tfvcPermsStr("Checkin"), Bit: tfvcPermsInt(4)},
		{Name: tfvcPermsStr("Merge"), Bit: tfvcPermsInt(4096)},
	}}}, nil
}

func (f *tfvcPermsSecurityFake) QueryAccessControlLists(_ context.Context, args security.QueryAccessControlListsArgs) (*[]security.AccessControlList, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queries++
	if f.queryErr != nil {
		return nil, f.queryErr
	}
	if f.staleLeft > 0 {
		f.staleLeft--
		if f.staleLeft == 0 {
			for tok, aces := range f.pending {
				f.acls[tok] = aces
			}
			f.pending = map[string]map[string]security.AccessControlEntry{}
		}
	}
	aces, ok := f.acls[*args.Token]
	if !ok {
		return &[]security.AccessControlList{}, nil
	}
	dict := map[string]security.AccessControlEntry{}
	for d, a := range aces {
		dict[d] = a
	}
	return &[]security.AccessControlList{{Token: args.Token, AcesDictionary: &dict}}, nil
}

func (f *tfvcPermsSecurityFake) SetAccessControlEntries(_ context.Context, args security.SetAccessControlEntriesArgs) (*[]security.AccessControlEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, err := json.Marshal(args.Container)
	if err != nil {
		return nil, err
	}
	var container map[string]interface{}
	if err := json.Unmarshal(raw, &container); err != nil {
		return nil, err
	}
	f.sets = append(f.sets, container)
	token := container["token"].(string)
	target := f.acls
	if f.staleReads > 0 {
		// the previous entry stays readable until the stale window ends
		f.pending[token] = map[string]security.AccessControlEntry{}
		for d, a := range f.acls[token] {
			f.pending[token][d] = a
		}
		f.staleLeft = f.staleReads
		target = f.pending
	}
	if target[token] == nil {
		target[token] = map[string]security.AccessControlEntry{}
	}
	for _, e := range container["accessControlEntries"].([]interface{}) {
		entry := e.(map[string]interface{})
		ace := security.AccessControlEntry{Descriptor: tfvcPermsStr(entry["descriptor"].(string))}
		ace.Allow = tfvcPermsInt(int(entry["allow"].(float64)))
		ace.Deny = tfvcPermsInt(int(entry["deny"].(float64)))
		target[token][*ace.Descriptor] = ace
	}
	return &[]security.AccessControlEntry{}, nil
}

type tfvcPermsIdentityFake struct {
	identity.Client
}

func (tfvcPermsIdentityFake) ReadIdentities(_ context.Context, _ identity.ReadIdentitiesArgs) (*[]identity.Identity, error) {
	return &[]identity.Identity{{
		Descriptor:        tfvcPermsStr(tfvcPermsDescriptor),
		SubjectDescriptor: tfvcPermsStr(tfvcPermsSubject),
	}}, nil
}

func tfvcPermsResource(t *testing.T, f *tfvcPermsSecurityFake) (resource.Resource, resource.SchemaResponse) {
	t.Helper()
	tfvcPermissionsPollInterval = time.Millisecond
	tfvcPermissionsSyncTimeout = 2 * time.Second
	r := NewTfvcPermissionsResource()
	var sr resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &sr)
	var cr resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(), resource.ConfigureRequest{
		ProviderData: &client.AggregatedClient{Ctx: context.Background(), SecurityClient: f, IdentityClient: tfvcPermsIdentityFake{}},
	}, &cr)
	require.False(t, cr.Diagnostics.HasError(), "%v", cr.Diagnostics)
	return r, sr
}

func tfvcPermsModel(path string, perms map[string]string, replace bool) tfvcPermissionsModel {
	elems := map[string]types.String{}
	for k, v := range perms {
		elems[k] = types.StringValue(v)
	}
	m, _ := types.MapValueFrom(context.Background(), types.StringType, elems)
	pth := types.StringNull()
	if path != "" {
		pth = types.StringValue(path)
	}
	return tfvcPermissionsModel{
		Timeouts:    aclPermissionsNullTimeouts(),
		ID:          types.StringUnknown(),
		ProjectID:   types.StringValue(tfvcPermsProject),
		Path:        pth,
		Principal:   types.StringValue(tfvcPermsSubject),
		Permissions: m,
		Replace:     types.BoolValue(replace),
	}
}

func tfvcPermsRaw(sr resource.SchemaResponse) tftypes.Value {
	return tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)
}

func tfvcPermsPlan(t *testing.T, sr resource.SchemaResponse, m tfvcPermissionsModel) tfsdk.Plan {
	t.Helper()
	pl := tfsdk.Plan{Schema: sr.Schema, Raw: tfvcPermsRaw(sr)}
	require.False(t, pl.Set(context.Background(), &m).HasError())
	return pl
}

func tfvcPermsState(t *testing.T, sr resource.SchemaResponse, m tfvcPermissionsModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: sr.Schema, Raw: tfvcPermsRaw(sr)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func tfvcPermsModelOf(t *testing.T, st tfsdk.State) tfvcPermissionsModel {
	t.Helper()
	var m tfvcPermissionsModel
	require.False(t, st.Get(context.Background(), &m).HasError())
	return m
}

func tfvcPermsCreate(t *testing.T, f *tfvcPermsSecurityFake, m tfvcPermissionsModel) (*resource.CreateResponse, resource.SchemaResponse) {
	t.Helper()
	r, sr := tfvcPermsResource(t, f)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sr.Schema, Raw: tfvcPermsRaw(sr)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfvcPermsPlan(t, sr, m)}, resp)
	return resp, sr
}

func TestTfvcPermissionsToken(t *testing.T) {
	for name, tc := range map[string]struct {
		path    string
		want    string
		wantErr bool
	}{
		"root":                {"", "$/" + tfvcPermsProject, false},
		"path":                {"src/app", "$/" + tfvcPermsProject + "/src/app", false},
		"leading slash":       {"/src/app", "$/" + tfvcPermsProject + "/src/app", false},
		"backslashes":         {`\src\app\`, "$/" + tfvcPermsProject + "/src/app", false},
		"slash only is root":  {"/", "$/" + tfvcPermsProject, false},
		"parent segment":      {"src/../x", "", true},
		"empty inner segment": {"src//x", "", true},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := tfvcPermissionsToken(tfvcPermsProject, tc.path)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
	_, err := tfvcPermissionsToken("", "src")
	require.Error(t, err)
}

func TestTfvcPermissionsParseID(t *testing.T) {
	proj, p, principal, err := tfvcPermissionsParseID("$/" + tfvcPermsProject + "/src/app/" + tfvcPermsSubject)
	require.NoError(t, err)
	require.Equal(t, tfvcPermsProject, proj)
	require.Equal(t, "src/app", p)
	require.Equal(t, tfvcPermsSubject, principal)

	proj, p, principal, err = tfvcPermissionsParseID("$/" + tfvcPermsProject + "/" + tfvcPermsSubject)
	require.NoError(t, err)
	require.Equal(t, tfvcPermsProject, proj)
	require.Empty(t, p)
	require.Equal(t, tfvcPermsSubject, principal)

	for _, bad := range []string{"", tfvcPermsProject + "/" + tfvcPermsSubject, "$/" + tfvcPermsProject, "$/Contoso/" + tfvcPermsSubject, "$/" + tfvcPermsProject + "//" + tfvcPermsSubject} {
		_, _, _, err := tfvcPermissionsParseID(bad)
		require.Error(t, err, "id %q", bad)
	}
}

func TestTfvcPermissionsSchemaValidators(t *testing.T) {
	r := NewTfvcPermissionsResource()
	var sr resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &sr)

	run := func(attr, value string) bool {
		a := sr.Schema.Attributes[attr]
		sa, ok := a.(interface {
			StringValidators() []validator.String
		})
		require.True(t, ok)
		for _, v := range sa.StringValidators() {
			var resp validator.StringResponse
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, &resp)
			if resp.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}
	require.True(t, run("project_id", tfvcPermsProject))
	require.False(t, run("project_id", "Contoso"))
	require.True(t, run("path", "src/app"))
	require.False(t, run("path", "   "))
	require.False(t, run("path", "$/Contoso/src"))
	require.True(t, run("principal", tfvcPermsSubject))
	require.False(t, run("principal", " "))
}

func TestTfvcPermissionsCreateWritesTheTokenAndRegistersAnID(t *testing.T) {
	f := newTfvcPermsSecurityFake()
	resp, _ := tfvcPermsCreate(t, f, tfvcPermsModel("src/app", map[string]string{"Read": "Allow", "Merge": "Deny"}, true))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, f.sets, 1)
	require.Equal(t, "$/"+tfvcPermsProject+"/src/app", f.sets[0]["token"])
	require.Equal(t, false, f.sets[0]["merge"], "replace=true must not merge")
	aces := f.acls["$/"+tfvcPermsProject+"/src/app"]
	require.Equal(t, 1, *aces[tfvcPermsDescriptor].Allow)
	require.Equal(t, 4096, *aces[tfvcPermsDescriptor].Deny)

	m := tfvcPermsModelOf(t, resp.State)
	require.Equal(t, "$/"+tfvcPermsProject+"/src/app/"+tfvcPermsSubject, m.ID.ValueString())
}

func TestTfvcPermissionsCreateWaitsOutAStaleRead(t *testing.T) {
	f := newTfvcPermsSecurityFake()
	f.staleReads = 3
	resp, _ := tfvcPermsCreate(t, f, tfvcPermsModel("", map[string]string{"Checkin": "Allow"}, true))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.GreaterOrEqual(t, f.queries, 4, "create must keep reading until the write is visible")
	require.Contains(t, tfvcPermsModelOf(t, resp.State).ID.ValueString(), "$/"+tfvcPermsProject+"/")
}

func TestTfvcPermissionsCreateTimesOutWhenTheWriteNeverShows(t *testing.T) {
	f := newTfvcPermsSecurityFake()
	f.staleReads = 1 << 30
	r, sr := tfvcPermsResource(t, f)
	tfvcPermissionsSyncTimeout = 50 * time.Millisecond
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sr.Schema, Raw: tfvcPermsRaw(sr)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfvcPermsPlan(t, sr, tfvcPermsModel("", map[string]string{"Checkin": "Allow"}, true))}, resp)
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

func TestTfvcPermissionsCreateAllNotSetNeedsNoEntry(t *testing.T) {
	f := newTfvcPermsSecurityFake()
	f.staleReads = 1 << 30
	r, sr := tfvcPermsResource(t, f)
	tfvcPermissionsSyncTimeout = 50 * time.Millisecond
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sr.Schema, Raw: tfvcPermsRaw(sr)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfvcPermsPlan(t, sr, tfvcPermsModel("", map[string]string{"Checkin": "NotSet"}, true))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestTfvcPermissionsCreateReturnsTheQueryError(t *testing.T) {
	f := newTfvcPermsSecurityFake()
	f.queryErr = errors.New("boom")
	resp, _ := tfvcPermsCreate(t, f, tfvcPermsModel("", map[string]string{"Read": "Allow"}, true))
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestTfvcPermissionsUpdateWithMergeKeepsTheOtherBits(t *testing.T) {
	f := newTfvcPermsSecurityFake()
	created, sr := tfvcPermsCreate(t, f, tfvcPermsModel("", map[string]string{"Read": "Allow"}, true))
	require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)

	r, _ := tfvcPermsResource(t, f)
	upd := tfvcPermsModel("", map[string]string{"Merge": "Deny"}, false)
	upd.ID = tfvcPermsModelOf(t, created.State).ID
	resp := &resource.UpdateResponse{State: created.State}
	r.Update(context.Background(), resource.UpdateRequest{Plan: tfvcPermsPlan(t, sr, upd), State: created.State}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Equal(t, true, f.sets[1]["merge"])
	ace := f.acls["$/"+tfvcPermsProject][tfvcPermsDescriptor]
	require.Equal(t, 1, *ace.Allow, "the Read allow set earlier survives")
	require.Equal(t, 4096, *ace.Deny)
}

func TestTfvcPermissionsReadReportsOnlyTheManagedPermissions(t *testing.T) {
	f := newTfvcPermsSecurityFake()
	token := "$/" + tfvcPermsProject + "/src"
	f.acls[token] = map[string]security.AccessControlEntry{tfvcPermsDescriptor: {Allow: tfvcPermsInt(1 | 4), Deny: tfvcPermsInt(4096)}}
	r, sr := tfvcPermsResource(t, f)

	state := tfvcPermsState(t, sr, tfvcPermsModel("src", map[string]string{"Read": "allow", "Merge": "notset"}, true))
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	got := map[string]string{}
	require.False(t, tfvcPermsModelOf(t, resp.State).Permissions.ElementsAs(context.Background(), &got, false).HasError())
	require.Equal(t, map[string]string{"Read": "allow", "Merge": "deny"}, got, "drift in Merge is reported, Checkin is not managed")
}

func TestTfvcPermissionsReadWithoutAnACLRemovesTheResource(t *testing.T) {
	f := newTfvcPermsSecurityFake()
	r, sr := tfvcPermsResource(t, f)
	state := tfvcPermsState(t, sr, tfvcPermsModel("src", map[string]string{"Read": "allow"}, true))
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.True(t, resp.State.Raw.IsNull(), "an ACL that is gone removes the resource from state")
}

func TestTfvcPermissionsReadKeepsStateOnAnyOtherError(t *testing.T) {
	f := newTfvcPermsSecurityFake()
	code := http.StatusInternalServerError
	f.queryErr = azuredevops.WrappedError{StatusCode: &code}
	r, sr := tfvcPermsResource(t, f)
	state := tfvcPermsState(t, sr, tfvcPermsModel("src", map[string]string{"Read": "allow"}, true))
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	require.True(t, resp.Diagnostics.HasError())
	require.False(t, resp.State.Raw.IsNull())
}

func TestTfvcPermissionsReadAfterImportReportsEverySetPermission(t *testing.T) {
	f := newTfvcPermsSecurityFake()
	f.acls["$/"+tfvcPermsProject] = map[string]security.AccessControlEntry{tfvcPermsDescriptor: {Allow: tfvcPermsInt(1 | 4), Deny: tfvcPermsInt(4096)}}
	r, sr := tfvcPermsResource(t, f)

	imp := &resource.ImportStateResponse{State: tfsdk.State{Schema: sr.Schema, Raw: tfvcPermsRaw(sr)}}
	r.(resource.ResourceWithImportState).ImportState(context.Background(), resource.ImportStateRequest{ID: "$/" + tfvcPermsProject + "/" + tfvcPermsSubject}, imp)
	require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)

	resp := &resource.ReadResponse{State: imp.State}
	r.Read(context.Background(), resource.ReadRequest{State: imp.State}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	m := tfvcPermsModelOf(t, resp.State)
	require.True(t, m.Path.IsNull())
	require.True(t, m.Replace.ValueBool())
	got := map[string]string{}
	require.False(t, m.Permissions.ElementsAs(context.Background(), &got, false).HasError())
	require.Equal(t, map[string]string{"Read": "allow", "Checkin": "allow", "Merge": "deny"}, got)
}

func TestTfvcPermissionsImportRejectsABadID(t *testing.T) {
	r, sr := tfvcPermsResource(t, newTfvcPermsSecurityFake())
	imp := &resource.ImportStateResponse{State: tfsdk.State{Schema: sr.Schema, Raw: tfvcPermsRaw(sr)}}
	r.(resource.ResourceWithImportState).ImportState(context.Background(), resource.ImportStateRequest{ID: "nope"}, imp)
	require.True(t, imp.Diagnostics.HasError())
}

func TestTfvcPermissionsDeleteClearsTheManagedBits(t *testing.T) {
	f := newTfvcPermsSecurityFake()
	created, _ := tfvcPermsCreate(t, f, tfvcPermsModel("src", map[string]string{"Read": "Allow", "Merge": "Deny"}, true))
	require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)

	r, _ := tfvcPermsResource(t, f)
	resp := &resource.DeleteResponse{State: created.State}
	r.Delete(context.Background(), resource.DeleteRequest{State: created.State}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	ace := f.acls["$/"+tfvcPermsProject+"/src"][tfvcPermsDescriptor]
	require.Equal(t, 0, *ace.Allow)
	require.Equal(t, 0, *ace.Deny)
}

func TestTfvcPermissionsRegistersTheTypeName(t *testing.T) {
	var resp resource.MetadataResponse
	NewTfvcPermissionsResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	require.Equal(t, "betterado_tfvc_permissions", resp.TypeName)
}
