//go:build all || core

package core

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/operations"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestNewProjectInfo(t *testing.T) {
	t.Run("a full project", func(t *testing.T) {
		p := apiProject("demo")
		p.Abbreviation = converter.String("DMO")
		info := newProjectInfo(p, types.StringValue(testImageURL))
		assert.Equal(t, "DMO", info.Abbreviation.ValueString())
		assert.Equal(t, "wellFormed", info.State.ValueString())
		assert.Equal(t, int64(7), info.Revision.ValueInt64())
		assert.Equal(t, "2026-12-04T05:57:33.247Z", info.LastUpdateTime.ValueString())
		assert.Equal(t, testTeamID.String(), info.DefaultTeamID.ValueString())
		assert.Equal(t, "demo Team", info.DefaultTeamName.ValueString())
		assert.Equal(t, "https://example.invalid/demo", info.WebURL.ValueString())
		assert.Equal(t, testImageURL, info.DefaultTeamImageURL.ValueString())
	})

	t.Run("what the service omits is null, and an omitted abbreviation is empty", func(t *testing.T) {
		info := newProjectInfo(&core.TeamProject{}, types.StringNull())
		assert.False(t, info.Abbreviation.IsNull())
		assert.Equal(t, "", info.Abbreviation.ValueString())
		assert.True(t, info.State.IsNull())
		assert.True(t, info.Revision.IsNull())
		assert.True(t, info.LastUpdateTime.IsNull())
		assert.True(t, info.DefaultTeamID.IsNull())
		assert.True(t, info.DefaultTeamName.IsNull())
		assert.True(t, info.WebURL.IsNull())
		assert.True(t, info.DefaultTeamImageURL.IsNull())
	})
}

func TestProjectWebURL(t *testing.T) {
	web := func(v interface{}) interface{} { return map[string]interface{}{"web": v} }
	assert.Equal(t, "https://x/y", projectWebURL(web(map[string]interface{}{"href": "https://x/y"})).ValueString())
	for name, links := range map[string]interface{}{
		"nil":           nil,
		"not a map":     "links",
		"no web link":   map[string]interface{}{"self": map[string]interface{}{"href": "h"}},
		"web not a map": web("h"),
		"no href":       web(map[string]interface{}{}),
		"empty href":    web(map[string]interface{}{"href": ""}),
		"href not text": web(map[string]interface{}{"href": 4}),
	} {
		assert.True(t, projectWebURL(links).IsNull(), name)
	}
}

func projectListClient(t *testing.T) (*client.AggregatedClient, *azdosdkmocks.MockCoreClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockCoreClient(ctrl)
	return &client.AggregatedClient{CoreClient: mock}, mock
}

func TestGetDefaultTeamImageURL(t *testing.T) {
	other := testProcessID

	t.Run("walks the pages until it finds the project", func(t *testing.T) {
		agg, mock := projectListClient(t)
		gomock.InOrder(
			mock.EXPECT().GetProjects(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args core.GetProjectsArgs) (*core.GetProjectsResponseValue, error) {
					assert.True(t, *args.GetDefaultTeamImageUrl, "the image URL must be requested")
					assert.Nil(t, args.ContinuationToken)
					return &core.GetProjectsResponseValue{
						Value:             []core.TeamProjectReference{{Id: &other}},
						ContinuationToken: "100",
					}, nil
				},
			),
			mock.EXPECT().GetProjects(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args core.GetProjectsArgs) (*core.GetProjectsResponseValue, error) {
					require.NotNil(t, args.ContinuationToken)
					assert.Equal(t, 100, *args.ContinuationToken)
					return &core.GetProjectsResponseValue{Value: []core.TeamProjectReference{
						{Id: &testProjectID, DefaultTeamImageUrl: &testImageURL},
					}}, nil
				},
			),
		)
		got, err := getDefaultTeamImageURL(context.Background(), agg, testProjectID)
		require.NoError(t, err)
		assert.Equal(t, testImageURL, got.ValueString())
	})

	t.Run("a project that is not listed has a null image URL", func(t *testing.T) {
		agg, mock := projectListClient(t)
		mock.EXPECT().GetProjects(gomock.Any(), gomock.Any()).
			Return(&core.GetProjectsResponseValue{Value: []core.TeamProjectReference{{Id: &other}}}, nil)
		got, err := getDefaultTeamImageURL(context.Background(), agg, testProjectID)
		require.NoError(t, err)
		assert.True(t, got.IsNull())
	})

	t.Run("a listed project without an image URL has a null one", func(t *testing.T) {
		agg, mock := projectListClient(t)
		mock.EXPECT().GetProjects(gomock.Any(), gomock.Any()).
			Return(&core.GetProjectsResponseValue{Value: []core.TeamProjectReference{{Id: &testProjectID}}}, nil)
		got, err := getDefaultTeamImageURL(context.Background(), agg, testProjectID)
		require.NoError(t, err)
		assert.True(t, got.IsNull())
	})

	t.Run("a list error is returned", func(t *testing.T) {
		agg, mock := projectListClient(t)
		mock.EXPECT().GetProjects(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))
		_, err := getDefaultTeamImageURL(context.Background(), agg, testProjectID)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "denied")
	})

	t.Run("a malformed continuation token is returned", func(t *testing.T) {
		agg, mock := projectListClient(t)
		mock.EXPECT().GetProjects(gomock.Any(), gomock.Any()).
			Return(&core.GetProjectsResponseValue{ContinuationToken: "next"}, nil)
		_, err := getDefaultTeamImageURL(context.Background(), agg, testProjectID)
		require.Error(t, err)
	})
}

