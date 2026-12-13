//go:build all || resource_pipeline_authorization_framework

package build

import (
	"context"
	"math/big"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/testhelper"
	"github.com/stretchr/testify/require"
)

const (
	pipelineAuthorizationMoveProvider = "registry.terraform.io/parsoFish/betterado"
	pipelineAuthorizationMoveProject  = "5f2c3a46-3b2b-4a39-9bf4-9d1d3cbbd5a1"
	pipelineAuthorizationMoveEndpoint = "0b1c9d14-7f8f-4d2c-8d46-6b9a3c1f4e27"
)

// pipelineAuthorizationMoveSourceState is a betterado_resource_authorization state as 2.0.2
// wrote it: six attributes, the id being the resource id and definition_id absent for an
// authorization of every pipeline of the project.
func pipelineAuthorizationMoveSourceState(resourceType, definitionID, authorized string) string {
	return `{
		"id": "` + pipelineAuthorizationMoveEndpoint + `",
		"project_id": "` + pipelineAuthorizationMoveProject + `",
		"resource_id": "` + pipelineAuthorizationMoveEndpoint + `",
		"definition_id": ` + definitionID + `,
		"type": "` + resourceType + `",
		"authorized": ` + authorized + `
	}`
}

func pipelineAuthorizationMoveCall(sourceType, provider, state string) testhelper.MoveStateCall {
	return testhelper.MoveStateCall{
		TargetTypeName:        "betterado_pipeline_authorization",
		SourceTypeName:        sourceType,
		SourceProviderAddress: provider,
		SourceSchemaVersion:   0,
		SourceStateJSON:       state,
	}
}

