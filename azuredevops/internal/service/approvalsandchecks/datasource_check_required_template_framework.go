package approvalsandchecks

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

var (
	_ datasource.DataSource                     = (*RequiredTemplateDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*RequiredTemplateDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*RequiredTemplateDataSource)(nil)
)

// RequiredTemplateDataSource reads an existing required template check, by its id or by the
// resource it is configured on.
type RequiredTemplateDataSource struct {
	client *client.AggregatedClient
}

func NewRequiredTemplateDataSource() datasource.DataSource {
	return &RequiredTemplateDataSource{}
}

func (d *RequiredTemplateDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_check_required_template"
}

func (d *RequiredTemplateDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = agg
}

func (d *RequiredTemplateDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("target_resource_id")),
		datasourcevalidator.RequiredTogether(path.MatchRoot("target_resource_id"), path.MatchRoot("target_resource_type")),
	}
}

func (d *RequiredTemplateDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Looks up an existing required template check, by its id or by the resource it is configured on.",
		Attributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project that contains the check.",
				Validators:  requiredTemplateProjectIDValidators(),
			},
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The check configuration ID. Exactly one of `id` and `target_resource_id` must be set.",
				Validators:  requiredTemplateDigitsValidators(),
			},
			"target_resource_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the resource the check is configured on. Set together with `target_resource_type` to look the check up by its target.",
				Validators:  requiredTemplateNonBlankValidators(),
			},
			"target_resource_type": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The type of the resource the check is configured on: `endpoint`, `environment`, `queue`, `repository`, `securefile` or `variablegroup`.",
				Validators:  requiredTemplateTargetResourceTypeValidators(),
			},
			"timeout":              schema.Int64Attribute{Computed: true, Description: "How long, in minutes, the check waits before it times out."},
			"version":              schema.Int64Attribute{Computed: true, Description: "The version of the check configuration."},
			"target_resource_name": schema.StringAttribute{Computed: true, Description: "The display name the service gives the target resource."},
			"check_type_name":      schema.StringAttribute{Computed: true, Description: "The name of the check type."},
			"created_by":           schema.StringAttribute{Computed: true, Description: "The display name of the identity that configured the check."},
			"created_on":           schema.StringAttribute{Computed: true, Description: "The time the check was configured (RFC 3339, UTC)."},
			"modified_by":          schema.StringAttribute{Computed: true, Description: "The display name of the identity that last modified the check."},
			"modified_on":          schema.StringAttribute{Computed: true, Description: "The time the check was last modified (RFC 3339, UTC)."},
			"issue": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The error or warning the service reports for the check configuration; null when it reports none.",
				Attributes: map[string]schema.Attribute{
					"type":             schema.StringAttribute{Computed: true, Description: "The severity, `error` or `warning`."},
					"message":          schema.StringAttribute{Computed: true, Description: "A description of the issue."},
					"detailed_message": schema.StringAttribute{Computed: true, Description: "A more detailed description of the issue."},
				},
			},
			"required_template": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The templates a pipeline must extend.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"repository_type": schema.StringAttribute{Computed: true, Description: "The kind of repository holding the template."},
						"repository_name": schema.StringAttribute{Computed: true, Description: "The repository holding the template."},
						"repository_ref":  schema.StringAttribute{Computed: true, Description: "The ref of the repository the template is read from."},
						"template_path":   schema.StringAttribute{Computed: true, Description: "The path of the template in the repository."},
					},
				},
			},
		},
	}
}

