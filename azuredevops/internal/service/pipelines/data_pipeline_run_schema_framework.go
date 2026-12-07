package pipelines

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// pipelineRunExtraAttributes returns the computed attributes of the run data source
// beyond the original id/name/state/result/dates set. Every one is read-only.
func pipelineRunExtraAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"final_yaml": schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "The fully expanded YAML the run executed. The service populates it only for preview runs, so it is empty for an ordinary run; `yaml_details.expanded_yaml_url` locates the expanded YAML of a real run.",
		},
		"pipeline_name": schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "The name of the pipeline the run belongs to.",
		},
		"pipeline_folder": schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "The folder of the pipeline the run belongs to.",
		},
		"pipeline_revision": schema.Int64Attribute{
			Computed:            true,
			MarkdownDescription: "The revision of the pipeline the run executed against.",
		},
		"pipeline_web_url": schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "The portal URL of the pipeline the run belongs to.",
		},
		"web_url": schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "The portal URL of the run.",
		},
		"tags": schema.ListAttribute{
			Computed:            true,
			ElementType:         types.StringType,
			MarkdownDescription: "The tags of the run.",
		},
		"template_parameters": schema.MapAttribute{
			Computed:            true,
			ElementType:         types.StringType,
			MarkdownDescription: "The template parameters the run was queued with. A parameter whose value is not a string is returned as its JSON encoding.",
		},
		"variables": schema.MapNestedAttribute{
			Computed:            true,
			MarkdownDescription: "The variables of the run, keyed by variable name. The service does not return a secret variable of a run (observed live), but a secret it does return has its value masked.",
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"is_secret": schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the variable is a secret."},
					"value":     schema.StringAttribute{Computed: true, Sensitive: true, MarkdownDescription: "The variable value (masked by the service for a secret)."},
				},
			},
		},
		"resources_repositories": schema.MapNestedAttribute{
			Computed:            true,
			MarkdownDescription: "The repository resources of the run, keyed by resource alias (`self` is always present).",
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"ref_name":             schema.StringAttribute{Computed: true, MarkdownDescription: "The ref the run resolved."},
					"version":              schema.StringAttribute{Computed: true, MarkdownDescription: "The resolved version (commit)."},
					"repository_id":        schema.StringAttribute{Computed: true, MarkdownDescription: "The ID of the repository."},
					"repository_full_name": schema.StringAttribute{Computed: true, MarkdownDescription: "The full name of the repository."},
					"repository_type":      schema.StringAttribute{Computed: true, MarkdownDescription: "The repository type, for example `azureReposGit`."},
				},
			},
		},
		"resources_pipelines": schema.MapNestedAttribute{
			Computed:            true,
			MarkdownDescription: "The pipeline resources consumed by the run, keyed by resource alias.",
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"pipeline_id":       schema.Int64Attribute{Computed: true, MarkdownDescription: "The ID of the consumed pipeline."},
					"pipeline_name":     schema.StringAttribute{Computed: true, MarkdownDescription: "The name of the consumed pipeline."},
					"pipeline_folder":   schema.StringAttribute{Computed: true, MarkdownDescription: "The folder of the consumed pipeline."},
					"pipeline_revision": schema.Int64Attribute{Computed: true, MarkdownDescription: "The revision of the consumed pipeline."},
					"version":           schema.StringAttribute{Computed: true, MarkdownDescription: "The version (run) consumed."},
				},
			},
		},
		"resources_containers": schema.MapNestedAttribute{
			Computed:            true,
			MarkdownDescription: "The container resources used by the run, keyed by resource alias.",
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"image":             schema.StringAttribute{Computed: true, MarkdownDescription: "The container image."},
					"options":           schema.StringAttribute{Computed: true, MarkdownDescription: "The container create options."},
					"map_docker_socket": schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the Docker socket is mapped into the container."},
					"environment":       schema.MapAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "The container environment variables."},
					"ports":             schema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "The exposed ports."},
					"volumes":           schema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "The mounted volumes."},
				},
			},
		},
		"resources_builds": schema.MapNestedAttribute{
			Computed:            true,
			MarkdownDescription: "The external build resources of the run, keyed by resource alias.",
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"type":                        schema.StringAttribute{Computed: true, MarkdownDescription: "The build resource type."},
					"version_id":                  schema.StringAttribute{Computed: true, MarkdownDescription: "The ID of the consumed build version."},
					"version_name":                schema.StringAttribute{Computed: true, MarkdownDescription: "The name of the consumed build version."},
					"artifact_source_version_url": schema.StringAttribute{Computed: true, MarkdownDescription: "The URL of the artifact source version."},
				},
			},
		},
		"yaml_details": schema.SingleNestedAttribute{
			Computed:            true,
			MarkdownDescription: "The YAML files the run used. Null when the service returns no YAML details.",
			Attributes: map[string]schema.Attribute{
				"expanded_yaml_url":  schema.StringAttribute{Computed: true, MarkdownDescription: "The URL of the expanded YAML of the run."},
				"root_yaml_file":     pipelineRunYamlFileAttribute("The root YAML file of the run."),
				"included_templates": pipelineRunYamlFilesAttribute("The templates the run included."),
				"extended_templates": pipelineRunYamlFilesAttribute("The templates the run extended."),
			},
		},
	}
}

func pipelineRunYamlFileFields() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"ref":        schema.StringAttribute{Computed: true, MarkdownDescription: "The ref the file was read from."},
		"yaml_file":  schema.StringAttribute{Computed: true, MarkdownDescription: "The path of the YAML file."},
		"repo_alias": schema.StringAttribute{Computed: true, MarkdownDescription: "The alias of the repository holding the file."},
	}
}

func pipelineRunYamlFileAttribute(desc string) schema.Attribute {
	return schema.SingleNestedAttribute{Computed: true, MarkdownDescription: desc, Attributes: pipelineRunYamlFileFields()}
}

func pipelineRunYamlFilesAttribute(desc string) schema.Attribute {
	return schema.ListNestedAttribute{
		Computed:            true,
		MarkdownDescription: desc,
		NestedObject:        schema.NestedAttributeObject{Attributes: pipelineRunYamlFileFields()},
	}
}
