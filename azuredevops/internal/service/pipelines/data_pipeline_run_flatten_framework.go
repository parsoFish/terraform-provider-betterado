package pipelines

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"
)

type pipelineRunVariableModel struct {
	IsSecret bool   `tfsdk:"is_secret"`
	Value    string `tfsdk:"value"`
}

type pipelineRunRepositoryModel struct {
	RefName            string `tfsdk:"ref_name"`
	Version            string `tfsdk:"version"`
	RepositoryID       string `tfsdk:"repository_id"`
	RepositoryFullName string `tfsdk:"repository_full_name"`
	RepositoryType     string `tfsdk:"repository_type"`
}

type pipelineRunPipelineResourceModel struct {
	PipelineID       int64  `tfsdk:"pipeline_id"`
	PipelineName     string `tfsdk:"pipeline_name"`
	PipelineFolder   string `tfsdk:"pipeline_folder"`
	PipelineRevision int64  `tfsdk:"pipeline_revision"`
	Version          string `tfsdk:"version"`
}

type pipelineRunContainerModel struct {
	Image           string            `tfsdk:"image"`
	Options         string            `tfsdk:"options"`
	MapDockerSocket bool              `tfsdk:"map_docker_socket"`
	Environment     map[string]string `tfsdk:"environment"`
	Ports           []string          `tfsdk:"ports"`
	Volumes         []string          `tfsdk:"volumes"`
}

type pipelineRunBuildResourceModel struct {
	Type                     string `tfsdk:"type"`
	VersionID                string `tfsdk:"version_id"`
	VersionName              string `tfsdk:"version_name"`
	ArtifactSourceVersionURL string `tfsdk:"artifact_source_version_url"`
}

type pipelineRunYamlFileModel struct {
	Ref       string `tfsdk:"ref"`
	YamlFile  string `tfsdk:"yaml_file"`
	RepoAlias string `tfsdk:"repo_alias"`
}

type pipelineRunYamlDetailsModel struct {
	ExpandedYamlURL   string                     `tfsdk:"expanded_yaml_url"`
	RootYamlFile      *pipelineRunYamlFileModel  `tfsdk:"root_yaml_file"`
	IncludedTemplates []pipelineRunYamlFileModel `tfsdk:"included_templates"`
	ExtendedTemplates []pipelineRunYamlFileModel `tfsdk:"extended_templates"`
}

func pipelineRunStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func pipelineRunInt(i *int) int64 {
	if i == nil {
		return 0
	}
	return int64(*i)
}

func pipelineRunBool(b *bool) bool {
	return b != nil && *b
}

// pipelineRunWebLink returns _links[name].href, or "" when the link is absent.
// The service returns _links as a JSON object, which the SDK decodes into interface{}.
func pipelineRunWebLink(links interface{}, name string) string {
	m, ok := links.(map[string]interface{})
	if !ok {
		return ""
	}
	entry, ok := m[name].(map[string]interface{})
	if !ok {
		return ""
	}
	href, _ := entry["href"].(string)
	return href
}

// pipelineRunSortedKeys returns the keys of m in order, so the flattened result never depends on map order.
func pipelineRunSortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func pipelineRunTemplateParameters(in *map[string]interface{}) (map[string]string, error) {
	out := map[string]string{}
	if in == nil {
		return out, nil
	}
	for _, k := range pipelineRunSortedKeys(*in) {
		switch v := (*in)[k].(type) {
		case string:
			out[k] = v
		default:
			encoded, err := json.Marshal(v)
			if err != nil {
				return nil, fmt.Errorf("encoding template parameter %q: %w", k, err)
			}
			out[k] = string(encoded)
		}
	}
	return out, nil
}

func pipelineRunYamlFile(f *adoPipelines.YamlFileDetails) pipelineRunYamlFileModel {
	return pipelineRunYamlFileModel{Ref: pipelineRunStr(f.Ref), YamlFile: pipelineRunStr(f.YamlFile), RepoAlias: pipelineRunStr(f.RepoAlias)}
}

func pipelineRunYamlFiles(in *[]adoPipelines.YamlFileDetails) []pipelineRunYamlFileModel {
	out := []pipelineRunYamlFileModel{}
	if in == nil {
		return out
	}
	for i := range *in {
		out = append(out, pipelineRunYamlFile(&(*in)[i]))
	}
	return out
}

// pipelineRunElemType returns the element type of a computed collection attribute, so the
// flatten code and the schema cannot drift apart.
func pipelineRunElemType(name string) attr.Type {
	t := pipelineRunExtraAttributes()[name].GetType()
	switch c := t.(type) {
	case types.MapType:
		return c.ElemType
	case types.ListType:
		return c.ElemType
	}
	return t
}

