package wiki

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// uuidPattern is the canonical 8-4-4-4-12 hexadecimal UUID form the wiki API takes.
var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// uuidValidator rejects a value that is not a canonical UUID at plan time.
func uuidValidator() validator.String {
	return validate.UUIDStringCanonical()
}

// nonBlankValidator rejects an empty or whitespace-only value.
func nonBlankValidator() validator.String {
	return stringvalidator.RegexMatches(regexp.MustCompile(`\S`), "must not be empty or blank")
}

// ConfigValidators enforces the codeWiki / projectWiki attribute rules at plan
// time instead of surfacing them as API errors during apply.
func (r *WikiResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.Conflicting(path.MatchRoot("version"), path.MatchRoot("versions")),
		wikiTypeValidator{},
	}
}

// wikiTypeValidator checks that a codeWiki names its repository, mapped path
// and version, and that a projectWiki names none of them (the API ignores them
// for project wikis, so a configured value could never be read back).
type wikiTypeValidator struct{}

func (wikiTypeValidator) Description(_ context.Context) string {
	return "type = codeWiki requires repository_id, mapped_path and version (or versions); type = projectWiki forbids them"
}

func (v wikiTypeValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (wikiTypeValidator) ValidateResource(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var wikiType types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("type"), &wikiType)...)
	if resp.Diagnostics.HasError() || wikiType.IsNull() || wikiType.IsUnknown() {
		return
	}

	var repositoryID, mappedPath, version types.String
	var versions types.List
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("repository_id"), &repositoryID)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("mapped_path"), &mappedPath)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("version"), &version)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("versions"), &versions)...)
	if resp.Diagnostics.HasError() {
		return
	}

	switch azwiki.WikiType(wikiType.ValueString()) {
	case azwiki.WikiTypeValues.CodeWiki:
		if !stringSet(repositoryID) {
			resp.Diagnostics.AddAttributeError(path.Root("repository_id"),
				"Missing repository_id", "repository_id is required when type is \"codeWiki\".")
		}
		if !stringSet(mappedPath) {
			resp.Diagnostics.AddAttributeError(path.Root("mapped_path"),
				"Missing mapped_path", "mapped_path is required when type is \"codeWiki\".")
		}
		if !stringSet(version) && !listSet(versions) {
			resp.Diagnostics.AddAttributeError(path.Root("version"),
				"Missing version", "version (or versions) is required when type is \"codeWiki\".")
		}
	case azwiki.WikiTypeValues.ProjectWiki:
		for name, set := range map[string]bool{
			"repository_id": !repositoryID.IsNull() && !repositoryID.IsUnknown() && repositoryID.ValueString() != "",
			"mapped_path":   !mappedPath.IsNull() && !mappedPath.IsUnknown() && mappedPath.ValueString() != "",
			"version":       !version.IsNull() && !version.IsUnknown() && version.ValueString() != "",
			"versions":      !versions.IsNull() && !versions.IsUnknown() && len(versions.Elements()) > 0,
		} {
			if set {
				resp.Diagnostics.AddAttributeError(path.Root(name),
					"Attribute not allowed for a project wiki",
					name+" can only be set when type is \"codeWiki\"; the API ignores it for a projectWiki.")
			}
		}
	}
}

// stringSet reports whether a string is configured to a non-empty value. An
// unknown value counts as set: it is resolved at apply time.
func stringSet(s types.String) bool {
	if s.IsUnknown() {
		return true
	}
	return !s.IsNull() && s.ValueString() != ""
}

// listSet reports whether a list is configured with at least one element or is unknown.
func listSet(l types.List) bool {
	if l.IsUnknown() {
		return true
	}
	return !l.IsNull() && len(l.Elements()) > 0
}
