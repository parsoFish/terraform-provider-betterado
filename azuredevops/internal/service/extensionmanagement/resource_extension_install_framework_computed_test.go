//go:build all || resource_extension_install

package extensionmanagement

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/gallery"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	extensionInstallTestPublisher = "ms-securitydevops"
	extensionInstallTestExtension = "microsoft-security-devops-azdevops"
)

// ── helpers ───────────────────────────────────────────────────────────────────

func extensionInstallTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewExtensionInstallResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

// extensionInstallNullModel is a model whose every attribute is null, with the element types the schema needs.
func extensionInstallNullModel() extensionInstallModel {
	return extensionInstallModel{
		ID:                             types.StringNull(),
		PublisherID:                    types.StringNull(),
		ExtensionID:                    types.StringNull(),
		Version:                        types.StringNull(),
		Disabled:                       types.BoolNull(),
		UninstallReason:                types.StringNull(),
		UninstallReasonCode:            types.StringNull(),
		ExtensionName:                  types.StringNull(),
		PublisherName:                  types.StringNull(),
		Scope:                          types.ListNull(types.StringType),
		BaseURI:                        types.StringNull(),
		FallbackBaseURI:                types.StringNull(),
		MarketplaceBaseURI:             types.StringNull(),
		Demands:                        types.ListNull(types.StringType),
		EventCallbacks:                 types.ObjectNull(extensionInstallCallbackAttrTypes),
		Files:                          types.ListNull(types.ObjectType{AttrTypes: extensionInstallFileAttrTypes}),
		Flags:                          types.StringNull(),
		Language:                       types.StringNull(),
		Licensing:                      types.ListNull(types.ObjectType{AttrTypes: extensionInstallLicensingAttrTypes}),
		ManifestVersion:                types.Float64Null(),
		RestrictedTo:                   types.ListNull(types.StringType),
		ServiceInstanceType:            types.StringNull(),
		LastPublished:                  types.StringNull(),
		RegistrationID:                 types.StringNull(),
		InstallStateLastUpdated:        types.StringNull(),
		InstallStateInstallationIssues: types.ListNull(types.ObjectType{AttrTypes: extensionInstallIssueAttrTypes}),
		InstallStateFlags:              types.StringNull(),
		LastVersionCheck:               types.StringNull(),
	}
}

// extensionInstallPlannedModel is a plan for the test extension; computed values are unknown like in a real plan.
func extensionInstallPlannedModel() extensionInstallModel {
	m := extensionInstallNullModel()
	m.PublisherID = types.StringValue(extensionInstallTestPublisher)
	m.ExtensionID = types.StringValue(extensionInstallTestExtension)
	m.ID = types.StringUnknown()
	m.Version = types.StringUnknown()
	m.Disabled = types.BoolUnknown()
	return m
}

func extensionInstallRaw(t *testing.T, m extensionInstallModel) tftypes.Value {
	t.Helper()
	s := extensionInstallTestSchema(t).Schema
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), &m).HasError())
	return state.Raw
}

type extensionInstallFixture struct {
	r   *ExtensionInstallResource
	api *azdosdkmocks.MockExtensionmanagementClient
}

func newExtensionInstallFixture(t *testing.T) extensionInstallFixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	api := azdosdkmocks.NewMockExtensionmanagementClient(ctrl)
	r := &ExtensionInstallResource{client: &client.AggregatedClient{ExtensionManagementClient: api, Ctx: context.Background()}}

	oldTimeout, oldInterval := extensionInstallPollTimeout, extensionInstallPollInterval
	extensionInstallPollTimeout, extensionInstallPollInterval = 300*time.Millisecond, time.Millisecond
	t.Cleanup(func() { extensionInstallPollTimeout, extensionInstallPollInterval = oldTimeout, oldInterval })
	return extensionInstallFixture{r: r, api: api}
}

func extensionInstallAPIExtension(version string, flags extensionmanagement.ExtensionStateFlags) *extensionmanagement.InstalledExtension {
	return &extensionmanagement.InstalledExtension{
		PublisherId: converter.String(extensionInstallTestPublisher),
		ExtensionId: converter.String(extensionInstallTestExtension),
		Version:     converter.String(version),
		InstallState: &extensionmanagement.InstalledExtensionState{
			Flags: &flags,
		},
	}
}

