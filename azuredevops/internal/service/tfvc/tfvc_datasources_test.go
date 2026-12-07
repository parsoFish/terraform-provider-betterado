//go:build all || tfvc

package tfvc

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/require"
)

// tfvcDSRead drives ds.Read with the given config values (every other attribute
// null) through the real schema.
func tfvcDSRead(t *testing.T, ds datasource.DataSource, f *tfvcFake, cfg map[string]tftypes.Value) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	var cr datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(ctx, datasource.ConfigureRequest{ProviderData: tfvcAgg(f)}, &cr)
	require.False(t, cr.Diagnostics.HasError(), "%v", cr.Diagnostics)
	var sr datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &sr)
	require.False(t, sr.Diagnostics.HasError(), "%v", sr.Diagnostics)
	objType := sr.Schema.Type().TerraformType(ctx).(tftypes.Object)
	all := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		all[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range cfg {
		_, known := objType.AttributeTypes[name]
		require.True(t, known, "unknown attribute %q", name)
		all[name] = v
	}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sr.Schema, Raw: tftypes.NewValue(objType, all)}}, resp)
	return resp
}

func tfvcTfString(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }
func tfvcTfBool(b bool) tftypes.Value     { return tftypes.NewValue(tftypes.Bool, b) }
func tfvcTfNumber(n int64) tftypes.Value  { return tftypes.NewValue(tftypes.Number, n) }

func tfvcDSAttr[T any](t *testing.T, resp *datasource.ReadResponse, p path.Path) T {
	t.Helper()
	var v T
	require.False(t, resp.State.GetAttribute(context.Background(), p, &v).HasError(), "reading %s", p)
	return v
}

