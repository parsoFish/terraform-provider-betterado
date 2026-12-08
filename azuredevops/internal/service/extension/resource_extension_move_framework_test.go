//go:build all || extension

package extension

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/testhelper"
	"github.com/stretchr/testify/require"
)

const (
	extensionMoveProvider = "registry.terraform.io/parsoFish/betterado"

	// extensionMoveState202 is betterado_extension_install as 2.0.2 wrote it: five attributes.
	extensionMoveState202 = `{
		"id": "fabrikam/contoso-search",
		"publisher_id": "fabrikam",
		"extension_id": "contoso-search",
		"version": "4.2.1",
		"disabled": true
	}`

	// extensionMoveStateBase is betterado_extension_install as the 3.0.0 development line wrote
	// it before the type was removed: the five attributes, the two uninstall arguments and every
	// computed value the service reports.
	extensionMoveStateBase = `{
		"id": "fabrikam/contoso-search",
		"publisher_id": "fabrikam",
		"extension_id": "contoso-search",
		"version": "4.2.1",
		"disabled": false,
		"uninstall_reason": "replaced by another extension",
		"uninstall_reason_code": "retired",
		"extension_name": "Contoso Search",
		"publisher_name": "Fabrikam",
		"scope": ["vso.code"],
		"base_uri": "https://fabrikam.gallerycdn.example/contoso-search",
		"fallback_base_uri": null,
		"marketplace_base_uri": "https://marketplace.example/contoso-search",
		"demands": ["api-version/3.0"],
		"event_callbacks": {"post_disable": null, "post_enable": null, "post_install": "https://fabrikam.example/installed", "post_uninstall": null, "post_update": null, "pre_install": null, "version_check": null},
		"files": [{"asset_type": "Microsoft.VisualStudio.Services.Icons.Default", "source": "https://fabrikam.example/icon.png"}],
		"flags": "trusted",
		"language": "en-US",
		"licensing": [{"id": "fabrikam.contoso-search.hub", "behavior": "alwaysInclude"}],
		"manifest_version": 1,
		"restricted_to": [],
		"service_instance_type": "00000000-0000-0000-0000-000000000000",
		"last_published": "2026-11-24T02:00:04Z",
		"registration_id": "11111111-1111-1111-1111-111111111111",
		"install_state_last_updated": "2026-11-24T02:00:04Z",
		"install_state_installation_issues": [],
		"install_state_flags": "none",
		"last_version_check": "2026-11-24T02:00:04Z"
	}`
)

func extensionMoveCall(sourceType, provider, state string) testhelper.MoveStateCall {
	return testhelper.MoveStateCall{
		TargetTypeName:        "betterado_extension",
		SourceTypeName:        sourceType,
		SourceProviderAddress: provider,
		SourceSchemaVersion:   0,
		SourceStateJSON:       state,
	}
}

func extensionMoveString(t *testing.T, target map[string]tftypes.Value, name string) *string {
	t.Helper()
	value, ok := target[name]
	require.True(t, ok, "target state has no attribute %q", name)
	if value.IsNull() {
		return nil
	}
	var s string
	require.NoError(t, value.As(&s))
	return &s
}

func extensionMoveBool(t *testing.T, target map[string]tftypes.Value, name string) *bool {
	t.Helper()
	value, ok := target[name]
	require.True(t, ok, "target state has no attribute %q", name)
	if value.IsNull() {
		return nil
	}
	var b bool
	require.NoError(t, value.As(&b))
	return &b
}

func requireExtensionMoveString(t *testing.T, target map[string]tftypes.Value, name, want string) {
	t.Helper()
	got := extensionMoveString(t, target, name)
	require.NotNil(t, got, "%s is null, want %q", name, want)
	require.Equal(t, want, *got, name)
}

// requireExtensionMoveComputedUnset holds that the values only the service can report are left
// null: the read that follows the move fills them.
func requireExtensionMoveComputedUnset(t *testing.T, target map[string]tftypes.Value) {
	t.Helper()
	for _, name := range []string{
		"extension_name", "publisher_name", "scope", "base_uri", "fallback_base_uri", "marketplace_base_uri",
		"demands", "event_callbacks", "files", "flags", "language", "licensing", "manifest_version", "restricted_to",
		"service_instance_type", "last_published", "registration_id", "install_state_last_updated",
		"install_state_installation_issues", "install_state_flags", "last_version_check",
	} {
		value, ok := target[name]
		require.True(t, ok, "target state has no attribute %q", name)
		require.True(t, value.IsNull(), "%s must be left for the read to fill, got %s", name, value)
	}
}

func TestExtensionMoveState_from202State(t *testing.T) {
	out := testhelper.RunMoveState(t, NewExtensionResource, extensionMoveCall("betterado_extension_install", extensionMoveProvider, extensionMoveState202))
	require.Empty(t, out.Diagnostics)
	require.NotNil(t, out.Target)

	requireExtensionMoveString(t, out.Target, "id", "fabrikam/contoso-search")
	requireExtensionMoveString(t, out.Target, "publisher_id", "fabrikam")
	requireExtensionMoveString(t, out.Target, "extension_id", "contoso-search")
	requireExtensionMoveString(t, out.Target, "version", "4.2.1")
	disabled := extensionMoveBool(t, out.Target, "disabled")
	require.NotNil(t, disabled)
	require.True(t, *disabled)
	require.Nil(t, extensionMoveString(t, out.Target, "uninstall_reason"))
	require.Nil(t, extensionMoveString(t, out.Target, "uninstall_reason_code"))
	requireExtensionMoveComputedUnset(t, out.Target)
}

