//go:build all || work

package work

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// boardCardRulesTestService is the service: the rules of one board, replaced
// kind by kind by a PATCH (a kind whose key is absent from the body is kept).
type boardCardRulesTestService struct {
	mu       sync.Mutex
	live     map[string][]adowork.Rule
	patches  []map[string][]adowork.Rule
	patchErr error
	stale    bool // a write is acknowledged but the reads keep showing the old rules
	before   map[string][]adowork.Rule
}

func (s *boardCardRulesTestService) copyLive(in map[string][]adowork.Rule) map[string][]adowork.Rule {
	out := map[string][]adowork.Rule{}
	for k, v := range in {
		out[k] = append([]adowork.Rule(nil), v...)
	}
	return out
}

func (s *boardCardRulesTestService) get() *adowork.BoardCardRuleSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	src := s.live
	if s.stale && s.before != nil {
		src = s.before
	}
	rules := s.copyLive(src)
	return &adowork.BoardCardRuleSettings{Rules: &rules}
}

func (s *boardCardRulesTestService) patch(in *adowork.BoardCardRuleSettings) (*adowork.BoardCardRuleSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.patchErr != nil {
		return nil, s.patchErr
	}
	s.patches = append(s.patches, s.copyLive(*in.Rules))
	s.before = s.copyLive(s.live)
	for k, v := range *in.Rules {
		s.live[k] = v
	}
	rules := s.copyLive(s.live)
	if s.stale {
		rules = s.copyLive(s.before)
	}
	return &adowork.BoardCardRuleSettings{Rules: &rules}, nil
}

func boardCardRulesTestWire(t *testing.T, svc *boardCardRulesTestService) *BoardCardRulesResource {
	t.Helper()
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().GetBoardCardRuleSettings(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, adowork.GetBoardCardRuleSettingsArgs) (*adowork.BoardCardRuleSettings, error) {
			return svc.get(), nil
		},
	).AnyTimes()
	mock.EXPECT().UpdateBoardCardRuleSettings(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adowork.UpdateBoardCardRuleSettingsArgs) (*adowork.BoardCardRuleSettings, error) {
			return svc.patch(args.BoardCardRuleSettings)
		},
	).AnyTimes()
	return boardCardRulesTestResource(mock)
}

func boardCardRulesTestPlanned(t *testing.T, name string) tftypes.Value {
	t.Helper()
	plan := boardCardRulesTestModel(t, []boardCardRulesRuleModel{
		boardCardRulesTestPlannedRule("fill", name, "", true, map[string]string{"title-color": "#222222"}),
	})
	return boardCardRulesTestPlan(t, plan).Raw
}

func boardCardRulesTestHarness(t *testing.T, r *BoardCardRulesResource) *workAdoptionHarness {
	t.Helper()
	return newWorkAdoptionHarness(t, "betterado_board_card_rules", r.client, func() resource.Resource { return r })
}

func TestBoardCardRulesResource_Delete_PutsTheRecordedRulesBackAndReadsThemBack(t *testing.T) {
	original := boardCardRulesTestServerRule("original", "", "True", map[string]string{"title-color": "#111111"})
	svc := &boardCardRulesTestService{live: map[string][]adowork.Rule{
		"fill":     {original},
		"tagStyle": {boardCardRulesTestServerRule("old-tag", "", "True", map[string]string{"background-color": "#00ff00"})},
	}}
	r := boardCardRulesTestWire(t, svc)
	h := boardCardRulesTestHarness(t, r)

	state, private, diags := h.create(context.Background(), boardCardRulesTestPlanned(t, "managed"))
	require.False(t, diags.HasError(), "%v", diags)
	require.Equal(t, "managed", *svc.live["fill"][0].Name)
	require.Empty(t, svc.live["tagStyle"], "the create replaced the tag rules the configuration omits")

	diags = h.destroy(context.Background(), state, private)
	require.False(t, diags.HasError(), "%v", diags)

	require.Len(t, svc.live["fill"], 1)
	assert.Equal(t, "original", *svc.live["fill"][0].Name)
	require.Len(t, svc.live["tagStyle"], 1, "the rules the board had before are back, including the kind the configuration did not name")
	assert.Equal(t, "old-tag", *svc.live["tagStyle"][0].Name)
	assert.Nil(t, svc.live["fill"][0].Clauses, "clauses are derived by the service and never sent")
}

func TestBoardCardRulesResource_Delete_EmptiesAKindTheBoardDidNotHave(t *testing.T) {
	svc := &boardCardRulesTestService{live: map[string][]adowork.Rule{}}
	r := boardCardRulesTestWire(t, svc)
	h := boardCardRulesTestHarness(t, r)

	state, private, diags := h.create(context.Background(), boardCardRulesTestPlanned(t, "managed"))
	require.False(t, diags.HasError(), "%v", diags)
	require.NotEmpty(t, svc.live["fill"])

	diags = h.destroy(context.Background(), state, private)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Empty(t, svc.live["fill"], "a board that had no rules has none again")
}

