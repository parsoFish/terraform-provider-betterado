//go:build all || work

package work

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var boardCardSettingsTestFirst = []boardCardSettingsTestCard{
	{"User Story", "System.Title", ""},
	{"User Story", "System.AssignedTo", "AvatarOnly"},
	{"User Story", "Microsoft.VSTS.Scheduling.StoryPoints", ""},
}

func TestBoardCardSettingsResource_Create_SendsFieldsByTypeAndBuildsStateFromTheWriteAnswer(t *testing.T) {
	t.Parallel()
	h := newBoardCardSettingsHarness(t)

	state, private, diags := h.apply(h.null(), nil, h.config(boardCardSettingsTestFirst))
	require.Empty(t, diags, boardCardSettingsTestDiagText(diags))

	require.Len(t, h.fake.puts, 1)
	sent := h.fake.puts[0]["User Story"]
	require.Len(t, sent, 3)
	assert.Equal(t, "System.Title", *sent[0].FieldIdentifier)
	assert.Nil(t, sent[0].DisplayFormat, "an unset display format is not sent")
	assert.Equal(t, "AvatarOnly", *sent[1].DisplayFormat)

	assert.Equal(t, boardCardSettingsTestFirst, boardCardSettingsTestStateCards(t, state))
	attrs := map[string]tftypes.Value{}
	require.NoError(t, state.As(&attrs))
	var id string
	require.NoError(t, attrs["id"].As(&id))
	assert.Equal(t, boardCardSettingsTestProjectID+"/"+boardCardSettingsTestTeamID+"/"+boardCardSettingsTestBoard, id)
	assert.NotEmpty(t, private, "the fields the board had are recorded")
	// One read before the write, to record the prior fields; none after it, the
	// state comes from the write's own answer.
	assert.Equal(t, 1, h.fake.gets)
}

// The service is eventually consistent: an answer to the write that still shows
// the old fields is read again until it shows the new ones.
func TestBoardCardSettingsResource_Create_StaleAnswerIsReadAgainUntilItSettles(t *testing.T) {
	t.Parallel()
	h := newBoardCardSettingsHarness(t)
	h.fake.staleOn = 3

	state, _, diags := h.apply(h.null(), nil, h.config(boardCardSettingsTestFirst))
	require.Empty(t, diags, boardCardSettingsTestDiagText(diags))

	assert.Equal(t, boardCardSettingsTestFirst, boardCardSettingsTestStateCards(t, state), "the state shows what was written, not the stale answer")
	assert.Greater(t, h.fake.gets, 2, "the stale answers were read past")
}

func TestBoardCardSettingsResource_Update_StaleAnswerIsReadAgainUntilItSettles(t *testing.T) {
	t.Parallel()
	h := newBoardCardSettingsHarness(t)
	state, private, diags := h.apply(h.null(), nil, h.config(boardCardSettingsTestFirst))
	require.Empty(t, diags, boardCardSettingsTestDiagText(diags))

	h.fake.staleOn = 2
	next := []boardCardSettingsTestCard{
		{"User Story", "System.Title", ""},
		{"User Story", "System.AssignedTo", "FullName"},
	}
	updated, _, udiags := h.apply(state, private, h.config(next))
	require.Empty(t, udiags, boardCardSettingsTestDiagText(udiags))
	assert.Equal(t, next, boardCardSettingsTestStateCards(t, updated))
}

func TestBoardCardSettingsResource_Create_AnswerThatNeverSettlesIsAnError(t *testing.T) {
	t.Parallel()
	h := newBoardCardSettingsHarness(t)
	h.fake.staleOn = 1 << 20

	_, _, diags := h.apply(h.null(), nil, h.config(boardCardSettingsTestFirst))
	require.NotEmpty(t, diags)
	assert.Contains(t, boardCardSettingsTestDiagText(diags), "still shows")
}

func TestBoardCardSettingsResource_Create_WriteErrorIsReturned(t *testing.T) {
	t.Parallel()
	h := newBoardCardSettingsHarness(t)
	h.fake.putErr = errors.New("TF1530014: The card settings are invalid")

	_, _, diags := h.apply(h.null(), nil, h.config(boardCardSettingsTestFirst))
	require.NotEmpty(t, diags)
	assert.Contains(t, boardCardSettingsTestDiagText(diags), "TF1530014")
}

