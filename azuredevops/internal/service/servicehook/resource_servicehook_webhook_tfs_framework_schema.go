package servicehook

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
)

// httpOrHTTPSRegexp matches URLs that start with http:// or https://.
var httpOrHTTPSRegexp = regexp.MustCompile(`^https?://`)

const (
	// tfsBasicAuthMaxLength is the maxLength of the webHooks/httpRequest
	// basicAuthUsername and basicAuthPassword inputs.
	tfsBasicAuthMaxLength = 256
	// tfsBusinessJustificationMaxLength is the maxLength of the
	// businessJustification input.
	tfsBusinessJustificationMaxLength = 1024
	// tfsCommentPatternMaxLength is the maxLength of the workitem.commented
	// commentPattern input.
	tfsCommentPatternMaxLength = 1024
)

var (
	// tfsNoWhitespaceRegexp is the "^[\S]+$" pattern of the basic auth inputs
	// (an empty value is allowed here: it means "not set").
	tfsNoWhitespaceRegexp = regexp.MustCompile(`^\S*$`)
	// tfsHeaderNameRegexp is the name half of the httpHeaders pattern
	// "^([^:\s]+:.*[\n]*)*$": no colon, no whitespace.
	tfsHeaderNameRegexp = regexp.MustCompile(`^[^:\s]+$`)
	// tfsSingleLineRegexp keeps a header value on one line: the inputs are
	// encoded one header per line.
	tfsSingleLineRegexp = regexp.MustCompile(`^[^\r\n]*$`)
	// tfsTfvcPathRegexp is the pattern of the tfvc.checkin path input: it
	// starts at the root "$/" and has none of & < > ' ".
	tfsTfvcPathRegexp = regexp.MustCompile(`^\$/[^&<>'"]*$`)
	// tfsCommentPatternRegexp is the pattern of the workitem.commented
	// commentPattern input: at least one non-whitespace character, none of
	// & < > ' ".
	tfsCommentPatternRegexp = regexp.MustCompile(`^\s*[^\s&<>'"][^&<>'"]*$`)
)

// tfsRepositoryIDValidators is the validation of every repository filter: the
// event descriptors declare it as dataType guid.
func tfsRepositoryIDValidators() []validator.String {
	return []validator.String{
		stringvalidator.RegexMatches(uuidRegexp, "repository_id must be a valid UUID (e.g. 00000000-0000-0000-0000-000000000000)"),
	}
}

// tfsBlockProjectIDAttribute is the redundant project_id of the events whose
// descriptor declares no inputs: the project filter is the top-level project_id.
func tfsBlockProjectIDAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Optional:    true,
		Computed:    true,
		Description: description + " The event has no project input of its own: this is always the top-level project_id (leave it unset, or set it to the same value).",
	}
}

// tfsIdentityAttribute is a computed identity (id, display name, unique name).
func tfsIdentityAttribute(description string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Computed:    true,
		Description: description,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The identity ID.",
			},
			"display_name": schema.StringAttribute{
				Computed:    true,
				Description: "The identity display name.",
			},
			"unique_name": schema.StringAttribute{
				Computed:    true,
				Description: "The identity unique name (sign-in name).",
			},
		},
	}
}

