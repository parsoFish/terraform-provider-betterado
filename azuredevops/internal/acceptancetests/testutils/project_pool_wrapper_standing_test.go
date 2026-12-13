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

func TestPoolWrapper_leasesAStandingProjectByRename(t *testing.T) {
	api := newPoolFakeAPI()
	ids := poolStandingTestRange(api, 2)
	wrapper := poolTestWrapper(t, api)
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
	if len(api.renames) != 1 || api.renames[0] != "test-acc-new0123456 Team" {
		t.Fatalf("team renames = %v", api.renames)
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
	if api.nameOf(ids[0]) != poolStandingName(1) {
		t.Fatalf("the project is %q: it must be back in the range", api.nameOf(ids[0]))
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

func poolStandingDeleteRequest(t *testing.T, id, name string) resource.DeleteRequest {
	t.Helper()
	schemaResp, objectType := poolTestSchemaType(t)
	values := map[string]tftypes.Value{}
	for attr, typ := range objectType.AttributeTypes {
		values[attr] = tftypes.NewValue(typ, nil)
	}
	values["id"] = tftypes.NewValue(tftypes.String, id)
	values["name"] = tftypes.NewValue(tftypes.String, name)
	return resource.DeleteRequest{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objectType, values)}}
}

func TestPoolWrapper_deleteReleasesTheProjectToTheRangeAndDeletesNothing(t *testing.T) {
	api := newPoolFakeAPI()
	poolStandingTestRange(api, 2)
	leased := api.addLive("test-acc-aaaaaaaaaa")
	wrapper := poolTestWrapper(t, api)
	resp := &resource.DeleteResponse{}
	wrapper.Delete(context.Background(), poolStandingDeleteRequest(t, leased.String(), "test-acc-aaaaaaaaaa"), resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
	if got := api.nameOf(leased); got != poolStandingName(3) {
		t.Fatalf("the project is %q, want the next free standing name", got)
	}
	if _, live := api.live[leased]; !live {
		t.Fatal("the project must stay live")
	}
}

func TestPoolWrapper_deleteRefusesABadIDAndReportsAFailedRelease(t *testing.T) {
	api := newPoolFakeAPI()
	wrapper := poolTestWrapper(t, api)
	resp := &resource.DeleteResponse{}
	wrapper.Delete(context.Background(), poolStandingDeleteRequest(t, "not-a-uuid", "test-acc-aaaaaaaaaa"), resp)
	if !resp.Diagnostics.HasError() {
		t.Fatal("an id that is not a UUID must be an error")
	}

	id := api.addLive("test-acc-aaaaaaaaaa")
	api.projectRenameErr[id] = errors.New("boom")
	resp = &resource.DeleteResponse{}
	wrapper.Delete(context.Background(), poolStandingDeleteRequest(t, id.String(), "test-acc-aaaaaaaaaa"), resp)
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