// flattenPipelineRunExtras fills the attributes added after the first release of the data source.
func flattenPipelineRunExtras(ctx context.Context, r *adoPipelines.Run, model *pipelineRunDataModel) diag.Diagnostics {
	var diags diag.Diagnostics
	add := func(d diag.Diagnostics) { diags.Append(d...) }

	model.FinalYaml = types.StringValue(pipelineRunStr(r.FinalYaml))
	model.WebURL = types.StringValue(pipelineRunWebLink(r.Links, "web"))
	model.PipelineWebURL = types.StringValue(pipelineRunWebLink(r.Links, "pipeline.web"))

	model.PipelineName = types.StringValue("")
	model.PipelineFolder = types.StringValue("")
	model.PipelineRevision = types.Int64Value(0)
	if r.Pipeline != nil {
		model.PipelineName = types.StringValue(pipelineRunStr(r.Pipeline.Name))
		model.PipelineFolder = types.StringValue(pipelineRunStr(r.Pipeline.Folder))
		model.PipelineRevision = types.Int64Value(pipelineRunInt(r.Pipeline.Revision))
	}

	tags := []string{}
	if r.Tags != nil {
		tags = append(tags, *r.Tags...)
	}
	var d diag.Diagnostics
	model.Tags, d = types.ListValueFrom(ctx, types.StringType, tags)
	add(d)

	params, err := pipelineRunTemplateParameters(r.TemplateParameters)
	if err != nil {
		diags.AddError("Error reading pipeline run", err.Error())
		return diags
	}
	model.TemplateParameters, d = types.MapValueFrom(ctx, types.StringType, params)
	add(d)

	variables := map[string]pipelineRunVariableModel{}
	if r.Variables != nil {
		for k, v := range *r.Variables {
			variables[k] = pipelineRunVariableModel{IsSecret: pipelineRunBool(v.IsSecret), Value: pipelineRunStr(v.Value)}
		}
	}
	model.Variables, d = types.MapValueFrom(ctx, pipelineRunElemType("variables"), variables)
	add(d)

	repos := map[string]pipelineRunRepositoryModel{}
	pipes := map[string]pipelineRunPipelineResourceModel{}
	containers := map[string]pipelineRunContainerModel{}
	builds := map[string]pipelineRunBuildResourceModel{}
	if res := r.Resources; res != nil {
		if res.Repositories != nil {
			for k, v := range *res.Repositories {
				m := pipelineRunRepositoryModel{RefName: pipelineRunStr(v.RefName), Version: pipelineRunStr(v.Version)}
				if v.Repository != nil {
					m.RepositoryID = pipelineRunStr(v.Repository.Id)
					m.RepositoryFullName = pipelineRunStr(v.Repository.FullName)
					if v.Repository.Type != nil {
						m.RepositoryType = string(*v.Repository.Type)
					}
				}
				repos[k] = m
			}
		}
		if res.Pipelines != nil {
			for k, v := range *res.Pipelines {
				m := pipelineRunPipelineResourceModel{Version: pipelineRunStr(v.Version)}
				if p := v.Pipeline; p != nil {
					m.PipelineID = pipelineRunInt(p.Id)
					m.PipelineName = pipelineRunStr(p.Name)
					m.PipelineFolder = pipelineRunStr(p.Folder)
					m.PipelineRevision = pipelineRunInt(p.Revision)
				}
				pipes[k] = m
			}
		}
		if res.Containers != nil {
			for k, v := range *res.Containers {
				m := pipelineRunContainerModel{Environment: map[string]string{}, Ports: []string{}, Volumes: []string{}}
				if c := v.Container; c != nil {
					m.Image = pipelineRunStr(c.Image)
					m.Options = pipelineRunStr(c.Options)
					m.MapDockerSocket = pipelineRunBool(c.MapDockerSocket)
					if c.Environment != nil {
						for ek, ev := range *c.Environment {
							m.Environment[ek] = ev
						}
					}
					if c.Ports != nil {
						m.Ports = append(m.Ports, *c.Ports...)
					}
					if c.Volumes != nil {
						m.Volumes = append(m.Volumes, *c.Volumes...)
					}
				}
				containers[k] = m
			}
		}
		if res.Builds != nil {
			for k, v := range *res.Builds {
				builds[k] = pipelineRunBuildResourceModel{
					Type:                     pipelineRunStr(v.Type),
					VersionID:                pipelineRunStr(v.VersionId),
					VersionName:              pipelineRunStr(v.VersionName),
					ArtifactSourceVersionURL: pipelineRunStr(v.ArtifactSourceVersionUrl),
				}
			}
		}
	}
	model.ResourcesRepositories, d = types.MapValueFrom(ctx, pipelineRunElemType("resources_repositories"), repos)
	add(d)
	model.ResourcesPipelines, d = types.MapValueFrom(ctx, pipelineRunElemType("resources_pipelines"), pipes)
	add(d)
	model.ResourcesContainers, d = types.MapValueFrom(ctx, pipelineRunElemType("resources_containers"), containers)
	add(d)
	model.ResourcesBuilds, d = types.MapValueFrom(ctx, pipelineRunElemType("resources_builds"), builds)
	add(d)

	model.YamlDetails = types.ObjectNull(pipelineRunExtraAttributes()["yaml_details"].GetType().(types.ObjectType).AttrTypes)
	if y := r.YamlDetails; y != nil {
		details := pipelineRunYamlDetailsModel{
			ExpandedYamlURL:   pipelineRunStr(y.ExpandedYamlUrl),
			IncludedTemplates: pipelineRunYamlFiles(y.IncludedTemplates),
			ExtendedTemplates: pipelineRunYamlFiles(y.ExtendedTemplates),
		}
		if y.RootYamlFile != nil {
			root := pipelineRunYamlFile(y.RootYamlFile)
			details.RootYamlFile = &root
		}
		model.YamlDetails, d = types.ObjectValueFrom(ctx, pipelineRunExtraAttributes()["yaml_details"].GetType().(types.ObjectType).AttrTypes, details)
		add(d)
	}
	return diags
}
