//go:build all || data_source_pipeline

package pipelines_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	plpkg "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/pipelines"
)

// pipelineRunFieldsFullRun is the shape the service returns for a completed run (API 7.2),
// extended with every resource kind so each flattened attribute is exercised.
const pipelineRunFieldsFullRun = `{
  "id": 129, "name": "20260703.1", "state": "completed", "result": "succeeded",
  "createdDate": "2026-07-03T06:51:43.1675662Z", "finishedDate": "2026-07-03T06:52:02.5648073Z",
  "_links": {
    "web": {"href": "https://dev.example/p/_build/results?buildId=129"},
    "pipeline.web": {"href": "https://dev.example/p/_build/definition?definitionId=607"}
  },
  "pipeline": {"id": 607, "revision": 3, "name": "ci", "folder": "\\tf-acc-run"},
  "finalYaml": "steps: []",
  "tags": ["nightly", "smoke"],
  "templateParameters": {"env": "prod", "count": 3, "flags": ["a", "b"]},
  "variables": {"plain": {"value": "v1"}, "hidden": {"isSecret": true}},
  "resources": {
    "repositories": {"self": {"refName": "refs/heads/main", "version": "abc123",
      "repository": {"id": "repo-1", "fullName": "proj/repo", "type": "azureReposGit"}}},
    "pipelines": {"upstream": {"version": "42", "pipeline": {"id": 7, "revision": 2, "name": "up", "folder": "\\f"}}},
    "containers": {"cache": {"container": {"image": "ubuntu:22.04", "options": "--cpus 1", "mapDockerSocket": true,
      "environment": {"A": "1"}, "ports": ["80:80"], "volumes": ["/data:/data"]}}},
    "builds": {"jenkins": {"type": "Jenkins", "versionId": "9", "versionName": "build-9", "artifactSourceVersionUrl": "https://ci.example/9"}}
  },
  "yamlDetails": {
    "expandedYamlUrl": "https://dev.example/logs/1",
    "rootYamlFile": {"ref": "refs/heads/main", "yamlFile": "azure-pipelines.yml", "repoAlias": "self"},
    "includedTemplates": [{"ref": "refs/heads/main", "yamlFile": "t/a.yml", "repoAlias": "self"}],
    "extendedTemplates": [{"ref": "refs/heads/dev", "yamlFile": "t/base.yml", "repoAlias": "shared"}]
  }
}`

func pipelineRunFieldsRead(t *testing.T, run string, getErr error) datasource.ReadResponse {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockPipelinesClient(ctrl)
	mock.EXPECT().GetRun(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adoPipelines.GetRunArgs) (*adoPipelines.Run, error) {
			assert.Equal(t, "proj-id", *args.Project)
			assert.Equal(t, 607, *args.PipelineId)
			assert.Equal(t, 129, *args.RunId)
			if getErr != nil {
				return nil, getErr
			}
			var r adoPipelines.Run
			require.NoError(t, json.Unmarshal([]byte(run), &r))
			return &r, nil
		},
	)

	ds := plpkg.NewPipelineRunDataSource()
	var sr datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &sr)
	require.False(t, sr.Diagnostics.HasError(), "%v", sr.Diagnostics)
	require.False(t, sr.Schema.ValidateImplementation(context.Background()).HasError())

	var cr datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(context.Background(),
		datasource.ConfigureRequest{ProviderData: &client.AggregatedClient{PipelinesClient: mock}}, &cr)
	require.False(t, cr.Diagnostics.HasError(), "%v", cr.Diagnostics)

	obj, ok := sr.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	require.True(t, ok)
	vals := map[string]tftypes.Value{}
	for name, typ := range obj.AttributeTypes {
		vals[name] = tftypes.NewValue(typ, nil)
	}
	vals["project_id"] = tftypes.NewValue(tftypes.String, "proj-id")
	vals["pipeline_id"] = tftypes.NewValue(tftypes.Number, 607)
	vals["run_id"] = tftypes.NewValue(tftypes.Number, 129)
	raw := tftypes.NewValue(obj, vals)

	resp := datasource.ReadResponse{State: tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(obj, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: sr.Schema, Raw: raw}}, &resp)
	return resp
}

func pipelineRunFieldsGet[T any](t *testing.T, resp datasource.ReadResponse, path string, out *T) {
	t.Helper()
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var v T
	d := resp.State.GetAttribute(context.Background(), pipelineRunFieldsPath(path), &v)
	require.False(t, d.HasError(), "%v", d)
	*out = v
}

