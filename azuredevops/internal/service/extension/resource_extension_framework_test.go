//go:build all || extension

package extension

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmanagementextras"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// extensionFakeExtras is a hand-written fake of the extras client: get answers each by-name read in turn.
type extensionFakeExtras struct {
	getCalls int
	get      func(call int) (*extensionmanagementextras.InstalledExtension, error)
	states   func() (*[]extensionmanagement.ExtensionState, error)
}

func (f *extensionFakeExtras) GetInstalledExtensionByName(_ context.Context, args extensionmanagementextras.GetInstalledExtensionByNameArgs) (*extensionmanagementextras.InstalledExtension, error) {
	f.getCalls++
	if args.AssetTypes == nil || len(*args.AssetTypes) != 1 || (*args.AssetTypes)[0] != "*" {
		return nil, errors.New("the read must ask for every asset type")
	}
	if args.IncludeInstallationIssues == nil || !*args.IncludeInstallationIssues {
		return nil, errors.New("the read must ask for the installation issues")
	}
	return f.get(f.getCalls)
}

func (f *extensionFakeExtras) GetExtensionStates(_ context.Context) (*[]extensionmanagement.ExtensionState, error) {
	if f.states != nil {
		return f.states()
	}
	checked := azuredevops.Time{Time: time.Date(2026, 11, 24, 2, 0, 4, 0, time.UTC)}
	return &[]extensionmanagement.ExtensionState{
		{PublisherName: converter.String("ms"), ExtensionName: converter.String("feed"), LastVersionCheck: &checked},
	}, nil
}

type extensionFixture struct {
	t        *testing.T
	ctx      context.Context
	resource *ExtensionResource
	sdk      *azdosdkmocks.MockExtensionmanagementClient
	extras   *extensionFakeExtras
	schema   resource.SchemaResponse
}

func newExtensionFixture(t *testing.T) *extensionFixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	oldInterval, oldTimeout := extensionPollInterval, extensionReadTimeout
	extensionPollInterval, extensionReadTimeout = time.Millisecond, 2*time.Second
	t.Cleanup(func() { extensionPollInterval, extensionReadTimeout = oldInterval, oldTimeout })

	f := &extensionFixture{
		t:      t,
		ctx:    context.Background(),
		sdk:    azdosdkmocks.NewMockExtensionmanagementClient(ctrl),
		extras: &extensionFakeExtras{},
	}
	f.resource = &ExtensionResource{client: &client.AggregatedClient{
		Ctx:                       f.ctx,
		ExtensionManagementClient: f.sdk,
		ExtensionManagementExtras: f.extras,
	}}
	f.resource.Schema(f.ctx, resource.SchemaRequest{}, &f.schema)
	require.False(t, f.schema.Diagnostics.HasError())
	return f
}

func (f *extensionFixture) emptyState() tfsdk.State {
	return tfsdk.State{Schema: f.schema.Schema, Raw: tftypes.NewValue(f.schema.Schema.Type().TerraformType(f.ctx), nil)}
}

// unknownRead is what a plan holds for every attribute that is read from the service.
func extensionTestUnknownRead() extensionRead {
	return extensionRead{
		Disabled: types.BoolUnknown(), Version: types.StringUnknown(), ExtensionName: types.StringUnknown(),
		PublisherName: types.StringUnknown(), Scope: types.ListUnknown(types.StringType),
		BaseURI: types.StringUnknown(), FallbackBaseURI: types.StringUnknown(), MarketplaceBaseURI: types.StringUnknown(),
		Demands: types.ListUnknown(types.StringType), EventCallbacks: types.ObjectUnknown(extensionEventCallbacksAttrTypes),
		Files: types.ListUnknown(types.ObjectType{AttrTypes: extensionFileAttrTypes}),
		Flags: types.StringUnknown(), Language: types.StringUnknown(), Licensing: types.ObjectUnknown(extensionLicensingAttrTypes),
		ManifestVersion: types.Float64Unknown(), RestrictedTo: types.ListUnknown(types.StringType),
		ServiceInstanceType: types.StringUnknown(), LastPublished: types.StringUnknown(), RegistrationID: types.StringUnknown(),
		InstallStateLastUpdated:        types.StringUnknown(),
		InstallStateInstallationIssues: types.ListUnknown(types.ObjectType{AttrTypes: extensionInstallIssueAttrTypes}),
		InstallStateFlags:              types.StringUnknown(), LastVersionCheck: types.StringUnknown(),
	}
}

