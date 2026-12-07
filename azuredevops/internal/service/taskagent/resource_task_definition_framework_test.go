//go:build all || taskagent_org_extras

package taskagent

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTaskDefinitionResourceUnderTest(f *orgExtrasFake) *taskDefinitionResource {
	return &taskDefinitionResource{client: orgExtrasAggregated(f), settleInterval: time.Millisecond, settleTimeout: 2 * time.Second}
}

// taskDefinitionTestPlan is a create plan: only the package path is known.
func taskDefinitionTestPlan(pkgPath string) taskDefinitionResourceModel {
	unknown := types.StringUnknown()
	return taskDefinitionResourceModel{
		taskDefinitionCoreModel: taskDefinitionCoreModel{
			ID: unknown, TaskID: unknown, Version: unknown, Name: unknown, FriendlyName: unknown, Description: unknown,
			Category: unknown, Author: unknown, DefinitionType: unknown, HelpURL: unknown, HelpMarkdown: unknown,
			ReleaseNotes: unknown, IconURL: unknown, MinimumAgentVersion: unknown, InstanceNameFormat: unknown,
			ServerOwned: types.BoolUnknown(), ContentsUploaded: types.BoolUnknown(), Preview: types.BoolUnknown(),
			Deprecated: types.BoolUnknown(), Disabled: types.BoolUnknown(),
			RunsOn: types.ListUnknown(types.StringType), Visibility: types.ListUnknown(types.StringType),
		},
		PackagePath: types.StringValue(pkgPath), PackageSHA256: unknown,
	}
}

func taskDefinitionTestState(t *testing.T, pkgPath, sha string, version string) taskDefinitionResourceModel {
	t.Helper()
	core, diags := taskDefinitionCoreFromAPI(context.Background(), taskDefinitionTestID, taskDefinitionTestAPI("Greeter", 1, 0, 0))
	require.False(t, diags.HasError())
	m := taskDefinitionResourceModel{taskDefinitionCoreModel: core, PackagePath: types.StringValue(pkgPath), PackageSHA256: types.StringValue(sha)}
	if pkgPath == "" {
		m.PackagePath, m.PackageSHA256 = types.StringNull(), types.StringNull()
	}
	m.Version = types.StringValue(version)
	return m
}

func taskDefinitionOneZeroZeroZip(t *testing.T) string {
	t.Helper()
	return taskDefinitionTestZip(t, map[string]string{"task.json": taskDefinitionTestManifest(`{"Major":1,"Minor":0,"Patch":0}`), "index.js": "x"})
}

func taskDefinitionNotFoundErr() error {
	code := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &code, Message: converter.String("No task definition found")}
}

func TestUnitTaskDefinitionResource_CreateUploadsAndWaitsForTheService(t *testing.T) {
	zipPath := taskDefinitionOneZeroZeroZip(t)
	uploaded := false
	gets := 0
	f := &orgExtrasFake{
		t: t,
		getTask: func(_ context.Context, id uuid.UUID, version string) (*taskagent.TaskDefinition, error) {
			gets++
			assert.Equal(t, taskDefinitionTestID, id)
			assert.Equal(t, "1.0.0", version)
			// get 1 is the existence check; the first reads after the upload are still 404
			if !uploaded || gets < 4 {
				return nil, taskDefinitionNotFoundErr()
			}
			return taskDefinitionTestAPI("Greeter", 1, 0, 0), nil
		},
		uploadTask: func(_ context.Context, id uuid.UUID, pkg []byte, overwrite bool) (*taskagent.TaskDefinition, error) {
			assert.Equal(t, taskDefinitionTestID, id)
			assert.False(t, overwrite, "an upload never overwrites an existing definition")
			assert.NotEmpty(t, pkg)
			uploaded = true
			return nil, nil
		},
	}
	resp, got := orgExtrasCreate(t, newTaskDefinitionResourceUnderTest(f), taskDefinitionTestPlan(zipPath))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.True(t, uploaded)
	assert.GreaterOrEqual(t, gets, 4, "state is built from a read that finds the definition")
	assert.Equal(t, taskDefinitionTestID.String()+"/1.0.0", got.ID.ValueString())
	assert.Equal(t, "1.0.0", got.Version.ValueString())
	assert.Equal(t, "Greeter", got.Name.ValueString())
	assert.Equal(t, zipPath, got.PackagePath.ValueString())
	want, err := taskDefinitionPackageHash(zipPath)
	require.NoError(t, err)
	assert.Equal(t, want, got.PackageSHA256.ValueString())
}

func TestUnitTaskDefinitionResource_CreateTimesOutWhenTheDefinitionNeverShows(t *testing.T) {
	f := &orgExtrasFake{
		t: t,
		getTask: func(context.Context, uuid.UUID, string) (*taskagent.TaskDefinition, error) {
			return nil, taskDefinitionNotFoundErr()
		},
		uploadTask: func(context.Context, uuid.UUID, []byte, bool) (*taskagent.TaskDefinition, error) { return nil, nil },
	}
	r := newTaskDefinitionResourceUnderTest(f)
	r.settleTimeout = 30 * time.Millisecond
	resp, _ := orgExtrasCreate(t, r, taskDefinitionTestPlan(taskDefinitionOneZeroZeroZip(t)))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "is not served yet")
}