func TestPipelineRunDataSource_ReadFlattensEveryField(t *testing.T) {
	resp := pipelineRunFieldsRead(t, pipelineRunFieldsFullRun, nil)

	var s string
	var n int64
	var list []string
	var m map[string]string

	pipelineRunFieldsGet(t, resp, "pipeline_name", &s)
	assert.Equal(t, "ci", s)
	pipelineRunFieldsGet(t, resp, "pipeline_folder", &s)
	assert.Equal(t, `\tf-acc-run`, s)
	pipelineRunFieldsGet(t, resp, "pipeline_revision", &n)
	assert.Equal(t, int64(3), n)
	pipelineRunFieldsGet(t, resp, "web_url", &s)
	assert.Equal(t, "https://dev.example/p/_build/results?buildId=129", s)
	pipelineRunFieldsGet(t, resp, "pipeline_web_url", &s)
	assert.Equal(t, "https://dev.example/p/_build/definition?definitionId=607", s)
	pipelineRunFieldsGet(t, resp, "final_yaml", &s)
	assert.Equal(t, "steps: []", s)
	pipelineRunFieldsGet(t, resp, "tags", &list)
	assert.Equal(t, []string{"nightly", "smoke"}, list)
	pipelineRunFieldsGet(t, resp, "template_parameters", &m)
	assert.Equal(t, map[string]string{"env": "prod", "count": "3", "flags": `["a","b"]`}, m)

	var vars map[string]struct {
		IsSecret bool   `tfsdk:"is_secret"`
		Value    string `tfsdk:"value"`
	}
	pipelineRunFieldsGet(t, resp, "variables", &vars)
	assert.Equal(t, "v1", vars["plain"].Value)
	assert.False(t, vars["plain"].IsSecret)
	assert.True(t, vars["hidden"].IsSecret)
	assert.Empty(t, vars["hidden"].Value)

	var repos map[string]struct {
		RefName  string `tfsdk:"ref_name"`
		Version  string `tfsdk:"version"`
		ID       string `tfsdk:"repository_id"`
		FullName string `tfsdk:"repository_full_name"`
		Type     string `tfsdk:"repository_type"`
	}
	pipelineRunFieldsGet(t, resp, "resources_repositories", &repos)
	assert.Equal(t, "refs/heads/main", repos["self"].RefName)
	assert.Equal(t, "abc123", repos["self"].Version)
	assert.Equal(t, "repo-1", repos["self"].ID)
	assert.Equal(t, "proj/repo", repos["self"].FullName)
	assert.Equal(t, "azureReposGit", repos["self"].Type)

	var pipes map[string]struct {
		ID       int64  `tfsdk:"pipeline_id"`
		Name     string `tfsdk:"pipeline_name"`
		Folder   string `tfsdk:"pipeline_folder"`
		Revision int64  `tfsdk:"pipeline_revision"`
		Version  string `tfsdk:"version"`
	}
	pipelineRunFieldsGet(t, resp, "resources_pipelines", &pipes)
	assert.Equal(t, int64(7), pipes["upstream"].ID)
	assert.Equal(t, "up", pipes["upstream"].Name)
	assert.Equal(t, `\f`, pipes["upstream"].Folder)
	assert.Equal(t, int64(2), pipes["upstream"].Revision)
	assert.Equal(t, "42", pipes["upstream"].Version)

	var containers map[string]struct {
		Image  string            `tfsdk:"image"`
		Opts   string            `tfsdk:"options"`
		Socket bool              `tfsdk:"map_docker_socket"`
		Env    map[string]string `tfsdk:"environment"`
		Ports  []string          `tfsdk:"ports"`
		Vols   []string          `tfsdk:"volumes"`
	}
	pipelineRunFieldsGet(t, resp, "resources_containers", &containers)
	assert.Equal(t, "ubuntu:22.04", containers["cache"].Image)
	assert.Equal(t, "--cpus 1", containers["cache"].Opts)
	assert.True(t, containers["cache"].Socket)
	assert.Equal(t, map[string]string{"A": "1"}, containers["cache"].Env)
	assert.Equal(t, []string{"80:80"}, containers["cache"].Ports)
	assert.Equal(t, []string{"/data:/data"}, containers["cache"].Vols)

	var builds map[string]struct {
		Type string `tfsdk:"type"`
		ID   string `tfsdk:"version_id"`
		Name string `tfsdk:"version_name"`
		URL  string `tfsdk:"artifact_source_version_url"`
	}
	pipelineRunFieldsGet(t, resp, "resources_builds", &builds)
	assert.Equal(t, "Jenkins", builds["jenkins"].Type)
	assert.Equal(t, "9", builds["jenkins"].ID)
	assert.Equal(t, "build-9", builds["jenkins"].Name)
	assert.Equal(t, "https://ci.example/9", builds["jenkins"].URL)

	pipelineRunFieldsGet(t, resp, "yaml_details.expanded_yaml_url", &s)
	assert.Equal(t, "https://dev.example/logs/1", s)
	pipelineRunFieldsGet(t, resp, "yaml_details.root_yaml_file.yaml_file", &s)
	assert.Equal(t, "azure-pipelines.yml", s)
	pipelineRunFieldsGet(t, resp, "yaml_details.root_yaml_file.repo_alias", &s)
	assert.Equal(t, "self", s)

	var included, extended []struct {
		Ref   string `tfsdk:"ref"`
		File  string `tfsdk:"yaml_file"`
		Alias string `tfsdk:"repo_alias"`
	}
	pipelineRunFieldsGet(t, resp, "yaml_details.included_templates", &included)
	pipelineRunFieldsGet(t, resp, "yaml_details.extended_templates", &extended)
	require.Len(t, included, 1)
	require.Len(t, extended, 1)
	assert.Equal(t, "t/a.yml", included[0].File)
	assert.Equal(t, "shared", extended[0].Alias)
	assert.Equal(t, "refs/heads/dev", extended[0].Ref)
}

