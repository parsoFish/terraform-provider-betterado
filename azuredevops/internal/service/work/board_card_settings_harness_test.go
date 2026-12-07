//go:build all || work

package work

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	boardCardSettingsTestTypeName  = "betterado_board_card_settings"
	boardCardSettingsTestProjectID = "11111111-1111-1111-1111-111111111111"
	boardCardSettingsTestTeamID    = "22222222-2222-2222-2222-222222222222"
	boardCardSettingsTestBoard     = "Stories"
)

// boardCardSettingsFake is the service: the card fields of one board, a PUT that
// replaces the types it names, and reads that can lag behind a write.
type boardCardSettingsFake struct {
	mu       sync.Mutex
	current  map[string][]adowork.FieldSetting
	lagging  map[string][]adowork.FieldSetting
	staleOn  int // reads (and the write's own answer) served stale after each PUT
	staleNow int
	getErr   error
	putErr   error
	gets     int
	puts     []map[string][]adowork.FieldSetting
}

func boardCardSettingsTestField(id, format string) adowork.FieldSetting {
	f := adowork.FieldSetting{FieldIdentifier: converter.String(id)}
	if format != "" {
		f.DisplayFormat = converter.String(format)
	}
	return f
}

func boardCardSettingsTestDefaults() map[string][]adowork.FieldSetting {
	return map[string][]adowork.FieldSetting{
		"User Story": {
			boardCardSettingsTestField("System.Id", ""),
			boardCardSettingsTestField("System.Title", ""),
			boardCardSettingsTestField("System.AssignedTo", "AvatarAndFullName"),
			boardCardSettingsTestField("System.State", ""),
		},
	}
}

func boardCardSettingsTestCopy(in map[string][]adowork.FieldSetting) map[string][]adowork.FieldSetting {
	out := map[string][]adowork.FieldSetting{}
	for k, v := range in {
		out[k] = append([]adowork.FieldSetting(nil), v...)
	}
	return out
}

func (f *boardCardSettingsFake) answer() *adowork.BoardCardSettings {
	src := f.current
	if f.staleNow > 0 {
		f.staleNow--
		src = f.lagging
	}
	cards := boardCardSettingsTestCopy(src)
	return &adowork.BoardCardSettings{Cards: &cards}
}

func (f *boardCardSettingsFake) get() (*adowork.BoardCardSettings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gets++
	if f.getErr != nil {
		return nil, f.getErr
	}
	return f.answer(), nil
}

func (f *boardCardSettingsFake) put(in adowork.BoardCardSettings) (*adowork.BoardCardSettings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.putErr != nil {
		return nil, f.putErr
	}
	sent := boardCardSettingsTestCopy(*in.Cards)
	f.puts = append(f.puts, sent)
	f.lagging = boardCardSettingsTestCopy(f.current)
	for t, fields := range sent {
		f.current[t] = fields
	}
	f.staleNow = f.staleOn
	return f.answer(), nil
}

func boardCardSettingsTestHTTPError(status int) error {
	code := status
	return azuredevops.WrappedError{StatusCode: &code, Message: converter.String(http.StatusText(status))}
}

// A real provider server around the resource: the private state that records the
// fields the board had cannot be built outside the framework, so create, update
// and delete are driven through its server.

type boardCardSettingsTestProvider struct{ agg *client.AggregatedClient }

func (p *boardCardSettingsTestProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "betterado"
}

func (p *boardCardSettingsTestProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{}
}

func (p *boardCardSettingsTestProvider) Configure(_ context.Context, _ provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	resp.ResourceData = p.agg
	resp.DataSourceData = p.agg
}

func (p *boardCardSettingsTestProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{func() resource.Resource {
		r := NewBoardCardSettingsResource().(*BoardCardSettingsResource)
		r.settleTimeout = 200 * time.Millisecond
		r.settleInterval = time.Millisecond
		return r
	}}
}

func (p *boardCardSettingsTestProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{NewBoardCardSettingsDataSource}
}

type boardCardSettingsHarness struct {
	t       *testing.T
	server  tfprotov6.ProviderServer
	objType tftypes.Object
	fake    *boardCardSettingsFake
}

