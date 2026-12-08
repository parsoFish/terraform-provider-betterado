//go:build all || taskagent_org_extras

package taskagent

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// taskHubLicenseTestStore is an in-memory stand-in for the framework's private state.
type taskHubLicenseTestStore map[string][]byte

func (s taskHubLicenseTestStore) GetKey(_ context.Context, key string) ([]byte, diag.Diagnostics) {
	return s[key], nil
}

func (s taskHubLicenseTestStore) SetKey(_ context.Context, key string, v []byte) diag.Diagnostics {
	s[key] = v
	return nil
}

// taskHubLicenseTestCreate runs Create's logic with an in-memory private state (the framework's
// own type cannot be built outside the framework).
func taskHubLicenseTestCreate(t *testing.T, r *taskHubLicenseResource, store taskHubLicenseTestStore, plan taskHubLicenseModel) (diag.Diagnostics, tfsdk.State, taskHubLicenseModel) {
	t.Helper()
	ctx := context.Background()
	s := orgExtrasResourceSchema(t, r)
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	diags := r.create(ctx, tfsdk.Plan{Schema: s, Raw: orgExtrasRawOf(t, s, plan)}, store, &state)
	var got taskHubLicenseModel
	if !diags.HasError() {
		require.False(t, state.Get(ctx, &got).HasError())
	}
	return diags, state, got
}

func TestUnitTaskHubLicenseResource_CreateRecordsThePriorValuesAndKeepsStateWhenTheSettleFails(t *testing.T) {
	f := &orgExtrasFake{
		t: t,
		getHubLicense: func(context.Context, string) (*taskagent.TaskHubLicenseDetails, error) {
			return hubLicenseAPI(2, 1, false), nil
		},
		putHubLicense: func(context.Context, string, taskagent.TaskHubLicenseDetails) (*taskagent.TaskHubLicenseDetails, error) {
			return nil, nil
		},
	}
	r := newTaskHubLicenseResourceUnderTest(f)
	r.settleTimeout = 30 * time.Millisecond // the reads never show the write
	store := taskHubLicenseTestStore{}

	diags, state, _ := taskHubLicenseTestCreate(t, r, store, hubLicensePlan("build", types.Int64Value(7), types.Int64Unknown(), types.BoolUnknown()))

	require.True(t, diags.HasError(), "a write the service never shows is an error")
	assert.JSONEq(t, `{"purchased_license_count":2,"purchased_hosted_license_count":1,"hosted_licenses_are_premium":false}`, string(store[taskHubLicensePriorKey]))
	require.False(t, state.Raw.IsNull(), "state is saved before the settle so the record is not lost")
	var kept taskHubLicenseModel
	require.False(t, state.Get(context.Background(), &kept).HasError())
	assert.Equal(t, "build", kept.ID.ValueString())
}

func TestUnitTaskHubLicenseResource_CreateReadFailureWritesNothing(t *testing.T) {
	f := &orgExtrasFake{
		t: t,
		getHubLicense: func(context.Context, string) (*taskagent.TaskHubLicenseDetails, error) {
			return nil, errors.New("denied")
		},
	} // no putHubLicense: a write fails the test
	store := taskHubLicenseTestStore{}
	diags, state, _ := taskHubLicenseTestCreate(t, newTaskHubLicenseResourceUnderTest(f), store, hubLicensePlan("build", types.Int64Value(7), types.Int64Unknown(), types.BoolUnknown()))
	require.True(t, diags.HasError())
	assert.Empty(t, store)
	assert.True(t, state.Raw.IsNull())
}