func (f *extensionFixture) plan(model extensionModel) tfsdk.Plan {
	plan := tfsdk.Plan{Schema: f.schema.Schema, Raw: tftypes.NewValue(f.schema.Schema.Type().TerraformType(f.ctx), nil)}
	require.False(f.t, plan.Set(f.ctx, &model).HasError())
	return plan
}

func (f *extensionFixture) state(model extensionModel) tfsdk.State {
	state := f.emptyState()
	require.False(f.t, state.Set(f.ctx, &model).HasError())
	return state
}

func extensionTestPlanModel(version types.String, disabled types.Bool) extensionModel {
	read := extensionTestUnknownRead()
	read.Version, read.Disabled = version, disabled
	return extensionModel{
		ID: types.StringUnknown(), ExtensionID: types.StringValue("feed"), PublisherID: types.StringValue("ms"),
		UninstallReason: types.StringNull(), UninstallReasonCode: types.StringNull(), extensionRead: read,
	}
}

// extensionTestStateModel is the model as stored, built by flattening an installed extension.
func (f *extensionFixture) stateModel(version, flags string) extensionModel {
	read, diags := newExtensionRead(f.ctx, extensionTestInstalledAs(version, flags), nil)
	require.False(f.t, diags.HasError())
	return extensionModel{
		ID: types.StringValue("ms/feed"), ExtensionID: types.StringValue("feed"), PublisherID: types.StringValue("ms"),
		UninstallReason: types.StringNull(), UninstallReasonCode: types.StringNull(), extensionRead: read,
	}
}

func extensionTestInstalledAs(version, stateFlags string) *extensionmanagementextras.InstalledExtension {
	ext := extensionTestInstalled()
	ext.Version = converter.String(version)
	flags := extensionmanagement.ExtensionStateFlags(stateFlags)
	ext.InstallState.Flags = &flags
	return ext
}

func extensionTestNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound), Message: converter.String("TF1590003: not installed")}
}

func TestExtensionResource_Create_waitsForTheServiceToShowTheWrite(t *testing.T) {
	f := newExtensionFixture(t)
	f.sdk.EXPECT().InstallExtensionByName(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args extensionmanagement.InstallExtensionByNameArgs) (*extensionmanagement.InstalledExtension, error) {
			require.Equal(t, "ms", *args.PublisherName)
			require.Equal(t, "feed", *args.ExtensionName)
			require.Equal(t, "1.0.0", *args.Version)
			return &extensionmanagement.InstalledExtension{PublisherId: converter.String("ms"), ExtensionId: converter.String("feed")}, nil
		},
	)
	f.sdk.EXPECT().UpdateInstalledExtension(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args extensionmanagement.UpdateInstalledExtensionArgs) (*extensionmanagement.InstalledExtension, error) {
			require.Equal(t, "1.0.0", *args.Extension.Version)
			require.Equal(t, extensionmanagement.ExtensionStateFlagsValues.Disabled, *args.Extension.InstallState.Flags)
			return &extensionmanagement.InstalledExtension{}, nil
		},
	)
	// Not found, then the previous version, then the version without the disabled flag, then the write.
	f.extras.get = func(call int) (*extensionmanagementextras.InstalledExtension, error) {
		switch call {
		case 1:
			return nil, extensionTestNotFound()
		case 2:
			return extensionTestInstalledAs("0.9.0", "none"), nil
		case 3:
			return extensionTestInstalledAs("1.0.0", "none"), nil
		default:
			return extensionTestInstalledAs("1.0.0", "disabled"), nil
		}
	}

	resp := resource.CreateResponse{State: f.emptyState()}
	f.resource.Create(f.ctx, resource.CreateRequest{Plan: f.plan(extensionTestPlanModel(types.StringValue("1.0.0"), types.BoolValue(true)))}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, 4, f.extras.getCalls)
	var got extensionModel
	require.False(t, resp.State.Get(f.ctx, &got).HasError())
	require.Equal(t, "ms/feed", got.ID.ValueString())
	require.Equal(t, "1.0.0", got.Version.ValueString())
	require.True(t, got.Disabled.ValueBool())
	require.Equal(t, "https://market.example/base", got.MarketplaceBaseURI.ValueString())
	require.Equal(t, "2026-11-24T02:00:04Z", got.LastVersionCheck.ValueString())
}

