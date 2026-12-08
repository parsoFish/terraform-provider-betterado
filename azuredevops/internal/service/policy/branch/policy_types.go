package branch

import "github.com/google/uuid"

// Policy type IDs of the branch policies.
// https://learn.microsoft.com/en-us/rest/api/azure/devops/policy/types/list
var (
	MinReviewerCount  = uuid.MustParse("fa4e907d-c16b-4a4c-9dfa-4906e5d171dd")
	BuildValidation   = uuid.MustParse("0609b952-1397-4640-95ec-e00a01b2c241")
	AutoReviewers     = uuid.MustParse("fd2167ab-b0be-447a-8ec8-39368250530e")
	WorkItemLinking   = uuid.MustParse("40e92b44-2fe1-4dd6-b3d8-74a9c21d0c6e")
	CommentResolution = uuid.MustParse("c6a1889d-b943-4856-b76f-9e46bb6b0df2")
	MergeTypes        = uuid.MustParse("fa4e907d-c16b-4a4c-9dfa-4916e5d171ab")
	StatusCheck       = uuid.MustParse("cbdc66da-9728-4af8-aada-9a5a32e4a226")
	// CopilotCodeReview is "Automatic Copilot code review".
	CopilotCodeReview = uuid.MustParse("6b227907-7d27-46ea-841a-7f6fe96eef5c")
	// ProofOfPresence is "Proof Of Presence".
	ProofOfPresence = uuid.MustParse("67ed70bd-2a6b-4006-af44-be590463f46d")
)