func TestExtensionMoveState_fromBaseState(t *testing.T) {
	out := testhelper.RunMoveState(t, NewExtensionResource, extensionMoveCall("betterado_extension_install", extensionMoveProvider, extensionMoveStateBase))
	require.Empty(t, out.Diagnostics)
	require.NotNil(t, out.Target)

	requireExtensionMoveString(t, out.Target, "id", "fabrikam/contoso-search")
	requireExtensionMoveString(t, out.Target, "publisher_id", "fabrikam")
	requireExtensionMoveString(t, out.Target, "extension_id", "contoso-search")
	requireExtensionMoveString(t, out.Target, "version", "4.2.1")
	disabled := extensionMoveBool(t, out.Target, "disabled")
	require.NotNil(t, disabled)
	require.False(t, *disabled)
	requireExtensionMoveString(t, out.Target, "uninstall_reason", "replaced by another extension")
	requireExtensionMoveString(t, out.Target, "uninstall_reason_code", "retired")
	requireExtensionMoveComputedUnset(t, out.Target)
}

func TestExtensionMoveState_noVersionAndNoDisabledStayNull(t *testing.T) {
	state := `{"id": "fabrikam/contoso-search", "publisher_id": "fabrikam", "extension_id": "contoso-search", "version": null, "disabled": null}`
	out := testhelper.RunMoveState(t, NewExtensionResource, extensionMoveCall("betterado_extension_install", extensionMoveProvider, state))
	require.Empty(t, out.Diagnostics)
	require.NotNil(t, out.Target)
	require.Nil(t, extensionMoveString(t, out.Target, "version"))
	require.Nil(t, extensionMoveBool(t, out.Target, "disabled"))
}

// A request for another source type, or from another provider, is not this mover's: through the
// framework server it is answered as "no implementation", never with a state.
func TestExtensionMoveState_otherSourcesAreNotHandled(t *testing.T) {
	for name, call := range map[string]testhelper.MoveStateCall{
		"another type of this provider": extensionMoveCall("betterado_extension_data_document", extensionMoveProvider, extensionMoveState202),
		"the type of another provider":  extensionMoveCall("betterado_extension_install", "registry.terraform.io/hashicorp/random", extensionMoveState202),
		"another provider of the name":  extensionMoveCall("betterado_extension_install", "registry.terraform.io/microsoft/azuredevops", extensionMoveState202),
		"the target type itself":        extensionMoveCall("betterado_extension", extensionMoveProvider, extensionMoveState202),
	} {
		t.Run(name, func(t *testing.T) {
			out := testhelper.RunMoveState(t, NewExtensionResource, call)
			require.Nil(t, out.Target, "no state may be written")
			require.True(t, out.HasError(), "the framework reports that no implementation matched")
		})
	}
}

// The mover itself returns without setting a state and without a diagnostic when the request is
// not for it, which is what lets the framework try the next implementation.
func TestExtensionMoveState_moverSkipsOtherSources(t *testing.T) {
	movers := NewExtensionResource().(resource.ResourceWithMoveState).MoveState(context.Background())
	require.Len(t, movers, 1)

	for name, req := range map[string]resource.MoveStateRequest{
		"another type": {
			SourceTypeName: "betterado_project", SourceProviderAddress: extensionMoveProvider,
			SourceRawState: &tfprotov6.RawState{JSON: []byte(extensionMoveState202)},
		},
		"another provider": {
			SourceTypeName: "betterado_extension_install", SourceProviderAddress: "registry.terraform.io/hashicorp/random",
			SourceRawState: &tfprotov6.RawState{JSON: []byte(extensionMoveState202)},
		},
	} {
		t.Run(name, func(t *testing.T) {
			resp := resource.MoveStateResponse{TargetState: tfsdk.State{Raw: tftypes.NewValue(tftypes.Object{}, nil)}}
			movers[0].StateMover(context.Background(), req, &resp)
			require.Empty(t, resp.Diagnostics)
			require.True(t, resp.TargetState.Raw.IsNull(), "the state must stay unset")
		})
	}
}

func TestExtensionMoveState_malformedStateIsADiagnostic(t *testing.T) {
	for name, state := range map[string]string{
		"not JSON":                    `{"id": `,
		"an empty document":           ``,
		"JSON that is not an object":  `["fabrikam", "contoso-search"]`,
		"a null state":                `null`,
		"a string as disabled":        `{"id": "x/y", "publisher_id": "x", "extension_id": "y", "disabled": "yes"}`,
		"no publisher":                `{"id": "x/y", "extension_id": "y"}`,
		"a blank extension":           `{"id": "x/y", "publisher_id": "x", "extension_id": "  "}`,
		"a null publisher":            `{"id": "x/y", "publisher_id": null, "extension_id": "y"}`,
		"an object without anything":  `{}`,
		"a string as the whole state": `"fabrikam/contoso-search"`,
	} {
		t.Run(name, func(t *testing.T) {
			out := testhelper.RunMoveState(t, NewExtensionResource, extensionMoveCall("betterado_extension_install", extensionMoveProvider, state))
			require.True(t, out.HasError(), "a state that cannot be moved must be reported")
			require.Nil(t, out.Target, "no state may be written")
			require.NotEmpty(t, out.Diagnostics[0].Summary)
		})
	}
}

// A source schema version the removed type never had cannot be read with the shape this mover knows.
func TestExtensionMoveState_unknownSchemaVersionIsADiagnostic(t *testing.T) {
	call := extensionMoveCall("betterado_extension_install", extensionMoveProvider, extensionMoveState202)
	call.SourceSchemaVersion = 7
	out := testhelper.RunMoveState(t, NewExtensionResource, call)
	require.True(t, out.HasError())
	require.Nil(t, out.Target)
}