func TestExtensionResource_Create_withoutVersionOrDisabledInstallsTheLatestAndReadsOnce(t *testing.T) {
	f := newExtensionFixture(t)
	f.sdk.EXPECT().InstallExtensionByName(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args extensionmanagement.InstallExtensionByNameArgs) (*extensionmanagement.InstalledExtension, error) {
			require.Nil(t, args.Version, "no version is sent when none is planned")
			return &extensionmanagement.InstalledExtension{PublisherId: converter.String("ms"), ExtensionId: converter.String("feed")}, nil
		},
	)
	f.extras.get = func(int) (*extensionmanagementextras.InstalledExtension, error) {
		return extensionTestInstalledAs("9.9.9", "none"), nil
	}

	resp := resource.CreateResponse{State: f.emptyState()}
	f.resource.Create(f.ctx, resource.CreateRequest{Plan: f.plan(extensionTestPlanModel(types.StringUnknown(), types.BoolUnknown()))}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, 1, f.extras.getCalls)
	var got extensionModel
	require.False(t, resp.State.Get(f.ctx, &got).HasError())
	require.Equal(t, "9.9.9", got.Version.ValueString())
	require.False(t, got.Disabled.ValueBool())
}

func TestExtensionResource_Create_failsClearlyWhenTheServiceNeverShowsTheWrite(t *testing.T) {
	f := newExtensionFixture(t)
	extensionReadTimeout = 30 * time.Millisecond
	f.sdk.EXPECT().InstallExtensionByName(gomock.Any(), gomock.Any()).Return(
		&extensionmanagement.InstalledExtension{PublisherId: converter.String("ms"), ExtensionId: converter.String("feed")}, nil,
	)
	f.extras.get = func(int) (*extensionmanagementextras.InstalledExtension, error) {
		return extensionTestInstalledAs("0.9.0", "none"), nil
	}

	resp := resource.CreateResponse{State: f.emptyState()}
	f.resource.Create(f.ctx, resource.CreateRequest{Plan: f.plan(extensionTestPlanModel(types.StringValue("1.0.0"), types.BoolUnknown()))}, &resp)

	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not show the written version and disabled state")
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "the service shows version 0.9.0, disabled false")
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "installs the latest published version")

	// The extension is installed, so its identity is kept: Terraform taints and destroys it
	// rather than leave an installed extension that no state knows about.
	require.False(t, resp.State.Raw.IsNull(), "a failed read after the install must still save the state")
	var got extensionModel
	require.False(t, resp.State.Get(f.ctx, &got).HasError())
	require.Equal(t, "ms/feed", got.ID.ValueString())
	require.Equal(t, "ms", got.PublisherID.ValueString())
	require.Equal(t, "feed", got.ExtensionID.ValueString())
	require.Equal(t, "1.0.0", got.Version.ValueString())
	require.True(t, got.BaseURI.IsNull())
}

