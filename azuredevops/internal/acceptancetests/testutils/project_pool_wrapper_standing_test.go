package testutils

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func poolStandingFreshBring(t *testing.T) func(context.Context, resource.CreateRequest, uuid.UUID) (tfsdk.State, diag.Diagnostics) {
	t.Helper()
	return func(_ context.Context, req resource.CreateRequest, _ uuid.UUID) (tfsdk.State, diag.Diagnostics) {
		return tfsdk.State{Schema: req.Plan.Schema, Raw: poolFreshState(t, "Git", "Agile")}, nil
	}
}

func poolStandingCreate(t *testing.T, wrapper *poolProjectResource, name string) *resource.CreateResponse {
	t.Helper()
	plan := poolTestPlan(t, map[string]string{"name": name, "version_control": "Git"})
	resp := poolTestCreateResponse(plan)
	wrapper.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	return resp
}

func TestPoolWrapper_leasesAStandingProjectWithoutRestoringAnything(t *testing.T) {
	fixture := poolTestProject("test-acc-zzzzzzzzzz")
	api := newPoolFakeAPI(fixture)
	ids := poolStandingTestRange(api, 2)
	wrapper := poolTestWrapper(t, api)
	wrapper.createReal = func(context.Context, resource.CreateRequest, *resource.CreateResponse) {
		t.Error("the real Create must not run when a standing project is free")
	}
	var brought uuid.UUID
	wrapper.bring = func(ctx context.Context, req resource.CreateRequest, id uuid.UUID) (tfsdk.State, diag.Diagnostics) {
		brought = id
		return poolStandingFreshBring(t)(ctx, req, id)
	}

	resp := poolStandingCreate(t, wrapper, "test-acc-new0123456")
	if resp.Diagnostics.HasError() {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
	if brought != ids[0] || api.nameOf(ids[0]) != "test-acc-new0123456" {
		t.Fatalf("brought %v to the plan (now %q), want the first standing project", brought, api.nameOf(ids[0]))
	}
	if len(api.restoreLog) != 0 || len(api.softDeleted) != 0 {
		t.Fatalf("restores %v, soft deletes %v", api.restoreLog, api.softDeleted)
	}
	if len(api.renames) != 1 || api.renames[0] != "test-acc-new0123456 Team" {
		t.Fatalf("team renames = %v", api.renames)
	}
}

func TestPoolWrapper_refusesANameThatIsNotAFixtureNameWithoutRenamingAnything(t *testing.T) {
	api := newPoolFakeAPI(poolTestProject("test-acc-zzzzzzzzzz"))
	poolStandingTestRange(api, 2)
	wrapper := poolTestWrapper(t, api)
	realCalls := 0
	wrapper.createReal = func(context.Context, resource.CreateRequest, *resource.CreateResponse) { realCalls++ }
	resp := poolStandingCreate(t, wrapper, "Fabrikam")
	if realCalls != 1 || resp.Diagnostics.WarningsCount() != 1 {
		t.Fatalf("real creates %d, diagnostics %v; want the fall-through with one warning", realCalls, resp.Diagnostics)
	}
	if api.renameCallsN != 0 || len(api.restoreLog) != 0 {
		t.Fatalf("renames %d, restores %v: a foreign name touches nothing", api.renameCallsN, api.restoreLog)
	}
}

func TestPoolWrapper_giveBackAStandingProjectByRenameWhenItIsNotAgileGit(t *testing.T) {
	api := newPoolFakeAPI()
	ids := poolStandingTestRange(api, 2)
	wrapper := poolTestWrapper(t, api)
	wrapper.bring = func(_ context.Context, req resource.CreateRequest, id uuid.UUID) (tfsdk.State, diag.Diagnostics) {
		template := "Agile"
		if id == ids[0] {
			template = "Scrum"
		}
		return tfsdk.State{Schema: req.Plan.Schema, Raw: poolFreshState(t, "Git", template)}, nil
	}

	resp := poolStandingCreate(t, wrapper, "test-acc-new0123456")
	if resp.Diagnostics.HasError() {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
	if len(api.softDeleted) != 0 {
		t.Fatalf("a standing project was soft-deleted: %v", api.softDeleted)
	}
	if api.nameOf(ids[0]) != poolStandingName(1) {
		t.Fatalf("the unusable standing project is %q, want it back in the range", api.nameOf(ids[0]))
	}
	if api.nameOf(ids[1]) != "test-acc-new0123456" {
		t.Fatal("the usable standing project must be the one served")
	}
	if _, remembered := poolRejectedSnapshot()[ids[0]]; !remembered {
		t.Fatal("the unusable project must be remembered for the rest of the process")
	}
}

func TestPoolWrapper_releasesAStandingProjectWhenReadOrUpdateFail(t *testing.T) {
	api := newPoolFakeAPI()
	ids := poolStandingTestRange(api, 1)
	wrapper := poolTestWrapper(t, api)
	wrapper.bring = func(context.Context, resource.CreateRequest, uuid.UUID) (tfsdk.State, diag.Diagnostics) {
		var diags diag.Diagnostics
		diags.AddError("updating project", "boom")
		return tfsdk.State{}, diags
	}
	resp := poolStandingCreate(t, wrapper, "test-acc-new0123456")
	if !resp.Diagnostics.HasError() || !strings.Contains(fmt.Sprint(resp.Diagnostics), "boom") {
		t.Fatalf("diagnostics %v must carry the update error", resp.Diagnostics)
	}
	if len(api.softDeleted) != 0 || api.nameOf(ids[0]) != poolStandingName(1) {
		t.Fatalf("soft deletes %v, project is %q: it must be back in the range", api.softDeleted, api.nameOf(ids[0]))
	}
}

func TestPoolWrapper_failsNamingTheCauseWhenTheRangeStaysFull(t *testing.T) {
	api := newPoolFakeAPI(poolTestProject("test-acc-zzzzzzzzzz"))
	wrapper := poolTestWrapper(t, api)
	wrapper.opts.Size = 1
	api.addLive("test-acc-aaaaaaaaaa")
	wrapper.createReal = func(context.Context, resource.CreateRequest, *resource.CreateResponse) {
		t.Error("a full range never creates")
	}
	resp := poolStandingCreate(t, wrapper, "test-acc-new0123456")
	if !resp.Diagnostics.HasError() || !strings.Contains(fmt.Sprint(resp.Diagnostics), "every standing project is leased") {
		t.Fatalf("diagnostics %v must say the range is full", resp.Diagnostics)
	}
}

func TestPoolWrapper_reportsABadSizeVariable(t *testing.T) {
	t.Setenv(ProjectPoolSizeEnvVar, "0")
	api := newPoolFakeAPI()
	wrapper := poolTestWrapper(t, api)
	if wrapper.sizeErr == nil {
		t.Fatal("the wrapper must keep the error of an invalid size")
	}
	resp := poolStandingCreate(t, wrapper, "test-acc-new0123456")
	if !resp.Diagnostics.HasError() || !strings.Contains(fmt.Sprint(resp.Diagnostics), ProjectPoolSizeEnvVar) {
		t.Fatalf("diagnostics %v must name %s", resp.Diagnostics, ProjectPoolSizeEnvVar)
	}
}

func TestPoolWrapper_aRealCreateIsTheLastSeedingResort(t *testing.T) {
	// nothing standing, nothing soft-deleted that matches, below the size and the limit
	api := newPoolFakeAPI(poolTestProject("Fabrikam"))
	wrapper := poolTestWrapper(t, api)
	realCalls := 0
	wrapper.createReal = func(context.Context, resource.CreateRequest, *resource.CreateResponse) { realCalls++ }
	resp := poolStandingCreate(t, wrapper, "test-acc-new0123456")
	if realCalls != 1 || resp.Diagnostics.HasError() || resp.Diagnostics.WarningsCount() != 1 {
		t.Fatalf("real creates %d, diagnostics %v; want one create and one warning", realCalls, resp.Diagnostics)
	}
}

func TestPoolWrapper_aFailedLastResortCreateSaysSo(t *testing.T) {
	api := newPoolFakeAPI()
	wrapper := poolTestWrapper(t, api)
	wrapper.createReal = func(_ context.Context, _ resource.CreateRequest, resp *resource.CreateResponse) {
		resp.Diagnostics.AddError("creating project", "the service said no")
	}
	resp := poolStandingCreate(t, wrapper, "test-acc-new0123456")
	text := fmt.Sprint(resp.Diagnostics)
	if !resp.Diagnostics.HasError() || !strings.Contains(text, "last resort") || !strings.Contains(text, "the service said no") {
		t.Fatalf("diagnostics %v must say it was the last resort and carry the cause", resp.Diagnostics)
	}
}

func TestPoolWrapper_neverCreatesAtTheOrganisationLimit(t *testing.T) {
	api := newPoolFakeAPI()
	api.otherLive = poolOrgProjectLimit
	wrapper := poolTestWrapper(t, api)
	wrapper.createReal = func(context.Context, resource.CreateRequest, *resource.CreateResponse) {
		t.Error("the organisation is at its limit: nothing may be created")
	}
	resp := poolStandingCreate(t, wrapper, "test-acc-new0123456")
	if !resp.Diagnostics.HasError() || !strings.Contains(fmt.Sprint(resp.Diagnostics), "so none is created") {
		t.Fatalf("diagnostics %v must say why nothing was created", resp.Diagnostics)
	}
}

func TestPoolWrapper_softDeletedProjectsCountTowardsTheLimit(t *testing.T) {
	api := newPoolFakeAPI(poolTestProject("Fabrikam"), poolTestProject("Contoso Web"))
	api.otherLive = poolOrgProjectLimit - 2
	wrapper := poolTestWrapper(t, api)
	wrapper.createReal = func(context.Context, resource.CreateRequest, *resource.CreateResponse) {
		t.Error("live plus soft-deleted reach the limit: nothing may be created")
	}
	resp := poolStandingCreate(t, wrapper, "test-acc-new0123456")
	if !resp.Diagnostics.HasError() {
		t.Fatal("a create at the limit must fail")
	}
}

func poolStandingDeleteRequest(t *testing.T, id, versionControl, template string) resource.DeleteRequest {
	t.Helper()
	schemaResp, objectType := poolTestSchemaType(t)
	values := map[string]tftypes.Value{}
	for attr, typ := range objectType.AttributeTypes {
		values[attr] = tftypes.NewValue(typ, nil)
	}
	values["id"] = tftypes.NewValue(tftypes.String, id)
	values["version_control"] = tftypes.NewValue(tftypes.String, versionControl)
	values["work_item_template"] = tftypes.NewValue(tftypes.String, template)
	return resource.DeleteRequest{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objectType, values)}}
}