func TestBoardCardSettingsResource_Create_BoardNotFoundIsAnError(t *testing.T) {
	t.Parallel()
	h := newBoardCardSettingsHarness(t)
	h.fake.getErr = boardCardSettingsTestHTTPError(http.StatusNotFound)

	_, _, diags := h.apply(h.null(), nil, h.config(boardCardSettingsTestFirst))
	require.NotEmpty(t, diags)
	assert.Contains(t, boardCardSettingsTestDiagText(diags), "does not exist")
	assert.Empty(t, h.fake.puts, "nothing is written to a board that is not there")
}

func TestBoardCardSettingsResource_Update_ChangesFieldsAndFormats(t *testing.T) {
	t.Parallel()
	h := newBoardCardSettingsHarness(t)
	state, private, diags := h.apply(h.null(), nil, h.config(boardCardSettingsTestFirst))
	require.Empty(t, diags)

	next := []boardCardSettingsTestCard{
		{"User Story", "System.State", ""},
		{"User Story", "System.Title", ""},
		{"User Story", "System.AssignedTo", "FullName"},
	}
	updated, _, udiags := h.apply(state, private, h.config(next))
	require.Empty(t, udiags, boardCardSettingsTestDiagText(udiags))
	assert.Equal(t, next, boardCardSettingsTestStateCards(t, updated), "the order of the fields is the order on the card")
	assert.Len(t, h.fake.puts, 2)
}

func TestBoardCardSettingsResource_Read_ReportsDriftAndKeepsTheOrderOfTypes(t *testing.T) {
	t.Parallel()
	h := newBoardCardSettingsHarness(t)
	h.fake.current["Bug"] = []adowork.FieldSetting{boardCardSettingsTestField("System.Title", "")}
	cards := []boardCardSettingsTestCard{
		{"User Story", "System.Title", ""},
		{"User Story", "System.AssignedTo", "AvatarOnly"},
	}
	state, _, diags := h.apply(h.null(), nil, h.config(cards))
	require.Empty(t, diags, boardCardSettingsTestDiagText(diags))

	// The service shows a type this resource did not write, and a changed field.
	h.fake.current["User Story"] = []adowork.FieldSetting{
		boardCardSettingsTestField("System.Title", ""),
		boardCardSettingsTestField("System.Tags", ""),
	}
	read, rdiags := h.read(state, nil)
	require.Empty(t, rdiags, boardCardSettingsTestDiagText(rdiags))
	assert.Equal(t, []boardCardSettingsTestCard{
		{"User Story", "System.Title", ""},
		{"User Story", "System.Tags", ""},
		{"Bug", "System.Title", ""},
	}, boardCardSettingsTestStateCards(t, read))
}

func TestBoardCardSettingsResource_Read_NotFoundRemovesTheResource(t *testing.T) {
	t.Parallel()
	h := newBoardCardSettingsHarness(t)
	state, private, diags := h.apply(h.null(), nil, h.config(boardCardSettingsTestFirst))
	require.Empty(t, diags)

	h.fake.getErr = boardCardSettingsTestHTTPError(http.StatusNotFound)
	read, rdiags := h.read(state, private)
	require.Empty(t, rdiags, boardCardSettingsTestDiagText(rdiags))
	assert.True(t, read.IsNull(), "a 404 means the board is gone: the resource leaves the state")
}

func TestBoardCardSettingsResource_Read_OtherErrorsAreNotTreatedAsGone(t *testing.T) {
	t.Parallel()
	h := newBoardCardSettingsHarness(t)
	state, private, diags := h.apply(h.null(), nil, h.config(boardCardSettingsTestFirst))
	require.Empty(t, diags)

	h.fake.getErr = boardCardSettingsTestHTTPError(http.StatusForbidden)
	_, rdiags := h.read(state, private)
	require.NotEmpty(t, rdiags)
	assert.Contains(t, boardCardSettingsTestDiagText(rdiags), "reading board card settings")
}

func TestBoardCardSettingsResource_Delete_PutsTheFieldsBackToWhatTheyWere(t *testing.T) {
	t.Parallel()
	h := newBoardCardSettingsHarness(t)
	original := boardCardSettingsTestCopy(h.fake.current)
	state, private, diags := h.apply(h.null(), nil, h.config(boardCardSettingsTestFirst))
	require.Empty(t, diags)
	require.NotEqual(t, original, h.fake.current)

	require.Empty(t, h.destroy(state, private))
	assert.Equal(t, original, h.fake.current)
}