// ── project operation wait ────────────────────────────────────────────────────

func operationWithStatus(status operations.OperationStatus, message string) *operations.Operation {
	op := &operations.Operation{Id: &testOperation, Status: &status}
	if message != "" {
		op.DetailedMessage = &message
	}
	return op
}

func operationClient(t *testing.T) (*client.AggregatedClient, *azdosdkmocks.MockOperationsClient) {
	t.Helper()
	fastProjectPolling(t)
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockOperationsClient(ctrl)
	return &client.AggregatedClient{OperationsClient: mock}, mock
}

func TestWaitForProjectOperation(t *testing.T) {
	ref := &operations.OperationReference{Id: &testOperation}

	t.Run("waits through pending statuses until it succeeds", func(t *testing.T) {
		agg, mock := operationClient(t)
		gomock.InOrder(
			mock.EXPECT().GetOperation(gomock.Any(), gomock.Any()).Return(operationWithStatus(operations.OperationStatusValues.Queued, ""), nil),
			mock.EXPECT().GetOperation(gomock.Any(), gomock.Any()).Return(operationWithStatus(operations.OperationStatusValues.InProgress, ""), nil),
			mock.EXPECT().GetOperation(gomock.Any(), gomock.Any()).Return(operationWithStatus(operations.OperationStatusValues.Succeeded, ""), nil),
		)
		require.NoError(t, waitForProjectOperation(context.Background(), agg, ref, time.Minute))
	})

	t.Run("a failed or cancelled operation is an error with the service's message", func(t *testing.T) {
		for _, status := range []operations.OperationStatus{operations.OperationStatusValues.Failed, operations.OperationStatusValues.Cancelled} {
			agg, mock := operationClient(t)
			mock.EXPECT().GetOperation(gomock.Any(), gomock.Any()).Return(operationWithStatus(status, "quota exceeded"), nil)
			err := waitForProjectOperation(context.Background(), agg, ref, time.Minute)
			require.Error(t, err, string(status))
			assert.Contains(t, err.Error(), "quota exceeded")
			assert.Contains(t, err.Error(), string(status))
		}
	})

	t.Run("a polling error is returned", func(t *testing.T) {
		agg, mock := operationClient(t)
		mock.EXPECT().GetOperation(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{Message: converter.String("denied")})
		err := waitForProjectOperation(context.Background(), agg, ref, time.Minute)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "denied")
	})

	t.Run("a stuck operation times out instead of polling forever", func(t *testing.T) {
		agg, mock := operationClient(t)
		calls := 0
		mock.EXPECT().GetOperation(gomock.Any(), gomock.Any()).DoAndReturn(
			func(context.Context, operations.GetOperationArgs) (*operations.Operation, error) {
				calls++
				return operationWithStatus(operations.OperationStatusValues.InProgress, ""), nil
			},
		).AnyTimes()

		start := time.Now()
		err := waitForProjectOperation(context.Background(), agg, ref, 700*time.Millisecond)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "timeout")
		assert.Less(t, time.Since(start), 5*time.Second)
		assert.Greater(t, calls, 1, "the operation is polled")
		assert.Less(t, calls, 400, "polling is paced, not a tight loop")
	})
}