func extensionInstallAPIStates(lastCheck time.Time) *[]extensionmanagement.ExtensionState {
	return &[]extensionmanagement.ExtensionState{
		{PublisherName: converter.String("other"), ExtensionName: converter.String("else")},
		{
			PublisherName:    converter.String(extensionInstallTestPublisher),
			ExtensionName:    converter.String(extensionInstallTestExtension),
			LastVersionCheck: &azuredevops.Time{Time: lastCheck},
		},
	}
}

func extensionInstallNotFound() error {
	status := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &status}
}

func extensionInstallDecode(t *testing.T, state tfsdk.State) extensionInstallModel {
	t.Helper()
	var m extensionInstallModel
	require.False(t, state.Get(context.Background(), &m).HasError())
	return m
}

// ── schema ────────────────────────────────────────────────────────────────────

func TestExtensionInstallResource_Schema_NewAttributes(t *testing.T) {
	attrs := extensionInstallTestSchema(t).Schema.Attributes

	computedOnly := []string{
		"extension_name", "publisher_name", "scope", "base_uri", "fallback_base_uri", "marketplace_base_uri",
		"demands", "event_callbacks", "files", "flags", "language", "licensing", "manifest_version",
		"restricted_to", "service_instance_type", "last_published", "registration_id",
		"install_state_last_updated", "install_state_installation_issues", "install_state_flags",
		"last_version_check",
	}
	for _, name := range computedOnly {
		a, ok := attrs[name]
		require.True(t, ok, "schema must contain %q", name)
		assert.True(t, a.IsComputed(), "%s must be computed", name)
		assert.False(t, a.IsOptional(), "%s must not be optional", name)
		assert.False(t, a.IsRequired(), "%s must not be required", name)
	}

	for _, name := range []string{"uninstall_reason", "uninstall_reason_code"} {
		a, ok := attrs[name]
		require.True(t, ok, "schema must contain %q", name)
		assert.True(t, a.IsOptional(), "%s must be optional", name)
		assert.False(t, a.IsComputed(), "%s must not be computed: it is never read back", name)
	}
}

func TestExtensionInstallResource_DisabledKeepsStateWhenUnknown(t *testing.T) {
	resp := &planmodifier.BoolResponse{PlanValue: types.BoolUnknown()}
	extensionInstallUseStateForUnknownBool().PlanModifyBool(context.Background(),
		planmodifier.BoolRequest{PlanValue: types.BoolUnknown(), StateValue: types.BoolValue(true)}, resp)
	assert.True(t, resp.PlanValue.ValueBool(), "an unset disabled must keep the out-of-band value from state")

	resp = &planmodifier.BoolResponse{PlanValue: types.BoolUnknown()}
	extensionInstallUseStateForUnknownBool().PlanModifyBool(context.Background(),
		planmodifier.BoolRequest{PlanValue: types.BoolUnknown(), StateValue: types.BoolNull()}, resp)
	assert.True(t, resp.PlanValue.IsUnknown(), "nothing to keep on create")

	resp = &planmodifier.BoolResponse{PlanValue: types.BoolValue(false)}
	extensionInstallUseStateForUnknownBool().PlanModifyBool(context.Background(),
		planmodifier.BoolRequest{PlanValue: types.BoolValue(false), StateValue: types.BoolValue(true)}, resp)
	assert.False(t, resp.PlanValue.ValueBool(), "a configured value wins over state")
}

// ── flatten ───────────────────────────────────────────────────────────────────

