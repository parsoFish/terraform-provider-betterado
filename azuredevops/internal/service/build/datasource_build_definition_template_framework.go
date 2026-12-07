package build

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = &BuildDefinitionTemplateDataSource{}
	_ datasource.DataSourceWithConfigure        = &BuildDefinitionTemplateDataSource{}
	_ datasource.DataSourceWithConfigValidators = &BuildDefinitionTemplateDataSource{}
)

// BuildDefinitionTemplateDataSource is the framework data source for betterado_build_definition_template.
// It reads a built-in or custom template by ID (GetTemplate) or by name (GetTemplates).
type BuildDefinitionTemplateDataSource struct {
	client *client.AggregatedClient
}

// NewBuildDefinitionTemplateDataSource returns a new framework datasource.DataSource for betterado_build_definition_template.
func NewBuildDefinitionTemplateDataSource() datasource.DataSource {
	return &BuildDefinitionTemplateDataSource{}
}

func (d *BuildDefinitionTemplateDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_definition_template"
}

func (d *BuildDefinitionTemplateDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads a built-in or custom build definition template of a project, by `id` or by `name`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the template, for example `blank` or `vsBuild`. Exactly one of `id` and `name` must be set.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the template. Exactly one of `id` and `name` must be set.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"description":          schema.StringAttribute{Computed: true, Description: "The description of the template."},
			"category":             schema.StringAttribute{Computed: true, Description: "The category the template is listed under."},
			"default_hosted_queue": schema.StringAttribute{Computed: true, Description: "The name of the hosted agent queue the template uses by default."},
			"icon_task_id":         schema.StringAttribute{Computed: true, Description: "The ID of the task whose icon is shown for the template."},
			"icons":                schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "The icon links of the template, by content type."},
			"can_delete":           schema.BoolAttribute{Computed: true, Description: "Whether the template can be deleted. `false` for the built-in templates."},
			"template":             schema.StringAttribute{Computed: true, Description: "The build definition the template starts new definitions from, as a JSON object."},
		},
	}
}

func (d *BuildDefinitionTemplateDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *BuildDefinitionTemplateDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("betterado_build_definition_template: expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *BuildDefinitionTemplateDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_definition_template Read: provider client not configured")
		return
	}
	var model buildDefinitionTemplateModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := model.ProjectID.ValueString()

	var found *build.BuildDefinitionTemplate
	if !model.ID.IsNull() {
		got, err := d.client.BuildClient.GetTemplate(ctx, build.GetTemplateArgs{
			Project:    converter.String(project),
			TemplateId: converter.String(model.ID.ValueString()),
		})
		if err != nil {
			if buildDefinitionTemplateMissing(err) {
				resp.Diagnostics.AddError("Build definition template not found",
					fmt.Sprintf("Project %q has no template with ID %q.", project, model.ID.ValueString()))
				return
			}
			resp.Diagnostics.AddError("Error reading build definition template", err.Error())
			return
		}
		found = got
	} else {
		list, err := d.client.BuildClient.GetTemplates(ctx, build.GetTemplatesArgs{Project: converter.String(project)})
		if err != nil {
			resp.Diagnostics.AddError("Error reading build definition templates", err.Error())
			return
		}
		var matches []build.BuildDefinitionTemplate
		if list != nil {
			for _, t := range *list {
				if t.Name != nil && *t.Name == model.Name.ValueString() {
					matches = append(matches, t)
				}
			}
		}
		switch len(matches) {
		case 0:
			resp.Diagnostics.AddError("Build definition template not found",
				fmt.Sprintf("Project %q has no template named %q.", project, model.Name.ValueString()))
			return
		case 1:
			found = &matches[0]
		default:
			resp.Diagnostics.AddError("Build definition template name is ambiguous",
				fmt.Sprintf("Project %q has %d templates named %q; look it up by id.", project, len(matches), model.Name.ValueString()))
			return
		}
	}
	if found == nil {
		resp.Diagnostics.AddError("Error reading build definition template", "the API returned no template")
		return
	}

	body, err := buildDefinitionTemplateBodyJSON(found)
	if err != nil {
		resp.Diagnostics.AddError("Error reading build definition template", err.Error())
		return
	}
	if err := buildDefinitionTemplateFlatten(found, &model); err != nil {
		resp.Diagnostics.AddError("Error reading build definition template", err.Error())
		return
	}
	model.Template = types.StringValue(body)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