func TestBoardCardSettingsResource_Delete_RecordSurvivesAnUpdate(t *testing.T) {
	t.Parallel()
	h := newBoardCardSettingsHarness(t)
	original := boardCardSettingsTestCopy(h.fake.current)
	state, private, diags := h.apply(h.null(), nil, h.config(boardCardSettingsTestFirst))
	require.Empty(t, diags)
	state, private, diags = h.apply(state, private, h.config([]boardCardSettingsTestCard{{"User Story", "System.Title", ""}}))
	require.Empty(t, diags)

	require.Empty(t, h.destroy(state, private))
	assert.Equal(t, original, h.fake.current, "back to what it was before the resource, not before the update")
}

func TestBoardCardSettingsResource_Delete_WithoutARecordLeavesTheFieldsAsTheyAre(t *testing.T) {
	t.Parallel()
	h := newBoardCardSettingsHarness(t)
	state, _, diags := h.apply(h.null(), nil, h.config(boardCardSettingsTestFirst))
	require.Empty(t, diags)
	puts := len(h.fake.puts)

	imported := h.destroy(state, nil)
	require.Len(t, imported, 1, "an imported resource has no record: destroy only warns that the setting stays as written")
	require.Equal(t, tfprotov6.DiagnosticSeverityWarning, imported[0].Severity)
	assert.Len(t, h.fake.puts, puts, "nothing is written")
}

func TestBoardCardSettingsResource_Delete_BoardAlreadyGoneSucceedsAndOtherErrorsAreReported(t *testing.T) {
	t.Parallel()
	h := newBoardCardSettingsHarness(t)
	state, private, diags := h.apply(h.null(), nil, h.config(boardCardSettingsTestFirst))
	require.Empty(t, diags)

	h.fake.putErr = boardCardSettingsTestHTTPError(http.StatusNotFound)
	assert.Empty(t, h.destroy(state, private))
	h.fake.putErr = boardCardSettingsTestHTTPError(http.StatusForbidden)
	assert.NotEmpty(t, h.destroy(state, private), "any other failure to restore is reported")
}

func TestBoardCardSettingsResource_Validate_RejectsWhatTheServiceRefuses(t *testing.T) {
	t.Parallel()
	h := newBoardCardSettingsHarness(t)
	assert.Empty(t, h.validate(h.config(boardCardSettingsTestFirst)))
	assert.Contains(t, boardCardSettingsJoin(h.validate(h.config([]boardCardSettingsTestCard{
		{"User Story", "System.Title", ""}, {"Bug", "System.Title", ""}, {"User Story", "System.Id", ""},
	}))), "must be listed together")
	assert.Contains(t, boardCardSettingsJoin(h.validate(h.config([]boardCardSettingsTestCard{
		{"User Story", "System.Title", ""}, {"User Story", "System.Title", ""},
	}))), "Duplicate card field")
	assert.Contains(t, boardCardSettingsJoin(h.validate(h.config([]boardCardSettingsTestCard{
		{"User Story", "System.Id", ""}, {"Bug", "System.Title", ""},
	}))), "must include the title")
	assert.Contains(t, boardCardSettingsJoin(h.validate(h.config(nil))), "at least 1")
}

func boardCardSettingsJoin(msgs []string) string {
	out := ""
	for _, m := range msgs {
		out += m + "\n"
	}
	return out
}

func TestBoardCardSettingsResource_ImportState(t *testing.T) {
	t.Parallel()
	r := NewBoardCardSettingsResource().(*BoardCardSettingsResource)
	var schemaResp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())

	project, team, board, err := boardCardSettingsParseID(boardCardSettingsTestProjectID + "/" + boardCardSettingsTestTeamID + "/Stories")
	require.NoError(t, err)
	assert.Equal(t, boardCardSettingsTestProjectID, project)
	assert.Equal(t, boardCardSettingsTestTeamID, team)
	assert.Equal(t, "Stories", board)

	for _, bad := range []string{"", "a/b", "a/b/c/d", "a//c", "/b/c"} {
		_, _, _, err := boardCardSettingsParseID(bad)
		assert.Error(t, err, "id %q", bad)
	}
}