func TestExtensionInstallFlatten_Populated(t *testing.T) {
	registration := uuid.MustParse("a71342af-7fec-439b-b797-b5fef5ffac25")
	instance := uuid.MustParse("00000036-0000-8888-0000-000000000000")
	published := time.Date(2026, 5, 27, 16, 59, 35, 793000000, time.UTC)
	updated := time.Date(2026, 12, 4, 2, 0, 2, 523000000, time.UTC)
	flags := extensionmanagement.ExtensionStateFlags("builtIn, multiVersion")
	extFlags := extensionmanagement.ExtensionFlags("builtIn, trusted")
	behavior := extensionmanagement.ContributionLicensingBehaviorTypeValues.AlwaysInclude

	ext := &extensionmanagement.InstalledExtension{
		PublisherId:         converter.String("ms"),
		ExtensionId:         converter.String("vss"),
		Version:             converter.String("1.2.3"),
		ExtensionName:       converter.String("Extension Name"),
		PublisherName:       converter.String("Publisher Name"),
		Scopes:              &[]string{"vso.work", "vso.code"},
		BaseUri:             converter.String("https://cdn.invalid/base"),
		FallbackBaseUri:     converter.String("https://cdn.invalid/fallback"),
		MarketplaceBaseUri:  converter.String("https://cdn.invalid/market"),
		Demands:             &[]string{"api-version/3.0"},
		RestrictedTo:        &[]string{"member"},
		Language:            converter.String("en-US"),
		LastPublished:       &azuredevops.Time{Time: published},
		ManifestVersion:     converter.ToPtr(1.5),
		ServiceInstanceType: &instance,
		RegistrationId:      &registration,
		Flags:               &extFlags,
		EventCallbacks: &extensionmanagement.ExtensionEventCallbackCollection{
			PreInstall:   &extensionmanagement.ExtensionEventCallback{Uri: converter.String("https://cb.invalid/pre")},
			VersionCheck: &extensionmanagement.ExtensionEventCallback{Uri: converter.String("https://cb.invalid/check")},
		},
		Files: &[]gallery.ExtensionFile{
			{AssetType: converter.String("icon"), Source: converter.String("https://cdn.invalid/icon.png")},
		},
		Licensing: &extensionmanagement.ExtensionLicensing{
			Overrides: &[]extensionmanagement.LicensingOverride{{Id: converter.String("ms.vss.contrib"), Behavior: &behavior}},
		},
		InstallState: &extensionmanagement.InstalledExtensionState{
			Flags:       &flags,
			LastUpdated: &azuredevops.Time{Time: updated},
		},
	}
	issueType := extensionmanagement.InstalledExtensionStateIssueTypeValues.Warning
	checked := time.Date(2026, 12, 4, 3, 0, 0, 0, time.UTC)
	state := &extensionmanagement.ExtensionState{
		LastVersionCheck: &azuredevops.Time{Time: checked},
		InstallationIssues: &[]extensionmanagement.InstalledExtensionStateIssue{
			{Message: converter.String("demand missing"), Source: converter.String("Demands"), Type: &issueType},
		},
	}

	model := extensionInstallNullModel()
	applyExtensionInstallObservation(&model, &extensionInstallObservation{extension: ext, state: state})

	assert.Equal(t, "ms/vss", model.ID.ValueString())
	assert.Equal(t, "Extension Name", model.ExtensionName.ValueString())
	assert.Equal(t, "Publisher Name", model.PublisherName.ValueString())
	assert.Equal(t, "https://cdn.invalid/base", model.BaseURI.ValueString())
	assert.Equal(t, "https://cdn.invalid/fallback", model.FallbackBaseURI.ValueString())
	assert.Equal(t, "https://cdn.invalid/market", model.MarketplaceBaseURI.ValueString())
	assert.Equal(t, "en-US", model.Language.ValueString())
	assert.Equal(t, "builtIn, trusted", model.Flags.ValueString())
	assert.InDelta(t, 1.5, model.ManifestVersion.ValueFloat64(), 0)
	assert.Equal(t, instance.String(), model.ServiceInstanceType.ValueString())
	assert.Equal(t, registration.String(), model.RegistrationID.ValueString())
	assert.Equal(t, "2026-05-27T16:59:35.793Z", model.LastPublished.ValueString())
	assert.Equal(t, "2026-12-04T02:00:02.523Z", model.InstallStateLastUpdated.ValueString())
	assert.Equal(t, "builtIn, multiVersion", model.InstallStateFlags.ValueString())
	assert.Equal(t, "2026-12-04T03:00:00Z", model.LastVersionCheck.ValueString())
	assert.False(t, model.Disabled.ValueBool(), "builtIn, multiVersion is not disabled")

	assert.Equal(t, []attr.Value{types.StringValue("vso.work"), types.StringValue("vso.code")}, model.Scope.Elements())
	assert.Equal(t, []attr.Value{types.StringValue("api-version/3.0")}, model.Demands.Elements())
	assert.Equal(t, []attr.Value{types.StringValue("member")}, model.RestrictedTo.Elements())

	callbacks := model.EventCallbacks.Attributes()
	assert.Equal(t, types.StringValue("https://cb.invalid/pre"), callbacks["pre_install"])
	assert.Equal(t, types.StringValue("https://cb.invalid/check"), callbacks["version_check"])
	assert.True(t, callbacks["post_install"].IsNull(), "a callback the extension does not declare is null")

	require.Len(t, model.Files.Elements(), 1)
	file := model.Files.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("icon"), file["asset_type"])
	assert.Equal(t, types.StringValue("https://cdn.invalid/icon.png"), file["source"])

	require.Len(t, model.Licensing.Elements(), 1)
	lic := model.Licensing.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("ms.vss.contrib"), lic["id"])
	assert.Equal(t, types.StringValue("alwaysInclude"), lic["behavior"])

	require.Len(t, model.InstallStateInstallationIssues.Elements(), 1)
	issue := model.InstallStateInstallationIssues.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("demand missing"), issue["message"])
	assert.Equal(t, types.StringValue("Demands"), issue["source"])
	assert.Equal(t, types.StringValue("warning"), issue["type"])

	// The whole model must be a valid value for the schema.
	_ = extensionInstallRaw(t, model)
}