func TestUnitTaskHubLicenseResource_DeletePutsTheRecordedValuesBackAndReadsThemBack(t *testing.T) {
	var written taskagent.TaskHubLicenseDetails
	wrote := false
	f := &orgExtrasFake{
		t: t,
		getHubLicense: func(context.Context, string) (*taskagent.TaskHubLicenseDetails, error) {
			if wrote {
				return hubLicenseAPI(2, 1, false), nil
			}
			return hubLicenseAPI(9, 4, true), nil
		},
		putHubLicense: func(_ context.Context, hub string, d taskagent.TaskHubLicenseDetails) (*taskagent.TaskHubLicenseDetails, error) {
			assert.Equal(t, "build", hub)
			written, wrote = d, true
			return nil, nil
		},
	}
	store := taskHubLicenseTestStore{taskHubLicensePriorKey: []byte(`{"purchased_license_count":2,"purchased_hosted_license_count":1,"hosted_licenses_are_premium":false}`)}
	diags := newTaskHubLicenseResourceUnderTest(f).restore(context.Background(), taskHubLicenseFromAPI("build", hubLicenseAPI(9, 4, true)), store)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, 2, *written.PurchasedLicenseCount, "the recorded count is put back")
	assert.Equal(t, 1, *written.PurchasedHostedLicenseCount)
	assert.False(t, *written.HostedLicensesArePremium)
}

func TestUnitTaskHubLicenseResource_DeleteRefusedRestoreReturnsTheAPIMessage(t *testing.T) {
	f := &orgExtrasFake{
		t: t,
		getHubLicense: func(context.Context, string) (*taskagent.TaskHubLicenseDetails, error) {
			return hubLicenseAPI(9, 4, true), nil
		},
		putHubLicense: func(context.Context, string, taskagent.TaskHubLicenseDetails) (*taskagent.TaskHubLicenseDetails, error) {
			return nil, errors.New("licence change refused by the service")
		},
	}
	store := taskHubLicenseTestStore{taskHubLicensePriorKey: []byte(`{"purchased_license_count":2}`)}
	diags := newTaskHubLicenseResourceUnderTest(f).restore(context.Background(), taskHubLicenseFromAPI("build", hubLicenseAPI(9, 4, true)), store)
	require.True(t, diags.HasError())
	assert.Contains(t, diags.Errors()[0].Detail(), "licence change refused by the service")
}

func TestUnitTaskHubLicenseResource_DeleteGoneHubIsNotAnError(t *testing.T) {
	notFound := http.StatusNotFound
	f := &orgExtrasFake{
		t: t,
		getHubLicense: func(context.Context, string) (*taskagent.TaskHubLicenseDetails, error) {
			return nil, azuredevops.WrappedError{StatusCode: &notFound}
		},
	}
	store := taskHubLicenseTestStore{taskHubLicensePriorKey: []byte(`{"purchased_license_count":2}`)}
	diags := newTaskHubLicenseResourceUnderTest(f).restore(context.Background(), taskHubLicenseFromAPI("build", hubLicenseAPI(9, 4, true)), store)
	assert.False(t, diags.HasError(), "%v", diags)
}

func TestUnitTaskHubLicenseResource_DeleteImportedResourceLeavesTheLicence(t *testing.T) {
	f := &orgExtrasFake{t: t} // any client call fails the test
	diags := newTaskHubLicenseResourceUnderTest(f).restore(context.Background(), taskHubLicenseFromAPI("build", hubLicenseAPI(0, 0, false)), taskHubLicenseTestStore{})
	assert.False(t, diags.HasError(), "%v", diags)
}

type taskHubLicenseFailingStore struct{ taskHubLicenseTestStore }

func (taskHubLicenseFailingStore) SetKey(context.Context, string, []byte) diag.Diagnostics {
	var d diag.Diagnostics
	d.AddError("private state", "the record cannot be saved")
	return d
}

func TestUnitTaskHubLicenseResource_ARecordThatCannotBeSavedStopsTheWrite(t *testing.T) {
	f := &orgExtrasFake{
		t: t,
		getHubLicense: func(context.Context, string) (*taskagent.TaskHubLicenseDetails, error) {
			return hubLicenseAPI(2, 1, false), nil
		},
	} // no putHubLicense: a write fails the test
	ctx := context.Background()
	r := newTaskHubLicenseResourceUnderTest(f)
	s := orgExtrasResourceSchema(t, r)
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	plan := hubLicensePlan("build", types.Int64Value(7), types.Int64Unknown(), types.BoolUnknown())
	diags := r.create(ctx, tfsdk.Plan{Schema: s, Raw: orgExtrasRawOf(t, s, plan)}, taskHubLicenseFailingStore{taskHubLicenseTestStore{}}, &state)
	require.True(t, diags.HasError())
	assert.True(t, state.Raw.IsNull())
}
