//go:build all || work

package work

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const teamSettingsTestTypeName = "betterado_team_settings"

// The iterations of the fake service, and the project and team the tests use.
var (
	teamSettingsTestProject = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	teamSettingsTestTeam    = uuid.MustParse("22222222-2222-2222-2222-222222222222")
	teamSettingsTestRoot    = uuid.MustParse("33333333-3333-3333-3333-333333333330")
	teamSettingsTestIter1   = uuid.MustParse("33333333-3333-3333-3333-333333333331")
	teamSettingsTestIter2   = uuid.MustParse("33333333-3333-3333-3333-333333333332")
)

// teamSettingsFake is the service: the settings of one team, a PATCH that merges, and
// reads that can lag behind a write.
type teamSettingsFake struct {
	mu        sync.Mutex
	current   work.TeamSetting
	lagging   work.TeamSetting
	staleLeft int // reads that still return `lagging` after a PATCH
	staleOn   int // how many reads to serve stale after each PATCH
	getErr    error
	patchErr  error
	gets      int
	patches   []work.TeamSettingsPatch
}

func teamSettingsFakeIteration(id uuid.UUID, name, path string) *work.TeamSettingsIteration {
	return &work.TeamSettingsIteration{Id: &id, Name: converter.String(name), Path: converter.String(path)}
}

func teamSettingsFakeIterations() map[uuid.UUID]*work.TeamSettingsIteration {
	return map[uuid.UUID]*work.TeamSettingsIteration{
		teamSettingsTestRoot:  teamSettingsFakeIteration(teamSettingsTestRoot, "Fabrikam", ""),
		teamSettingsTestIter1: teamSettingsFakeIteration(teamSettingsTestIter1, "Iteration 1", `\Iteration 1`),
		teamSettingsTestIter2: teamSettingsFakeIteration(teamSettingsTestIter2, "Iteration 2", `\Iteration 2`),
	}
}

// newTeamSettingsFake returns a team with the settings a new Agile team has.
func newTeamSettingsFake() *teamSettingsFake {
	iterations := teamSettingsFakeIterations()
	behavior := work.BugsBehaviorValues.AsTasks
	return &teamSettingsFake{current: work.TeamSetting{
		BacklogIteration:      iterations[teamSettingsTestRoot],
		BugsBehavior:          &behavior,
		DefaultIteration:      iterations[teamSettingsTestIter1],
		DefaultIterationMacro: converter.String("@currentIteration"),
		WorkingDays:           &[]string{"monday", "tuesday", "wednesday", "thursday", "friday"},
		BacklogVisibilities: &map[string]bool{
			"Microsoft.EpicCategory": false, "Microsoft.FeatureCategory": true, "Microsoft.RequirementCategory": true,
		},
	}}
}

func teamSettingsCopy(s work.TeamSetting) work.TeamSetting {
	out := s
	if s.BacklogVisibilities != nil {
		m := map[string]bool{}
		for k, v := range *s.BacklogVisibilities {
			m[k] = v
		}
		out.BacklogVisibilities = &m
	}
	if s.WorkingDays != nil {
		d := append([]string{}, *s.WorkingDays...)
		out.WorkingDays = &d
	}
	return out
}

func (f *teamSettingsFake) get() (*work.TeamSetting, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gets++
	if f.getErr != nil {
		return nil, f.getErr
	}
	if f.staleLeft > 0 {
		f.staleLeft--
		out := teamSettingsCopy(f.lagging)
		return &out, nil
	}
	out := teamSettingsCopy(f.current)
	return &out, nil
}

func (f *teamSettingsFake) patch(p work.TeamSettingsPatch) (*work.TeamSetting, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.patchErr != nil {
		return nil, f.patchErr
	}
	f.patches = append(f.patches, p)
	f.lagging = teamSettingsCopy(f.current)
	f.staleLeft = f.staleOn
	iterations := teamSettingsFakeIterations()
	if p.BacklogIteration != nil {
		f.current.BacklogIteration = iterations[*p.BacklogIteration]
	}
	if p.BugsBehavior != nil {
		f.current.BugsBehavior = p.BugsBehavior
	}
	if p.WorkingDays != nil {
		f.current.WorkingDays = p.WorkingDays
	}
	if p.BacklogVisibilities != nil {
		merged := map[string]bool{}
		for k, v := range *f.current.BacklogVisibilities {
			merged[k] = v
		}
		for k, v := range *p.BacklogVisibilities {
			merged[k] = v
		}
		f.current.BacklogVisibilities = &merged
	}
	if p.DefaultIteration != nil {
		f.current.DefaultIteration = iterations[*p.DefaultIteration]
		f.current.DefaultIterationMacro = converter.String("")
	}
	if p.DefaultIterationMacro != nil {
		f.current.DefaultIterationMacro = p.DefaultIterationMacro
		f.current.DefaultIteration = iterations[teamSettingsTestIter1]
	}
	out := teamSettingsCopy(f.current)
	return &out, nil
}

func (f *teamSettingsFake) patchCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.patches)
}