func TestBoardCardRulesResource_Delete_ReturnsTheAPIMessageWhenTheRestoreIsRefused(t *testing.T) {
	svc := &boardCardRulesTestService{live: map[string][]adowork.Rule{
		"fill": {boardCardRulesTestServerRule("original", "", "True", map[string]string{"title-color": "#111111"})},
	}}
	r := boardCardRulesTestWire(t, svc)
	h := boardCardRulesTestHarness(t, r)
	state, private, diags := h.create(context.Background(), boardCardRulesTestPlanned(t, "managed"))
	require.False(t, diags.HasError(), "%v", diags)

	svc.mu.Lock()
	svc.patchErr = errors.New("TF1530017: the field of rule original is no longer on the board")
	svc.mu.Unlock()
	diags = h.destroy(context.Background(), state, private)
	require.True(t, diags.HasError())
	text := diags[0].Summary() + " " + diags[0].Detail()
	assert.Contains(t, text, "TF1530017")
	assert.Contains(t, text, "board card rules")
}

func TestBoardCardRulesResource_Delete_ImportedResourceLeavesTheRules(t *testing.T) {
	svc := &boardCardRulesTestService{live: map[string][]adowork.Rule{
		"fill": {boardCardRulesTestServerRule("kept", "", "True", map[string]string{"title-color": "#111111"})},
	}}
	r := boardCardRulesTestWire(t, svc)
	h := boardCardRulesTestHarness(t, r)
	st := boardCardRulesTestReadState(t, []boardCardRulesRuleModel{
		boardCardRulesTestPlannedRule("fill", "kept", "", true, map[string]string{"title-color": "#111111"}),
	})

	diags := h.destroy(context.Background(), st.Raw, nil)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Empty(t, svc.patches, "an imported resource has no record: nothing is written")
	assert.Equal(t, "kept", *svc.live["fill"][0].Name)
}

// The write is accepted but the service never shows it: Create fails, yet the
// resource is tracked and the record of the prior rules survives, so a destroy
// puts them back.
func TestBoardCardRulesResource_Create_KeepsStateAndRecordWhenTheSettleFails(t *testing.T) {
	svc := &boardCardRulesTestService{
		live:  map[string][]adowork.Rule{"fill": {boardCardRulesTestServerRule("original", "", "True", map[string]string{"title-color": "#111111"})}},
		stale: true,
	}
	r := boardCardRulesTestWire(t, svc)
	h := boardCardRulesTestHarness(t, r)

	state, private, diags := h.create(context.Background(), boardCardRulesTestPlanned(t, "managed"))
	require.True(t, diags.HasError(), "the settle must fail")
	assert.True(t, strings.Contains(diags[0].Detail(), "still shows"), "%v", diags)
	require.False(t, state.IsNull(), "the state is saved before the settle error is returned")
	require.NotEmpty(t, private, "the record of the prior rules is kept")

	svc.mu.Lock()
	svc.stale = false
	svc.mu.Unlock()
	diags = h.destroy(context.Background(), state, private)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, "original", *svc.live["fill"][0].Name)
}

func TestBoardCardRulesResource_Create_WriteRefusedKeepsNothing(t *testing.T) {
	svc := &boardCardRulesTestService{
		live:     map[string][]adowork.Rule{},
		patchErr: errors.New("TF1530017: the card rules are invalid"),
	}
	r := boardCardRulesTestWire(t, svc)
	h := boardCardRulesTestHarness(t, r)
	state, _, diags := h.create(context.Background(), boardCardRulesTestPlanned(t, "managed"))
	require.True(t, diags.HasError())
	assert.True(t, state.IsNull(), "a write the service refused changed nothing: nothing is tracked")
}

func TestBoardCardRulesResource_Delete_BoardGoneIsNotAnError(t *testing.T) {
	svc := &boardCardRulesTestService{live: map[string][]adowork.Rule{}}
	r := boardCardRulesTestWire(t, svc)
	h := boardCardRulesTestHarness(t, r)
	state, private, diags := h.create(context.Background(), boardCardRulesTestPlanned(t, "managed"))
	require.False(t, diags.HasError(), "%v", diags)

	notFound := http.StatusNotFound
	svc.mu.Lock()
	svc.patchErr = azuredevops.WrappedError{StatusCode: &notFound}
	svc.mu.Unlock()
	diags = h.destroy(context.Background(), state, private)
	require.False(t, diags.HasError(), "a team or board deleted outside Terraform has nothing to restore: %v", diags)
}
