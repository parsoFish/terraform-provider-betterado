//go:build all || data_release_reads

package release

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const releaseRevisionSampleJSON = `{
  "source": "restApi",
  "revision": 3,
  "description": "a revision",
  "createdBy": {"id": "creator-id", "displayName": "Creator Name"},
  "createdOn": "2026-12-01T10:30:00Z",
  "modifiedBy": {"id": "modifier-id", "displayName": "Modifier Name"},
  "modifiedOn": "2026-12-02T08:00:00.5Z",
  "comment": "tightened retention",
  "id": 42,
  "name": "Pipeline",
  "path": "\\fixtures",
  "releaseNameFormat": "Release-$(rev:r)",
  "tags": ["b", "a"],
  "variableGroups": [11, 12],
  "variables": {
    "ZED":    {"value": "last", "allowOverride": true},
    "ALPHA":  {"value": "first"},
    "SECRET": {"isSecret": true, "value": null}
  },
  "artifacts": [{"alias": "_build", "type": "Build", "isPrimary": true, "definitionReference": {
      "definition": {"id": "7", "name": "Build 7"}, "project": {"id": "proj-id", "name": "Proj"}}}],
  "environments": [
    {"id": 1, "name": "Dev", "rank": 1, "owner": {"id": "owner-id", "displayName": "Owner Name"}},
    {"id": 2, "name": "Prod", "rank": 2}
  ],
  "triggers": [
    {"triggerType": "artifactSource", "artifactAlias": "_build"},
    {"triggerType": "schedule", "schedule": {"startHours": 2, "startMinutes": 30, "timeZoneId": "UTC"}},
    "unexpected"
  ]
}`

func releaseRevisionTestClients(t *testing.T, body string, err error) *client.AggregatedClient {
	t.Helper()
	ctrl := gomock.NewController(t)
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	rc.EXPECT().GetDefinitionRevision(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a releaseapi.GetDefinitionRevisionArgs) (io.ReadCloser, error) {
		require.Equal(t, releaseReadsProjectID, *a.Project)
		require.Equal(t, 42, *a.DefinitionId)
		require.Equal(t, 3, *a.Revision)
		if err != nil {
			return nil, err
		}
		return io.NopCloser(strings.NewReader(body)), nil
	})
	return &client.AggregatedClient{ReleaseClient: rc}
}

func releaseRevisionTestInput() releaseDefinitionRevisionDataModel {
	return releaseDefinitionRevisionDataModel{
		ProjectID:           types.StringValue(releaseReadsProjectID),
		ReleaseDefinitionID: types.Int64Value(42),
		Revision:            types.Int64Value(3),
	}
}