func TestExtensionInstallFlatten_Sparse(t *testing.T) {
	model := extensionInstallNullModel()
	applyExtensionInstallObservation(&model, &extensionInstallObservation{
		extension: extensionInstallAPIExtension("1.0.0", extensionmanagement.ExtensionStateFlagsValues.None),
	})

	assert.True(t, model.ExtensionName.IsNull())
	assert.True(t, model.BaseURI.IsNull())
	assert.True(t, model.ManifestVersion.IsNull())
	assert.True(t, model.RegistrationID.IsNull())
	assert.True(t, model.EventCallbacks.IsNull())
	assert.True(t, model.LastVersionCheck.IsNull(), "no state entry: no last version check")
	assert.False(t, model.Scope.IsNull())
	assert.Empty(t, model.Scope.Elements())
	assert.Empty(t, model.Files.Elements())
	assert.Empty(t, model.Licensing.Elements())
	assert.Empty(t, model.InstallStateInstallationIssues.Elements())
	assert.Equal(t, "none", model.InstallStateFlags.ValueString())
	_ = extensionInstallRaw(t, model)
}

func TestExtensionInstallIsDisabled(t *testing.T) {
	cases := map[string]bool{
		"none":                           false,
		"disabled":                       true,
		"builtIn, disabled":              true,
		"disabled, multiVersion":         true,
		"builtIn, multiVersion, trusted": false,
		"Disabled":                       true,
	}
	for in, want := range cases {
		flags := extensionmanagement.ExtensionStateFlags(in)
		assert.Equal(t, want, extensionInstallIsDisabled(&flags), in)
	}
	assert.False(t, extensionInstallIsDisabled(nil))
}

// ── create ────────────────────────────────────────────────────────────────────

func extensionInstallCreate(t *testing.T, f extensionInstallFixture, plan extensionInstallModel) *resource.CreateResponse {
	t.Helper()
	s := extensionInstallTestSchema(t).Schema
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: extensionInstallRaw(t, plan)}}, resp)
	return resp
}

