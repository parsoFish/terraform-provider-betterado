package git

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/gittemplates"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &gitTemplatesDataSource{}
	_ datasource.DataSourceWithConfigure = &gitTemplatesDataSource{}
)

// NewGitTemplatesDataSource returns the betterado_git_templates data source.
func NewGitTemplatesDataSource() datasource.DataSource {
	return &gitTemplatesDataSource{}
}

// gitTemplatesDataSource lists the gitignore and readme templates a project offers.
type gitTemplatesDataSource struct {
	client *client.AggregatedClient
}

type gitTemplatesDataModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Type      types.String `tfsdk:"type"`
	Templates types.List   `tfsdk:"templates"`
}

var gitTemplateAttrTypes = map[string]attr.Type{
	"name": types.StringType,
	"type": types.StringType,
}

func (d *gitTemplatesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_templates"
}

func (d *gitTemplatesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the gitignore and readme templates that can be used to initialise a Git repository.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the project the catalogue was read from, with the type filter appended when one is set.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"type": schema.StringAttribute{
				Optional:    true,
				Description: "Return only templates of this type, for example `gitignore` or `readme`. The match ignores case.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"templates": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The templates, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{Computed: true, Description: "The name of the template, for example `Go.gitignore`."},
						"type": schema.StringAttribute{Computed: true, Description: "The type of the template: `gitignore` or `readme`."},
					},
				},
			},
		},
	}
}

func (d *gitTemplatesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := gitListingConfigure(req)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *gitTemplatesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		gitListingNotConfigured(&resp.Diagnostics)
		return
	}
	var config gitTemplatesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := config.ProjectID.ValueString()
	templates, err := d.client.GitTemplatesClient.GetTemplates(ctx, gittemplates.GetTemplatesArgs{Project: &project})
	if err != nil {
		resp.Diagnostics.AddError("Error listing Git templates", fmt.Sprintf("Listing templates of project %q failed: %v", project, err))
		return
	}

	typeFilter := ""
	if !config.Type.IsNull() && !config.Type.IsUnknown() {
		typeFilter = config.Type.ValueString()
	}
	list, diags := flattenGitTemplates(templates, typeFilter)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := project
	if typeFilter != "" {
		id = project + "/" + strings.ToLower(typeFilter)
	}
	state := gitTemplatesDataModel{
		ID:        types.StringValue(id),
		ProjectID: config.ProjectID,
		Type:      config.Type,
		Templates: list,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// flattenGitTemplates maps the catalogue to the nested list, keeping only entries of
// the given type (case-insensitively) when typeFilter is not empty.
func flattenGitTemplates(templates *[]git.GitTemplate, typeFilter string) (types.List, diag.Diagnostics) {
	values := make([]attr.Value, 0)
	if templates != nil {
		for _, tmpl := range *templates {
			kind := converter.ToString(tmpl.Type, "")
			if typeFilter != "" && !strings.EqualFold(kind, typeFilter) {
				continue
			}
			values = append(values, types.ObjectValueMust(gitTemplateAttrTypes, map[string]attr.Value{
				"name": types.StringValue(converter.ToString(tmpl.Name, "")),
				"type": types.StringValue(kind),
			}))
		}
	}
	return types.ListValue(types.ObjectType{AttrTypes: gitTemplateAttrTypes}, values)
}