func TestReleaseDefinitionRevision_TypedAttributes(t *testing.T) {
	var out releaseDefinitionRevisionDataModel
	resp := releaseReadsTestRead(t, NewReleaseDefinitionRevisionDataSource(), releaseRevisionTestClients(t, releaseRevisionSampleJSON, nil), releaseRevisionTestInput(), &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Equal(t, releaseReadsProjectID+"-42-3", out.ID.ValueString())
	require.JSONEq(t, releaseRevisionSampleJSON, out.JSONContent.ValueString(), "the raw content stays exposed")
	require.Equal(t, "Pipeline", out.Name.ValueString())
	require.Equal(t, `\fixtures`, out.Path.ValueString())
	require.Equal(t, "a revision", out.Description.ValueString())
	require.Equal(t, "Release-$(rev:r)", out.ReleaseNameFormat.ValueString())
	require.Equal(t, "restApi", out.Source.ValueString())
	require.Equal(t, "2026-12-01T10:30:00Z", out.CreatedOn.ValueString())
	require.Equal(t, "Creator Name", out.CreatedByName.ValueString())
	require.Equal(t, "2026-12-02T08:00:00Z", out.ModifiedOn.ValueString())
	require.Equal(t, "Modifier Name", out.ModifiedByName.ValueString())
	require.Equal(t, "tightened retention", out.Comment.ValueString())
	require.Equal(t, []string{"b", "a"}, out.Tags)
	require.Equal(t, []int64{11, 12}, out.VariableGroups)

	require.Len(t, out.Stages, 2)
	require.EqualValues(t, 1, out.Stages[0].ID.ValueInt64())
	require.Equal(t, "Dev", out.Stages[0].Name.ValueString())
	require.EqualValues(t, 1, out.Stages[0].Rank.ValueInt64())
	require.Equal(t, "Owner Name", out.Stages[0].OwnerName.ValueString())
	require.True(t, out.Stages[1].OwnerID.IsNull())

	require.Len(t, out.Artifacts, 1)
	art := out.Artifacts[0]
	require.Equal(t, "_build", art.Alias.ValueString())
	require.Equal(t, "Build", art.Type.ValueString())
	require.True(t, art.IsPrimary.ValueBool())
	require.True(t, art.IsRetained.IsNull())
	ref := art.DefinitionReference.Elements()
	require.Equal(t, `"7"`, ref["definition"].String())
	require.Equal(t, `"proj-id"`, ref["project"].String())

	require.Len(t, out.Variables, 3)
	require.Equal(t, "ALPHA", out.Variables[0].Name.ValueString(), "variables are sorted by name")
	require.Equal(t, "first", out.Variables[0].Value.ValueString())
	require.False(t, out.Variables[0].IsSecret.IsNull(), "a variable the service does not mark secret is not a secret")
	require.False(t, out.Variables[0].IsSecret.ValueBool())
	require.Equal(t, "SECRET", out.Variables[1].Name.ValueString())
	require.True(t, out.Variables[1].IsSecret.ValueBool())
	require.True(t, out.Variables[1].Value.IsNull(), "a secret has no value")
	require.Equal(t, "ZED", out.Variables[2].Name.ValueString())
	require.True(t, out.Variables[2].AllowOverride.ValueBool())

	require.Len(t, out.Triggers, 3)
	require.Equal(t, "artifactSource", out.Triggers[0].TriggerType.ValueString())
	require.Equal(t, "_build", out.Triggers[0].ArtifactAlias.ValueString())
	require.Equal(t, "schedule", out.Triggers[1].TriggerType.ValueString())
	require.EqualValues(t, 2, out.Triggers[1].ScheduleStartHours.ValueInt64())
	require.EqualValues(t, 30, out.Triggers[1].ScheduleStartMinute.ValueInt64())
	require.Equal(t, "UTC", out.Triggers[1].ScheduleTimeZoneID.ValueString())
	require.True(t, out.Triggers[2].TriggerType.IsNull(), "a trigger of an unexpected shape is empty, not an error")
}

func TestReleaseDefinitionRevision_MinimalRevisionHasEmptyCollections(t *testing.T) {
	var out releaseDefinitionRevisionDataModel
	resp := releaseReadsTestRead(t, NewReleaseDefinitionRevisionDataSource(), releaseRevisionTestClients(t, "\xef\xbb\xbf"+`{"id":42,"name":"Bare"}`, nil), releaseRevisionTestInput(), &out)
	require.False(t, resp.Diagnostics.HasError(), "a leading byte order mark is accepted: %v", resp.Diagnostics)
	require.Equal(t, "Bare", out.Name.ValueString())
	require.True(t, out.Description.IsNull())
	require.NotNil(t, out.Stages)
	require.Empty(t, out.Stages)
	require.Empty(t, out.Artifacts)
	require.Empty(t, out.Variables)
	require.Empty(t, out.Triggers)
	require.Empty(t, out.Tags)
}

func TestReleaseDefinitionRevision_UndecodableContentIsAnError(t *testing.T) {
	resp := releaseReadsTestRead(t, NewReleaseDefinitionRevisionDataSource(), releaseRevisionTestClients(t, `not json`, nil), releaseRevisionTestInput(), nil)
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "decoding the revision JSON")
}

func TestReleaseDefinitionRevision_ReadErrorIsReported(t *testing.T) {
	resp := releaseReadsTestRead(t, NewReleaseDefinitionRevisionDataSource(), releaseRevisionTestClients(t, "", errors.New("boom")), releaseRevisionTestInput(), nil)
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