// A configured disabled = true is applied after the install, and a read that still shows the extension enabled
// (the service has not caught up) is polled until it shows disabled.
func TestExtensionInstallCreate_DisabledAppliedAfterStaleRead(t *testing.T) {
	f := newExtensionInstallFixture(t)
	plan := extensionInstallPlannedModel()
	plan.Disabled = types.BoolValue(true)

	gomock.InOrder(
		f.api.EXPECT().InstallExtensionByName(gomock.Any(), gomock.Any()).
			Return(extensionInstallAPIExtension("1.0.0", extensionmanagement.ExtensionStateFlagsValues.None), nil),
		f.api.EXPECT().UpdateInstalledExtension(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args extensionmanagement.UpdateInstalledExtensionArgs) (*extensionmanagement.InstalledExtension, error) {
				require.NotNil(t, args.Extension.InstallState)
				assert.Equal(t, extensionmanagement.ExtensionStateFlagsValues.Disabled, *args.Extension.InstallState.Flags)
				assert.Equal(t, extensionInstallTestPublisher, *args.Extension.PublisherId)
				assert.Equal(t, extensionInstallTestExtension, *args.Extension.ExtensionId)
				return nil, nil
			},
		),
		// stale: not found, then still enabled, then disabled
		f.api.EXPECT().GetInstalledExtensionByName(gomock.Any(), gomock.Any()).Return(nil, extensionInstallNotFound()),
		f.api.EXPECT().GetInstalledExtensionByName(gomock.Any(), gomock.Any()).
			Return(extensionInstallAPIExtension("1.0.0", extensionmanagement.ExtensionStateFlagsValues.None), nil),
		f.api.EXPECT().GetInstalledExtensionByName(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, args extensionmanagement.GetInstalledExtensionByNameArgs) (*extensionmanagement.InstalledExtension, error) {
				require.NotNil(t, args.AssetTypes, "the read must ask for the asset files")
				assert.Equal(t, []string{"*"}, *args.AssetTypes)
				return extensionInstallAPIExtension("1.0.0", extensionmanagement.ExtensionStateFlagsValues.Disabled), nil
			}),
		f.api.EXPECT().GetExtensionStates(gomock.Any(), gomock.Any()).
			Return(extensionInstallAPIStates(time.Date(2026, 12, 4, 3, 0, 0, 0, time.UTC)), nil),
	)

	resp := extensionInstallCreate(t, f, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	got := extensionInstallDecode(t, resp.State)
	assert.True(t, got.Disabled.ValueBool(), "state must show the disabled flag that was written")
	assert.Equal(t, extensionInstallTestPublisher+"/"+extensionInstallTestExtension, got.ID.ValueString())
	assert.Equal(t, "2026-12-04T03:00:00Z", got.LastVersionCheck.ValueString())
}

