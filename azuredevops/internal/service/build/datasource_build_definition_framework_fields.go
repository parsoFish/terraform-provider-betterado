package build

// datasource_build_definition_framework_fields.go — the lookup by definition ID and the
// service-reported scalar and reference attributes of data.betterado_build_definition. The values
// come from the resource's own flatten, so the data source and the resource report them alike.

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// bddsDsFieldAttributes are the attributes this file owns.
func bddsDsFieldAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"definition_id": schema.Int64Attribute{
			Optional:    true,
			Computed:    true,
			Description: "The ID of the build definition to look up. Set exactly one of `name` and `definition_id`.",
		},
		"agent_pool_id": schema.Int64Attribute{Computed: true, Description: "The ID of the agent pool the definition resolved to."},
		"agent_pool_is_hosted": schema.BoolAttribute{
			Computed:    true,
			Description: "Whether the agent pool the definition resolved to is Microsoft-hosted.",
		},
		"authored_by": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "The identity that authored the current revision of the definition.",
			Attributes: map[string]schema.Attribute{
				"id":           schema.StringAttribute{Computed: true, Description: "The identity ID."},
				"display_name": schema.StringAttribute{Computed: true, Description: "The identity display name."},
				"unique_name":  schema.StringAttribute{Computed: true, Description: "The identity unique name."},
			},
		},
		"badge_enabled":       schema.BoolAttribute{Computed: true, Description: "Whether the status badge is enabled."},
		"build_number_format": schema.StringAttribute{Computed: true, Description: "The build number (run name) format."},
		"comment":             schema.StringAttribute{Computed: true, Description: "The revision comment saved with the definition."},
		"created_date":        schema.StringAttribute{Computed: true, Description: "The creation timestamp (RFC 3339) of the current revision."},
		"demands": schema.ListAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: "The definition-level agent demands.",
		},
		"description": schema.StringAttribute{Computed: true, Description: "The description of the definition."},
		"draft_of": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "The definition this definition is a draft of, null when it is not a draft.",
			Attributes: map[string]schema.Attribute{
				"id":   schema.Int64Attribute{Computed: true, Description: "The referenced definition ID."},
				"name": schema.StringAttribute{Computed: true, Description: "The referenced definition name."},
			},
		},
		"drafts": schema.ListNestedAttribute{
			Computed:    true,
			Description: "The drafts of this definition.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"id":   schema.Int64Attribute{Computed: true, Description: "The draft definition ID."},
				"name": schema.StringAttribute{Computed: true, Description: "The draft definition name."},
			}},
		},
		"drop_location":                 schema.StringAttribute{Computed: true, Description: "The drop location of the definition, as the service reports it."},
		"job_timeout_in_minutes":        schema.Int64Attribute{Computed: true, Description: "The job execution timeout in minutes."},
		"job_cancel_timeout_in_minutes": schema.Int64Attribute{Computed: true, Description: "The job cancel timeout in minutes."},
	}
}