func teamSettingsHTTPError(status int) error {
	code := status
	return azuredevops.WrappedError{StatusCode: &code, Message: converter.String(http.StatusText(status))}
}

// ── a real provider server around the resource ───────────────────────────────
//
// The private state (where the settings the team had are recorded) cannot be built
// outside the framework, so create / update / delete are driven through its server.

type teamSettingsTestProvider struct{ agg *client.AggregatedClient }

func (p *teamSettingsTestProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "betterado"
}

func (p *teamSettingsTestProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{}
}

func (p *teamSettingsTestProvider) Configure(_ context.Context, _ provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	resp.ResourceData = p.agg
	resp.DataSourceData = p.agg
}

func (p *teamSettingsTestProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{func() resource.Resource {
		r := NewTeamSettingsResource().(*TeamSettingsResource)
		r.settle = teamSettingsSettleConfig{timeout: 2 * time.Second, interval: time.Millisecond, stableReads: 2}
		return r
	}}
}

func (p *teamSettingsTestProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{NewTeamSettingsDataSource}
}

type teamSettingsHarness struct {
	t       *testing.T
	server  tfprotov6.ProviderServer
	objType tftypes.Object
	fake    *teamSettingsFake
}

func newTeamSettingsHarness(t *testing.T) *teamSettingsHarness {
	t.Helper()
	ctx := context.Background()
	fake := newTeamSettingsFake()
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().GetTeamSettings(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args work.GetTeamSettingsArgs) (*work.TeamSetting, error) {
			require.Equal(t, teamSettingsTestProject.String(), *args.Project)
			require.Equal(t, teamSettingsTestTeam.String(), *args.Team)
			return fake.get()
		},
	).AnyTimes()
	mock.EXPECT().UpdateTeamSettings(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args work.UpdateTeamSettingsArgs) (*work.TeamSetting, error) {
			require.Equal(t, teamSettingsTestProject.String(), *args.Project)
			require.Equal(t, teamSettingsTestTeam.String(), *args.Team)
			return fake.patch(*args.TeamSettingsPatch)
		},
	).AnyTimes()

	server := providerserver.NewProtocol6(&teamSettingsTestProvider{agg: &client.AggregatedClient{WorkClient: mock}})()
	schemaResp, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	require.NoError(t, err)
	require.Empty(t, schemaResp.Diagnostics)
	resourceSchema, ok := schemaResp.ResourceSchemas[teamSettingsTestTypeName]
	require.True(t, ok)
	objType, ok := resourceSchema.ValueType().(tftypes.Object)
	require.True(t, ok)

	providerType := schemaResp.Provider.ValueType()
	providerCfg, err := tfprotov6.NewDynamicValue(providerType, tftypes.NewValue(providerType, map[string]tftypes.Value{}))
	require.NoError(t, err)
	cfgResp, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: &providerCfg})
	require.NoError(t, err)
	require.Empty(t, cfgResp.Diagnostics)
	return &teamSettingsHarness{t: t, server: server, objType: objType, fake: fake}
}

func (h *teamSettingsHarness) dyn(v tftypes.Value) *tfprotov6.DynamicValue {
	h.t.Helper()
	d, err := tfprotov6.NewDynamicValue(h.objType, v)
	require.NoError(h.t, err)
	return &d
}

func (h *teamSettingsHarness) null() tftypes.Value { return tftypes.NewValue(h.objType, nil) }

// config builds a configuration: the given values, every other attribute null.
func (h *teamSettingsHarness) config(extra map[string]tftypes.Value) tftypes.Value {
	vals := map[string]tftypes.Value{}
	for name, typ := range h.objType.AttributeTypes {
		vals[name] = tftypes.NewValue(typ, nil)
	}
	vals["project_id"] = tftypes.NewValue(tftypes.String, teamSettingsTestProject.String())
	vals["team_id"] = tftypes.NewValue(tftypes.String, teamSettingsTestTeam.String())
	for k, v := range extra {
		_, ok := h.objType.AttributeTypes[k]
		require.True(h.t, ok, "unknown attribute %q", k)
		vals[k] = v
	}
	return tftypes.NewValue(h.objType, vals)
}

func (h *teamSettingsHarness) validate(config tftypes.Value) []string {
	h.t.Helper()
	resp, err := h.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
		TypeName: teamSettingsTestTypeName, Config: h.dyn(config),
	})
	require.NoError(h.t, err)
	out := []string{}
	for _, d := range resp.Diagnostics {
		out = append(out, d.Summary+": "+d.Detail)
	}
	return out
}

// proposedNew approximates Terraform core's proposed new state: configured values, and the
// prior value for every unconfigured attribute.
func (h *teamSettingsHarness) proposedNew(prior, config tftypes.Value) tftypes.Value {
	h.t.Helper()
	cfg := map[string]tftypes.Value{}
	require.NoError(h.t, config.As(&cfg))
	merged := map[string]tftypes.Value{}
	var priorVals map[string]tftypes.Value
	if !prior.IsNull() {
		require.NoError(h.t, prior.As(&priorVals))
	}
	for name, typ := range h.objType.AttributeTypes {
		switch {
		case !cfg[name].IsNull():
			merged[name] = cfg[name]
		case priorVals != nil:
			merged[name] = priorVals[name]
		default:
			merged[name] = tftypes.NewValue(typ, nil)
		}
	}
	return tftypes.NewValue(h.objType, merged)
}

