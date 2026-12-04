package servicehook

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Constraints published by the live azureStorageQueue/enqueue input descriptors.
const (
	sqpAccountNameMinLength = 1
	sqpAccountNameMaxLength = 100
	sqpQueueNameMinLength   = 3
	sqpQueueNameMaxLength   = 63
	sqpVisiTimeoutMax       = 604800
	sqpTTLMin               = 1
	sqpTTLMax               = 604800
	sqpJustificationMax     = 1024
)

// The payload options all share "all" as the server default (the descriptor's empty value).
const sqpPayloadAll = "all"

var (
	// uuidRegexp matches a standard UUID (RFC 4122).
	uuidRegexp = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

	// sqpQueueNameRegexp is the descriptor's queueName pattern.
	sqpQueueNameRegexp = regexp.MustCompile(`^[a-z0-9]+[a-z0-9-]+[a-z0-9]$`)

	sqpStatusValues        = []string{"enabled", "disabledByUser"}
	sqpResourceDetails     = []string{sqpPayloadAll, "minimal", "none"}
	sqpMessageFormatValues = []string{sqpPayloadAll, "text", "html", "markdown", "none"}
	sqpStateResultValues   = []string{"Canceled", "Failed", "Rejected", "Skipped", "Succeeded"}
)

// sqpEventBlockPaths lists every event block; exactly one must be configured.
var sqpEventBlockPaths = []string{
	"stage_state_changed_event",
	"run_state_changed_event",
	"job_state_changed_event",
	"approval_pending_event",
	"approval_completed_event",
	"check_updated_event",
}

// ── Model ────────────────────────────────────────────────────────────────────

// stageStateChangedEventModel holds the optional stage-state-changed event block.
type stageStateChangedEventModel struct {
	PipelineID        types.String `tfsdk:"pipeline_id"`
	StageName         types.String `tfsdk:"stage_name"`
	StageStateFilter  types.String `tfsdk:"stage_state_filter"`
	StageResultFilter types.String `tfsdk:"stage_result_filter"`
}

// runStateChangedEventModel holds the optional run-state-changed event block.
type runStateChangedEventModel struct {
	PipelineID      types.String `tfsdk:"pipeline_id"`
	RunStateFilter  types.String `tfsdk:"run_state_filter"`
	RunResultFilter types.String `tfsdk:"run_result_filter"`
}

// jobStateChangedEventModel holds the optional job-state-changed event block.
type jobStateChangedEventModel struct {
	PipelineID      types.String `tfsdk:"pipeline_id"`
	StageName       types.String `tfsdk:"stage_name"`
	JobName         types.String `tfsdk:"job_name"`
	JobStateFilter  types.String `tfsdk:"job_state_filter"`
	JobResultFilter types.String `tfsdk:"job_result_filter"`
}

// approvalEventModel holds the optional approval-pending / approval-completed event blocks.
type approvalEventModel struct {
	PipelineID      types.String `tfsdk:"pipeline_id"`
	StageName       types.String `tfsdk:"stage_name"`
	EnvironmentName types.String `tfsdk:"environment_name"`
}

// checkUpdatedEventModel holds the optional check-updated event block.
type checkUpdatedEventModel struct {
	ResourceType types.String `tfsdk:"resource_type"`
}