func TestUnitTaskDefinitionResource_CreateRefusesAnExistingDefinition(t *testing.T) {
	f := &orgExtrasFake{t: t, getTask: func(context.Context, uuid.UUID, string) (*taskagent.TaskDefinition, error) {
		return taskDefinitionTestAPI("Greeter", 1, 0, 0), nil
	}} // no upload is set: an upload fails the test
	resp, _ := orgExtrasCreate(t, newTaskDefinitionResourceUnderTest(f), taskDefinitionTestPlan(taskDefinitionOneZeroZeroZip(t)))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "import it with")
}

func TestUnitTaskDefinitionResource_CreateErrors(t *testing.T) {
	zipPath := taskDefinitionOneZeroZeroZip(t)
	forbidden := http.StatusForbidden
	cases := map[string]struct {
		path string
		f    *orgExtrasFake
		want string
	}{
		"missing file": {path: zipPath + ".absent", f: &orgExtrasFake{t: t}, want: "no such file"},
		"existence check fails": {path: zipPath, want: "forbidden check", f: &orgExtrasFake{
			t: t,
			getTask: func(context.Context, uuid.UUID, string) (*taskagent.TaskDefinition, error) {
				return nil, errors.New("forbidden check")
			},
		}},
		"upload refused": {path: zipPath, want: "TF400813", f: &orgExtrasFake{
			t: t,
			getTask: func(context.Context, uuid.UUID, string) (*taskagent.TaskDefinition, error) {
				return nil, taskDefinitionNotFoundErr()
			},
			uploadTask: func(context.Context, uuid.UUID, []byte, bool) (*taskagent.TaskDefinition, error) {
				return nil, azuredevops.WrappedError{StatusCode: &forbidden, Message: converter.String("TF400813 not authorized")}
			},
		}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resp, _ := orgExtrasCreate(t, newTaskDefinitionResourceUnderTest(tc.f), taskDefinitionTestPlan(tc.path))
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tc.want)
		})
	}
}

func TestUnitTaskDefinitionResource_ReadAndGone(t *testing.T) {
	prior := taskDefinitionTestState(t, "/tmp/greeter.zip", "abc", "1.0.0")
	f := &orgExtrasFake{t: t, getTask: func(context.Context, uuid.UUID, string) (*taskagent.TaskDefinition, error) {
		def := taskDefinitionTestAPI("Greeter", 1, 0, 0)
		def.Description = converter.String("changed remotely")
		return def, nil
	}}
	resp, got, removed := orgExtrasRead(t, newTaskDefinitionResourceUnderTest(f), prior)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, removed)
	assert.Equal(t, "changed remotely", got.Description.ValueString())
	assert.Equal(t, "/tmp/greeter.zip", got.PackagePath.ValueString(), "the package is not read back from the service")
	assert.Equal(t, "abc", got.PackageSHA256.ValueString())

	f.getTask = func(context.Context, uuid.UUID, string) (*taskagent.TaskDefinition, error) {
		return nil, taskDefinitionNotFoundErr()
	}
	_, _, removed = orgExtrasRead(t, newTaskDefinitionResourceUnderTest(f), prior)
	assert.True(t, removed, "a 404 removes the resource from the state")

	f.getTask = func(context.Context, uuid.UUID, string) (*taskagent.TaskDefinition, error) {
		return nil, errors.New("service unavailable")
	}
	resp, _, removed = orgExtrasRead(t, newTaskDefinitionResourceUnderTest(f), prior)
	assert.True(t, resp.Diagnostics.HasError(), "any other error is a diagnostic")
	assert.False(t, removed)
}

