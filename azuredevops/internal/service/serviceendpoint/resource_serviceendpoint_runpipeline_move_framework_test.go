//go:build all || serviceendpoint

package serviceendpoint

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/testhelper"
	"github.com/stretchr/testify/require"
)

const (
	runPipelineMoveProvider = "registry.terraform.io/parsoFish/betterado"
	runPipelineMoveToken    = "fixture-token-do-not-leak-0123456789"

	// runPipelineMoveState202 is a betterado_serviceendpoint_azuredevops state as 2.0.2 wrote it:
	// the token is kept in state, the authorization map holds the scheme.
	runPipelineMoveState202 = `{
		"id": "7d6e5c10-2a4b-4c73-8e55-0b0a8c9d1e22",
		"project_id": "5f2c3a46-3b2b-4a39-9bf4-9d1d3cbbd5a1",
		"service_endpoint_name": "Fabrikam run pipeline",
		"description": "Managed by Terraform",
		"org_url": "https://dev.azure.com/fabrikam",
		"release_api_url": "https://vsrm.dev.azure.com/fabrikam",
		"personal_access_token": "` + runPipelineMoveToken + `",
		"authorization": {"scheme": "Token"}
	}`
)

// runPipelineMoveTarget is the resource as the provider serves it: wrapped by the service endpoint
// envelope, which forwards the mover and adds its own attributes to the state it writes.
func runPipelineMoveTarget() resource.Resource {
	return newEnvelopeResource(NewServiceEndpointRunPipelineResource(), false)
}

func runPipelineMoveCall(sourceType, provider, state string) testhelper.MoveStateCall {
	return testhelper.MoveStateCall{
		TargetTypeName:        "betterado_serviceendpoint_runpipeline",
		SourceTypeName:        sourceType,
		SourceProviderAddress: provider,
		SourceSchemaVersion:   0,
		SourceStateJSON:       state,
	}
}