func TestExtensionInstallCreate_EnabledByDefaultDoesNotPatch(t *testing.T) {
	f := newExtensionInstallFixture(t)
	plan := extensionInstallPlannedModel()
	plan.Disabled = types.BoolValue(false)

	f.api.EXPECT().InstallExtensionByName(gomock.Any(), gomock.Any()).
		Return(extensionInstallAPIExtension("2.0.0", extensionmanagement.ExtensionStateFlagsValues.None), nil)
	f.api.EXPECT().GetInstalledExtensionByName(gomock.Any(), gomock.Any()).
		Return(extensionInstallAPIExtension("2.0.0", extensionmanagement.ExtensionStateFlagsValues.None), nil)
	f.api.EXPECT().GetExtensionStates(gomock.Any(), gomock.Any()).Return(&[]extensionmanagement.ExtensionState{}, nil)

	resp := extensionInstallCreate(t, f, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := extensionInstallDecode(t, resp.State)
	assert.False(t, got.Disabled.ValueBool())
	assert.Equal(t, "2.0.0", got.Version.ValueString())
}

func TestExtensionInstallCreate_PollTimesOutWithClearError(t *testing.T) {
	f := newExtensionInstallFixture(t)
	plan := extensionInstallPlannedModel()
	plan.Disabled = types.BoolValue(true)

	f.api.EXPECT().InstallExtensionByName(gomock.Any(), gomock.Any()).
		Return(extensionInstallAPIExtension("1.0.0", extensionmanagement.ExtensionStateFlagsValues.None), nil)
	f.api.EXPECT().UpdateInstalledExtension(gomock.Any(), gomock.Any()).Return(nil, nil)
	f.api.EXPECT().GetInstalledExtensionByName(gomock.Any(), gomock.Any()).AnyTimes().
		Return(extensionInstallAPIExtension("1.0.0", extensionmanagement.ExtensionStateFlagsValues.None), nil)
	f.api.EXPECT().GetExtensionStates(gomock.Any(), gomock.Any()).AnyTimes().Return(&[]extensionmanagement.ExtensionState{}, nil)

	resp := extensionInstallCreate(t, f, plan)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

func TestExtensionInstallCreate_DisableFailureIsReported(t *testing.T) {
	f := newExtensionInstallFixture(t)
	plan := extensionInstallPlannedModel()
	plan.Disabled = types.BoolValue(true)

	f.api.EXPECT().InstallExtensionByName(gomock.Any(), gomock.Any()).
		Return(extensionInstallAPIExtension("1.0.0", extensionmanagement.ExtensionStateFlagsValues.None), nil)
	f.api.EXPECT().UpdateInstalledExtension(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp := extensionInstallCreate(t, f, plan)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

// ── read ──────────────────────────────────────────────────────────────────────

func extensionInstallRead(t *testing.T, f extensionInstallFixture, prior extensionInstallModel) *resource.ReadResponse {
	t.Helper()
	s := extensionInstallTestSchema(t).Schema
	st := tfsdk.State{Schema: s, Raw: extensionInstallRaw(t, prior)}
	resp := &resource.ReadResponse{State: st}
	f.r.Read(context.Background(), resource.ReadRequest{State: st}, resp)
	return resp
}

func extensionInstallPriorModel() extensionInstallModel {
	m := extensionInstallNullModel()
	m.ID = types.StringValue(extensionInstallTestPublisher + "/" + extensionInstallTestExtension)
	m.PublisherID = types.StringValue(extensionInstallTestPublisher)
	m.ExtensionID = types.StringValue(extensionInstallTestExtension)
	m.Version = types.StringValue("1.0.0")
	m.Disabled = types.BoolValue(false)
	m.UninstallReason = types.StringValue("no longer needed")
	return m
}

func TestExtensionInstallRead_KeepsUninstallReasonAndFillsComputed(t *testing.T) {
	f := newExtensionInstallFixture(t)
	f.api.EXPECT().GetInstalledExtensionByName(gomock.Any(), gomock.Any()).
		Return(extensionInstallAPIExtension("1.0.0", extensionmanagement.ExtensionStateFlagsValues.Disabled), nil)
	f.api.EXPECT().GetExtensionStates(gomock.Any(), gomock.Any()).
		Return(extensionInstallAPIStates(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)), nil)

	resp := extensionInstallRead(t, f, extensionInstallPriorModel())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := extensionInstallDecode(t, resp.State)
	assert.True(t, got.Disabled.ValueBool())
	assert.Equal(t, "no longer needed", got.UninstallReason.ValueString(), "uninstall_reason is not read back and must survive a refresh")
	assert.Equal(t, "2026-01-02T03:04:05Z", got.LastVersionCheck.ValueString())
}

func TestExtensionInstallRead_NotFoundRemovesResource(t *testing.T) {
	f := newExtensionInstallFixture(t)
	f.api.EXPECT().GetInstalledExtensionByName(gomock.Any(), gomock.Any()).Return(nil, extensionInstallNotFound())

	resp := extensionInstallRead(t, f, extensionInstallPriorModel())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a 404 means uninstalled outside Terraform")
}

func TestExtensionInstallRead_OtherErrorIsReturned(t *testing.T) {
	f := newExtensionInstallFixture(t)
	f.api.EXPECT().GetInstalledExtensionByName(gomock.Any(), gomock.Any()).Return(nil, errors.New("server error"))

	resp := extensionInstallRead(t, f, extensionInstallPriorModel())
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "a failed read must not drop the resource from state")
}

func TestExtensionInstallRead_StatesErrorIsReturned(t *testing.T) {
	f := newExtensionInstallFixture(t)
	f.api.EXPECT().GetInstalledExtensionByName(gomock.Any(), gomock.Any()).
		Return(extensionInstallAPIExtension("1.0.0", extensionmanagement.ExtensionStateFlagsValues.None), nil)
	f.api.EXPECT().GetExtensionStates(gomock.Any(), gomock.Any()).Return(nil, errors.New("states unavailable"))

	resp := extensionInstallRead(t, f, extensionInstallPriorModel())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "states unavailable")
}

// ── update ────────────────────────────────────────────────────────────────────

func extensionInstallUpdate(t *testing.T, f extensionInstallFixture, plan, prior extensionInstallModel) *resource.UpdateResponse {
	t.Helper()
	s := extensionInstallTestSchema(t).Schema
	st := tfsdk.State{Schema: s, Raw: extensionInstallRaw(t, prior)}
	resp := &resource.UpdateResponse{State: st}
	f.r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: extensionInstallRaw(t, plan)},
		State: st,
	}, resp)
	return resp
}

