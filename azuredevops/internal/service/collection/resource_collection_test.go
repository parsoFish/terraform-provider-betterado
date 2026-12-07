//go:build all || collection

package collection

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"
)

func collectionTestResource(f *collectionFake) *collectionResource {
	return &collectionResource{collections: f, settle: collectionTestSettle()}
}

func collectionTestPlan(name string) collectionModel {
	return collectionModel{
		ID: types.StringUnknown(), Name: types.StringValue(name), Status: types.StringUnknown(), OwnerID: types.StringUnknown(),
		TenantID: types.StringUnknown(), DateCreated: types.StringUnknown(), LastUpdated: types.StringUnknown(),
		PreferredRegion: types.StringUnknown(), PreferredGeography: types.StringUnknown(),
	}
}

func collectionTestState(f *collectionFake) collectionModel {
	var m collectionModel
	m.apply(&f.record)
	return m
}

func TestCollectionCreateAdoptsWithoutWritingWhenNameMatches(t *testing.T) {
	f := newCollectionFake()
	resp, got := collectionTestCreate(t, resource.Resource(collectionTestResource(f)), collectionTestPlan("fabrikam"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Empty(t, f.renames, "an unchanged name writes nothing")
	require.Equal(t, collectionTestID, got.ID.ValueString())
	require.Equal(t, "enabled", got.Status.ValueString())
	require.Equal(t, "EAU", got.PreferredRegion.ValueString())
}

func TestCollectionCreateRenamesAndUsesTheWritesOwnAnswer(t *testing.T) {
	f := newCollectionFake()
	f.renameResponds = true
	f.staleReads = 5
	resp, got := collectionTestCreate(t, resource.Resource(collectionTestResource(f)), collectionTestPlan("contoso"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, []string{"contoso"}, f.renames)
	require.Equal(t, "contoso", got.Name.ValueString())
}

func TestCollectionCreateRenameWithoutAnswerPollsPastStaleReads(t *testing.T) {
	f := newCollectionFake()
	f.staleReads = 3
	resp, got := collectionTestCreate(t, resource.Resource(collectionTestResource(f)), collectionTestPlan("contoso"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "contoso", got.Name.ValueString(), "state reflects the rename, not the stale read")
}

func TestCollectionCreateRenameTimesOut(t *testing.T) {
	f := newCollectionFake()
	f.staleReads = 1 << 20
	r := collectionTestResource(f)
	r.settle.timeout = 30 * time.Millisecond
	resp, _ := collectionTestCreate(t, resource.Resource(r), collectionTestPlan("contoso"))
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

func TestCollectionCreateSurfacesRenameError(t *testing.T) {
	f := newCollectionFake()
	f.renameErr = collectionTestStatusError(403)
	resp, _ := collectionTestCreate(t, resource.Resource(collectionTestResource(f)), collectionTestPlan("contoso"))
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "HTTP 403")
}

func TestCollectionReadRefreshesComputedFields(t *testing.T) {
	f := newCollectionFake()
	state := collectionTestState(f)
	f.record.Status = "disabled"
	f.record.LastUpdated = "2025-01-01T00:00:00Z"
	resp, got := collectionTestRead(t, resource.Resource(collectionTestResource(f)), state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "disabled", got.Status.ValueString())
	require.Equal(t, "2025-01-01T00:00:00Z", got.LastUpdated.ValueString())
}

func TestCollectionReadDetectsRenameOutsideTerraform(t *testing.T) {
	f := newCollectionFake()
	state := collectionTestState(f)
	f.record.Name = "renamed-elsewhere"
	_, got := collectionTestRead(t, resource.Resource(collectionTestResource(f)), state)
	require.Equal(t, "renamed-elsewhere", got.Name.ValueString())
}

func TestCollectionReadRefusesAnotherCollection(t *testing.T) {
	f := newCollectionFake()
	state := collectionTestState(f)
	state.ID = types.StringValue("22222222-2222-2222-2222-222222222222")
	resp, _ := collectionTestRead(t, resource.Resource(collectionTestResource(f)), state)
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), errCollectionNotOwn.Error())
}

func TestCollectionReadAcceptsTheMeAlias(t *testing.T) {
	f := newCollectionFake()
	state := collectionTestState(f)
	state.ID = types.StringValue("me")
	resp, got := collectionTestRead(t, resource.Resource(collectionTestResource(f)), state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, collectionTestID, got.ID.ValueString())
}

func TestCollectionReadRemovesOnNotFoundAndReturnsOtherErrors(t *testing.T) {
	f := newCollectionFake()
	state := collectionTestState(f)
	f.getErr = collectionTestStatusError(404)
	resp, _ := collectionTestRead(t, resource.Resource(collectionTestResource(f)), state)
	require.False(t, resp.Diagnostics.HasError())
	require.True(t, resp.State.Raw.IsNull())

	f.getErr = collectionTestStatusError(500)
	resp, _ = collectionTestRead(t, resource.Resource(collectionTestResource(f)), state)
	require.True(t, resp.Diagnostics.HasError())
}

func TestCollectionUpdateRenames(t *testing.T) {
	f := newCollectionFake()
	f.staleReads = 2
	state := collectionTestState(f)
	plan := collectionTestPlan("contoso")
	plan.ID = state.ID
	resp, got := collectionTestUpdate(t, resource.Resource(collectionTestResource(f)), state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, []string{"contoso"}, f.renames)
	require.Equal(t, "contoso", got.Name.ValueString())
}

func TestCollectionDeleteOnlyRemovesFromState(t *testing.T) {
	f := newCollectionFake()
	resp := collectionTestDelete(t, resource.Resource(collectionTestResource(f)), collectionTestState(f))
	require.False(t, resp.Diagnostics.HasError())
	require.Equal(t, 1, resp.Diagnostics.WarningsCount(), "the user is told the organization was left alone")
	require.Empty(t, f.renames)
	require.Zero(t, f.avatarDelete)
}

func TestCollectionImportRequiresID(t *testing.T) {
	r := collectionTestResource(newCollectionFake())
	resp := &resource.ImportStateResponse{State: collectionTestEmptyState(t, collectionTestSchema(t, r))}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: ""}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

const collectionTestNewOwner = "22222222-2222-2222-2222-222222222222"

func TestCollectionCreateWithoutOwnerWritesNoTransfer(t *testing.T) {
	f := newCollectionFake()
	resp, got := collectionTestCreate(t, resource.Resource(collectionTestResource(f)), collectionTestPlan("fabrikam"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Empty(t, f.transfers, "an owner left out of the configuration is never written")
	require.Equal(t, "owner-1", got.OwnerID.ValueString(), "the current owner is read back")
}

func TestCollectionCreateWithTheCurrentOwnerWritesNothing(t *testing.T) {
	f := newCollectionFake()
	plan := collectionTestPlan("fabrikam")
	plan.OwnerID = types.StringValue("OWNER-1")
	resp, _ := collectionTestCreate(t, resource.Resource(collectionTestResource(f)), plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Empty(t, f.transfers)
}

func TestCollectionCreateTransfersOwnershipAndUsesTheWritesOwnAnswer(t *testing.T) {
	f := newCollectionFake()
	f.ownerResponds = true
	f.staleReads = 5
	plan := collectionTestPlan("fabrikam")
	plan.OwnerID = types.StringValue(collectionTestNewOwner)
	resp, got := collectionTestCreate(t, resource.Resource(collectionTestResource(f)), plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, []string{collectionTestNewOwner}, f.transfers)
	require.Equal(t, collectionTestNewOwner, got.OwnerID.ValueString())
}

func TestCollectionTransferWithoutAnswerPollsPastStaleReads(t *testing.T) {
	f := newCollectionFake()
	f.staleReads = 3
	state := collectionTestState(f)
	plan := collectionTestPlan("fabrikam")
	plan.ID = state.ID
	plan.OwnerID = types.StringValue(collectionTestNewOwner)
	resp, got := collectionTestUpdate(t, resource.Resource(collectionTestResource(f)), state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, collectionTestNewOwner, got.OwnerID.ValueString(), "state reflects the transfer, not the stale read")
}

func TestCollectionTransferTimesOut(t *testing.T) {
	f := newCollectionFake()
	f.staleReads = 1 << 20
	r := collectionTestResource(f)
	r.settle.timeout = 30 * time.Millisecond
	plan := collectionTestPlan("fabrikam")
	plan.OwnerID = types.StringValue(collectionTestNewOwner)
	resp, _ := collectionTestCreate(t, resource.Resource(r), plan)
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

func TestCollectionTransferSurfacesTheServiceError(t *testing.T) {
	f := newCollectionFake()
	f.ownerErr = collectionTestStatusError(403)
	plan := collectionTestPlan("fabrikam")
	plan.OwnerID = types.StringValue(collectionTestNewOwner)
	resp, _ := collectionTestCreate(t, resource.Resource(collectionTestResource(f)), plan)
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "HTTP 403")
	require.Empty(t, f.renames, "a refused transfer stops before anything else is written")
}

func TestCollectionOwnershipIsTransferredBeforeTheRename(t *testing.T) {
	// A rename changes the organization's URL, so it is the last write.
	f := newCollectionFake()
	f.ownerResponds = true
	f.renameResponds = true
	plan := collectionTestPlan("contoso")
	plan.OwnerID = types.StringValue(collectionTestNewOwner)
	resp, got := collectionTestCreate(t, resource.Resource(collectionTestResource(f)), plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, []string{"transfer", "rename"}, f.calls)
	require.Equal(t, "contoso", got.Name.ValueString())
	require.Equal(t, collectionTestNewOwner, got.OwnerID.ValueString())
}

func TestCollectionOwnerIDMustBeAUUID(t *testing.T) {
	r := collectionTestResource(newCollectionFake())
	resp := resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	attr := resp.Schema.Attributes["owner_id"]
	require.True(t, attr.IsOptional(), "owner_id is writable")
	require.True(t, attr.IsComputed(), "owner_id keeps the server's value when it is left out")
	sa, ok := attr.(rschema.StringAttribute)
	require.True(t, ok)
	for value, valid := range map[string]bool{collectionTestNewOwner: true, "not-a-uuid": false, "": false} {
		var errs int
		for _, v := range sa.Validators {
			vr := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, vr)
			if vr.Diagnostics.HasError() {
				errs++
			}
		}
		require.Equal(t, valid, errs == 0, "owner_id %q", value)
	}
}

const collectionTestUpperOwner = "ABCDEF01-2222-2222-2222-222222222222"

func TestCollectionTransferKeepsTheConfiguredUpperCaseOwner(t *testing.T) {
	// The service answers in lower case; state must keep the planned spelling or
	// Terraform fails with "inconsistent result after apply".
	f := newCollectionFake()
	f.ownerResponds = true
	plan := collectionTestPlan("fabrikam")
	plan.OwnerID = types.StringValue(collectionTestUpperOwner)
	resp, got := collectionTestCreate(t, resource.Resource(collectionTestResource(f)), plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, collectionTestUpperOwner, got.OwnerID.ValueString())
}

func TestCollectionUpdateTransfersOwnershipAndKeepsTheConfiguredSpelling(t *testing.T) {
	f := newCollectionFake()
	f.staleReads = 2
	state := collectionTestState(f)
	plan := collectionTestPlan("fabrikam")
	plan.ID = state.ID
	plan.OwnerID = types.StringValue(collectionTestUpperOwner)
	resp, got := collectionTestUpdate(t, resource.Resource(collectionTestResource(f)), state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, []string{collectionTestUpperOwner}, f.transfers)
	require.Equal(t, collectionTestUpperOwner, got.OwnerID.ValueString())
}

func TestCollectionReadKeepsTheStateSpellingOfTheOwner(t *testing.T) {
	f := newCollectionFake()
	f.record.Owner = "abcdef01-2222-2222-2222-222222222222"
	state := collectionTestState(f)
	state.OwnerID = types.StringValue(collectionTestUpperOwner)
	resp, got := collectionTestRead(t, resource.Resource(collectionTestResource(f)), state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, collectionTestUpperOwner, got.OwnerID.ValueString(), "no perpetual diff on case")

	f.record.Owner = collectionTestNewOwner
	_, got = collectionTestRead(t, resource.Resource(collectionTestResource(f)), state)
	require.Equal(t, collectionTestNewOwner, got.OwnerID.ValueString(), "a different owner is reported as it is")
}
