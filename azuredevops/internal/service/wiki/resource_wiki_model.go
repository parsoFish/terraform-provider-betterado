package wiki

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// wikiModel is the Terraform model shared by the betterado_wiki resource and
// the betterado_wiki data source.
type wikiModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Type         types.String `tfsdk:"type"`
	ProjectID    types.String `tfsdk:"project_id"`
	MappedPath   types.String `tfsdk:"mapped_path"`
	RepositoryID types.String `tfsdk:"repository_id"`
	Version      types.String `tfsdk:"version"`
	Versions     types.List   `tfsdk:"versions"`
	RemoteURL    types.String `tfsdk:"remote_url"`
	URL          types.String `tfsdk:"url"`
	IsDisabled   types.Bool   `tfsdk:"is_disabled"`
	Properties   types.Map    `tfsdk:"properties"`
}

// flattenWiki maps an API wiki response into the model. Every attribute the
// resource reports is set, so the result never contains an unknown value.
func flattenWiki(w *azwiki.WikiV2, model *wikiModel) {
	if w.Id != nil {
		model.ID = types.StringValue(w.Id.String())
	}
	if w.Name != nil {
		model.Name = types.StringValue(*w.Name)
	}
	if w.Type != nil {
		model.Type = types.StringValue(string(*w.Type))
	}
	if w.ProjectId != nil {
		model.ProjectID = types.StringValue(w.ProjectId.String())
	}
	model.MappedPath = types.StringValue(derefString(w.MappedPath))
	model.RemoteURL = types.StringValue(derefString(w.RemoteUrl))
	model.URL = types.StringValue(derefString(w.Url))
	if w.RepositoryId != nil {
		model.RepositoryID = types.StringValue(w.RepositoryId.String())
	} else {
		model.RepositoryID = types.StringValue("")
	}
	model.IsDisabled = types.BoolValue(w.IsDisabled != nil && *w.IsDisabled)

	versions := versionNames(w.Versions)
	elems := make([]attr.Value, 0, len(versions))
	for _, v := range versions {
		elems = append(elems, types.StringValue(v))
	}
	model.Versions = types.ListValueMust(types.StringType, elems)
	if len(versions) > 0 {
		model.Version = types.StringValue(versions[0])
	} else {
		model.Version = types.StringValue("")
	}

	props := map[string]attr.Value{}
	if w.Properties != nil {
		for k, v := range *w.Properties {
			props[k] = types.StringValue(v)
		}
	}
	model.Properties = types.MapValueMust(types.StringType, props)
}

// versionNames returns the version (branch) names of a wiki in server order,
// skipping descriptors that carry no version.
func versionNames(vs *[]git.GitVersionDescriptor) []string {
	if vs == nil {
		return nil
	}
	names := make([]string, 0, len(*vs))
	for _, v := range *vs {
		if v.Version != nil && *v.Version != "" {
			names = append(names, *v.Version)
		}
	}
	return names
}

// versionDescriptors converts branch names into the descriptors the wiki API takes.
func versionDescriptors(names []string) []git.GitVersionDescriptor {
	out := make([]git.GitVersionDescriptor, 0, len(names))
	for _, n := range names {
		out = append(out, git.GitVersionDescriptor{Version: converter.String(n)})
	}
	return out
}

// desiredVersions returns the branch names a plan asks for: versions when it is
// known and non-empty, otherwise the single version. A nil result means the
// plan names no version (project wikis, or values not yet known).
func desiredVersions(m *wikiModel) []string {
	if !m.Versions.IsNull() && !m.Versions.IsUnknown() {
		names := make([]string, 0, len(m.Versions.Elements()))
		for _, e := range m.Versions.Elements() {
			if s, ok := e.(types.String); ok && !s.IsNull() && !s.IsUnknown() && s.ValueString() != "" {
				names = append(names, s.ValueString())
			}
		}
		if len(names) > 0 {
			return names
		}
	}
	if !m.Version.IsNull() && !m.Version.IsUnknown() && m.Version.ValueString() != "" {
		return []string{m.Version.ValueString()}
	}
	return nil
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