func newBoardCardSettingsHarness(t *testing.T) *boardCardSettingsHarness {
	t.Helper()
	ctx := context.Background()
	fake := &boardCardSettingsFake{current: boardCardSettingsTestDefaults()}
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().GetBoardCardSettings(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adowork.GetBoardCardSettingsArgs) (*adowork.BoardCardSettings, error) {
			require.Equal(t, boardCardSettingsTestProjectID, *args.Project)
			require.Equal(t, boardCardSettingsTestTeamID, *args.Team)
			require.Equal(t, boardCardSettingsTestBoard, *args.Board)
			return fake.get()
		},
	).AnyTimes()
	mock.EXPECT().UpdateBoardCardSettings(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adowork.UpdateBoardCardSettingsArgs) (*adowork.BoardCardSettings, error) {
			require.Equal(t, boardCardSettingsTestProjectID, *args.Project)
			require.Equal(t, boardCardSettingsTestTeamID, *args.Team)
			require.Equal(t, boardCardSettingsTestBoard, *args.Board)
			return fake.put(*args.BoardCardSettingsToSave)
		},
	).AnyTimes()

	server := providerserver.NewProtocol6(&boardCardSettingsTestProvider{agg: &client.AggregatedClient{WorkClient: mock, Ctx: ctx}})()
	schemaResp, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	require.NoError(t, err)
	require.Empty(t, schemaResp.Diagnostics)
	resourceSchema, ok := schemaResp.ResourceSchemas[boardCardSettingsTestTypeName]
	require.True(t, ok)
	objType, ok := resourceSchema.ValueType().(tftypes.Object)
	require.True(t, ok)

	providerType := schemaResp.Provider.ValueType()
	providerCfg, err := tfprotov6.NewDynamicValue(providerType, tftypes.NewValue(providerType, map[string]tftypes.Value{}))
	require.NoError(t, err)
	cfgResp, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: &providerCfg})
	require.NoError(t, err)
	require.Empty(t, cfgResp.Diagnostics)
	return &boardCardSettingsHarness{t: t, server: server, objType: objType, fake: fake}
}

func (h *boardCardSettingsHarness) dyn(v tftypes.Value) *tfprotov6.DynamicValue {
	h.t.Helper()
	d, err := tfprotov6.NewDynamicValue(h.objType, v)
	require.NoError(h.t, err)
	return &d
}

func (h *boardCardSettingsHarness) null() tftypes.Value { return tftypes.NewValue(h.objType, nil) }

// boardCardSettingsTestCard is one planned or configured card field: type, field, display format ("" for none).
type boardCardSettingsTestCard struct{ wit, field, format string }

// config builds a configuration with the given card fields.
func (h *boardCardSettingsHarness) config(cards []boardCardSettingsTestCard) tftypes.Value {
	listType, ok := h.objType.AttributeTypes["cards"].(tftypes.List)
	require.True(h.t, ok)
	elemType, ok := listType.ElementType.(tftypes.Object)
	require.True(h.t, ok)
	elems := make([]tftypes.Value, 0, len(cards))
	for _, c := range cards {
		format := tftypes.NewValue(tftypes.String, nil)
		if c.format != "" {
			format = tftypes.NewValue(tftypes.String, c.format)
		}
		elems = append(elems, tftypes.NewValue(elemType, map[string]tftypes.Value{
			"work_item_type":   tftypes.NewValue(tftypes.String, c.wit),
			"field_identifier": tftypes.NewValue(tftypes.String, c.field),
			"display_format":   format,
		}))
	}
	return tftypes.NewValue(h.objType, map[string]tftypes.Value{
		"id":         tftypes.NewValue(tftypes.String, nil),
		"project_id": tftypes.NewValue(tftypes.String, boardCardSettingsTestProjectID),
		"team_id":    tftypes.NewValue(tftypes.String, boardCardSettingsTestTeamID),
		"board":      tftypes.NewValue(tftypes.String, boardCardSettingsTestBoard),
		"cards":      tftypes.NewValue(listType, elems),
	})
}

