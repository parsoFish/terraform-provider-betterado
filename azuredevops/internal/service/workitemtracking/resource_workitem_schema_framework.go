package workitemtracking

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// workItemStableString is a server-computed string that is stable once set.
func workItemStableString(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Computed:      true,
		Description:   description,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

// workItemVolatileString is a server-computed string that changes with every revision.
func workItemVolatileString(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: description}
}

func workItemVolatileInt64(description string) schema.Int64Attribute {
	return schema.Int64Attribute{Computed: true, Description: description}
}

// workItemSchema is the schema of betterado_workitem.
func workItemSchema() schema.Schema {
	return schema.Schema{
		Description: "Manages a work item.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				PlanModifiers: []planmodifier.String{workItemUseStateForUnknown()},
			},
			"title": schema.StringAttribute{
				Required: true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace"),
				},
			},
			"description": schema.StringAttribute{
				Optional: true,
				Computed: true,
				// TODO: Remove Computed in a major release — matches SDKv2 behaviour.
				PlanModifiers: []planmodifier.String{workItemUseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				PlanModifiers: []planmodifier.String{workItemRequiresReplace()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(uuidRegexp, "value must be a valid UUID"),
				},
			},
			"type": schema.StringAttribute{
				Required:    true,
				Description: "The work item type. Changing it moves the work item to the new type in place; the id, history and links are kept.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace"),
				},
			},
			"state": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.String{workItemUseStateForUnknown()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace"),
				},
			},
			"custom_fields": schema.MapAttribute{
				Optional:    true,
				ElementType: types.StringType,
				DeprecationMessage: "This property is deprecated and will be removed in a future release. " +
					"Please use \"additional_fields_json\" argument instead.",
			},
			"additional_fields_json": schema.StringAttribute{
				Optional:    true,
				Description: "A JSON object of field reference names to values, for fields without their own attribute.",
				Validators:  []validator.String{workItemJSONObject()},
			},
			"tags": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "The tags of the work item. A tag must not contain ';', is trimmed by the service and is case-insensitive.",
				Validators:  []validator.Set{workItemTags(), setvalidator.SizeAtLeast(1)},
			},
			"area_path": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.String{workItemUseStateForUnknown()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace"),
				},
			},
			"iteration_path": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.String{workItemUseStateForUnknown()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace"),
				},
			},
			"parent_id": schema.Int64Attribute{
				Optional:   true,
				Validators: []validator.Int64{int64validator.AtLeast(1)},
			},
			"url": schema.StringAttribute{
				Computed:      true,
				PlanModifiers: []planmodifier.String{workItemUseStateForUnknown()},
			},
			"relations": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Every link the work item holds, whoever created it.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"rel": schema.StringAttribute{Computed: true},
						"url": schema.StringAttribute{Computed: true},
						"attributes": schema.MapAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The link attributes the service holds, such as name, comment, isLocked and resourceSize.",
						},
					},
				},
			},

			"assigned_to": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The identity the work item is assigned to: a unique name (usually the e-mail address) or \"Display Name <unique name>\". Set it to an empty string to unassign.",
			},
			"board_column": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The board column of the work item (System.BoardColumn).",
			},
			"board_lane": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The board swimlane of the work item (System.BoardLane).",
			},
			"board_column_done": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Whether the work item is in the done sub-column of its board column (System.BoardColumnDone).",
			},
			"relation": schema.SetNestedAttribute{
				Optional: true,
				Description: "Links to manage, other than the parent link (parent_id) and attachments (attachment). " +
					"Only the links declared here are managed; other links of the work item are left alone. " +
					"Leave unset to manage none.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"rel": schema.StringAttribute{
							Required:    true,
							Description: "The link type reference name, such as System.LinkTypes.Related, System.LinkTypes.Hierarchy-Forward, System.LinkTypes.Dependency-Forward, Hyperlink or ArtifactLink.",
							Validators: []validator.String{
								stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace"),
								workItemRelNotManagedElsewhere(),
							},
						},
						"target": schema.StringAttribute{
							Required:    true,
							Description: "A work item id for work item links, otherwise the URI (a hyperlink URL, a vstfs:/// artifact URI).",
							Validators:  []validator.String{workItemRelTarget()},
						},
						"name": schema.StringAttribute{
							Optional:    true,
							Description: "The link name; an artifact link needs one (for example Branch or Pull Request).",
							Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
						},
						"comment": schema.StringAttribute{
							Optional:    true,
							Description: "A comment stored with the link.",
							Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
						},
					},
				},
			},
			"attachment": schema.SetNestedAttribute{
				Optional: true,
				Description: "Files attached to the work item. Each file is uploaded and linked. " +
					"Only the files declared here are managed; the content is never read back.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"file_name": schema.StringAttribute{
							Required:    true,
							Description: "The name of the attached file.",
							Validators: []validator.String{
								stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace"),
							},
						},
						"content_base64": schema.StringAttribute{
							Required:    true,
							Description: "The file content, base64 encoded (for example filebase64(\"report.pdf\")).",
							Validators:  []validator.String{workItemBase64()},
						},
						"comment": schema.StringAttribute{
							Optional:    true,
							Description: "A comment stored with the attachment link.",
							Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
						},
					},
				},
			},
			"destroy_on_delete": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Permanently destroy the work item on delete instead of moving it to the recycle bin. Needs the project permission to permanently delete work items. Defaults to false.",
			},
			"bypass_rules": schema.BoolAttribute{
				Optional:    true,
				Description: "Send the writes of this work item with bypassRules, so the work item type rules are not enforced (needed to set System.CreatedBy, System.CreatedDate or System.ChangedDate). Needs the project permission to bypass rules.",
			},
			"suppress_notifications": schema.BoolAttribute{
				Optional:    true,
				Description: "Send the writes of this work item with suppressNotifications, so no notification is fired for them.",
			},

			"reason":        workItemVolatileString("The reason of the last state transition (System.Reason)."),
			"created_by":    workItemStableString("The unique name of the identity that created the work item."),
			"created_date":  workItemStableString("When the work item was created."),
			"changed_by":    workItemVolatileString("The unique name of the identity that last changed the work item."),
			"changed_date":  workItemVolatileString("When the work item was last changed."),
			"comment_count": workItemVolatileInt64("The number of comments on the work item."),
			"rev":           workItemVolatileInt64("The revision number of the work item."),
			"comment_version_ref": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The comment version added in the current revision, when there is one.",
				Attributes: map[string]schema.Attribute{
					"comment_id": schema.Int64Attribute{Computed: true},
					"version":    schema.Int64Attribute{Computed: true},
					"url":        schema.StringAttribute{Computed: true},
				},
			},
			"fields": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Every field the service holds for the work item, by reference name. Identities are rendered by unique name, other non-scalar values as JSON.",
			},
			"state_change_date": workItemVolatileString("When the state last changed (Microsoft.VSTS.Common.StateChangeDate)."),
			"revised_date":      workItemVolatileString("When the current revision ends (System.RevisedDate)."),
			"authorized_as":     workItemVolatileString("The unique name of the identity the last change was authorized as."),
			"authorized_date":   workItemVolatileString("When the current revision was authorized."),
			"watermark":         workItemVolatileInt64("The watermark of the current revision, increasing with every change."),
			"team_project":      workItemStableString("The name of the project the work item belongs to."),
			"area_id": schema.Int64Attribute{
				Computed:    true,
				Description: "The node id of the area path.",
			},
			"iteration_id": schema.Int64Attribute{
				Computed:    true,
				Description: "The node id of the iteration path.",
			},
		},
	}
}