func runPipelineMoveString(t *testing.T, target map[string]tftypes.Value, name string) *string {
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

func requireRunPipelineMoveString(t *testing.T, target map[string]tftypes.Value, name, want string) {
	t.Helper()
	got := runPipelineMoveString(t, target, name)
	require.NotNil(t, got, "%s is null, want %q", name, want)
	require.Equal(t, want, *got, name)
}

// runPipelineMoveTokens returns the personal access tokens of the auth_personal blocks.
func runPipelineMoveTokens(t *testing.T, target map[string]tftypes.Value) []string {
	t.Helper()
	block, ok := target["auth_personal"]
	require.True(t, ok)
	require.False(t, block.IsNull(), "auth_personal must be a set, not null")
	var elements []tftypes.Value
	require.NoError(t, block.As(&elements))
	tokens := make([]string, 0, len(elements))
	for _, element := range elements {
		var attributes map[string]tftypes.Value
		require.NoError(t, element.As(&attributes))
		var token string
		require.NoError(t, attributes["personal_access_token"].As(&token))
		tokens = append(tokens, token)
	}
	return tokens
}

func TestServiceEndpointRunPipelineMoveState_from202State(t *testing.T) {
	out := testhelper.RunMoveState(t, runPipelineMoveTarget,
		runPipelineMoveCall("betterado_serviceendpoint_azuredevops", runPipelineMoveProvider, runPipelineMoveState202))
	require.Empty(t, out.Diagnostics)
	require.NotNil(t, out.Target)

	requireRunPipelineMoveString(t, out.Target, "id", "7d6e5c10-2a4b-4c73-8e55-0b0a8c9d1e22")
	requireRunPipelineMoveString(t, out.Target, "project_id", "5f2c3a46-3b2b-4a39-9bf4-9d1d3cbbd5a1")
	requireRunPipelineMoveString(t, out.Target, "service_endpoint_name", "Fabrikam run pipeline")
	requireRunPipelineMoveString(t, out.Target, "description", "Managed by Terraform")
	requireRunPipelineMoveString(t, out.Target, "organization_name", "fabrikam")
	require.Equal(t, []string{runPipelineMoveToken}, runPipelineMoveTokens(t, out.Target), "the token moves to auth_personal")

	var authorization map[string]tftypes.Value
	require.NoError(t, out.Target["authorization"].As(&authorization))
	require.Len(t, authorization, 1)
	var scheme string
	require.NoError(t, authorization["scheme"].As(&scheme))
	require.Equal(t, "Token", scheme)

	// The envelope attributes are left for the read that follows the move.
	for _, name := range []string{envAttrIsReady, envAttrOwner, envAttrCreatedBy, envAttrData, envAttrProjectReferences} {
		require.Contains(t, out.Target, name)
		require.True(t, out.Target[name].IsNull(), "%s is filled by the read, got %s", name, out.Target[name])
	}

	// The old attributes the new type derives from organization_name are not attributes of it.
	require.NotContains(t, out.Target, "org_url")
	require.NotContains(t, out.Target, "release_api_url")
	require.NotContains(t, out.Target, "personal_access_token")
}

// The token stays sensitive: the new type marks it so, in the block it lands in.
func TestServiceEndpointRunPipelineMoveState_tokenStaysSensitive(t *testing.T) {
	var resp resource.SchemaResponse
	NewServiceEndpointRunPipelineResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	block, ok := resp.Schema.Blocks["auth_personal"]
	require.True(t, ok)
	nested, ok := block.GetNestedObject().GetAttributes()["personal_access_token"]
	require.True(t, ok)
	require.True(t, nested.IsSensitive(), "the token must be a sensitive attribute of auth_personal")
}

func TestServiceEndpointRunPipelineMoveState_organizationFromTrailingSlashURL(t *testing.T) {
	state := strings.Replace(runPipelineMoveState202, `"https://dev.azure.com/fabrikam"`, `"https://dev.azure.com/fabrikam/"`, 1)
	out := testhelper.RunMoveState(t, runPipelineMoveTarget,
		runPipelineMoveCall("betterado_serviceendpoint_azuredevops", runPipelineMoveProvider, state))
	require.Empty(t, out.Diagnostics)
	requireRunPipelineMoveString(t, out.Target, "organization_name", "fabrikam")
}

// A release URL the new type would not send is carried as a warning: the next update of the
// endpoint rewrites it from organization_name.
func TestServiceEndpointRunPipelineMoveState_releaseURLThatDiffersIsAWarning(t *testing.T) {
	state := strings.Replace(runPipelineMoveState202, `"https://vsrm.dev.azure.com/fabrikam"`, `"https://vsrm.dev.azure.com/contoso"`, 1)
	out := testhelper.RunMoveState(t, runPipelineMoveTarget,
		runPipelineMoveCall("betterado_serviceendpoint_azuredevops", runPipelineMoveProvider, state))
	require.False(t, out.HasError())
	require.NotNil(t, out.Target, "the state is still moved")
	require.Len(t, out.Diagnostics, 1)
	require.Equal(t, tfprotov6.DiagnosticSeverityWarning, out.Diagnostics[0].Severity)
	require.NotContains(t, out.Diagnostics[0].Detail, runPipelineMoveToken)
	require.NotContains(t, out.Diagnostics[0].Detail, "contoso", "the old value is not printed")
}

func TestServiceEndpointRunPipelineMoveState_releaseURLThatMatchesHasNoWarning(t *testing.T) {
	state := strings.Replace(runPipelineMoveState202, `"https://vsrm.dev.azure.com/fabrikam"`, `"https://VSRM.dev.azure.com/fabrikam/"`, 1)
	out := testhelper.RunMoveState(t, runPipelineMoveTarget,
		runPipelineMoveCall("betterado_serviceendpoint_azuredevops", runPipelineMoveProvider, state))
	require.Empty(t, out.Diagnostics)
}

func TestServiceEndpointRunPipelineMoveState_otherSourcesAreNotHandled(t *testing.T) {
	for name, call := range map[string]testhelper.MoveStateCall{
		"another type of this provider": runPipelineMoveCall("betterado_serviceendpoint_github", runPipelineMoveProvider, runPipelineMoveState202),
		"the type of another provider":  runPipelineMoveCall("betterado_serviceendpoint_azuredevops", "registry.terraform.io/hashicorp/random", runPipelineMoveState202),
		"another provider of the name":  runPipelineMoveCall("betterado_serviceendpoint_azuredevops", "registry.terraform.io/microsoft/azuredevops", runPipelineMoveState202),
	} {
		t.Run(name, func(t *testing.T) {
			out := testhelper.RunMoveState(t, runPipelineMoveTarget, call)
			require.Nil(t, out.Target, "no state may be written")
			require.True(t, out.HasError(), "the framework reports that no implementation matched")
		})
	}
}

func TestServiceEndpointRunPipelineMoveState_moverSkipsOtherSources(t *testing.T) {
	movers := NewServiceEndpointRunPipelineResource().(resource.ResourceWithMoveState).MoveState(context.Background())
	require.Len(t, movers, 1)

	state := []byte(runPipelineMoveState202)
	for name, req := range map[string]resource.MoveStateRequest{
		"another type":     {SourceTypeName: "betterado_team", SourceProviderAddress: runPipelineMoveProvider, SourceRawState: &tfprotov6.RawState{JSON: state}},
		"another provider": {SourceTypeName: "betterado_serviceendpoint_azuredevops", SourceProviderAddress: "registry.terraform.io/hashicorp/random", SourceRawState: &tfprotov6.RawState{JSON: state}},
	} {
		t.Run(name, func(t *testing.T) {
			resp := resource.MoveStateResponse{TargetState: tfsdk.State{Raw: tftypes.NewValue(tftypes.Object{}, nil)}}
			movers[0].StateMover(context.Background(), req, &resp)
			require.Empty(t, resp.Diagnostics)
			require.True(t, resp.TargetState.Raw.IsNull(), "the state must stay unset")
		})
	}
}

func TestServiceEndpointRunPipelineMoveState_malformedStateIsADiagnostic(t *testing.T) {
	withOrg := func(orgURL string) string {
		return strings.Replace(runPipelineMoveState202, `"https://dev.azure.com/fabrikam"`, orgURL, 1)
	}
	for name, state := range map[string]string{
		"not JSON":                        `{"id": `,
		"an empty document":               ``,
		"JSON that is not an object":      `["a"]`,
		"a null state":                    `null`,
		"an object without anything":      `{}`,
		"no id":                           strings.Replace(runPipelineMoveState202, `"id": "7d6e5c10-2a4b-4c73-8e55-0b0a8c9d1e22",`, ``, 1),
		"an id that is not a UUID":        strings.Replace(runPipelineMoveState202, `7d6e5c10-2a4b-4c73-8e55-0b0a8c9d1e22`, `not-a-uuid`, 1),
		"no project":                      strings.Replace(runPipelineMoveState202, `"project_id": "5f2c3a46-3b2b-4a39-9bf4-9d1d3cbbd5a1",`, ``, 1),
		"no name":                         strings.Replace(runPipelineMoveState202, `"service_endpoint_name": "Fabrikam run pipeline",`, ``, 1),
		"no organization url":             strings.Replace(runPipelineMoveState202, `"org_url": "https://dev.azure.com/fabrikam",`, ``, 1),
		"an organization url with no org": withOrg(`"https://dev.azure.com"`),
		"an organization url with a path": withOrg(`"https://dev.azure.com/fabrikam/extra"`),
		"an unparsable organization url":  withOrg(`"https://dev.azure.com/%zz"`),
		"an object as description":        strings.Replace(runPipelineMoveState202, `"description": "Managed by Terraform"`, `"description": {"a": 1}`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			out := testhelper.RunMoveState(t, runPipelineMoveTarget,
				runPipelineMoveCall("betterado_serviceendpoint_azuredevops", runPipelineMoveProvider, state))
			require.True(t, out.HasError(), "a state that cannot be moved must be reported")
			require.Nil(t, out.Target, "no state may be written")
			require.NotEmpty(t, out.Diagnostics[0].Summary)
			for _, d := range out.Diagnostics {
				require.NotContains(t, d.Summary+d.Detail, runPipelineMoveToken, "a diagnostic must not carry the token")
			}
		})
	}
}