func pipelineAuthorizationMoveString(t *testing.T, target map[string]tftypes.Value, name string) *string {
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

func requirePipelineAuthorizationMoveString(t *testing.T, target map[string]tftypes.Value, name, want string) {
	t.Helper()
	got := pipelineAuthorizationMoveString(t, target, name)
	require.NotNil(t, got, "%s is null, want %q", name, want)
	require.Equal(t, want, *got, name)
}

func pipelineAuthorizationMovePipelineID(t *testing.T, target map[string]tftypes.Value) *int64 {
	t.Helper()
	value, ok := target["pipeline_id"]
	require.True(t, ok)
	if value.IsNull() {
		return nil
	}
	number := new(big.Float)
	require.NoError(t, value.As(&number))
	n, _ := number.Int64()
	return &n
}

func TestPipelineAuthorizationMoveState_allPipelines(t *testing.T) {
	out := testhelper.RunMoveState(t, NewPipelineAuthorizationResource,
		pipelineAuthorizationMoveCall("betterado_resource_authorization", pipelineAuthorizationMoveProvider,
			pipelineAuthorizationMoveSourceState("endpoint", "null", "true")))
	require.Empty(t, out.Diagnostics)
	require.NotNil(t, out.Target)

	requirePipelineAuthorizationMoveString(t, out.Target, "id", pipelineAuthorizationMoveProject+"/endpoint/"+pipelineAuthorizationMoveEndpoint)
	requirePipelineAuthorizationMoveString(t, out.Target, "project_id", pipelineAuthorizationMoveProject)
	requirePipelineAuthorizationMoveString(t, out.Target, "resource_id", pipelineAuthorizationMoveEndpoint)
	requirePipelineAuthorizationMoveString(t, out.Target, "type", "endpoint")
	require.Nil(t, pipelineAuthorizationMovePipelineID(t, out.Target), "no definition_id means every pipeline")
	require.Nil(t, pipelineAuthorizationMoveString(t, out.Target, "pipeline_project_id"))
	// The service reports who authorized and when: the read that follows the move fills them.
	require.Nil(t, pipelineAuthorizationMoveString(t, out.Target, "authorized_by"))
	require.Nil(t, pipelineAuthorizationMoveString(t, out.Target, "authorized_on"))
}

func TestPipelineAuthorizationMoveState_onePipeline(t *testing.T) {
	out := testhelper.RunMoveState(t, NewPipelineAuthorizationResource,
		pipelineAuthorizationMoveCall("betterado_resource_authorization", pipelineAuthorizationMoveProvider,
			pipelineAuthorizationMoveSourceState("queue", "17", "true")))
	require.Empty(t, out.Diagnostics)
	require.NotNil(t, out.Target)

	requirePipelineAuthorizationMoveString(t, out.Target, "id", pipelineAuthorizationMoveProject+"/queue/"+pipelineAuthorizationMoveEndpoint+";pipeline_id=17")
	requirePipelineAuthorizationMoveString(t, out.Target, "type", "queue")
	pipelineID := pipelineAuthorizationMovePipelineID(t, out.Target)
	require.NotNil(t, pipelineID)
	require.EqualValues(t, 17, *pipelineID)
}

// The old type accepted any case for its type; the new one is exact.
func TestPipelineAuthorizationMoveState_typeIsLowerCased(t *testing.T) {
	out := testhelper.RunMoveState(t, NewPipelineAuthorizationResource,
		pipelineAuthorizationMoveCall("betterado_resource_authorization", pipelineAuthorizationMoveProvider,
			pipelineAuthorizationMoveSourceState("VariableGroup", "null", "true")))
	require.Empty(t, out.Diagnostics)
	requirePipelineAuthorizationMoveString(t, out.Target, "type", "variablegroup")
	requirePipelineAuthorizationMoveString(t, out.Target, "id", pipelineAuthorizationMoveProject+"/variablegroup/"+pipelineAuthorizationMoveEndpoint)
}

func TestPipelineAuthorizationMoveState_zeroDefinitionIsAllPipelines(t *testing.T) {
	out := testhelper.RunMoveState(t, NewPipelineAuthorizationResource,
		pipelineAuthorizationMoveCall("betterado_resource_authorization", pipelineAuthorizationMoveProvider,
			pipelineAuthorizationMoveSourceState("endpoint", "0", "true")))
	require.Empty(t, out.Diagnostics)
	require.Nil(t, pipelineAuthorizationMovePipelineID(t, out.Target))
}

func TestPipelineAuthorizationMoveState_otherSourcesAreNotHandled(t *testing.T) {
	state := pipelineAuthorizationMoveSourceState("endpoint", "null", "true")
	for name, call := range map[string]testhelper.MoveStateCall{
		"another type of this provider": pipelineAuthorizationMoveCall("betterado_build_folder", pipelineAuthorizationMoveProvider, state),
		"the type of another provider":  pipelineAuthorizationMoveCall("betterado_resource_authorization", "registry.terraform.io/hashicorp/random", state),
		"another provider of the name":  pipelineAuthorizationMoveCall("betterado_resource_authorization", "registry.terraform.io/microsoft/azuredevops", state),
	} {
		t.Run(name, func(t *testing.T) {
			out := testhelper.RunMoveState(t, NewPipelineAuthorizationResource, call)
			require.Nil(t, out.Target, "no state may be written")
			require.True(t, out.HasError(), "the framework reports that no implementation matched")
		})
	}
}

func TestPipelineAuthorizationMoveState_moverSkipsOtherSources(t *testing.T) {
	movers := NewPipelineAuthorizationResource().(resource.ResourceWithMoveState).MoveState(context.Background())
	require.Len(t, movers, 1)

	state := []byte(pipelineAuthorizationMoveSourceState("endpoint", "null", "true"))
	for name, req := range map[string]resource.MoveStateRequest{
		"another type":     {SourceTypeName: "betterado_team", SourceProviderAddress: pipelineAuthorizationMoveProvider, SourceRawState: &tfprotov6.RawState{JSON: state}},
		"another provider": {SourceTypeName: "betterado_resource_authorization", SourceProviderAddress: "registry.terraform.io/hashicorp/random", SourceRawState: &tfprotov6.RawState{JSON: state}},
	} {
		t.Run(name, func(t *testing.T) {
			resp := resource.MoveStateResponse{TargetState: tfsdk.State{Raw: tftypes.NewValue(tftypes.Object{}, nil)}}
			movers[0].StateMover(context.Background(), req, &resp)
			require.Empty(t, resp.Diagnostics)
			require.True(t, resp.TargetState.Raw.IsNull(), "the state must stay unset")
		})
	}
}

// authorized = false is a resource that holds no authorization: pipeline_authorization has no
// such state, so the move refuses it rather than create an authorization the person revoked.
func TestPipelineAuthorizationMoveState_unauthorizedIsADiagnostic(t *testing.T) {
	out := testhelper.RunMoveState(t, NewPipelineAuthorizationResource,
		pipelineAuthorizationMoveCall("betterado_resource_authorization", pipelineAuthorizationMoveProvider,
			pipelineAuthorizationMoveSourceState("endpoint", "null", "false")))
	require.True(t, out.HasError())
	require.Nil(t, out.Target)
	require.Contains(t, out.Diagnostics[0].Detail, "authorized")
}

func TestPipelineAuthorizationMoveState_malformedStateIsADiagnostic(t *testing.T) {
	for name, state := range map[string]string{
		"not JSON":                   `{"id": `,
		"an empty document":          ``,
		"JSON that is not an object": `["a"]`,
		"a null state":               `null`,
		"an object without anything": `{}`,
		"no project":                 `{"resource_id": "r", "type": "endpoint", "authorized": true}`,
		"a blank resource":           `{"project_id": "p", "resource_id": " ", "type": "endpoint", "authorized": true}`,
		"no type":                    `{"project_id": "p", "resource_id": "r", "authorized": true}`,
		"an empty type":              `{"project_id": "p", "resource_id": "r", "type": "", "authorized": true}`,
		"a type the service rejects": `{"project_id": "p", "resource_id": "r", "type": "pool", "authorized": true}`,
		"no authorized flag":         `{"project_id": "p", "resource_id": "r", "type": "endpoint"}`,
		"a negative definition":      `{"project_id": "p", "resource_id": "r", "type": "endpoint", "definition_id": -3, "authorized": true}`,
		"a string as definition":     `{"project_id": "p", "resource_id": "r", "type": "endpoint", "definition_id": "x", "authorized": true}`,
	} {
		t.Run(name, func(t *testing.T) {
			out := testhelper.RunMoveState(t, NewPipelineAuthorizationResource,
				pipelineAuthorizationMoveCall("betterado_resource_authorization", pipelineAuthorizationMoveProvider, state))
			require.True(t, out.HasError(), "a state that cannot be moved must be reported")
			require.Nil(t, out.Target, "no state may be written")
			require.NotEmpty(t, out.Diagnostics[0].Summary)
		})
	}
}

func TestPipelineAuthorizationMoveState_unknownSchemaVersionIsADiagnostic(t *testing.T) {
	call := pipelineAuthorizationMoveCall("betterado_resource_authorization", pipelineAuthorizationMoveProvider,
		pipelineAuthorizationMoveSourceState("endpoint", "null", "true"))
	call.SourceSchemaVersion = 3
	out := testhelper.RunMoveState(t, NewPipelineAuthorizationResource, call)
	require.True(t, out.HasError())
	require.Nil(t, out.Target)
}

// 2.0.2 wrote the default type, endpoint, when the configuration set none; a state with an empty
// type is refused with the steps to take instead.
func TestPipelineAuthorizationMoveState_emptyTypeSaysWhatToDo(t *testing.T) {
	out := testhelper.RunMoveState(t, NewPipelineAuthorizationResource,
		pipelineAuthorizationMoveCall("betterado_resource_authorization", pipelineAuthorizationMoveProvider,
			pipelineAuthorizationMoveSourceState("", "null", "true")))
	require.True(t, out.HasError())
	require.Nil(t, out.Target)
	require.Contains(t, out.Diagnostics[0].Detail, "terraform state rm")
	require.Contains(t, out.Diagnostics[0].Detail, "terraform import betterado_pipeline_authorization")

	defaulted := testhelper.RunMoveState(t, NewPipelineAuthorizationResource,
		pipelineAuthorizationMoveCall("betterado_resource_authorization", pipelineAuthorizationMoveProvider,
			pipelineAuthorizationMoveSourceState("endpoint", "null", "true")))
	require.Empty(t, defaulted.Diagnostics, "the default 2.0.2 wrote moves")
}
