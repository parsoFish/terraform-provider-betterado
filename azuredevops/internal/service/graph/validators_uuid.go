package graph

import (
	"context"
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// uuidStringValidator rejects a string that is not a UUID in a form
// uuid.Parse accepts, so an invalid value fails at plan instead of apply.
type uuidStringValidator struct{}

// uuidString returns a validator.String that requires a UUID.
func uuidString() validator.String { return uuidStringValidator{} }

func (uuidStringValidator) Description(_ context.Context) string {
	return "value must be a UUID"
}

func (v uuidStringValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (uuidStringValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := uuid.Parse(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid UUID",
			fmt.Sprintf("%q is not a valid UUID: %s", req.ConfigValue.ValueString(), err),
		)
	}
}

// groupDescriptorPattern matches the SID a group descriptor encodes: S-1-9 and
// at least five numeric components (the built-in and project groups have nine
// or ten).
var groupDescriptorPattern = regexp.MustCompile(`^S-1-9-\d+(-\d+){4,}$`)

const groupDescriptorPrefix = "vssgp."

// groupDescriptorValidator accepts only a well-formed group descriptor. The
// service accepts a caller-chosen descriptor on creation but, given a
// malformed one, answers TF400898 and still creates an unusable group
// (descriptor "ungrp.") that makes every later group listing fail; so a
// malformed value is rejected at plan.
type groupDescriptorValidator struct{}

// groupDescriptor returns a validator.String that requires a well-formed group descriptor.
func groupDescriptor() validator.String { return groupDescriptorValidator{} }

func (groupDescriptorValidator) Description(_ context.Context) string {
	return "value must be a group descriptor: " + groupDescriptorPrefix + " followed by the base64url encoding of a group SID (S-1-9-...)"
}

func (v groupDescriptorValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v groupDescriptorValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	value := req.ConfigValue.ValueString()
	if encoded, ok := strings.CutPrefix(value, groupDescriptorPrefix); ok {
		if sid, err := base64.RawURLEncoding.DecodeString(encoded); err == nil && groupDescriptorPattern.Match(sid) {
			return
		}
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Invalid group descriptor",
		fmt.Sprintf("%q is not a well-formed group descriptor: %s", value, v.Description(ctx)))
}