// A state without the token is moved with an empty auth_personal: the configuration's block
// then shows as one update that sends the token.
func TestServiceEndpointRunPipelineMoveState_noTokenLeavesTheBlockEmpty(t *testing.T) {
	state := strings.Replace(runPipelineMoveState202, `"personal_access_token": "`+runPipelineMoveToken+`",`, `"personal_access_token": null,`, 1)
	out := testhelper.RunMoveState(t, runPipelineMoveTarget,
		runPipelineMoveCall("betterado_serviceendpoint_azuredevops", runPipelineMoveProvider, state))
	require.Empty(t, out.Diagnostics)
	require.Empty(t, runPipelineMoveTokens(t, out.Target))
}

func TestServiceEndpointRunPipelineMoveState_unknownSchemaVersionIsADiagnostic(t *testing.T) {
	call := runPipelineMoveCall("betterado_serviceendpoint_azuredevops", runPipelineMoveProvider, runPipelineMoveState202)
	call.SourceSchemaVersion = 2
	out := testhelper.RunMoveState(t, runPipelineMoveTarget, call)
	require.True(t, out.HasError())
	require.Nil(t, out.Target)
}

// The envelope hands on the movers of a typed resource that has them, and has none for one that has not.
func TestServiceEndpointEnvelope_forwardsMoveState(t *testing.T) {
	ctx := context.Background()
	require.Len(t, runPipelineMoveTarget().(resource.ResourceWithMoveState).MoveState(ctx), 1)

	plain := newEnvelopeResource(NewServiceEndpointArgoCDResource(), false)
	require.Empty(t, plain.MoveState(ctx), "a typed resource without a mover has none to forward")
}