func (r *servicehookWebhookTfsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a TFS/Azure DevOps service hook subscription that sends events to an HTTP endpoint (webhook).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The subscription ID.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(uuidRegexp, "project_id must be a valid UUID (e.g. 00000000-0000-0000-0000-000000000000)"),
				},
			},
			"url": schema.StringAttribute{
				Required:    true,
				Description: "The URL to send HTTP POST to.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(httpOrHTTPSRegexp, "url must start with http:// or https://"),
				},
			},
			"accept_untrusted_certs": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Accept untrusted SSL certificates.",
				Default:     booldefault.StaticBool(false),
			},
			"basic_auth_username": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Basic authentication username. No whitespace, at most 256 characters.",
				Default:     stringdefault.StaticString(""),
				Validators: []validator.String{
					stringvalidator.LengthAtMost(tfsBasicAuthMaxLength),
					stringvalidator.RegexMatches(tfsNoWhitespaceRegexp, "basic_auth_username must not contain whitespace"),
				},
			},
			"basic_auth_password": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Sensitive:   true,
				Description: "Basic authentication password. No whitespace, at most 256 characters.",
				Default:     stringdefault.StaticString(""),
				Validators: []validator.String{
					stringvalidator.LengthAtMost(tfsBasicAuthMaxLength),
					stringvalidator.RegexMatches(tfsNoWhitespaceRegexp, "basic_auth_password must not contain whitespace"),
				},
			},
			"http_headers": schema.MapAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "HTTP headers as key-value pairs. A name has no colon or whitespace; a value is a single line.",
				Validators: []validator.Map{
					mapvalidator.KeysAre(stringvalidator.RegexMatches(tfsHeaderNameRegexp, "an HTTP header name must not be empty or contain a colon or whitespace")),
					mapvalidator.ValueStringsAre(stringvalidator.RegexMatches(tfsSingleLineRegexp, "an HTTP header value must be a single line")),
				},
			},
			"resource_details_to_send": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Resource details to send - all, minimal, or none.",
				Default:     stringdefault.StaticString("all"),
				Validators: []validator.String{
					stringvalidator.OneOf("all", "minimal", "none"),
				},
			},
			"messages_to_send": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Resource details to send - all, text, html, markdown or none.",
				Default:     stringdefault.StaticString("all"),
				Validators: []validator.String{
					stringvalidator.OneOf("all", "text", "html", "markdown", "none"),
				},
			},
			"detailed_messages_to_send": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Detailed messages to send - all, text, html, markdown or none.",
				Default:     stringdefault.StaticString("all"),
				Validators: []validator.String{
					stringvalidator.OneOf("all", "text", "html", "markdown", "none"),
				},
			},
			"business_justification": schema.StringAttribute{
				Optional:    true,
				Description: "Free-text business justification sent with the httpRequest action (at most 1024 characters).",
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, tfsBusinessJustificationMaxLength),
				},
			},
			"action_description": schema.StringAttribute{
				Computed:    true,
				Description: "The server-rendered description of the action (for example \"To url: ...\").",
			},
			"event_description": schema.StringAttribute{
				Computed:    true,
				Description: "The server-rendered description of the event filter.",
			},
			"created_date": schema.StringAttribute{
				Computed:    true,
				Description: "When the subscription was created (RFC 3339).",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"created_by": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The identity that created the subscription.",
				PlanModifiers: []planmodifier.Object{
					objectplanmodifier.UseStateForUnknown(),
				},
				Attributes: map[string]schema.Attribute{
					"id": schema.StringAttribute{
						Computed:    true,
						Description: "The identity ID.",
					},
					"display_name": schema.StringAttribute{
						Computed:    true,
						Description: "The identity display name.",
					},
					"unique_name": schema.StringAttribute{
						Computed:    true,
						Description: "The identity unique name (sign-in name).",
					},
				},
			},
			"status": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The subscription status: enabled or disabledByUser. The service also reports onProbation, disabledBySystem and disabledByInactiveIdentity, which are read-only: a subscription in one of them plans back to the configured value.",
				Default:     stringdefault.StaticString(string(servicehooks.SubscriptionStatusValues.Enabled)),
				Validators: []validator.String{
					stringvalidator.OneOf(
						string(servicehooks.SubscriptionStatusValues.Enabled),
						string(servicehooks.SubscriptionStatusValues.DisabledByUser),
					),
				},
			},
			"team_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of the team the subscription is associated with (the teamId publisher input).",
				Validators: []validator.String{
					stringvalidator.RegexMatches(uuidRegexp, "team_id must be a valid UUID (e.g. 00000000-0000-0000-0000-000000000000)"),
				},
			},
			"subscriber_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of the group the subscription is associated with (the subscriberId publisher input).",
				Validators: []validator.String{
					stringvalidator.RegexMatches(uuidRegexp, "subscriber_id must be a valid UUID (e.g. 00000000-0000-0000-0000-000000000000)"),
				},
			},
			"tfs_subscription_id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the underlying tfs subscription (the tfsSubscriptionId publisher input the service adds).",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"modified_date": schema.StringAttribute{
				Computed:    true,
				Description: "When the subscription was last modified (RFC 3339).",
			},
			"modified_by": tfsIdentityAttribute("The identity that last modified the subscription."),
			"subscriber":  tfsIdentityAttribute("The identity the subscription runs as (it follows subscriber_id)."),
			"probation_retries": schema.Int64Attribute{
				Computed:    true,
				Description: "The number of probation retries while the subscription is on probation.",
			},
			"last_probation_retry_date": schema.StringAttribute{
				Computed:    true,
				Description: "When the subscription was last retried while on probation (RFC 3339).",
			},
			"resource_version": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The resource version for the webhook subscription.",
				Default:     stringdefault.StaticString("latest"),
			},
		},
		Blocks: map[string]schema.Block{
			"build_completed": schema.ListNestedBlock{
				Description: "Triggers the subscription on build completion events.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"definition_name": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for completed builds for a specific pipeline.",
						},
						"build_status": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for completed builds that have a specific completion status: Succeeded, PartiallySucceeded, Failed or Stopped.",
							Validators: []validator.String{
								stringvalidator.OneOf("Succeeded", "PartiallySucceeded", "Failed", "Stopped"),
							},
						},
					},
				},
			},
			"git_pull_request_commented": schema.ListNestedBlock{
				Description: "Triggers the subscription on git pull request comment events.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"repository_id": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for pull requests in a specific repository (repository ID). If not specified, all repositories in the project will trigger the event.",
							Validators:  tfsRepositoryIDValidators(),
						},
						"branch": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for pull requests in a specific branch.",
						},
					},
				},
			},
			"git_pull_request_created": schema.ListNestedBlock{
				Description: "Triggers the subscription on git pull request created events.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"repository_id": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for pull requests in a specific repository (repository ID). If not specified, all repositories in the project will trigger the event.",
							Validators:  tfsRepositoryIDValidators(),
						},
						"pull_request_created_by": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for pull requests created by users in a specific group.",
						},
						"pull_request_reviewers_contains": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for pull requests with reviewers in a specific group.",
						},
						"branch": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for pull requests in a specific branch.",
						},
					},
				},
			},
			"git_pull_request_merge_attempted": schema.ListNestedBlock{
				Description: "Triggers the subscription on git pull request merge attempted events.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"repository_id": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for pull requests in a specific repository (repository ID). If not specified, all repositories in the project will trigger the event.",
							Validators:  tfsRepositoryIDValidators(),
						},
						"pull_request_created_by": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for pull requests created by users in a specific group.",
						},
						"pull_request_reviewers_contains": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for pull requests with reviewers in a specific group.",
						},
						"branch": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for pull requests in a specific branch.",
						},
						"merge_result": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for pull requests with a specific merge result: Succeeded, Unsuccessful, Conflicts, Failure or RejectedByPolicy.",
							Validators: []validator.String{
								stringvalidator.OneOf("Succeeded", "Unsuccessful", "Conflicts", "Failure", "RejectedByPolicy"),
							},
						},
					},
				},
			},
			"git_pull_request_updated": schema.ListNestedBlock{
				Description: "Triggers the subscription on git pull request updated events.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"notification_type": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for pull requests with a specific change: PushNotification, ReviewersUpdateNotification, StatusUpdateNotification or ReviewerVoteNotification.",
							Validators: []validator.String{
								stringvalidator.OneOf("PushNotification", "ReviewersUpdateNotification", "StatusUpdateNotification", "ReviewerVoteNotification"),
							},
						},
						"repository_id": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for pull requests in a specific repository (repository ID). If not specified, all repositories in the project will trigger the event.",
							Validators:  tfsRepositoryIDValidators(),
						},
						"pull_request_created_by": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for pull requests created by users in a specific group.",
						},
						"pull_request_reviewers_contains": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for pull requests with reviewers in a specific group.",
						},
						"branch": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for pull requests in a specific branch.",
						},
					},
				},
			},
			"git_push": schema.ListNestedBlock{
				Description: "Triggers the subscription on git push events.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"branch": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for code pushes to a specific branch.",
						},
						"pushed_by": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for code pushes by users in a specific group.",
						},
						"repository_id": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for code pushes to a specific repository (repository ID). If not specified, all repositories in the project will trigger the event.",
							Validators:  tfsRepositoryIDValidators(),
						},
					},
				},
			},
			"repository_created": schema.ListNestedBlock{
				Description: "Triggers the subscription on repository created events.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"project_id": tfsBlockProjectIDAttribute("Include only events for repositories created in a specific project."),
					},
				},
			},
			"repository_deleted": schema.ListNestedBlock{
				Description: "Triggers the subscription on repository deleted events.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"repository_id": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for repositories with a specific repository ID.",
							Validators:  tfsRepositoryIDValidators(),
						},
					},
				},
			},
			"repository_forked": schema.ListNestedBlock{
				Description: "Triggers the subscription on repository forked events.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"repository_id": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for repositories with a specific repository ID.",
							Validators:  tfsRepositoryIDValidators(),
						},
					},
				},
			},
			"repository_renamed": schema.ListNestedBlock{
				Description: "Triggers the subscription on repository renamed events.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"repository_id": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for repositories with a specific repository ID.",
							Validators:  tfsRepositoryIDValidators(),
						},
					},
				},
			},
			"repository_status_changed": schema.ListNestedBlock{
				Description: "Triggers the subscription on repository status changed events.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"repository_id": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for repositories with a specific repository ID.",
							Validators:  tfsRepositoryIDValidators(),
						},
					},
				},
			},
			"service_connection_created": schema.ListNestedBlock{
				Description: "Triggers the subscription on service connection created events.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"project_id": tfsBlockProjectIDAttribute("Include only events for service connections created in a specific project."),
					},
				},
			},
			"service_connection_updated": schema.ListNestedBlock{
				Description: "Triggers the subscription on service connection updated events.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"project_id": tfsBlockProjectIDAttribute("Include only events for service connections updated in a specific project."),
					},
				},
			},
			"tfvc_checkin": schema.ListNestedBlock{
				Description: "Triggers the subscription on TFVC check-in events.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"path": schema.StringAttribute{
							Required:    true,
							Description: "Include only events for check-ins that change files under a specific path. Starts with $/ and has none of & < > ' \".",
							Validators: []validator.String{
								stringvalidator.RegexMatches(tfsTfvcPathRegexp, "path must start with $/ and must not contain & < > ' or \""),
							},
						},
					},
				},
			},
			"work_item_commented": schema.ListNestedBlock{
				Description: "Triggers the subscription on work item commented events.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"area_path": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for work items under a specific area path.",
						},
						"comment_pattern": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for work items with a comment that contains a specific string. At least one non-whitespace character, none of & < > ' \", at most 1024 characters.",
							Validators: []validator.String{
								stringvalidator.LengthAtMost(tfsCommentPatternMaxLength),
								stringvalidator.RegexMatches(tfsCommentPatternRegexp, "comment_pattern must contain at least one non-whitespace character and must not contain & < > ' or \""),
							},
						},
						"work_item_type": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for work items of a specific type.",
						},
						"tag": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for work items that contain a specific tag.",
						},
					},
				},
			},
			"work_item_created": schema.ListNestedBlock{
				Description: "Triggers the subscription on work item created events.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"area_path": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for work items under a specific area path.",
						},
						"work_item_type": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for work items of a specific type.",
						},
						"links_changed": schema.BoolAttribute{
							Optional:    true,
							Description: "Include only events for work items with one or more links added or removed.",
						},
						"tag": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for work items that contain a specific tag.",
						},
					},
				},
			},
			"work_item_deleted": schema.ListNestedBlock{
				Description: "Triggers the subscription on work item deleted events.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"area_path": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for work items under a specific area path.",
						},
						"work_item_type": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for work items of a specific type.",
						},
						"tag": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for work items that contain a specific tag.",
						},
					},
				},
			},
			"work_item_restored": schema.ListNestedBlock{
				Description: "Triggers the subscription on work item restored events.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"area_path": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for work items under a specific area path.",
						},
						"work_item_type": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for work items of a specific type.",
						},
						"tag": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for work items that contain a specific tag.",
						},
					},
				},
			},
			"work_item_updated": schema.ListNestedBlock{
				Description: "Triggers the subscription on work item updated events.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"area_path": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for work items under a specific area path.",
						},
						"changed_fields": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for work items with a change in a specific field.",
						},
						"work_item_type": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for work items of a specific type.",
						},
						"links_changed": schema.BoolAttribute{
							Optional:    true,
							Description: "Include only events for work items with one or more links added or removed.",
						},
						"tag": schema.StringAttribute{
							Optional:    true,
							Description: "Include only events for work items that contain a specific tag.",
						},
					},
				},
			},
		},
	}
}