func TestUnitTaskDefinitionResource_DeleteDeletesTheVersion(t *testing.T) {
	var gotVersion string
	f := &orgExtrasFake{t: t, deleteTask: func(_ context.Context, id uuid.UUID, version string) error {
		assert.Equal(t, taskDefinitionTestID, id)
		gotVersion = version
		return nil
	}}
	resp := orgExtrasDelete(t, newTaskDefinitionResourceUnderTest(f), taskDefinitionTestState(t, "/tmp/greeter.zip", "abc", "1.0.0"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "1.0.0", gotVersion)

	f.deleteTask = func(context.Context, uuid.UUID, string) error { return taskDefinitionNotFoundErr() }
	resp = orgExtrasDelete(t, newTaskDefinitionResourceUnderTest(f), taskDefinitionTestState(t, "/tmp/greeter.zip", "abc", "1.0.0"))
	assert.False(t, resp.Diagnostics.HasError(), "a definition that is already gone is deleted")

	f.deleteTask = func(context.Context, uuid.UUID, string) error { return errors.New("denied") }
	resp = orgExtrasDelete(t, newTaskDefinitionResourceUnderTest(f), taskDefinitionTestState(t, "/tmp/greeter.zip", "abc", "1.0.0"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
}

func TestUnitTaskDefinitionResource_UpdateOnlyRebindsThePath(t *testing.T) {
	zipPath := taskDefinitionOneZeroZeroZip(t)
	sum, err := taskDefinitionPackageHash(zipPath)
	require.NoError(t, err)

	f := &orgExtrasFake{t: t, getTask: func(context.Context, uuid.UUID, string) (*taskagent.TaskDefinition, error) {
		return taskDefinitionTestAPI("Greeter", 1, 0, 0), nil
	}} // no upload: an upload fails the test
	prior := taskDefinitionTestState(t, "/old/place.zip", sum, "1.0.0")
	plan := prior
	plan.PackagePath = types.StringValue(zipPath)
	resp, got := orgExtrasUpdate(t, newTaskDefinitionResourceUnderTest(f), prior, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, zipPath, got.PackagePath.ValueString())
	assert.Equal(t, sum, got.PackageSHA256.ValueString())

	// A package that declares another version is another definition.
	other := taskDefinitionTestZip(t, map[string]string{"task.json": taskDefinitionTestManifest(`{"Major":2,"Minor":0,"Patch":0}`)})
	plan.PackagePath = types.StringValue(other)
	resp, _ = orgExtrasUpdate(t, newTaskDefinitionResourceUnderTest(f), prior, plan)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "declares")
}

func TestUnitTaskDefinitionResource_ModifyPlan(t *testing.T) {
	zipPath := taskDefinitionOneZeroZeroZip(t)
	sum, err := taskDefinitionPackageHash(zipPath)
	require.NoError(t, err)
	r := newTaskDefinitionResourceUnderTest(&orgExtrasFake{t: t})
	s := orgExtrasResourceSchema(t, r)

	run := func(plan taskDefinitionResourceModel, prior *taskDefinitionResourceModel) (*resource.ModifyPlanResponse, taskDefinitionResourceModel) {
		planned := tfsdk.Plan{Schema: s, Raw: orgExtrasRawOf(t, s, plan)}
		state := tfsdk.State{Schema: s}
		if prior == nil {
			state.Raw = tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
		} else {
			state.Raw = orgExtrasRawOf(t, s, *prior)
		}
		resp := &resource.ModifyPlanResponse{Plan: planned}
		r.ModifyPlan(context.Background(), resource.ModifyPlanRequest{Plan: planned, State: state}, resp)
		var got taskDefinitionResourceModel
		if !resp.Diagnostics.HasError() {
			require.False(t, resp.Plan.Get(context.Background(), &got).HasError())
		}
		return resp, got
	}

	t.Run("create plans the hash", func(t *testing.T) {
		resp, got := run(taskDefinitionTestPlan(zipPath), nil)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, sum, got.PackageSHA256.ValueString())
		assert.Empty(t, resp.RequiresReplace)
	})
	t.Run("unchanged content is no change", func(t *testing.T) {
		prior := taskDefinitionTestState(t, zipPath, sum, "1.0.0")
		resp, got := run(prior, &prior)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, sum, got.PackageSHA256.ValueString())
		assert.Empty(t, resp.RequiresReplace)
	})
	t.Run("changed content replaces", func(t *testing.T) {
		prior := taskDefinitionTestState(t, zipPath, "0000", "1.0.0")
		plan := prior
		plan.PackageSHA256 = types.StringUnknown()
		resp, got := run(plan, &prior)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, sum, got.PackageSHA256.ValueString())
		require.Len(t, resp.RequiresReplace, 1)
		assert.Equal(t, "package_sha256", resp.RequiresReplace[0].String())
	})
	t.Run("an imported definition is adopted", func(t *testing.T) {
		prior := taskDefinitionTestState(t, "", "", "1.0.0")
		resp, got := run(taskDefinitionTestPlan(zipPath), &prior)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, sum, got.PackageSHA256.ValueString())
		assert.Empty(t, resp.RequiresReplace)
	})
	t.Run("a package that does not exist yet is unknown", func(t *testing.T) {
		missing := zipPath + ".absent"
		resp, got := run(taskDefinitionTestPlan(missing), nil)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, got.PackageSHA256.IsUnknown())

		prior := taskDefinitionTestState(t, missing, sum, "1.0.0")
		plan := prior
		plan.PackageSHA256 = types.StringUnknown()
		resp, _ = run(plan, &prior)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Len(t, resp.RequiresReplace, 1, "an unknown hash over a known one replaces")
	})
	t.Run("an unreadable package is an error", func(t *testing.T) {
		resp, _ := run(taskDefinitionTestPlan(t.TempDir()), nil)
		require.True(t, resp.Diagnostics.HasError())
	})
}

func TestUnitTaskDefinitionResource_ImportID(t *testing.T) {
	id, version, err := taskDefinitionSplitID(taskDefinitionTestID.String() + "/3.1.4")
	require.NoError(t, err)
	assert.Equal(t, taskDefinitionTestID, id)
	assert.Equal(t, "3.1.4", version)

	for _, bad := range []string{"", "nope", taskDefinitionTestID.String(), taskDefinitionTestID.String() + "/", "x/1.0.0", taskDefinitionTestID.String() + "/1.0.0/2"} {
		_, _, err := taskDefinitionSplitID(bad)
		assert.Error(t, err, "%q", bad)
	}
}