func TestPoolWrapper_deleteReleasesTheProjectToTheRangeAndDeletesNothing(t *testing.T) {
	api := newPoolFakeAPI()
	poolStandingTestRange(api, 2)
	leased := api.addLive("test-acc-aaaaaaaaaa")
	wrapper := poolTestWrapper(t, api)
	wrapper.deleteReal = func(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
		t.Error("the real Delete must not run for a pooled project")
	}
	resp := &resource.DeleteResponse{}
	wrapper.Delete(context.Background(), poolStandingDeleteRequest(t, leased.String(), "Git", "Agile"), resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
	if got := api.nameOf(leased); got != poolStandingName(3) {
		t.Fatalf("the project is %q, want the next free standing name", got)
	}
	if len(api.softDeleted) != 0 || strings.Contains(api.callLog(), "soft-delete") {
		t.Fatalf("Delete deleted something: %s", api.callLog())
	}
	if _, live := api.live[leased]; !live {
		t.Fatal("the project must stay live")
	}
}

func TestPoolWrapper_deleteLeavesAForeignNameAloneWithAWarning(t *testing.T) {
	api := newPoolFakeAPI()
	poolStandingTestRange(api, 1)
	foreign := api.addLive("Fabrikam")
	wrapper := poolTestWrapper(t, api)
	wrapper.deleteReal = func(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
		t.Error("the real Delete must not run for a project the pool leased")
	}
	resp := &resource.DeleteResponse{}
	wrapper.Delete(context.Background(), poolStandingDeleteRequest(t, foreign.String(), "Git", "Agile"), resp)
	if resp.Diagnostics.HasError() || resp.Diagnostics.WarningsCount() != 1 {
		t.Fatalf("diagnostics %v, want a single warning", resp.Diagnostics)
	}
	if api.nameOf(foreign) != "Fabrikam" || api.renameCallsN != 0 || len(api.softDeleted) != 0 {
		t.Fatal("a foreign name is never touched")
	}
}

func TestPoolWrapper_deleteOfAProjectThePoolCouldNotServeIsTheRealDelete(t *testing.T) {
	api := newPoolFakeAPI()
	poolStandingTestRange(api, 1)
	wrapper := poolTestWrapper(t, api)
	realDeletes := 0
	wrapper.deleteReal = func(context.Context, resource.DeleteRequest, *resource.DeleteResponse) { realDeletes++ }

	tfvc := api.addLive("test-acc-aaaaaaaaaa")
	wrapper.Delete(context.Background(), poolStandingDeleteRequest(t, tfvc.String(), "Tfvc", "Agile"), &resource.DeleteResponse{})
	madeByRealCreate := api.addLive("test-acc-bbbbbbbbbb")
	poolMarkRealCreated(madeByRealCreate.String())
	wrapper.Delete(context.Background(), poolStandingDeleteRequest(t, madeByRealCreate.String(), "Git", "Agile"), &resource.DeleteResponse{})

	if realDeletes != 2 {
		t.Fatalf("real deletes = %d, want 2", realDeletes)
	}
	if api.renameCallsN != 0 {
		t.Fatalf("%d rename(s): a project that never was standing is not released into the range", api.renameCallsN)
	}
}

func TestPoolWrapper_deleteRefusesABadIDAndReportsAFailedRelease(t *testing.T) {
	api := newPoolFakeAPI()
	wrapper := poolTestWrapper(t, api)
	resp := &resource.DeleteResponse{}
	wrapper.Delete(context.Background(), poolStandingDeleteRequest(t, "not-a-uuid", "Git", "Agile"), resp)
	if !resp.Diagnostics.HasError() {
		t.Fatal("an id that is not a UUID must be an error")
	}

	id := api.addLive("test-acc-aaaaaaaaaa")
	api.projectRenameErr[id] = errors.New("boom")
	resp = &resource.DeleteResponse{}
	wrapper.Delete(context.Background(), poolStandingDeleteRequest(t, id.String(), "Git", "Agile"), resp)
	if !resp.Diagnostics.HasError() || !strings.Contains(fmt.Sprint(resp.Diagnostics), "boom") {
		t.Fatalf("diagnostics %v must carry the failure", resp.Diagnostics)
	}
}

func TestPoolGroupsCarryName(t *testing.T) {
	for _, c := range []struct {
		label  string
		groups []string
		want   bool
	}{
		{"renamed", []string{`[test-acc-new]\Readers`, `[test-acc-new]\Contributors`}, true},
		{"case differs", []string{`[TEST-ACC-NEW]\readers`}, true},
		{"still the old name", []string{`[betterado-acc-pool-01]\Readers`}, false},
		{"half renamed", []string{`[test-acc-new]\Readers`, `[betterado-acc-pool-01]\Contributors`}, false},
		{"no groups", nil, false},
		{"another project's groups", []string{`[Fabrikam]\Readers`}, false},
	} {
		if got := poolGroupsCarryName(c.groups, "test-acc-new", poolStandingName(1)); got != c.want {
			t.Errorf("%s: %v, want %v", c.label, got, c.want)
		}
	}
}

func TestPoolWrapper_waitsForTheIdentityGroupsToCarryTheNewName(t *testing.T) {
	api := newPoolFakeAPI()
	ids := poolStandingTestRange(api, 1)
	api.groupStale[ids[0]], api.groupStaleCalls[ids[0]] = poolStandingName(1), 3
	wrapper := poolTestWrapper(t, api)
	var groupsSeenAtBring int
	wrapper.bring = func(ctx context.Context, req resource.CreateRequest, id uuid.UUID) (tfsdk.State, diag.Diagnostics) {
		groupsSeenAtBring = api.groupStaleCalls[id]
		return poolStandingFreshBring(t)(ctx, req, id)
	}
	resp := poolStandingCreate(t, wrapper, "test-acc-new0123456")
	if resp.Diagnostics.HasError() || resp.Diagnostics.WarningsCount() != 0 {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
	if groupsSeenAtBring != 0 {
		t.Fatalf("the project was brought to the plan while its groups still carried the old name (%d stale reads left)", groupsSeenAtBring)
	}
}

func TestPoolWrapper_warnsAndGoesOnWhenTheGroupsNeverFollow(t *testing.T) {
	api := newPoolFakeAPI()
	ids := poolStandingTestRange(api, 1)
	api.groupStale[ids[0]], api.groupStaleCalls[ids[0]] = poolStandingName(1), 1<<30
	wrapper := poolTestWrapper(t, api)
	wrapper.bring = poolStandingFreshBring(t)
	resp := poolStandingCreate(t, wrapper, "test-acc-new0123456")
	if resp.Diagnostics.HasError() || resp.Diagnostics.WarningsCount() != 1 {
		t.Fatalf("diagnostics %v, want one warning and no error", resp.Diagnostics)
	}
	if api.nameOf(ids[0]) != "test-acc-new0123456" {
		t.Fatal("the lease must stand")
	}
}