func (h *boardCardSettingsHarness) validate(config tftypes.Value) []string {
	h.t.Helper()
	resp, err := h.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
		TypeName: boardCardSettingsTestTypeName, Config: h.dyn(config),
	})
	require.NoError(h.t, err)
	out := []string{}
	for _, d := range resp.Diagnostics {
		out = append(out, d.Summary+": "+d.Detail)
	}
	return out
}

// proposedNew approximates Terraform core's proposed new state: configured values,
// and the prior value for the unconfigured id.
func (h *boardCardSettingsHarness) proposedNew(prior, config tftypes.Value) tftypes.Value {
	h.t.Helper()
	if prior.IsNull() {
		return config
	}
	cfg := map[string]tftypes.Value{}
	require.NoError(h.t, config.As(&cfg))
	var priorVals map[string]tftypes.Value
	require.NoError(h.t, prior.As(&priorVals))
	cfg["id"] = priorVals["id"]
	return tftypes.NewValue(h.objType, cfg)
}

// apply plans and applies a change from prior (null for a create) to config, as Terraform would.
func (h *boardCardSettingsHarness) apply(prior tftypes.Value, privatePrior []byte, config tftypes.Value) (tftypes.Value, []byte, []*tfprotov6.Diagnostic) {
	h.t.Helper()
	ctx := context.Background()
	plan, err := h.server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName: boardCardSettingsTestTypeName, PriorState: h.dyn(prior), ProposedNewState: h.dyn(h.proposedNew(prior, config)),
		Config: h.dyn(config), PriorPrivate: privatePrior,
	})
	require.NoError(h.t, err)
	require.Empty(h.t, plan.Diagnostics)
	applied, err := h.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName: boardCardSettingsTestTypeName, PriorState: h.dyn(prior), PlannedState: plan.PlannedState,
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

func (h *boardCardSettingsHarness) destroy(prior tftypes.Value, privatePrior []byte) []*tfprotov6.Diagnostic {
	h.t.Helper()
	applied, err := h.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{
		TypeName: boardCardSettingsTestTypeName, PriorState: h.dyn(prior), PlannedState: h.dyn(h.null()),
		Config: h.dyn(h.null()), PlannedPrivate: privatePrior,
	})
	require.NoError(h.t, err)
	return applied.Diagnostics
}

// read refreshes prior; a null state in the result means the resource is gone.
func (h *boardCardSettingsHarness) read(prior tftypes.Value, privatePrior []byte) (tftypes.Value, []*tfprotov6.Diagnostic) {
	h.t.Helper()
	resp, err := h.server.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{
		TypeName: boardCardSettingsTestTypeName, CurrentState: h.dyn(prior), Private: privatePrior,
	})
	require.NoError(h.t, err)
	if len(resp.Diagnostics) > 0 {
		return prior, resp.Diagnostics
	}
	state, err := resp.NewState.Unmarshal(h.objType)
	require.NoError(h.t, err)
	return state, nil
}

// boardCardSettingsTestStateCards reads the cards of a state back into test cards.
func boardCardSettingsTestStateCards(t *testing.T, state tftypes.Value) []boardCardSettingsTestCard {
	t.Helper()
	attrs := map[string]tftypes.Value{}
	require.NoError(t, state.As(&attrs))
	var elems []tftypes.Value
	require.NoError(t, attrs["cards"].As(&elems))
	out := make([]boardCardSettingsTestCard, 0, len(elems))
	for _, e := range elems {
		var obj map[string]tftypes.Value
		require.NoError(t, e.As(&obj))
		var c boardCardSettingsTestCard
		require.NoError(t, obj["work_item_type"].As(&c.wit))
		require.NoError(t, obj["field_identifier"].As(&c.field))
		if !obj["display_format"].IsNull() {
			require.NoError(t, obj["display_format"].As(&c.format))
		}
		out = append(out, c)
	}
	return out
}

func boardCardSettingsTestDiagText(diags []*tfprotov6.Diagnostic) string {
	text := ""
	for _, d := range diags {
		text += d.Summary + ": " + d.Detail + "\n"
	}
	return text
}
