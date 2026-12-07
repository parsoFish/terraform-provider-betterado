package advancedsecurity

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// advsecConfigureDataSource returns the provider data of a data source, or nil
// when the provider is not configured yet.
func advsecConfigureDataSource(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) *client.AggregatedClient {
	if req.ProviderData == nil {
		return nil
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return nil
	}
	return c
}

// advsecScopeDataSourceAttributes are the attributes the organisation and the
// project data sources share; each adds its own identifying ones.
func advsecScopeDataSourceAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"enable_secret_protection_on_create": schema.BoolAttribute{Computed: true, Description: "Whether Secret Protection is enabled on repositories created from now on."},
		"enable_code_security_on_create":     schema.BoolAttribute{Computed: true, Description: "Whether Code Security is enabled on repositories created from now on."},
		"is_bundled_sku":                     schema.BoolAttribute{Computed: true, Description: "Whether the organisation uses the bundled Advanced Security SKU."},
		"repositories": schema.ListNestedAttribute{
			Computed:    true,
			Description: "The Advanced Security status of the repositories in the scope, ordered by project and repository ID.",
			NestedObject: schema.NestedAttributeObject{
				Attributes: advsecRepositoryDataSourceAttributes(),
			},
		},
	}
}

func advsecRepositoryDataSourceAttributes() map[string]schema.Attribute {
	str := func(d string) schema.Attribute { return schema.StringAttribute{Computed: true, Description: d} }
	flag := func(d string) schema.Attribute { return schema.BoolAttribute{Computed: true, Description: d} }
	return map[string]schema.Attribute{
		"project_id":                            str("The ID of the project of the repository."),
		"repository_id":                         str("The ID of the repository."),
		"is_bundled_sku":                        flag("Whether the organisation uses the bundled Advanced Security SKU."),
		"secret_protection_enabled":             flag("Whether Secret Protection is enabled."),
		"secret_protection_last_changed_date":   str("When the Secret Protection status was last changed, as an RFC 3339 timestamp."),
		"secret_protection_changed_by":          str("The ID of the identity that last changed the Secret Protection status."),
		"code_security_enabled":                 flag("Whether Code Security is enabled."),
		"code_security_last_changed_date":       str("When the Code Security status was last changed, as an RFC 3339 timestamp."),
		"code_security_changed_by":              str("The ID of the identity that last changed the Code Security status."),
		"dependabot_enabled":                    flag("Whether Dependabot alerts are enabled."),
		"dependency_scanning_injection_enabled": flag("Whether the dependency scanning task is injected into pipelines."),
		"codeql_enabled":                        flag("Whether CodeQL default setup is used."),
		"autofix_enabled":                       flag("Whether Copilot Autofix is enabled."),
		"malware_alerts_enabled":                flag("Whether alerts are raised for malware in dependencies."),
	}
}

func advsecPathProjectID() path.Path    { return path.Root("project_id") }
func advsecPathRepositoryID() path.Path { return path.Root("repository_id") }
