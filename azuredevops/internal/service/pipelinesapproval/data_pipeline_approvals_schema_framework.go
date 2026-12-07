package pipelinesapproval

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adoApproval "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinesapproval"
)

const (
	// pipelineApprovalsUUIDPattern matches the canonical textual form of a UUID.
	pipelineApprovalsUUIDPattern = `^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`
	// pipelineApprovalsRunIDPattern matches a pipeline run id: a positive integer without sign or padding.
	pipelineApprovalsRunIDPattern = `^[1-9][0-9]*$`
	// pipelineApprovalsExpandPattern matches the values of the service's $expand parameter.
	pipelineApprovalsExpandPattern = `^(none|steps|permissions|steps,permissions|permissions,steps)$`
)

// pipelineApprovalsStates lists the approval statuses the `state` filter accepts.
func pipelineApprovalsStates() []string {
	v := adoApproval.ApprovalStatusValues
	all := []adoApproval.ApprovalStatus{
		v.Undefined, v.Uninitiated, v.Pending, v.Approved, v.Rejected, v.Skipped,
		v.Canceled, v.TimedOut, v.Failed, v.Completed, v.Deferred, v.All,
	}
	out := make([]string, 0, len(all))
	for _, s := range all {
		out = append(out, string(s))
	}
	return out
}

// pipelineApprovalsIdentityAttributes is the shape every identity reference takes in the schema.
func pipelineApprovalsIdentityAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":           schema.StringAttribute{Computed: true, MarkdownDescription: "The ID of the identity."},
		"display_name": schema.StringAttribute{Computed: true, MarkdownDescription: "The display name of the identity."},
		"unique_name":  schema.StringAttribute{Computed: true, MarkdownDescription: "The unique name (sign-in address) of the identity."},
		"descriptor":   schema.StringAttribute{Computed: true, MarkdownDescription: "The descriptor of the identity."},
	}
}

func pipelineApprovalsIdentityObject(description string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Computed:            true,
		MarkdownDescription: description,
		Attributes:          pipelineApprovalsIdentityAttributes(),
	}
}

func pipelineApprovalsHistoryAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"assigned_to": pipelineApprovalsIdentityObject("The identity the approval was assigned to."),
		"comment":     schema.StringAttribute{Computed: true, MarkdownDescription: "Comment recorded with this history entry."},
		"created_by":  pipelineApprovalsIdentityObject("The identity that created this history entry."),
		"created_on":  schema.StringAttribute{Computed: true, MarkdownDescription: "RFC 3339 timestamp at which this history entry was created."},
	}
}

func pipelineApprovalsStepAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"actual_approver":   pipelineApprovalsIdentityObject("The identity that approved or rejected the step."),
		"assigned_approver": pipelineApprovalsIdentityObject("The identity that should approve the step."),
		"comment":           schema.StringAttribute{Computed: true, MarkdownDescription: "Comment recorded with the step."},
		"deferred_to":       schema.StringAttribute{Computed: true, MarkdownDescription: "RFC 3339 timestamp the step is deferred to, when it is deferred."},
		"history": schema.ListNestedAttribute{
			Computed:            true,
			MarkdownDescription: "History of the step (reassignments).",
			NestedObject:        schema.NestedAttributeObject{Attributes: pipelineApprovalsHistoryAttributes()},
		},
		"initiated_on":     schema.StringAttribute{Computed: true, MarkdownDescription: "RFC 3339 timestamp at which the step was initiated."},
		"last_modified_by": pipelineApprovalsIdentityObject("The identity that last modified the step."),
		"last_modified_on": schema.StringAttribute{Computed: true, MarkdownDescription: "RFC 3339 timestamp at which the step was last modified."},
		"order":            schema.Int64Attribute{Computed: true, MarkdownDescription: "Order in which the approvers are allowed to approve."},
		"permissions": schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "The calling identity's permissions on the step. Set only when `expand` includes `permissions`.",
		},
		"status": schema.StringAttribute{Computed: true, MarkdownDescription: "Current status of the step."},
	}
}

func pipelineApprovalsItemAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":     schema.StringAttribute{Computed: true, MarkdownDescription: "The UUID of the approval."},
		"status": schema.StringAttribute{Computed: true, MarkdownDescription: "The current status of the approval."},
		"comment": schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "The first comment recorded on one of the approval's steps (the service keeps comments on steps, not on the approval). Null when no step has a comment or `expand` excludes steps.",
		},
		"instructions": schema.StringAttribute{Computed: true, MarkdownDescription: "Instructions for the approver."},
		"approved_by_id": schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "The ID of the identity that acted on the approval (`steps[].actual_approver.id` of the first step that has one). Null when nobody has acted or `expand` excludes steps.",
		},
		"created_on":             schema.StringAttribute{Computed: true, MarkdownDescription: "RFC 3339 timestamp at which the approval was created."},
		"last_modified_on":       schema.StringAttribute{Computed: true, MarkdownDescription: "RFC 3339 timestamp at which the approval was last modified."},
		"execution_order":        schema.StringAttribute{Computed: true, MarkdownDescription: "Order in which the approvers can act: `anyOrder` or `inSequence`."},
		"min_required_approvers": schema.Int64Attribute{Computed: true, MarkdownDescription: "Minimum number of approvers that must approve for the approval to be approved."},
		"blocked_approvers": schema.ListNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Identities that are not allowed to approve.",
			NestedObject:        schema.NestedAttributeObject{Attributes: pipelineApprovalsIdentityAttributes()},
		},
		"permissions": schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "The calling identity's permissions on the approval. Set only when `expand` includes `permissions`.",
		},
		"pipeline": schema.SingleNestedAttribute{
			Computed:            true,
			MarkdownDescription: "The pipeline run the approval belongs to.",
			Attributes: map[string]schema.Attribute{
				"id":       schema.StringAttribute{Computed: true, MarkdownDescription: "The ID of the pipeline."},
				"name":     schema.StringAttribute{Computed: true, MarkdownDescription: "The name of the pipeline."},
				"run_id":   schema.StringAttribute{Computed: true, MarkdownDescription: "The ID of the pipeline run that owns the approval."},
				"run_name": schema.StringAttribute{Computed: true, MarkdownDescription: "The name of the pipeline run that owns the approval."},
			},
		},
		"steps": schema.ListNestedAttribute{
			Computed:            true,
			MarkdownDescription: "The steps of the approval. Empty when `expand` is `none`.",
			NestedObject:        schema.NestedAttributeObject{Attributes: pipelineApprovalsStepAttributes()},
		},
	}
}

func (d *PipelineApprovalsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the pipeline approvals of a project in Azure DevOps, optionally narrowed to one pipeline run, to given approval IDs, to approvals assigned to given identities or to one status.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Computed ID: `project_id/pipeline_run_id` when `pipeline_run_id` is set, otherwise `project_id`.",
			},
			"project_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The ID or name of the Azure DevOps project.",
			},
			"pipeline_run_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Integer run ID as a string. Only the approvals of this run are returned. The service has no run filter on its approvals list, so the provider filters the result by the run each approval belongs to.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexp.MustCompile(pipelineApprovalsRunIDPattern), "must be a positive integer run ID"),
				},
			},
			"approval_ids": schema.SetAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "UUIDs of the approvals to return.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.RegexMatches(regexp.MustCompile(pipelineApprovalsUUIDPattern), "must be a UUID")),
				},
			},
			"assigned_to": schema.SetAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Return only approvals assigned to these identities (identity IDs, descriptors or e-mail addresses).",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
				},
			},
			"state": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Return only approvals in this status, for example `pending`. Only one status can be given.",
				Validators:          []validator.String{stringvalidator.OneOf(pipelineApprovalsStates()...)},
			},
			"top": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "Return at most this many approvals.",
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
			},
			"expand": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "What to include with each approval: `none`, `steps`, `permissions` or `steps,permissions`. Defaults to `steps`.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexp.MustCompile(pipelineApprovalsExpandPattern), "must be one of none, steps, permissions, steps,permissions"),
				},
			},
			"approvals": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The approvals that match the filters.",
				NestedObject:        schema.NestedAttributeObject{Attributes: pipelineApprovalsItemAttributes()},
			},
		},
	}
}