func TestExtensionResource_Create_disableErrorKeepsTheInstalledIdentity(t *testing.T) {
	f := newExtensionFixture(t)
	f.sdk.EXPECT().InstallExtensionByName(gomock.Any(), gomock.Any()).Return(
		&extensionmanagement.InstalledExtension{PublisherId: converter.String("ms"), ExtensionId: converter.String("feed")}, nil,
	)
	f.sdk.EXPECT().UpdateInstalledExtension(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))

	resp := resource.CreateResponse{State: f.emptyState()}
	f.resource.Create(f.ctx, resource.CreateRequest{Plan: f.plan(extensionTestPlanModel(types.StringUnknown(), types.BoolValue(true)))}, &resp)

	require.True(t, resp.Diagnostics.HasError())
	require.False(t, resp.State.Raw.IsNull())
	var got extensionModel
	require.False(t, resp.State.Get(f.ctx, &got).HasError())
	require.Equal(t, "ms/feed", got.ID.ValueString())
	require.True(t, got.Version.IsNull(), "a version nobody asked for is not invented")
}

func TestExtensionResource_Create_installErrorIsReturned(t *testing.T) {
	f := newExtensionFixture(t)
	f.sdk.EXPECT().InstallExtensionByName(gomock.Any(), gomock.Any()).Return(nil, errors.New("TF1590010: already installed"))

	resp := resource.CreateResponse{State: f.emptyState()}
	f.resource.Create(f.ctx, resource.CreateRequest{Plan: f.plan(extensionTestPlanModel(types.StringUnknown(), types.BoolUnknown()))}, &resp)

	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "Installing extension for Publisher: ms, Name: feed. Error: TF1590010: already installed")
	require.Equal(t, 0, f.extras.getCalls)
}

func TestExtensionResource_Read(t *testing.T) {
	t.Run("a 404 removes the resource", func(t *testing.T) {
		f := newExtensionFixture(t)
		f.extras.get = func(int) (*extensionmanagementextras.InstalledExtension, error) { return nil, extensionTestNotFound() }

		resp := resource.ReadResponse{State: f.state(f.stateModel("1.0.0", "none"))}
		f.resource.Read(f.ctx, resource.ReadRequest{State: f.state(f.stateModel("1.0.0", "none"))}, &resp)

		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		require.True(t, resp.State.Raw.IsNull(), "a deleted extension leaves the state")
	})

	t.Run("any other error is a diagnostic and keeps the state", func(t *testing.T) {
		for name, status := range map[string]int{"unauthorized": http.StatusUnauthorized, "server error": http.StatusInternalServerError} {
			t.Run(name, func(t *testing.T) {
				f := newExtensionFixture(t)
				f.extras.get = func(int) (*extensionmanagementextras.InstalledExtension, error) {
					return nil, azuredevops.WrappedError{StatusCode: converter.Int(status), Message: converter.String("denied")}
				}

				resp := resource.ReadResponse{State: f.state(f.stateModel("1.0.0", "none"))}
				f.resource.Read(f.ctx, resource.ReadRequest{State: f.state(f.stateModel("1.0.0", "none"))}, &resp)

				require.True(t, resp.Diagnostics.HasError())
				require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
				require.False(t, resp.State.Raw.IsNull(), "an error must not drop the resource from state")
			})
		}
	})

	t.Run("a failing states route is a diagnostic", func(t *testing.T) {
		f := newExtensionFixture(t)
		f.extras.get = func(int) (*extensionmanagementextras.InstalledExtension, error) {
			return extensionTestInstalledAs("1.0.0", "none"), nil
		}
		f.extras.states = func() (*[]extensionmanagement.ExtensionState, error) { return nil, errors.New("states unavailable") }

		resp := resource.ReadResponse{State: f.state(f.stateModel("1.0.0", "none"))}
		f.resource.Read(f.ctx, resource.ReadRequest{State: f.state(f.stateModel("1.0.0", "none"))}, &resp)

		require.True(t, resp.Diagnostics.HasError())
		require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "states unavailable")
	})

	t.Run("a refresh keeps the uninstall reason of the configuration", func(t *testing.T) {
		f := newExtensionFixture(t)
		f.extras.get = func(int) (*extensionmanagementextras.InstalledExtension, error) {
			return extensionTestInstalledAs("1.0.0", "disabled"), nil
		}
		stored := f.stateModel("1.0.0", "none")
		stored.UninstallReason = types.StringValue("cleanup")

		resp := resource.ReadResponse{State: f.state(stored)}
		f.resource.Read(f.ctx, resource.ReadRequest{State: f.state(stored)}, &resp)

		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got extensionModel
		require.False(t, resp.State.Get(f.ctx, &got).HasError())
		require.Equal(t, "cleanup", got.UninstallReason.ValueString())
		require.True(t, got.Disabled.ValueBool(), "drift in the disabled state is read back")
	})
}