// apply plans and applies a change from prior (null for a create) to config, as Terraform would.
func (h *teamSettingsHarness) apply(prior tftypes.Value, privatePrior []byte, config tftypes.Value) (tftypes.Value, []byte, []*tfprotov6.Diagnostic) {
	h.t.Helper()
	ctx := context.Background()
	plan, err := h.server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName: teamSettingsTestTypeName, PriorState: h.dyn(prior), ProposedNewState: h.dyn(h.proposedNew(prior, config)),
		Config: h.dyn(config), PriorPrivate: privatePrior,
	})
	require.NoError(h.t, err)
	require.Empty(h.t, plan.Diagnostics)
	applied, err := h.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName: teamSettingsTestTypeName, PriorState: h.dyn(prior), PlannedState: plan.PlannedState,
		Config: h.dyn(config), PlannedPrivate: plan.PlannedPrivate,
	})
	require.NoError(h.t, err)
	if len(applied.Diagnostics) > 0 {
		return prior, privatePrior, applied.Diagnostics
	}
	newState, err := applied.NewState.Unmarshal(h.objType)
	require.NoError(h.t, err)
	return newState, applied.Private, nil
}

func (h *teamSettingsHarness) destroy(prior tftypes.Value, privatePrior []byte) []*tfprotov6.Diagnostic {
	h.t.Helper()
	applied, err := h.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{
		TypeName: teamSettingsTestTypeName, PriorState: h.dyn(prior), PlannedState: h.dyn(h.null()),
		Config: h.dyn(h.null()), PlannedPrivate: privatePrior,
	})
	require.NoError(h.t, err)
	return applied.Diagnostics
}

func (h *teamSettingsHarness) read(prior tftypes.Value, privatePrior []byte) (tftypes.Value, []*tfprotov6.Diagnostic) {
	h.t.Helper()
	resp, err := h.server.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{
		TypeName: teamSettingsTestTypeName, CurrentState: h.dyn(prior), Private: privatePrior,
	})
	require.NoError(h.t, err)
	if len(resp.Diagnostics) > 0 {
		return prior, resp.Diagnostics
	}
	state, err := resp.NewState.Unmarshal(h.objType)
	require.NoError(h.t, err)
	return state, nil
}

// ── value helpers ────────────────────────────────────────────────────────────

func teamSettingsStrVal(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }

func teamSettingsSetVal(items ...string) tftypes.Value {
	vals := make([]tftypes.Value, 0, len(items))
	for _, i := range items {
		vals = append(vals, tftypes.NewValue(tftypes.String, i))
	}
	return tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, vals)
}

func teamSettingsMapVal(m map[string]bool) tftypes.Value {
	vals := map[string]tftypes.Value{}
	for k, v := range m {
		vals[k] = tftypes.NewValue(tftypes.Bool, v)
	}
	return tftypes.NewValue(tftypes.Map{ElementType: tftypes.Bool}, vals)
}

func teamSettingsAttr(t *testing.T, state tftypes.Value, name string) tftypes.Value {
	t.Helper()
	attrs := map[string]tftypes.Value{}
	require.NoError(t, state.As(&attrs))
	return attrs[name]
}

func teamSettingsStrAttr(t *testing.T, state tftypes.Value, name string) string {
	t.Helper()
	v := teamSettingsAttr(t, state, name)
	if v.IsNull() {
		return "<null>"
	}
	var s string
	require.NoError(t, v.As(&s))
	return s
}

func teamSettingsSetAttr(t *testing.T, state tftypes.Value, name string) []string {
	t.Helper()
	var vals []tftypes.Value
	require.NoError(t, teamSettingsAttr(t, state, name).As(&vals))
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		var s string
		require.NoError(t, v.As(&s))
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func teamSettingsMapAttr(t *testing.T, state tftypes.Value, name string) map[string]bool {
	t.Helper()
	var vals map[string]tftypes.Value
	require.NoError(t, teamSettingsAttr(t, state, name).As(&vals))
	out := map[string]bool{}
	for k, v := range vals {
		var b bool
		require.NoError(t, v.As(&b))
		out[k] = b
	}
	return out
}

func teamSettingsDiagSummaries(diags []*tfprotov6.Diagnostic) []string {
	out := []string{}
	for _, d := range diags {
		out = append(out, d.Summary+": "+d.Detail)
	}
	return out
}

var errTeamSettingsBoom = errors.New("boom")

func readRequest(h *teamSettingsHarness, state tftypes.Value) *tfprotov6.ReadResourceRequest {
	return &tfprotov6.ReadResourceRequest{TypeName: teamSettingsTestTypeName, CurrentState: h.dyn(state)}
}

func importRequest(id string) *tfprotov6.ImportResourceStateRequest {
	return &tfprotov6.ImportResourceStateRequest{TypeName: teamSettingsTestTypeName, ID: id}
}
