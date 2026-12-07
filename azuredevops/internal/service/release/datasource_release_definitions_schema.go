package release

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
)

// releaseDefinitionsQueryOrders are the orderings the service accepts for the list.
func releaseDefinitionsQueryOrders() []string {
	v := releaseapi.ReleaseDefinitionQueryOrderValues
	return []string{
		string(v.IdAscending), string(v.IdDescending), string(v.NameAscending), string(v.NameDescending),
	}
}

// releaseDefinitionsExpands are the nested collections the service can add to each listed definition.
func releaseDefinitionsExpands() []string {
	v := releaseapi.ReleaseDefinitionExpandsValues
	return []string{
		string(v.None), string(v.Environments), string(v.Artifacts), string(v.Triggers),
		string(v.Variables), string(v.Tags), string(v.LastRelease),
	}
}

func releaseDefinitionsStringSetInput(description string, elementValidators ...validator.String) schema.SetAttribute {
	attr := schema.SetAttribute{Optional: true, ElementType: types.StringType, Description: description}
	if len(elementValidators) > 0 {
		attr.Validators = []validator.Set{setvalidator.ValueStringsAre(elementValidators...)}
	}
	return attr
}

func (d *releaseDefinitionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the release definitions in an Azure DevOps project, optionally filtered. " +
			"Without top, every page the service holds is read; with top, one page is returned and " +
			"next_continuation_token says where the next one starts.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "A stable ID computed from the filter parameters.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
			},
			"path": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Filter release definitions by folder path.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Filter release definitions by name search text.",
			},
			"top": schema.Int64Attribute{
				Optional:    true,
				Description: "The number of release definitions to read. When set, one page of at most this many definitions is returned and next_continuation_token carries the position of the next page.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"continuation_token": schema.StringAttribute{
				Optional:    true,
				Description: "Read the release definitions after this continuation token (the next_continuation_token of an earlier read).",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"query_order": schema.StringAttribute{
				Optional:    true,
				Description: "The order of the results: one of idAscending (the service default), idDescending, nameAscending or nameDescending.",
				Validators:  []validator.String{stringvalidator.OneOf(releaseDefinitionsQueryOrders()...)},
			},
			"expand": releaseDefinitionsStringSetInput(
				"The nested collections to read for each definition: any of none, environments, artifacts, triggers, variables, tags and lastRelease. "+
					"When unset, all of them are read; a collection that is not read is null in release_definitions.",
				stringvalidator.OneOf(releaseDefinitionsExpands()...),
			),
			"artifact_type": schema.StringAttribute{
				Optional:    true,
				Description: "Only release definitions with an artifact of this type, for example Build, Jenkins, GitHub, Nuget, Git or TFVC.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"artifact_source_id": schema.StringAttribute{
				Optional:    true,
				Description: "Only release definitions with this artifact source id; for a build it is {project id}:{build definition id}.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"is_exact_name_match": schema.BoolAttribute{
				Optional:    true,
				Description: "Treat name as the exact name of the definition instead of search text.",
			},
			"tag_filter": releaseDefinitionsStringSetInput(
				"Only release definitions carrying these tags.",
				stringvalidator.LengthAtLeast(1),
			),
			"property_filters": releaseDefinitionsStringSetInput(
				"Extended property ids to read; this does not filter out any definition.",
				stringvalidator.LengthAtLeast(1),
			),
			"definition_id_filter": schema.SetAttribute{
				Optional:    true,
				ElementType: types.Int64Type,
				Description: "Only the release definitions with these ids.",
			},
			"is_deleted": schema.BoolAttribute{
				Optional:    true,
				Description: "Read the release definitions that have been deleted instead of the live ones.",
			},
			"search_text_contains_folder_name": schema.BoolAttribute{
				Optional:    true,
				Description: "Treat name as the name of a folder and read the definitions under it.",
			},
			"next_continuation_token": schema.StringAttribute{
				Computed:    true,
				Description: "With top set, the continuation token of the next page; null when there is none.",
			},
			"release_definitions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The list of release definitions matching the filter.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "The ID of the release definition.",
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the release definition.",
						},
						"path": schema.StringAttribute{
							Computed:    true,
							Description: "The folder path of the release definition.",
						},
						"revision": schema.Int64Attribute{
							Computed:    true,
							Description: "The revision number of the release definition.",
						},
						"description": schema.StringAttribute{
							Computed:    true,
							Description: "The description of the release definition.",
						},
						"release_name_format": schema.StringAttribute{
							Computed:    true,
							Description: "The release name format of the release definition.",
						},
						"created_by": schema.StringAttribute{
							Computed:    true,
							Description: "The display name of the identity that created the release definition.",
						},
						"created_on": schema.StringAttribute{
							Computed:    true,
							Description: "When the release definition was created, in RFC 3339 format.",
						},
						"modified_by": schema.StringAttribute{
							Computed:    true,
							Description: "The display name of the identity that last modified the release definition.",
						},
						"modified_on": schema.StringAttribute{
							Computed:    true,
							Description: "When the release definition was last modified, in RFC 3339 format.",
						},
						"is_deleted": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the release definition is deleted.",
						},
						"is_disabled": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the release definition is disabled.",
						},
						"source": schema.StringAttribute{
							Computed:    true,
							Description: "How the release definition was created, for example restApi or userInterface.",
						},
						"tags": schema.ListAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The tags of the release definition, sorted. Null when tags were not expanded.",
						},
						"last_release_id": schema.Int64Attribute{
							Computed:    true,
							Description: "The id of the latest release of the definition. Null when there is none or lastRelease was not expanded.",
						},
						"environments": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The stages of the release definition. Null when environments were not expanded.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"id":   schema.Int64Attribute{Computed: true, Description: "The id of the stage."},
									"name": schema.StringAttribute{Computed: true, Description: "The name of the stage."},
									"rank": schema.Int64Attribute{Computed: true, Description: "The position of the stage in the pipeline."},
								},
							},
						},
						"artifacts": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The artifact sources of the release definition. Null when artifacts were not expanded.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"alias":      schema.StringAttribute{Computed: true, Description: "The alias of the artifact source."},
									"type":       schema.StringAttribute{Computed: true, Description: "The artifact type, for example Build or Git."},
									"is_primary": schema.BoolAttribute{Computed: true, Description: "Whether this is the primary artifact source."},
									"source_id":  schema.StringAttribute{Computed: true, Description: "The id of the artifact source."},
								},
							},
						},
						"triggers": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The triggers of the release definition. Null when triggers were not expanded.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"trigger_type": schema.StringAttribute{Computed: true, Description: "The trigger type: artifactSource, schedule, sourceRepo, containerImage, package or pullRequest."},
								},
							},
						},
						"variables": schema.MapNestedAttribute{
							Computed:    true,
							Description: "The variables of the release definition by name. Null when variables were not expanded.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"value":          schema.StringAttribute{Computed: true, Description: "The value; null for a secret, which the service never returns."},
									"is_secret":      schema.BoolAttribute{Computed: true, Description: "Whether the variable is a secret."},
									"allow_override": schema.BoolAttribute{Computed: true, Description: "Whether the variable can be overridden when a release is created."},
								},
							},
						},
					},
				},
			},
		},
	}
}