// A disabled extension whose configuration does not mention disabled stays disabled when its version changes
// (the plan value for disabled is the prior state after the plan modifier), and the PATCH carries it.
func TestExtensionInstallUpdate_VersionChangeKeepsDisabled(t *testing.T) {
	f := newExtensionInstallFixture(t)
	prior := extensionInstallPriorModel()
	prior.Disabled = types.BoolValue(true)
	plan := prior
	plan.Version = types.StringValue("2.0.0")

	f.api.EXPECT().UpdateInstalledExtension(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args extensionmanagement.UpdateInstalledExtensionArgs) (*extensionmanagement.InstalledExtension, error) {
			assert.Equal(t, extensionmanagement.ExtensionStateFlagsValues.Disabled, *args.Extension.InstallState.Flags)
			assert.Equal(t, "2.0.0", *args.Extension.Version)
			return nil, nil
		},
	)
	f.api.EXPECT().GetInstalledExtensionByName(gomock.Any(), gomock.Any()).
		Return(extensionInstallAPIExtension("1.0.0", extensionmanagement.ExtensionStateFlagsValues.Disabled), nil)
	f.api.EXPECT().GetInstalledExtensionByName(gomock.Any(), gomock.Any()).
		Return(extensionInstallAPIExtension("2.0.0", extensionmanagement.ExtensionStateFlagsValues.Disabled), nil)
	f.api.EXPECT().GetExtensionStates(gomock.Any(), gomock.Any()).AnyTimes().Return(&[]extensionmanagement.ExtensionState{}, nil)

	resp := extensionInstallUpdate(t, f, plan, prior)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := extensionInstallDecode(t, resp.State)
	assert.Equal(t, "2.0.0", got.Version.ValueString(), "a stale read of the old version must be polled past")
	assert.True(t, got.Disabled.ValueBool())
}

func TestExtensionInstallUpdate_EnableAfterDisable(t *testing.T) {
	f := newExtensionInstallFixture(t)
	prior := extensionInstallPriorModel()
	prior.Disabled = types.BoolValue(true)
	plan := prior
	plan.Disabled = types.BoolValue(false)

	f.api.EXPECT().UpdateInstalledExtension(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args extensionmanagement.UpdateInstalledExtensionArgs) (*extensionmanagement.InstalledExtension, error) {
			assert.Equal(t, extensionmanagement.ExtensionStateFlagsValues.None, *args.Extension.InstallState.Flags)
			return nil, nil
		},
	)
	f.api.EXPECT().GetInstalledExtensionByName(gomock.Any(), gomock.Any()).
		Return(extensionInstallAPIExtension("1.0.0", extensionmanagement.ExtensionStateFlagsValues.None), nil)
	f.api.EXPECT().GetExtensionStates(gomock.Any(), gomock.Any()).Return(&[]extensionmanagement.ExtensionState{}, nil)

	resp := extensionInstallUpdate(t, f, plan, prior)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, extensionInstallDecode(t, resp.State).Disabled.ValueBool())
}