// servicehookStorageQueuePipelinesModel is the tfsdk model.
type servicehookStorageQueuePipelinesModel struct {
	ID                     types.String                  `tfsdk:"id"`
	ProjectID              types.String                  `tfsdk:"project_id"`
	AccountName            types.String                  `tfsdk:"account_name"`
	AccountKey             types.String                  `tfsdk:"account_key"`
	QueueName              types.String                  `tfsdk:"queue_name"`
	VisiTimeout            types.Int64                   `tfsdk:"visi_timeout"`
	TTL                    types.Int64                   `tfsdk:"ttl"`
	Status                 types.String                  `tfsdk:"status"`
	ResourceVersion        types.String                  `tfsdk:"resource_version"`
	ResourceDetailsToSend  types.String                  `tfsdk:"resource_details_to_send"`
	MessagesToSend         types.String                  `tfsdk:"messages_to_send"`
	DetailedMessagesToSend types.String                  `tfsdk:"detailed_messages_to_send"`
	BusinessJustification  types.String                  `tfsdk:"business_justification"`
	TeamID                 types.String                  `tfsdk:"team_id"`
	SubscriberID           types.String                  `tfsdk:"subscriber_id"`
	CreatedBy              types.String                  `tfsdk:"created_by"`
	CreatedDate            types.String                  `tfsdk:"created_date"`
	ModifiedBy             types.String                  `tfsdk:"modified_by"`
	ModifiedDate           types.String                  `tfsdk:"modified_date"`
	EventDescription       types.String                  `tfsdk:"event_description"`
	ActionDescription      types.String                  `tfsdk:"action_description"`
	ProbationRetries       types.Int64                   `tfsdk:"probation_retries"`
	LastProbationRetryDate types.String                  `tfsdk:"last_probation_retry_date"`
	StageStateChangedEvent []stageStateChangedEventModel `tfsdk:"stage_state_changed_event"`
	RunStateChangedEvent   []runStateChangedEventModel   `tfsdk:"run_state_changed_event"`
	JobStateChangedEvent   []jobStateChangedEventModel   `tfsdk:"job_state_changed_event"`
	ApprovalPendingEvent   []approvalEventModel          `tfsdk:"approval_pending_event"`
	ApprovalCompletedEvent []approvalEventModel          `tfsdk:"approval_completed_event"`
	CheckUpdatedEvent      []checkUpdatedEventModel      `tfsdk:"check_updated_event"`
}

// ── Schema ───────────────────────────────────────────────────────────────────

func sqpComputedString(description string, stable bool) schema.StringAttribute {
	attr := schema.StringAttribute{Computed: true, Description: description}
	if stable {
		attr.PlanModifiers = []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	}
	return attr
}

func sqpPayloadAttribute(description string, values []string) schema.StringAttribute {
	return schema.StringAttribute{
		Optional:    true,
		Computed:    true,
		Description: description,
		Validators:  []validator.String{stringvalidator.OneOf(values...)},
	}
}

func sqpOptionalPipelineID() schema.StringAttribute {
	return schema.StringAttribute{
		Optional:    true,
		Description: "The pipeline ID to monitor. If not specified, all pipelines trigger the event.",
	}
}

func sqpOptionalAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{Optional: true, Description: description}
}

func sqpEventBlock(description string, attributes map[string]schema.Attribute) schema.ListNestedBlock {
	return schema.ListNestedBlock{
		Description:  description,
		NestedObject: schema.NestedBlockObject{Attributes: attributes},
	}
}

func (r *servicehookStorageQueuePipelinesResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_servicehook_storage_queue_pipelines"
}

func (r *servicehookStorageQueuePipelinesResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a service hook subscription that sends pipeline events to an Azure Storage Queue. Exactly one event block must be set.",
		Attributes: map[string]schema.Attribute{
			"id": sqpComputedString("The subscription ID.", true),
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
			"account_name": schema.StringAttribute{
				Required:    true,
				Description: "The queue's storage account name (1-100 characters).",
				Validators: []validator.String{
					stringvalidator.LengthBetween(sqpAccountNameMinLength, sqpAccountNameMaxLength),
				},
			},
			"account_key": schema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "A valid account key from the queue's storage account (64–100 characters). The service never returns it, so it is not imported.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(64, 100),
				},
			},
			"queue_name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the queue that will store the events (3-63 lowercase letters, digits and hyphens, starting and ending with a letter or digit).",
				Validators: []validator.String{
					stringvalidator.LengthBetween(sqpQueueNameMinLength, sqpQueueNameMaxLength),
					stringvalidator.RegexMatches(sqpQueueNameRegexp, "queue_name must use lowercase letters, digits and hyphens, and start and end with a letter or digit"),
				},
			},
			"visi_timeout": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "Event visibility timeout in seconds (0-604800) — how long a message is invisible to other consumers after being dequeued.",
				Default:     int64default.StaticInt64(0),
				Validators: []validator.Int64{
					int64validator.Between(0, sqpVisiTimeoutMax),
				},
			},
			"ttl": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "Event time-to-live in seconds (1-604800) — the duration a message can remain in the queue before it is automatically removed.",
				Default:     int64default.StaticInt64(604800),
				Validators: []validator.Int64{
					int64validator.Between(sqpTTLMin, sqpTTLMax),
				},
			},
			"status": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Whether the subscription is active: `enabled` or `disabledByUser`. When unset the service value is kept; the service can also report `onProbation`, `disabledBySystem` or `disabledByInactiveIdentity`.",
				Validators:  []validator.String{stringvalidator.OneOf(sqpStatusValues...)},
			},
			"resource_version": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The event payload resource version. Defaults to the version the event type supports (`5.1-preview.1`, or `1.0-preview.1` for `check_updated_event`).",
			},
			"resource_details_to_send": sqpPayloadAttribute("How much resource detail the message carries: `all` (default), `minimal` or `none`.", sqpResourceDetails),
			"messages_to_send":         sqpPayloadAttribute("The format of the message text: `all` (default), `text`, `html`, `markdown` or `none`.", sqpMessageFormatValues),
			"detailed_messages_to_send": sqpPayloadAttribute("The format of the detailed message text: `all` (default), `text`, `html`, `markdown` or `none`.",
				sqpMessageFormatValues),
			"business_justification": schema.StringAttribute{
				Optional:    true,
				Description: "Free-text justification recorded on the consumer action (at most 1024 characters).",
				Validators:  []validator.String{stringvalidator.LengthAtMost(sqpJustificationMax)},
			},
			"team_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of the team (a GUID) passed as the publisher's `teamId` input.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(uuidRegexp, "team_id must be a valid UUID"),
				},
			},
			"subscriber_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of the subscriber identity (a GUID) passed as the publisher's `subscriberId` input.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(uuidRegexp, "subscriber_id must be a valid UUID"),
				},
			},
			"created_by":                sqpComputedString("The ID of the identity that created the subscription.", true),
			"created_date":              sqpComputedString("When the subscription was created (RFC 3339).", true),
			"modified_by":               sqpComputedString("The ID of the identity that last modified the subscription.", false),
			"modified_date":             sqpComputedString("When the subscription was last modified (RFC 3339).", false),
			"event_description":         sqpComputedString("The service's rendering of the event filter.", false),
			"action_description":        sqpComputedString("The service's rendering of the consumer action.", false),
			"last_probation_retry_date": sqpComputedString("When the service last retried a subscription that is on probation (RFC 3339); null when never.", false),
			"probation_retries": schema.Int64Attribute{
				Computed:    true,
				Description: "How many probation retries the service has made while the subscription was on probation.",
			},
		},
		Blocks: map[string]schema.Block{
			"stage_state_changed_event": sqpEventBlock("Triggers the subscription on stage-state-changed pipeline events.", map[string]schema.Attribute{
				"pipeline_id": sqpOptionalPipelineID(),
				"stage_name":  sqpOptionalAttribute("Which stage should generate an event. If not specified, all stages trigger the event."),
				"stage_state_filter": schema.StringAttribute{
					Optional:    true,
					Description: "Which stage state should generate an event (NotStarted, Waiting, Running, Completed).",
					Validators: []validator.String{
						stringvalidator.OneOf("NotStarted", "Waiting", "Running", "Completed"),
					},
				},
				"stage_result_filter": schema.StringAttribute{
					Optional:    true,
					Description: "Which stage result should generate an event (Canceled, Failed, Rejected, Skipped, Succeeded).",
					Validators:  []validator.String{stringvalidator.OneOf(sqpStateResultValues...)},
				},
			}),
			"run_state_changed_event": sqpEventBlock("Triggers the subscription on run-state-changed pipeline events.", map[string]schema.Attribute{
				"pipeline_id": sqpOptionalPipelineID(),
				"run_state_filter": schema.StringAttribute{
					Optional:    true,
					Description: "Which run state should generate an event (InProgress, Canceling, Completed).",
					Validators: []validator.String{
						stringvalidator.OneOf("InProgress", "Canceling", "Completed"),
					},
				},
				"run_result_filter": schema.StringAttribute{
					Optional:    true,
					Description: "Which run result should generate an event (Canceled, Failed, Succeeded).",
					Validators: []validator.String{
						stringvalidator.OneOf("Canceled", "Failed", "Succeeded"),
					},
				},
			}),
			"job_state_changed_event": sqpEventBlock("Triggers the subscription on job-state-changed pipeline events.", map[string]schema.Attribute{
				"pipeline_id": sqpOptionalPipelineID(),
				"stage_name":  sqpOptionalAttribute("Which stage's jobs should generate an event. If not specified, all stages trigger the event."),
				"job_name":    sqpOptionalAttribute("Which job should generate an event. If not specified, all jobs trigger the event."),
				"job_state_filter": schema.StringAttribute{
					Optional:    true,
					Description: "Which job state should generate an event (Waiting, Running, Completed).",
					Validators: []validator.String{
						stringvalidator.OneOf("Waiting", "Running", "Completed"),
					},
				},
				"job_result_filter": schema.StringAttribute{
					Optional:    true,
					Description: "Which job result should generate an event (Canceled, Failed, Rejected, Skipped, Succeeded).",
					Validators:  []validator.String{stringvalidator.OneOf(sqpStateResultValues...)},
				},
			}),
			"approval_pending_event":   sqpEventBlock("Triggers the subscription when a pipeline approval is pending.", sqpApprovalAttributes()),
			"approval_completed_event": sqpEventBlock("Triggers the subscription when a pipeline approval is completed.", sqpApprovalAttributes()),
			"check_updated_event": sqpEventBlock("Triggers the subscription when a pipeline check is updated.", map[string]schema.Attribute{
				"resource_type": schema.StringAttribute{
					Optional:    true,
					Description: "Which resource type's checks should generate an event. If not specified, all resource types trigger the event.",
				},
			}),
		},
	}
}

func sqpApprovalAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"pipeline_id": sqpOptionalPipelineID(),
		"stage_name":  sqpOptionalAttribute("Which stage should generate an event. If not specified, all stages trigger the event."),
		"environment_name": schema.StringAttribute{
			Optional:    true,
			Description: "Which environment should generate an event. If not specified, all environments trigger the event.",
		},
	}
}

// ── Config validators ────────────────────────────────────────────────────────

// sqpExactlyOneEventValidator requires exactly one event block to be configured.
// The blocks are lists, so "configured" means a non-empty list; a block that is
// still unknown at validation time (a dynamic block) defers the check to apply.
type sqpExactlyOneEventValidator struct{}

func (sqpExactlyOneEventValidator) Description(_ context.Context) string {
	return "exactly one event block must be configured"
}

func (v sqpExactlyOneEventValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (sqpExactlyOneEventValidator) ValidateResource(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	configured := 0
	for _, name := range sqpEventBlockPaths {
		var blocks types.List
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(name), &blocks)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if blocks.IsUnknown() {
			return
		}
		configured += len(blocks.Elements())
	}
	if configured != 1 {
		resp.Diagnostics.AddError(
			"Invalid event configuration",
			fmt.Sprintf("Exactly one event block must be configured (one of %v), got %d.", sqpEventBlockPaths, configured),
		)
	}
}

// ConfigValidators requires exactly one of the event blocks (each at most once).
func (r *servicehookStorageQueuePipelinesResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{sqpExactlyOneEventValidator{}}
}
