package pipelines

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ConfigValidators makes the rules the service enforces at create time fail at plan time.
func (r *PipelineResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{pipelineYAMLConfigValidator{}}
}

// pipelineYAMLConfigValidator requires, for a yaml pipeline, the YAML file path and the repository
// that holds it (an id or a full name).
type pipelineYAMLConfigValidator struct{}

func (pipelineYAMLConfigValidator) Description(_ context.Context) string {
	return "a yaml pipeline requires yaml_path and one of repo_id or repo_name"
}

func (v pipelineYAMLConfigValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (pipelineYAMLConfigValidator) ValidateResource(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var configType, yamlPath, repoID, repoName types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("configuration_type"), &configType)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("yaml_path"), &yamlPath)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("repo_id"), &repoID)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("repo_name"), &repoName)...)
	if resp.Diagnostics.HasError() || configType.IsUnknown() {
		return
	}
	// An unset type defaults to yaml.
	if !configType.IsNull() && configType.ValueString() != pipelineConfigurationTypeYAML {
		return
	}

	if yamlPath.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("yaml_path"), "Missing yaml_path",
			"yaml_path is required when configuration_type is \"yaml\".")
	}
	if repoID.IsNull() && repoName.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("repo_id"), "Missing repository",
			"One of repo_id or repo_name is required when configuration_type is \"yaml\".")
	}
}