func TestExtensionResource_Update(t *testing.T) {
	t.Run("a version change is sent and waited for", func(t *testing.T) {
		f := newExtensionFixture(t)
		f.sdk.EXPECT().UpdateInstalledExtension(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args extensionmanagement.UpdateInstalledExtensionArgs) (*extensionmanagement.InstalledExtension, error) {
				require.Equal(t, "1.1.0", *args.Extension.Version)
				require.Equal(t, extensionmanagement.ExtensionStateFlagsValues.None, *args.Extension.InstallState.Flags)
				return &extensionmanagement.InstalledExtension{}, nil
			},
		)
		f.extras.get = func(call int) (*extensionmanagementextras.InstalledExtension, error) {
			if call < 3 {
				return extensionTestInstalledAs("1.0.0", "none"), nil
			}
			return extensionTestInstalledAs("1.1.0", "none"), nil
		}
		planned := f.stateModel("1.0.0", "none")
		planned.Version = types.StringValue("1.1.0")

		resp := resource.UpdateResponse{State: f.state(f.stateModel("1.0.0", "none"))}
		f.resource.Update(f.ctx, resource.UpdateRequest{Plan: f.plan(planned), State: f.state(f.stateModel("1.0.0", "none"))}, &resp)

		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		require.Equal(t, 3, f.extras.getCalls)
		var got extensionModel
		require.False(t, resp.State.Get(f.ctx, &got).HasError())
		require.Equal(t, "1.1.0", got.Version.ValueString())
	})

	t.Run("a disable is waited for through a stale read", func(t *testing.T) {
		f := newExtensionFixture(t)
		f.sdk.EXPECT().UpdateInstalledExtension(gomock.Any(), gomock.Any()).Return(&extensionmanagement.InstalledExtension{}, nil)
		f.extras.get = func(call int) (*extensionmanagementextras.InstalledExtension, error) {
			if call < 3 {
				return extensionTestInstalledAs("1.0.0", "none"), nil
			}
			return extensionTestInstalledAs("1.0.0", "disabled"), nil
		}
		planned := f.stateModel("1.0.0", "none")
		planned.Disabled = types.BoolValue(true)

		resp := resource.UpdateResponse{State: f.state(f.stateModel("1.0.0", "none"))}
		f.resource.Update(f.ctx, resource.UpdateRequest{Plan: f.plan(planned), State: f.state(f.stateModel("1.0.0", "none"))}, &resp)

		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got extensionModel
		require.False(t, resp.State.Get(f.ctx, &got).HasError())
		require.True(t, got.Disabled.ValueBool())
	})

	t.Run("an uninstall reason change makes no service call", func(t *testing.T) {
		f := newExtensionFixture(t) // the strict mock fails the test on any write call
		f.extras.get = func(int) (*extensionmanagementextras.InstalledExtension, error) {
			return extensionTestInstalledAs("1.0.0", "none"), nil
		}
		planned := f.stateModel("1.0.0", "none")
		planned.UninstallReason = types.StringValue("no longer needed")
		planned.UninstallReasonCode = types.StringValue("other")

		resp := resource.UpdateResponse{State: f.state(f.stateModel("1.0.0", "none"))}
		f.resource.Update(f.ctx, resource.UpdateRequest{Plan: f.plan(planned), State: f.state(f.stateModel("1.0.0", "none"))}, &resp)

		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got extensionModel
		require.False(t, resp.State.Get(f.ctx, &got).HasError())
		require.Equal(t, "no longer needed", got.UninstallReason.ValueString())
		require.Equal(t, "other", got.UninstallReasonCode.ValueString())
	})

	t.Run("an update error is returned", func(t *testing.T) {
		f := newExtensionFixture(t)
		f.sdk.EXPECT().UpdateInstalledExtension(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))
		planned := f.stateModel("1.0.0", "none")
		planned.Disabled = types.BoolValue(true)

		resp := resource.UpdateResponse{State: f.state(f.stateModel("1.0.0", "none"))}
		f.resource.Update(f.ctx, resource.UpdateRequest{Plan: f.plan(planned), State: f.state(f.stateModel("1.0.0", "none"))}, &resp)

		require.True(t, resp.Diagnostics.HasError())
		require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
	})
}

