//go:build all || tfvc

package tfvc

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/stretchr/testify/require"
)

const (
	tfvcTestSource = "$/Contoso/Main"
	tfvcTestBranch = "$/Contoso/Release"
)

func tfvcBranchResourceFor(t *testing.T, f *tfvcFake) (*BranchResource, resource.SchemaResponse) {
	t.Helper()
	r := NewBranchResource().(*BranchResource)
	var cfg resource.ConfigureResponse
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: tfvcAgg(f)}, &cfg)
	require.False(t, cfg.Diagnostics.HasError(), "%v", cfg.Diagnostics)
	var sr resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &sr)
	require.False(t, sr.Diagnostics.HasError(), "%v", sr.Diagnostics)
	return r, sr
}

func tfvcBranchPlan() tfvcBranchModel {
	return tfvcBranchModel{
		ID: types.StringUnknown(), ProjectID: types.StringValue("Contoso"), Path: types.StringValue(tfvcTestBranch),
		SourcePath: types.StringValue(tfvcTestSource), Comment: types.StringValue("cut the release"),
		ChangesetID: types.Int64Unknown(), Description: types.StringUnknown(), Owner: types.StringUnknown(),
		CreatedDate: types.StringUnknown(), ParentPath: types.StringUnknown(),
	}
}

func tfvcEmptyState(sr resource.SchemaResponse) tfsdk.State {
	return tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}
}

func tfvcPlanOf(t *testing.T, sr resource.SchemaResponse, m tfvcBranchModel) tfsdk.Plan {
	t.Helper()
	pl := tfsdk.Plan{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, pl.Set(context.Background(), &m).HasError())
	return pl
}

func tfvcCreate(t *testing.T, f *tfvcFake, m tfvcBranchModel) (*resource.CreateResponse, resource.SchemaResponse) {
	t.Helper()
	r, sr := tfvcBranchResourceFor(t, f)
	resp := &resource.CreateResponse{State: tfvcEmptyState(sr)}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfvcPlanOf(t, sr, m)}, resp)
	return resp, sr
}

func tfvcStateModel(t *testing.T, st tfsdk.State) tfvcBranchModel {
	t.Helper()
	var m tfvcBranchModel
	require.False(t, st.Get(context.Background(), &m).HasError())
	return m
}

func TestTfvcBranchResource_CreateChecksInABranchChangeset(t *testing.T) {
	f := newTfvcFake()
	f.addBranch(tfvcTestSource)
	resp, _ := tfvcCreate(t, f, tfvcBranchPlan())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, f.checkIns, 1)
	change := (*f.checkIns[0].Changes)[0]
	require.Equal(t, git.VersionControlChangeTypeValues.Branch, *change.ChangeType)
	require.Equal(t, tfvcTestBranch, change.Item.(map[string]interface{})["path"])
	require.Equal(t, tfvcTestSource, *change.SourceServerItem)
	require.Equal(t, tfvcTestSource, *(*change.MergeSources)[0].ServerItem)
	require.Equal(t, "cut the release", *f.checkIns[0].Comment)

	got := tfvcStateModel(t, resp.State)
	require.Equal(t, tfvcTestBranch, got.ID.ValueString())
	require.Equal(t, int64(101), got.ChangesetID.ValueInt64())
	require.Equal(t, tfvcTestSource, got.ParentPath.ValueString())
	require.False(t, got.Description.IsUnknown())
}

func TestTfvcBranchResource_CreateDefaultsTheComment(t *testing.T) {
	f := newTfvcFake()
	plan := tfvcBranchPlan()
	plan.Comment = types.StringNull()
	resp, _ := tfvcCreate(t, f, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Contains(t, *f.checkIns[0].Comment, tfvcTestBranch)
}

// The branch can still be missing right after its changeset: the state must come
// from a read that shows it.
func TestTfvcBranchResource_CreateSurvivesStaleReads(t *testing.T) {
	f := newTfvcFake()
	f.staleReads = 2
	resp, _ := tfvcCreate(t, f, tfvcBranchPlan())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, tfvcTestBranch, tfvcStateModel(t, resp.State).ID.ValueString())
}

func TestTfvcBranchResource_CreateRefusesAnExistingBranch(t *testing.T) {
	f := newTfvcFake()
	f.addBranch(tfvcTestBranch)
	resp, _ := tfvcCreate(t, f, tfvcBranchPlan())
	require.True(t, resp.Diagnostics.HasError())
	require.Equal(t, "TFVC branch already exists", resp.Diagnostics.Errors()[0].Summary())
	require.Empty(t, f.checkIns, "no changeset is checked in over an existing branch")
}

func TestTfvcBranchResource_CreateReportsACheckInError(t *testing.T) {
	f := newTfvcFake()
	f.checkInErr = tfvcHTTPError(403)
	resp, _ := tfvcCreate(t, f, tfvcBranchPlan())
	require.True(t, resp.Diagnostics.HasError())
	require.Equal(t, "Error creating TFVC branch", resp.Diagnostics.Errors()[0].Summary())
}

func TestTfvcBranchResource_CreateReportsAReadError(t *testing.T) {
	f := newTfvcFake()
	f.getErr = tfvcHTTPError(500)
	resp, _ := tfvcCreate(t, f, tfvcBranchPlan())
	require.True(t, resp.Diagnostics.HasError())
	require.Empty(t, f.checkIns, "a failed existence check does not check anything in")
}