func TestPipelineRunDataSource_ReadSparseRunYieldsEmptyValues(t *testing.T) {
	resp := pipelineRunFieldsRead(t, `{"id": 129, "state": "inProgress"}`, nil)

	var s string
	var n int64
	var list []string
	var m map[string]string
	var anyMap map[string]struct{}

	pipelineRunFieldsGet(t, resp, "pipeline_name", &s)
	assert.Empty(t, s)
	pipelineRunFieldsGet(t, resp, "pipeline_revision", &n)
	assert.Zero(t, n)
	pipelineRunFieldsGet(t, resp, "web_url", &s)
	assert.Empty(t, s)
	pipelineRunFieldsGet(t, resp, "pipeline_web_url", &s)
	assert.Empty(t, s)
	pipelineRunFieldsGet(t, resp, "final_yaml", &s)
	assert.Empty(t, s)
	pipelineRunFieldsGet(t, resp, "tags", &list)
	assert.Empty(t, list)
	pipelineRunFieldsGet(t, resp, "template_parameters", &m)
	assert.Empty(t, m)
	for _, attr := range []string{"variables", "resources_repositories", "resources_pipelines", "resources_containers", "resources_builds"} {
		pipelineRunFieldsGet(t, resp, attr, &anyMap)
		assert.Empty(t, anyMap, attr)
	}

	var details *struct {
		URL string `tfsdk:"expanded_yaml_url"`
	}
	d := resp.State.GetAttribute(context.Background(), pipelineRunFieldsPath("yaml_details"), &details)
	require.False(t, d.HasError(), "%v", d)
	assert.Nil(t, details, "yaml_details is null when the service returns none")
}

func TestPipelineRunDataSource_ReadYamlDetailsWithoutRootFileKeepsRootNull(t *testing.T) {
	resp := pipelineRunFieldsRead(t, `{"id": 129, "yamlDetails": {"expandedYamlUrl": "u"}}`, nil)

	var s string
	pipelineRunFieldsGet(t, resp, "yaml_details.expanded_yaml_url", &s)
	assert.Equal(t, "u", s)
	var root *struct {
		File string `tfsdk:"yaml_file"`
	}
	d := resp.State.GetAttribute(context.Background(), pipelineRunFieldsPath("yaml_details.root_yaml_file"), &root)
	require.False(t, d.HasError(), "%v", d)
	assert.Nil(t, root)
	var tpl []struct{}
	pipelineRunFieldsGet(t, resp, "yaml_details.included_templates", &tpl)
	assert.Empty(t, tpl)
}

func TestPipelineRunDataSource_ReadErrorIsReturned(t *testing.T) {
	resp := pipelineRunFieldsRead(t, "", errors.New("boom"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestPipelineRunDataSource_SchemaExposesTheRunFields(t *testing.T) {
	ds := plpkg.NewPipelineRunDataSource()
	var sr datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &sr)
	for _, name := range []string{
		"final_yaml", "pipeline_name", "pipeline_folder", "pipeline_revision", "pipeline_web_url", "web_url",
		"tags", "template_parameters", "variables", "resources_repositories", "resources_pipelines",
		"resources_containers", "resources_builds", "yaml_details",
	} {
		a, ok := sr.Schema.Attributes[name]
		require.True(t, ok, name)
		assert.True(t, a.IsComputed(), name)
		assert.False(t, a.IsOptional() || a.IsRequired(), name)
	}
}

// pipelineRunFieldsPath turns "a.b.c" into an attribute path.
func pipelineRunFieldsPath(dotted string) path.Path {
	var p path.Path
	for i, part := range strings.Split(dotted, ".") {
		if i == 0 {
			p = path.Root(part)
		} else {
			p = p.AtName(part)
		}
	}
	return p
}
