package workitemtracking

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	// workItemTagSeparator is how Azure DevOps joins System.Tags.
	workItemTagSeparator = ";"
	// workItemTagMaxLength is the longest tag the service accepts.
	workItemTagMaxLength = 400

	workItemRelParent     = "System.LinkTypes.Hierarchy-Reverse"
	workItemRelAttachment = "AttachedFile"
)

// ── additional_fields_json ────────────────────────────────────────────────────

type workItemJSONObjectValidator struct{}

// workItemJSONObject rejects a string that is not one JSON object (or is empty).
func workItemJSONObject() validator.String { return workItemJSONObjectValidator{} }

func (workItemJSONObjectValidator) Description(_ context.Context) string {
	return "value must be a JSON object"
}

func (v workItemJSONObjectValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (workItemJSONObjectValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	raw := req.ConfigValue.ValueString()
	if raw == "" {
		return
	}
	var fields map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid additional_fields_json",
			fmt.Sprintf("additional_fields_json must be a JSON object of field reference names to values: %v", err))
	}
}

// ── tags ──────────────────────────────────────────────────────────────────────

type workItemTagsValidator struct{}

// workItemTags validates every tag of the set: Azure DevOps stores System.Tags
// as one ";"-joined string, trims each tag, caps its length and treats tags as
// case-insensitive, so anything else would read back differently.
func workItemTags() validator.Set { return workItemTagsValidator{} }

func (workItemTagsValidator) Description(_ context.Context) string {
	return "tags must be non-blank, trimmed, free of ';', at most 400 characters and unique ignoring case"
}

func (v workItemTagsValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (workItemTagsValidator) ValidateSet(_ context.Context, req validator.SetRequest, resp *validator.SetResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	seen := map[string]string{}
	for _, elem := range req.ConfigValue.Elements() {
		s, ok := elem.(types.String)
		if !ok || s.IsNull() || s.IsUnknown() {
			continue
		}
		tag := s.ValueString()
		switch {
		case strings.TrimSpace(tag) == "":
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid tag", "a tag must not be empty or whitespace")
		case strings.Contains(tag, workItemTagSeparator):
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid tag",
				fmt.Sprintf("tag %q contains %q, which Azure DevOps uses to separate tags: it would be split in two", tag, workItemTagSeparator))
		case tag != strings.TrimSpace(tag):
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid tag",
				fmt.Sprintf("tag %q has leading or trailing whitespace, which Azure DevOps trims", tag))
		case len(tag) > workItemTagMaxLength:
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid tag",
				fmt.Sprintf("tag %q is longer than %d characters", tag, workItemTagMaxLength))
		default:
			key := strings.ToLower(tag)
			if prior, dup := seen[key]; dup {
				resp.Diagnostics.AddAttributeError(req.Path, "Duplicate tag",
					fmt.Sprintf("tags %q and %q differ only by case; Azure DevOps treats tags as case-insensitive", prior, tag))
				continue
			}
			seen[key] = tag
		}
	}
}

// ── relation target / rel ─────────────────────────────────────────────────────

type workItemRelValidator struct{}

// workItemRelNotManagedElsewhere rejects the link types that have their own attribute.
func workItemRelNotManagedElsewhere() validator.String { return workItemRelValidator{} }

func (workItemRelValidator) Description(_ context.Context) string {
	return "rel must not be the parent link (use parent_id) or an attachment (use attachment)"
}

func (v workItemRelValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (workItemRelValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	switch {
	case strings.EqualFold(req.ConfigValue.ValueString(), workItemRelParent):
		resp.Diagnostics.AddAttributeError(req.Path, "Unsupported link type",
			"the parent link is managed by parent_id; set parent_id instead of declaring it as a relation")
	case strings.EqualFold(req.ConfigValue.ValueString(), workItemRelAttachment):
		resp.Diagnostics.AddAttributeError(req.Path, "Unsupported link type",
			"attachments are managed by the attachment block; declare the file there")
	}
}

type workItemRelTargetValidator struct{}

// workItemRelTarget accepts a work item id (digits) or an absolute URI, and rejects a
// work item URL, which the service would hand back as an id and so differ from config.
func workItemRelTarget() validator.String { return workItemRelTargetValidator{} }

func (workItemRelTargetValidator) Description(_ context.Context) string {
	return "target must be a work item id or an absolute URI that is not a work item URL"
}

func (v workItemRelTargetValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (workItemRelTargetValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	target := req.ConfigValue.ValueString()
	if id, err := strconv.Atoi(target); err == nil {
		if id < 1 {
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid target", "a work item id must be at least 1")
		}
		return
	}
	if workItemIDFromURL(target) != "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid target",
			"use the numeric work item id instead of a work item URL")
		return
	}
	if !strings.Contains(target, "://") || strings.TrimSpace(target) != target {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid target",
			fmt.Sprintf("target %q must be a work item id or an absolute URI such as https://... or vstfs:///...", target))
	}
}

// ── attachment content ────────────────────────────────────────────────────────

type workItemBase64Validator struct{}

// workItemBase64 rejects a string that is not standard base64.
func workItemBase64() validator.String { return workItemBase64Validator{} }

func (workItemBase64Validator) Description(_ context.Context) string {
	return "value must be standard base64"
}

func (v workItemBase64Validator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (workItemBase64Validator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := base64.StdEncoding.DecodeString(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid base64 content",
			fmt.Sprintf("content_base64 must be standard base64 (for example filebase64(\"file\")): %v", err))
	}
}