func TestTfvcBranchResource_ReadRemovesAMissingOrDeletedBranch(t *testing.T) {
	f := newTfvcFake()
	created, _ := tfvcCreate(t, f, tfvcBranchPlan())
	r, _ := tfvcBranchResourceFor(t, f)

	deleted := true
	f.branches[tfvcTestBranch].IsDeleted = &deleted
	resp := &resource.ReadResponse{State: created.State}
	r.Read(context.Background(), resource.ReadRequest{State: created.State}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.True(t, resp.State.Raw.IsNull(), "a branch the service marks deleted is gone")

	delete(f.branches, tfvcTestBranch)
	resp = &resource.ReadResponse{State: created.State}
	r.Read(context.Background(), resource.ReadRequest{State: created.State}, resp)
	require.False(t, resp.Diagnostics.HasError())
	require.True(t, resp.State.Raw.IsNull(), "a 404 is a deletion outside Terraform")
}

func TestTfvcBranchResource_ReadReturnsOtherErrors(t *testing.T) {
	f := newTfvcFake()
	created, _ := tfvcCreate(t, f, tfvcBranchPlan())
	f.getErr = tfvcHTTPError(500)
	r, _ := tfvcBranchResourceFor(t, f)
	resp := &resource.ReadResponse{State: created.State}
	r.Read(context.Background(), resource.ReadRequest{State: created.State}, resp)
	require.True(t, resp.Diagnostics.HasError())
	require.False(t, resp.State.Raw.IsNull(), "an error is not a deletion")
}

func TestTfvcBranchResource_ReadFillsTheSourceAfterAnImport(t *testing.T) {
	f := newTfvcFake()
	created, sr := tfvcCreate(t, f, tfvcBranchPlan())
	imported := tfvcStateModel(t, created.State)
	imported.SourcePath = types.StringNull()
	imported.ProjectID = types.StringNull()
	st := tfvcEmptyState(sr)
	require.False(t, st.Set(context.Background(), &imported).HasError())

	r, _ := tfvcBranchResourceFor(t, f)
	resp := &resource.ReadResponse{State: st}
	r.Read(context.Background(), resource.ReadRequest{State: st}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, tfvcTestSource, tfvcStateModel(t, resp.State).SourcePath.ValueString())
}

func TestTfvcBranchResource_DeleteChecksInADeleteChangesetAndWaits(t *testing.T) {
	f := newTfvcFake()
	created, _ := tfvcCreate(t, f, tfvcBranchPlan())
	f.staleReads = 2
	r, _ := tfvcBranchResourceFor(t, f)
	resp := &resource.DeleteResponse{State: created.State}
	r.Delete(context.Background(), resource.DeleteRequest{State: created.State}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, f.checkIns, 2)
	change := (*f.checkIns[1].Changes)[0]
	require.Equal(t, git.VersionControlChangeTypeValues.Delete, *change.ChangeType)
	require.Equal(t, tfvcTestBranch, change.Item.(map[string]interface{})["path"])
	require.Zero(t, f.staleLeft, "delete polled until the stale reads were over")
}

func TestTfvcBranchResource_DeleteOfAGoneBranchChecksNothingIn(t *testing.T) {
	f := newTfvcFake()
	created, _ := tfvcCreate(t, f, tfvcBranchPlan())
	delete(f.branches, tfvcTestBranch)
	r, _ := tfvcBranchResourceFor(t, f)
	resp := &resource.DeleteResponse{State: created.State}
	r.Delete(context.Background(), resource.DeleteRequest{State: created.State}, resp)
	require.False(t, resp.Diagnostics.HasError())
	require.Len(t, f.checkIns, 1)
}

func TestTfvcBranchResource_UpdateOnlyChangesTheComment(t *testing.T) {
	f := newTfvcFake()
	created, sr := tfvcCreate(t, f, tfvcBranchPlan())
	plan := tfvcStateModel(t, created.State)
	plan.Comment = types.StringValue("a better comment")

	r, _ := tfvcBranchResourceFor(t, f)
	resp := &resource.UpdateResponse{State: created.State}
	r.Update(context.Background(), resource.UpdateRequest{Plan: tfvcPlanOf(t, sr, plan), State: created.State}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := tfvcStateModel(t, resp.State)
	require.Equal(t, "a better comment", got.Comment.ValueString())
	require.Equal(t, int64(101), got.ChangesetID.ValueInt64())
	require.Len(t, f.checkIns, 1, "a comment change checks nothing in")
}

func TestTfvcBranchResource_ImportStateTakesAServerPath(t *testing.T) {
	f := newTfvcFake()
	r, sr := tfvcBranchResourceFor(t, f)
	resp := &resource.ImportStateResponse{State: tfvcEmptyState(sr)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: tfvcTestBranch}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var p types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("path"), &p).HasError())
	require.Equal(t, tfvcTestBranch, p.ValueString())

	for _, bad := range []string{"", "Contoso/Main", "$/", "$/Contoso/"} {
		resp := &resource.ImportStateResponse{State: tfvcEmptyState(sr)}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, resp)
		require.True(t, resp.Diagnostics.HasError(), "%q", bad)
	}
}

func TestTfvcServerPathValidator(t *testing.T) {
	check := func(value string) bool {
		resp := &validator.StringResponse{}
		tfvcServerPathValidator{}.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("path"), ConfigValue: types.StringValue(value)}, resp)
		return !resp.Diagnostics.HasError()
	}
	require.True(t, check("$/Contoso/Main"))
	require.True(t, check("$/Contoso"))
	require.False(t, check("$/"))
	require.False(t, check("Contoso/Main"))
	require.False(t, check("$/Contoso/Main/"))
	require.False(t, check(""))
}