// The legacy organization address is an organization address: the move derives the organization
// from its host and warns that the next write sends the dev.azure.com form.
func TestServiceEndpointRunPipelineMoveState_legacyOrganizationURL(t *testing.T) {
	state := strings.Replace(runPipelineMoveState202, `"https://dev.azure.com/fabrikam"`, `"https://fabrikam.visualstudio.com/"`, 1)
	out := testhelper.RunMoveState(t, runPipelineMoveTarget,
		runPipelineMoveCall("betterado_serviceendpoint_azuredevops", runPipelineMoveProvider, state))
	require.False(t, out.HasError())
	require.NotNil(t, out.Target)
	requireRunPipelineMoveString(t, out.Target, "organization_name", "fabrikam")
	require.Len(t, out.Diagnostics, 1)
	require.Equal(t, tfprotov6.DiagnosticSeverityWarning, out.Diagnostics[0].Severity)
	require.Contains(t, out.Diagnostics[0].Detail, "https://dev.azure.com/fabrikam")
	require.NotContains(t, out.Diagnostics[0].Summary+out.Diagnostics[0].Detail, "visualstudio.com", "the old value is not printed")
}

// org_url and release_api_url are free text: a person may have put credentials in them. No
// diagnostic, error or warning, repeats either value.
func TestServiceEndpointRunPipelineMoveState_diagnosticsNeverCarryURLs(t *testing.T) {
	const user, password = "fixture-user-name", "fixture-password-value"
	userinfo := `https://` + user + `:` + password + `@`
	for name, state := range map[string]string{
		"a foreign host with credentials":        strings.Replace(runPipelineMoveState202, `"https://dev.azure.com/fabrikam"`, `"`+userinfo+`example.com/fabrikam"`, 1),
		"a path with credentials":                strings.Replace(runPipelineMoveState202, `"https://dev.azure.com/fabrikam"`, `"`+userinfo+`dev.azure.com/fabrikam/extra"`, 1),
		"credentials on the legacy host path":    strings.Replace(runPipelineMoveState202, `"https://dev.azure.com/fabrikam"`, `"`+userinfo+`fabrikam.visualstudio.com/extra"`, 1),
		"credentials in a release url":           strings.Replace(runPipelineMoveState202, `"https://vsrm.dev.azure.com/fabrikam"`, `"`+userinfo+`vsrm.dev.azure.com/other"`, 1),
		"credentials in an organization url too": strings.Replace(runPipelineMoveState202, `"https://dev.azure.com/fabrikam"`, `"`+userinfo+`dev.azure.com/fabrikam"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			out := testhelper.RunMoveState(t, runPipelineMoveTarget,
				runPipelineMoveCall("betterado_serviceendpoint_azuredevops", runPipelineMoveProvider, state))
			require.NotEmpty(t, out.Diagnostics, "the case must produce a diagnostic")
			for _, d := range out.Diagnostics {
				text := d.Summary + d.Detail
				for _, secret := range []string{user, password, "example.com"} {
					require.NotContains(t, text, secret)
				}
			}
		})
	}
}

// The moved id is the canonical lower-case UUID, as the resource's own paths write it.
func TestServiceEndpointRunPipelineMoveState_idIsCanonical(t *testing.T) {
	state := strings.Replace(runPipelineMoveState202, `7d6e5c10-2a4b-4c73-8e55-0b0a8c9d1e22`, `7D6E5C10-2A4B-4C73-8E55-0B0A8C9D1E22`, 1)
	out := testhelper.RunMoveState(t, runPipelineMoveTarget,
		runPipelineMoveCall("betterado_serviceendpoint_azuredevops", runPipelineMoveProvider, state))
	require.Empty(t, out.Diagnostics)
	requireRunPipelineMoveString(t, out.Target, "id", "7d6e5c10-2a4b-4c73-8e55-0b0a8c9d1e22")
}

func TestServiceEndpointRunPipelineOrganizationFromURL(t *testing.T) {
	for name, tc := range map[string]struct{ raw, want string }{
		"dev.azure.com":                {"https://dev.azure.com/fabrikam", "fabrikam"},
		"trailing slash":               {"https://dev.azure.com/fabrikam/", "fabrikam"},
		"host in capitals":             {"https://DEV.AZURE.COM/Fabrikam", "Fabrikam"},
		"legacy":                       {"https://fabrikam.visualstudio.com", "fabrikam"},
		"legacy with a trailing slash": {"https://fabrikam.visualstudio.com/", "fabrikam"},
		"legacy in capitals":           {"https://Fabrikam.VisualStudio.com", "fabrikam"},
		"no organization":              {"https://dev.azure.com", ""},
		"a path on dev.azure.com":      {"https://dev.azure.com/fabrikam/project", ""},
		"a path on the legacy host":    {"https://fabrikam.visualstudio.com/project", ""},
		"the legacy domain itself":     {"https://visualstudio.com", ""},
		"a subdomain of a legacy host": {"https://a.b.visualstudio.com", ""},
		"a foreign host":               {"https://example.com/fabrikam", ""},
		"a host that only ends alike":  {"https://notdev.azure.com/fabrikam", ""},
		"the release host":             {"https://vsrm.dev.azure.com/fabrikam", ""},
		"not a URL":                    {"https://dev.azure.com/%zz", ""},
		"empty":                        {"", ""},
	} {
		t.Run(name, func(t *testing.T) {
			raw := tc.raw
			require.Equal(t, tc.want, seRunPipelineOrganizationFromURL(&raw))
		})
	}
	require.Empty(t, seRunPipelineOrganizationFromURL(nil))
}

// One source of the URLs the resource writes.
func TestServiceEndpointRunPipelineURLs(t *testing.T) {
	require.Equal(t, "https://dev.azure.com/fabrikam", seRunPipelineServiceURL("fabrikam"))
	require.Equal(t, "https://vsrm.dev.azure.com/fabrikam", seRunPipelineReleaseURL("fabrikam"))
}
