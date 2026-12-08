package testhelper

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

// MoveStateCall is one MoveResourceState request as Terraform sends it for a `moved` block whose
// `from` is a different resource type: the source type, the provider it belonged to, its schema
// version and its state as the JSON Terraform holds.
type MoveStateCall struct {
	TargetTypeName        string
	SourceTypeName        string
	SourceProviderAddress string
	SourceSchemaVersion   int64
	SourceStateJSON       string
}

// MoveStateOutcome is what the framework server answers: the diagnostics and, when a mover wrote
// one, the target state decoded into its attributes.
type MoveStateOutcome struct {
	Diagnostics []*tfprotov6.Diagnostic
	// Target holds the attributes of the target state, nil when the response carries no state.
	Target map[string]tftypes.Value
}

// HasError reports whether any diagnostic of the outcome is an error.
func (o MoveStateOutcome) HasError() bool {
	for _, d := range o.Diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			return true
		}
	}
	return false
}

// moveStateTestProvider serves exactly one resource, so that the framework server can route a
// MoveResourceState request to it.
type moveStateTestProvider struct {
	factory func() resource.Resource
}

func (p moveStateTestProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "betterado"
}

func (p moveStateTestProvider) Schema(context.Context, provider.SchemaRequest, *provider.SchemaResponse) {
}

func (p moveStateTestProvider) Configure(context.Context, provider.ConfigureRequest, *provider.ConfigureResponse) {
}

func (p moveStateTestProvider) DataSources(context.Context) []func() datasource.DataSource {
	return nil
}

func (p moveStateTestProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{p.factory}
}

// RunMoveState sends one MoveResourceState request through the real framework server (the same
// code path Terraform's `moved` block takes) to the resource the factory builds, and returns what
// the server answered.
func RunMoveState(t *testing.T, factory func() resource.Resource, call MoveStateCall) MoveStateOutcome {
	t.Helper()
	return RunMoveStateOnProvider(t, moveStateTestProvider{factory: factory}, call)
}

// RunMoveStateOnProvider is RunMoveState against a whole provider, as the provider serves its
// resources.
func RunMoveStateOnProvider(t *testing.T, p provider.Provider, call MoveStateCall) MoveStateOutcome {
	t.Helper()
	ctx := context.Background()

	server := providerserver.NewProtocol6(p)()
	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	require.NoError(t, err)
	for _, d := range schemas.Diagnostics {
		require.NotEqual(t, tfprotov6.DiagnosticSeverityError, d.Severity, "provider schema: %s: %s", d.Summary, d.Detail)
	}
	targetSchema, ok := schemas.ResourceSchemas[call.TargetTypeName]
	require.True(t, ok, "the test provider does not serve %s", call.TargetTypeName)

	resp, err := server.MoveResourceState(ctx, &tfprotov6.MoveResourceStateRequest{
		SourceProviderAddress: call.SourceProviderAddress,
		SourceSchemaVersion:   call.SourceSchemaVersion,
		SourceState:           &tfprotov6.RawState{JSON: []byte(call.SourceStateJSON)},
		SourceTypeName:        call.SourceTypeName,
		TargetTypeName:        call.TargetTypeName,
	})
	require.NoError(t, err)

	outcome := MoveStateOutcome{Diagnostics: resp.Diagnostics}
	if resp.TargetState == nil {
		return outcome
	}
	value, err := resp.TargetState.Unmarshal(targetSchema.ValueType())
	require.NoError(t, err)
	if value.IsNull() {
		return outcome
	}
	require.NoError(t, value.As(&outcome.Target))
	return outcome
}