func TestExtensionResource_Delete(t *testing.T) {
	t.Run("the reason and reason code are sent", func(t *testing.T) {
		f := newExtensionFixture(t)
		f.sdk.EXPECT().UninstallExtensionByName(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args extensionmanagement.UninstallExtensionByNameArgs) error {
				require.Equal(t, "ms", *args.PublisherName)
				require.Equal(t, "feed", *args.ExtensionName)
				require.Equal(t, "cleanup after the test", *args.Reason)
				require.Equal(t, "other", *args.ReasonCode)
				return nil
			},
		)
		stored := f.stateModel("1.0.0", "none")
		stored.UninstallReason = types.StringValue("cleanup after the test")
		stored.UninstallReasonCode = types.StringValue("other")

		resp := resource.DeleteResponse{State: f.state(stored)}
		f.resource.Delete(f.ctx, resource.DeleteRequest{State: f.state(stored)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})

	t.Run("no reason is sent when none is set", func(t *testing.T) {
		f := newExtensionFixture(t)
		f.sdk.EXPECT().UninstallExtensionByName(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args extensionmanagement.UninstallExtensionByNameArgs) error {
				require.Nil(t, args.Reason)
				require.Nil(t, args.ReasonCode)
				return nil
			},
		)

		resp := resource.DeleteResponse{State: f.state(f.stateModel("1.0.0", "none"))}
		f.resource.Delete(f.ctx, resource.DeleteRequest{State: f.state(f.stateModel("1.0.0", "none"))}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})

	t.Run("an extension that is already gone is not an error", func(t *testing.T) {
		f := newExtensionFixture(t)
		f.sdk.EXPECT().UninstallExtensionByName(gomock.Any(), gomock.Any()).Return(extensionTestNotFound())

		resp := resource.DeleteResponse{State: f.state(f.stateModel("1.0.0", "none"))}
		f.resource.Delete(f.ctx, resource.DeleteRequest{State: f.state(f.stateModel("1.0.0", "none"))}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})

	t.Run("any other error is returned", func(t *testing.T) {
		f := newExtensionFixture(t)
		f.sdk.EXPECT().UninstallExtensionByName(gomock.Any(), gomock.Any()).Return(errors.New("denied"))

		resp := resource.DeleteResponse{State: f.state(f.stateModel("1.0.0", "none"))}
		f.resource.Delete(f.ctx, resource.DeleteRequest{State: f.state(f.stateModel("1.0.0", "none"))}, &resp)
		require.True(t, resp.Diagnostics.HasError())
		require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
	})
}

func TestExtensionResource_ImportState(t *testing.T) {
	t.Run("a malformed id is rejected", func(t *testing.T) {
		for _, id := range []string{"", "ms", "ms/feed/extra", "/feed", "ms/ "} {
			f := newExtensionFixture(t)
			resp := resource.ImportStateResponse{State: f.emptyState()}
			f.resource.ImportState(f.ctx, resource.ImportStateRequest{ID: id}, &resp)
			require.True(t, resp.Diagnostics.HasError(), "id %q", id)
			require.Equal(t, 0, f.extras.getCalls, "id %q must be refused before any call", id)
		}
	})

	t.Run("an extension that is not installed is an error", func(t *testing.T) {
		f := newExtensionFixture(t)
		f.extras.get = func(int) (*extensionmanagementextras.InstalledExtension, error) { return nil, extensionTestNotFound() }
		resp := resource.ImportStateResponse{State: f.emptyState()}
		f.resource.ImportState(f.ctx, resource.ImportStateRequest{ID: "ms/feed"}, &resp)
		require.True(t, resp.Diagnostics.HasError())
	})

	t.Run("an installed extension is read in full", func(t *testing.T) {
		f := newExtensionFixture(t)
		f.extras.get = func(int) (*extensionmanagementextras.InstalledExtension, error) {
			return extensionTestInstalledAs("1.0.0", "disabled"), nil
		}
		resp := resource.ImportStateResponse{State: f.emptyState()}
		f.resource.ImportState(f.ctx, resource.ImportStateRequest{ID: "ms/feed"}, &resp)

		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got extensionModel
		require.False(t, resp.State.Get(f.ctx, &got).HasError())
		require.Equal(t, "ms/feed", got.ID.ValueString())
		require.True(t, got.Disabled.ValueBool())
		require.Equal(t, "https://cdn.example/base", got.BaseURI.ValueString())
		require.True(t, got.UninstallReason.IsNull())
	})
}

func TestExtensionDataSource_Read(t *testing.T) {
	setup := func(t *testing.T, get func(int) (*extensionmanagementextras.InstalledExtension, error)) (*ExtensionDataSource, *datasource.SchemaResponse) {
		fake := &extensionFakeExtras{get: get}
		source := &ExtensionDataSource{client: &client.AggregatedClient{Ctx: context.Background(), ExtensionManagementExtras: fake}}
		schemaResp := &datasource.SchemaResponse{}
		source.Schema(context.Background(), datasource.SchemaRequest{}, schemaResp)
		require.False(t, schemaResp.Diagnostics.HasError())
		return source, schemaResp
	}
	config := func(t *testing.T, schemaResp *datasource.SchemaResponse) tfsdk.Config {
		cfg := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}
		read := extensionTestUnknownRead()
		require.False(t, cfg.Set(context.Background(), &extensionDataModel{
			ID: types.StringUnknown(), ExtensionID: types.StringValue("feed"), PublisherID: types.StringValue("ms"), extensionRead: read,
		}).HasError())
		return tfsdk.Config{Schema: schemaResp.Schema, Raw: cfg.Raw}
	}

	t.Run("an installed extension", func(t *testing.T) {
		source, schemaResp := setup(t, func(int) (*extensionmanagementextras.InstalledExtension, error) {
			return extensionTestInstalledAs("1.0.0", "none"), nil
		})
		resp := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}}
		source.Read(context.Background(), datasource.ReadRequest{Config: config(t, schemaResp)}, &resp)

		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got extensionDataModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		require.Equal(t, "ms/feed", got.ID.ValueString())
		require.Equal(t, "1.0.0", got.Version.ValueString())
		require.Equal(t, "https://market.example/base", got.MarketplaceBaseURI.ValueString())
	})

	t.Run("an extension that is not installed is an error", func(t *testing.T) {
		source, schemaResp := setup(t, func(int) (*extensionmanagementextras.InstalledExtension, error) { return nil, extensionTestNotFound() })
		resp := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}}
		source.Read(context.Background(), datasource.ReadRequest{Config: config(t, schemaResp)}, &resp)

		require.True(t, resp.Diagnostics.HasError())
		require.Equal(t, "Azure DevOps Extension not found", resp.Diagnostics.Errors()[0].Summary())
	})

	t.Run("any other error is returned as it is", func(t *testing.T) {
		source, schemaResp := setup(t, func(int) (*extensionmanagementextras.InstalledExtension, error) {
			return nil, azuredevops.WrappedError{StatusCode: converter.Int(http.StatusUnauthorized), Message: converter.String("denied")}
		})
		resp := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}}
		source.Read(context.Background(), datasource.ReadRequest{Config: config(t, schemaResp)}, &resp)

		require.True(t, resp.Diagnostics.HasError())
		require.Equal(t, "Reading Azure DevOps Extension", resp.Diagnostics.Errors()[0].Summary())
	})
}