func TestTfvcBranchesDataSource_ListsBranchesSortedWithTheirDetail(t *testing.T) {
	f := newTfvcFake()
	f.addBranch("$/Contoso/Release")
	f.addBranch("$/Contoso/Main")
	mappingType, mappingItem := "mapped", "$/Contoso/Main"
	f.branches["$/Contoso/Main"].Mappings = &[]git.TfvcBranchMapping{{ServerItem: &mappingItem, Type: &mappingType}}
	f.branches["$/Contoso/Main"].Children = &[]git.TfvcBranch{{Path: tfvcStr("$/Contoso/Release")}}
	f.branches["$/Contoso/Main"].RelatedBranches = &[]git.TfvcShallowBranchRef{{Path: tfvcStr("$/Fabrikam/Main")}}

	resp := tfvcDSRead(t, NewBranchesDataSource(), f, map[string]tftypes.Value{
		"project_id": tfvcTfString("Contoso"), "include_children": tfvcTfBool(true), "include_deleted": tfvcTfBool(true),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, f.listArgs, 1)
	require.Equal(t, "Contoso", *f.listArgs[0].Project)
	require.True(t, *f.listArgs[0].IncludeChildren)
	require.True(t, *f.listArgs[0].IncludeDeleted)
	require.Nil(t, f.listArgs[0].IncludeParent, "an unset flag is not sent")

	require.Equal(t, "Contoso", tfvcDSAttr[types.String](t, resp, path.Root("id")).ValueString())
	require.Equal(t, "$/Contoso/Main", tfvcDSAttr[types.String](t, resp, path.Root("branches").AtListIndex(0).AtName("path")).ValueString())
	require.Equal(t, "$/Contoso/Release", tfvcDSAttr[types.String](t, resp, path.Root("branches").AtListIndex(1).AtName("path")).ValueString())
	require.Equal(t, "mapped", tfvcDSAttr[types.String](t, resp, path.Root("branches").AtListIndex(0).AtName("mappings").AtListIndex(0).AtName("type")).ValueString())
	require.Equal(t, "Fabrikam Admin", tfvcDSAttr[types.String](t, resp, path.Root("branches").AtListIndex(0).AtName("owner").AtName("display_name")).ValueString())
	require.Equal(t, "$/Contoso/Release", tfvcDSAttr[types.String](t, resp, path.Root("branches").AtListIndex(0).AtName("child_paths").AtListIndex(0)).ValueString())
	require.Equal(t, "$/Fabrikam/Main", tfvcDSAttr[types.String](t, resp, path.Root("branches").AtListIndex(0).AtName("related_branch_paths").AtListIndex(0)).ValueString())
}

func TestTfvcBranchesDataSource_ANoBranchOrganisationIsAnEmptyList(t *testing.T) {
	resp := tfvcDSRead(t, NewBranchesDataSource(), newTfvcFake(), nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "all", tfvcDSAttr[types.String](t, resp, path.Root("id")).ValueString())
	require.Empty(t, tfvcDSAttr[types.List](t, resp, path.Root("branches")).Elements())
}

func TestTfvcBranchesDataSource_ScopePathListsReferences(t *testing.T) {
	f := newTfvcFake()
	f.addBranch("$/Contoso/Main")
	resp := tfvcDSRead(t, NewBranchesDataSource(), f, map[string]tftypes.Value{"scope_path": tfvcTfString("$/Contoso")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Empty(t, f.listArgs)
	require.Equal(t, "$/Contoso", *f.refArgs[0].ScopePath)
	require.Equal(t, ":$/Contoso", tfvcDSAttr[types.String](t, resp, path.Root("id")).ValueString()[len("all"):])
	require.Equal(t, "$/Contoso/Main", tfvcDSAttr[types.String](t, resp, path.Root("branches").AtListIndex(0).AtName("path")).ValueString())
	require.True(t, tfvcDSAttr[types.String](t, resp, path.Root("branches").AtListIndex(0).AtName("parent_path")).IsNull())
}

func TestTfvcBranchesDataSource_ServiceErrorIsReported(t *testing.T) {
	f := newTfvcFake()
	f.getErr = tfvcHTTPError(500)
	resp := tfvcDSRead(t, NewBranchesDataSource(), f, nil)
	require.True(t, resp.Diagnostics.HasError())
	require.Equal(t, "Error listing TFVC branches", resp.Diagnostics.Errors()[0].Summary())
}

func tfvcSeededChangeset(f *tfvcFake) {
	id, author := 7, "Fabrikam Admin"
	changeType := git.VersionControlChangeType("add, edit")
	comment := "first"
	truncated, more := false, true
	account := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	project := uuid.MustParse("99999999-2222-3333-4444-555555555555")
	f.changesets[7] = &git.TfvcChangeset{
		ChangesetId: &id, Comment: &comment, CommentTruncated: &truncated, HasMoreChanges: &more, AccountId: &account,
		Author:         &webapi.IdentityRef{DisplayName: &author},
		CreatedDate:    &azuredevops.Time{Time: mustTime("2026-01-02T03:04:05Z")},
		TeamProjectIds: &[]uuid.UUID{project},
		CheckinNotes:   &[]git.CheckinNote{{Name: tfvcStr("Reviewer"), Value: tfvcStr("Contoso Lead")}},
		PolicyOverride: &git.TfvcPolicyOverrideInfo{Comment: tfvcStr("urgent"), PolicyFailures: &[]git.TfvcPolicyFailureInfo{{PolicyName: tfvcStr("Builds"), Message: tfvcStr("red")}}},
		Changes: &[]git.TfvcChange{{
			ChangeType: &changeType, SourceServerItem: tfvcStr("$/Contoso/Old"),
			Item:         map[string]interface{}{"path": "$/Contoso/New", "version": float64(7), "isFolder": true},
			MergeSources: &[]git.TfvcMergeSource{{ServerItem: tfvcStr("$/Contoso/Old"), IsRename: boolPtr(true)}},
		}},
		WorkItems: &[]git.AssociatedWorkItem{{Id: intPtr(42), Title: tfvcStr("Fix it"), State: tfvcStr("Active"), WorkItemType: tfvcStr("Bug")}},
	}
}

func intPtr(i int) *int { return &i }

func TestTfvcChangesetDataSource_FlattensTheChangeset(t *testing.T) {
	f := newTfvcFake()
	tfvcSeededChangeset(f)
	resp := tfvcDSRead(t, NewChangesetDataSource(), f, map[string]tftypes.Value{
		"changeset_id": tfvcTfNumber(7), "project_id": tfvcTfString("Contoso"),
		"include_details": tfvcTfBool(true), "include_work_items": tfvcTfBool(true), "max_change_count": tfvcTfNumber(50),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	args := f.csArgs[0]
	require.Equal(t, 7, *args.Id)
	require.Equal(t, "Contoso", *args.Project)
	require.True(t, *args.IncludeDetails)
	require.True(t, *args.IncludeWorkItems)
	require.Equal(t, 50, *args.MaxChangeCount)
	require.Nil(t, args.MaxCommentLength)

	get := func(p path.Path) string { return tfvcDSAttr[types.String](t, resp, p).ValueString() }
	require.Equal(t, "7", get(path.Root("id")))
	require.Equal(t, "first", get(path.Root("comment")))
	require.Equal(t, "2026-01-02T03:04:05Z", get(path.Root("created_date")))
	require.Equal(t, "Fabrikam Admin", get(path.Root("author").AtName("display_name")))
	require.Equal(t, "11111111-2222-3333-4444-555555555555", get(path.Root("account_id")))
	require.Equal(t, "99999999-2222-3333-4444-555555555555", get(path.Root("team_project_ids").AtListIndex(0)))
	require.Equal(t, "Contoso Lead", get(path.Root("checkin_notes").AtListIndex(0).AtName("value")))
	require.Equal(t, "urgent", get(path.Root("policy_override_comment")))
	require.Equal(t, "red", get(path.Root("policy_failures").AtListIndex(0).AtName("message")))
	require.Equal(t, "add, edit", get(path.Root("changes").AtListIndex(0).AtName("change_type")))
	require.Equal(t, "$/Contoso/New", get(path.Root("changes").AtListIndex(0).AtName("item_path")))
	require.Equal(t, "$/Contoso/Old", get(path.Root("changes").AtListIndex(0).AtName("merge_sources").AtListIndex(0).AtName("server_item")))
	require.Equal(t, "Bug", get(path.Root("work_items").AtListIndex(0).AtName("work_item_type")))
	require.True(t, tfvcDSAttr[types.Bool](t, resp, path.Root("has_more_changes")).ValueBool())
	require.Equal(t, int64(7), tfvcDSAttr[types.Int64](t, resp, path.Root("changes").AtListIndex(0).AtName("item_version")).ValueInt64())
	require.Equal(t, int64(42), tfvcDSAttr[types.Int64](t, resp, path.Root("work_items").AtListIndex(0).AtName("id")).ValueInt64())
}

func TestTfvcChangesetDataSource_AMinimalChangesetHasEmptyLists(t *testing.T) {
	f := newTfvcFake()
	id := 1
	f.changesets[1] = &git.TfvcChangeset{ChangesetId: &id}
	resp := tfvcDSRead(t, NewChangesetDataSource(), f, map[string]tftypes.Value{"changeset_id": tfvcTfNumber(1)})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Empty(t, tfvcDSAttr[types.List](t, resp, path.Root("changes")).Elements())
	require.True(t, tfvcDSAttr[types.String](t, resp, path.Root("comment")).IsNull())
	require.True(t, tfvcDSAttr[types.Object](t, resp, path.Root("author")).IsNull())
	require.Nil(t, f.csArgs[0].Project)
}

func TestTfvcChangesetDataSource_A404IsAClearNotFound(t *testing.T) {
	resp := tfvcDSRead(t, NewChangesetDataSource(), newTfvcFake(), map[string]tftypes.Value{"changeset_id": tfvcTfNumber(9)})
	require.True(t, resp.Diagnostics.HasError())
	require.Equal(t, "TFVC changeset not found", resp.Diagnostics.Errors()[0].Summary())
}

func TestTfvcChangesetDataSource_OtherErrorsAreReported(t *testing.T) {
	f := newTfvcFake()
	f.getErr = tfvcHTTPError(500)
	resp := tfvcDSRead(t, NewChangesetDataSource(), f, map[string]tftypes.Value{"changeset_id": tfvcTfNumber(9)})
	require.True(t, resp.Diagnostics.HasError())
	require.Equal(t, "Error reading TFVC changeset", resp.Diagnostics.Errors()[0].Summary())
}