// ── data source validators ────────────────────────────────────────────────────

func projectDataSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewProjectDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "Schema() diagnostics: %v", resp.Diagnostics)
	return resp.Schema
}

func TestProjectDataSource_Schema_ReadOnlyAttributes(t *testing.T) {
	s := projectDataSchema(t)
	for _, name := range []string{
		"abbreviation", "state", "revision", "last_update_time", "default_team_id",
		"default_team_name", "web_url", "default_team_image_url",
	} {
		a, ok := s.Attributes[name]
		require.True(t, ok, "attribute %q must exist", name)
		assert.True(t, a.IsComputed(), "%q must be Computed", name)
		assert.False(t, a.IsOptional(), "%q must not be configurable", name)
	}
}

// projectIDConfig is a data source configuration that sets project_id (and not name).
func projectIDConfig(t *testing.T, s schema.Schema, value types.String) tfsdk.Config {
	t.Helper()
	objType, ok := s.Type().TerraformType(context.Background()).(tftypes.Object)
	require.True(t, ok)
	vals := make(map[string]tftypes.Value, len(objType.AttributeTypes))
	for name, typ := range objType.AttributeTypes {
		vals[name] = tftypes.NewValue(typ, nil)
	}
	raw, err := value.ToTerraformValue(context.Background())
	require.NoError(t, err)
	vals["project_id"] = raw
	if value.IsNull() {
		// project_id may be left out when name is given.
		vals["name"] = tftypes.NewValue(tftypes.String, "demo")
	}
	return tfsdk.Config{Schema: s, Raw: tftypes.NewValue(objType, vals)}
}

// runProjectIDFormatValidators runs the project_id validators other than the
// name/project_id exclusivity, which TestAccProject_dataSource_lookupValidation covers.
func runProjectIDFormatValidators(t *testing.T, value types.String) bool {
	t.Helper()
	s := projectDataSchema(t)
	a, ok := s.Attributes["project_id"].(schema.StringAttribute)
	require.True(t, ok)
	req := validator.StringRequest{Path: path.Root("project_id"), ConfigValue: value, Config: projectIDConfig(t, s, value)}
	resp := &validator.StringResponse{}
	for _, v := range a.Validators {
		v.ValidateString(context.Background(), req, resp)
	}
	return resp.Diagnostics.HasError()
}

func TestProjectDataSource_ProjectIDMustBeAUUID(t *testing.T) {
	assert.False(t, runProjectIDFormatValidators(t, types.StringNull()))
	assert.False(t, runProjectIDFormatValidators(t, types.StringUnknown()))
	assert.False(t, runProjectIDFormatValidators(t, types.StringValue(testProjectID.String())))
	assert.False(t, runProjectIDFormatValidators(t, types.StringValue(strings.ToUpper(testProjectID.String()))))
	for _, bad := range []string{"", "my-project", "not-a-uuid", strings.ReplaceAll(testProjectID.String(), "-", ""), testProjectID.String()[:35]} {
		assert.True(t, runProjectIDFormatValidators(t, types.StringValue(bad)), "%q", bad)
	}
}

func TestProjectDataSource_NameAndProjectIDAreExclusive(t *testing.T) {
	s := projectDataSchema(t)
	projectID, ok := s.Attributes["project_id"].(schema.StringAttribute)
	require.True(t, ok)
	// The ExactlyOneOf validator reads the whole configuration, so it is exercised
	// end to end by TestAccProject_dataSource_lookupValidation; here it must be wired.
	probe := stringvalidator.ExactlyOneOf(path.MatchRoot("name"))
	found := false
	for _, v := range projectID.Validators {
		if v.Description(context.Background()) == probe.Description(context.Background()) {
			found = true
		}
	}
	assert.True(t, found, "project_id must carry an ExactlyOneOf(name) validator")
}