type requiredTemplateDataModel struct {
	ID                 types.String `tfsdk:"id"`
	ProjectID          types.String `tfsdk:"project_id"`
	TargetResourceID   types.String `tfsdk:"target_resource_id"`
	TargetResourceType types.String `tfsdk:"target_resource_type"`
	Timeout            types.Int64  `tfsdk:"timeout"`
	Version            types.Int64  `tfsdk:"version"`
	RequiredTemplate   types.List   `tfsdk:"required_template"`
	TargetResourceName types.String `tfsdk:"target_resource_name"`
	CheckTypeName      types.String `tfsdk:"check_type_name"`
	CreatedBy          types.String `tfsdk:"created_by"`
	CreatedOn          types.String `tfsdk:"created_on"`
	ModifiedBy         types.String `tfsdk:"modified_by"`
	ModifiedOn         types.String `tfsdk:"modified_on"`
	Issue              types.Object `tfsdk:"issue"`
}

func (d *RequiredTemplateDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model requiredTemplateDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	check, err := d.find(&model)
	if err != nil {
		resp.Diagnostics.AddError("Error reading required template check", err.Error())
		return
	}
	// The resource model carries the same attributes, so one flatten serves both.
	shared := requiredTemplateModel{ProjectID: model.ProjectID, TargetResourceID: model.TargetResourceID, TargetResourceType: model.TargetResourceType}
	resp.Diagnostics.Append(flattenRequiredTemplateFW(ctx, &shared, check)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out := requiredTemplateDataModel{
		ID: shared.ID, ProjectID: shared.ProjectID, TargetResourceID: shared.TargetResourceID, TargetResourceType: shared.TargetResourceType,
		Timeout: shared.Timeout, Version: shared.Version, RequiredTemplate: shared.RequiredTemplate,
		TargetResourceName: shared.TargetResourceName, CheckTypeName: shared.CheckTypeName,
		CreatedBy: shared.CreatedBy, CreatedOn: shared.CreatedOn, ModifiedBy: shared.ModifiedBy, ModifiedOn: shared.ModifiedOn,
		Issue: shared.Issue,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &out)...)
}

// find fetches the check by id, or by its target resource when no id is given.
func (d *RequiredTemplateDataSource) find(model *requiredTemplateDataModel) (*pipelineschecksextras.CheckConfiguration, error) {
	projectID := model.ProjectID.ValueString()
	if !model.ID.IsNull() && !model.ID.IsUnknown() {
		id, err := strconv.Atoi(model.ID.ValueString())
		if err != nil {
			return nil, fmt.Errorf("check id must be an integer, got %q", model.ID.ValueString())
		}
		check, notFound, err := readCheckFromAPI(d.client, projectID, id)
		if err != nil {
			return nil, err
		}
		if notFound {
			return nil, fmt.Errorf("no check with id %d exists in project %s", id, projectID)
		}
		if !requiredTemplateIsExtendsCheck(check) {
			return nil, fmt.Errorf("check %d is not a required template check", id)
		}
		return check, nil
	}

	resourceID, resourceType := model.TargetResourceID.ValueString(), model.TargetResourceType.ValueString()
	expand := pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings
	checks, err := d.client.PipelinesChecksClientExtras.GetCheckConfigurationsOnResource(d.client.Ctx, pipelineschecksextras.GetCheckConfigurationsOnResourceArgs{
		Project: &projectID, ResourceType: &resourceType, ResourceId: &resourceID, Expand: &expand,
	})
	if err != nil {
		return nil, err
	}
	var found []pipelineschecksextras.CheckConfiguration
	if checks != nil {
		for _, c := range *checks {
			if requiredTemplateIsExtendsCheck(&c) {
				found = append(found, c)
			}
		}
	}
	switch len(found) {
	case 0:
		return nil, fmt.Errorf("no required template check is configured on %s %s in project %s", resourceType, resourceID, projectID)
	case 1:
		return &found[0], nil
	default:
		return nil, fmt.Errorf("%d required template checks are configured on %s %s in project %s; look the check up by id", len(found), resourceType, resourceID, projectID)
	}
}

func requiredTemplateIsExtendsCheck(check *pipelineschecksextras.CheckConfiguration) bool {
	return check != nil && check.Type != nil && check.Type.Id != nil && *check.Type.Id == *approvalAndCheckType.ExtendsCheck.Id
}