// bddsDsFindDefinition returns the definition the configuration names: by definition_id when it
// is set, otherwise by name and path (which must match exactly one definition).
func (d *BuildDefinitionDataSource) bddsDsFindDefinition(ctx context.Context, model buildDefinitionDataSourceModel) (*build.BuildDefinition, diag.Diagnostics) {
	var diags diag.Diagnostics
	projectID := model.ProjectID.ValueString()

	if !model.DefinitionID.IsNull() && !model.DefinitionID.IsUnknown() {
		defID := int(model.DefinitionID.ValueInt64())
		def, err := d.client.BuildClient.GetDefinition(ctx, build.GetDefinitionArgs{
			Project: &projectID, DefinitionId: &defID, PropertyFilters: bddsDsPropertyFilters(),
		})
		switch {
		case err != nil && utils.ResponseWasNotFound(err):
			diags.AddError("Not found", fmt.Sprintf("build definition id=%d not found in project %q", defID, projectID))
		case err != nil:
			diags.AddError("Read error", fmt.Sprintf("reading build definition %d: %s", defID, err))
		case def == nil || def.Id == nil:
			diags.AddError("Read error", fmt.Sprintf("the service returned no build definition for id %d", defID))
		default:
			return def, diags
		}
		return nil, diags
	}

	name := model.Name.ValueString()
	defPath := model.Path.ValueString()
	if defPath == "" {
		defPath = `\`
	}
	defs, apiErr := getBuildDefinitionsByNameAndProject(ctx, d.client, name, defPath, projectID)
	switch {
	case apiErr != nil && utils.ResponseWasNotFound(apiErr):
		diags.AddError("Not found", fmt.Sprintf("build definition name=%q, path=%q not found in project %q", name, defPath, projectID))
	case apiErr != nil:
		diags.AddError("Read error", fmt.Sprintf("listing build definitions (name=%q, path=%q): %s", name, defPath, apiErr))
	case defs == nil || len(*defs) == 0:
		diags.AddError("Not found", fmt.Sprintf("no build definition found with name=%q, path=%q in project %q", name, defPath, projectID))
	case len(*defs) > 1:
		diags.AddError("Ambiguous result", fmt.Sprintf("multiple build definitions with name=%q found in project %q", name, projectID))
	case (*defs)[0].Id == nil:
		diags.AddError("Read error", fmt.Sprintf("the service returned a build definition without an id for name=%q", name))
	default:
		return &(*defs)[0], diags
	}
	return nil, diags
}

// bddsDsFlattenFields maps the attributes of this file onto the model. It runs the resource's own
// flatten on an empty prior, so an absent value is null rather than a configuration default.
func bddsDsFlattenFields(ctx context.Context, def *build.BuildDefinition, model *buildDefinitionDataSourceModel) error {
	scratch := buildDefinitionModel{
		Demands:    types.ListNull(types.StringType),
		AuthoredBy: types.ObjectNull(bdFwAuthoredByObjType.AttrTypes),
		DraftOf:    types.ObjectNull(bdFwDefRefObjType.AttrTypes),
		Drafts:     types.ListNull(bdFwDefRefObjType),
	}
	flattenBdFwQueue(def, &scratch)
	if err := flattenBdFwExtras(ctx, def, &scratch); err != nil {
		return err
	}
	model.DefinitionID = types.Int64Value(int64(*def.Id))
	model.AgentPoolID, model.AgentPoolIsHosted = scratch.AgentPoolID, scratch.AgentPoolIsHosted
	model.AuthoredBy, model.DraftOf, model.Drafts = scratch.AuthoredBy, scratch.DraftOf, scratch.Drafts
	model.BadgeEnabled, model.BuildNumberFormat = scratch.BadgeEnabled, scratch.BuildNumberFormat
	model.Comment, model.Description = scratch.Comment, scratch.Description
	model.CreatedDate, model.DropLocation, model.Demands = scratch.CreatedDate, scratch.DropLocation, scratch.Demands
	model.JobTimeoutMins, model.JobCancelTimeoutMins = scratch.JobTimeoutInMinutes, scratch.JobCancelTimeoutInMinutes
	return nil
}

// bddsDsPropertyFilters asks the service for the whole property bag, which a definition read
// leaves out unless it is requested.
func bddsDsPropertyFilters() *[]string { return &[]string{"*"} }

func getBuildDefinitionsByNameAndProject(ctx context.Context, clients *client.AggregatedClient, name string, path string, projectID string) (*[]build.BuildDefinition, error) {
	getArgs := build.GetDefinitionsArgs{
		Project: &projectID,
		Name:    converter.String(name),
	}

	if path != `\` {
		getArgs.Path = converter.String(path)
	}

	builds, err := clients.BuildClient.GetDefinitions(ctx, getArgs)
	if err != nil {
		return nil, err
	}
	buildDefinitions := make([]build.BuildDefinition, 0, len(builds.Value))
	for _, buildDefinition := range builds.Value {
		buildDetails, err := clients.BuildClient.GetDefinition(ctx, build.GetDefinitionArgs{
			Project:         &projectID,
			DefinitionId:    buildDefinition.Id,
			PropertyFilters: bddsDsPropertyFilters(),
		})
		if err != nil {
			return nil, err
		}

		buildDefinitions = append(buildDefinitions, *buildDetails)
	}

	return &buildDefinitions, nil
}