func TestExtensionInstallUpdate_ReasonOnlyChangeDoesNotPatch(t *testing.T) {
	f := newExtensionInstallFixture(t)
	prior := extensionInstallPriorModel()
	plan := prior
	plan.UninstallReason = types.StringValue("changed my mind")
	plan.Disabled = types.BoolUnknown()
	plan.Version = types.StringUnknown()

	// No UpdateInstalledExtension expectation: a call fails the test.
	f.api.EXPECT().GetInstalledExtensionByName(gomock.Any(), gomock.Any()).
		Return(extensionInstallAPIExtension("1.0.0", extensionmanagement.ExtensionStateFlagsValues.None), nil)
	f.api.EXPECT().GetExtensionStates(gomock.Any(), gomock.Any()).Return(&[]extensionmanagement.ExtensionState{}, nil)

	resp := extensionInstallUpdate(t, f, plan, prior)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "changed my mind", extensionInstallDecode(t, resp.State).UninstallReason.ValueString())
}

// ── delete ────────────────────────────────────────────────────────────────────

func extensionInstallDelete(t *testing.T, f extensionInstallFixture, prior extensionInstallModel) *resource.DeleteResponse {
	t.Helper()
	s := extensionInstallTestSchema(t).Schema
	st := tfsdk.State{Schema: s, Raw: extensionInstallRaw(t, prior)}
	resp := &resource.DeleteResponse{State: st}
	f.r.Delete(context.Background(), resource.DeleteRequest{State: st}, resp)
	return resp
}

func TestExtensionInstallDelete_SendsReasonAndReasonCode(t *testing.T) {
	f := newExtensionInstallFixture(t)
	prior := extensionInstallPriorModel()
	prior.UninstallReasonCode = types.StringValue("other")

	f.api.EXPECT().UninstallExtensionByName(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args extensionmanagement.UninstallExtensionByNameArgs) error {
			assert.Equal(t, extensionInstallTestPublisher, *args.PublisherName)
			assert.Equal(t, extensionInstallTestExtension, *args.ExtensionName)
			require.NotNil(t, args.Reason)
			assert.Equal(t, "no longer needed", *args.Reason)
			require.NotNil(t, args.ReasonCode)
			assert.Equal(t, "other", *args.ReasonCode)
			return nil
		},
	)

	resp := extensionInstallDelete(t, f, prior)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestExtensionInstallDelete_OmitsUnsetReason(t *testing.T) {
	f := newExtensionInstallFixture(t)
	prior := extensionInstallPriorModel()
	prior.UninstallReason = types.StringNull()

	f.api.EXPECT().UninstallExtensionByName(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args extensionmanagement.UninstallExtensionByNameArgs) error {
			assert.Nil(t, args.Reason)
			assert.Nil(t, args.ReasonCode)
			return nil
		},
	)

	resp := extensionInstallDelete(t, f, prior)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestExtensionInstallDelete_NotFoundIsSuccessOtherErrorIsReturned(t *testing.T) {
	f := newExtensionInstallFixture(t)
	f.api.EXPECT().UninstallExtensionByName(gomock.Any(), gomock.Any()).Return(extensionInstallNotFound())
	resp := extensionInstallDelete(t, f, extensionInstallPriorModel())
	assert.False(t, resp.Diagnostics.HasError(), "already uninstalled is the desired end state")

	f.api.EXPECT().UninstallExtensionByName(gomock.Any(), gomock.Any()).Return(errors.New("denied"))
	resp = extensionInstallDelete(t, f, extensionInstallPriorModel())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
}

// ── import ────────────────────────────────────────────────────────────────────

func TestExtensionInstallImportState(t *testing.T) {
	r := &ExtensionInstallResource{}
	s := extensionInstallTestSchema(t).Schema

	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: extensionInstallRaw(t, extensionInstallNullModel())}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "ms/vss-code-search"}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := extensionInstallDecode(t, resp.State)
	assert.Equal(t, "ms/vss-code-search", got.ID.ValueString())
	assert.Equal(t, "ms", got.PublisherID.ValueString())
	assert.Equal(t, "vss-code-search", got.ExtensionID.ValueString())

	for _, bad := range []string{"", "ms", "ms/", "/ext", "a/b/c"} {
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: extensionInstallRaw(t, extensionInstallNullModel())}}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, resp)
		assert.True(t, resp.Diagnostics.HasError(), "import id %q must be rejected", bad)
	}
}
