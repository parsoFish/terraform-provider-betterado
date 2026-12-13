package policybase

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
)

func boolPtr(b bool) *bool { return &b }

// Expand builds the API configuration, and the project it belongs to, from the
// values of a plan.
func (s Spec) Expand(ctx context.Context, in Values) (*policy.PolicyConfiguration, string, diag.Diagnostics) {
	var diags diag.Diagnostics
	projectID := in.String(attrProjectID).ValueString()

	settings, d := s.Layout.expandSettings(ctx, s, in)
	diags.Append(d...)
	if diags.HasError() {
		return nil, "", diags
	}

	typeID := s.TypeID
	pc := &policy.PolicyConfiguration{
		IsEnabled:  boolPtr(in.Bool(attrEnabled).ValueBool()),
		IsBlocking: boolPtr(in.Bool(attrBlocking).ValueBool()),
		Type:       &policy.PolicyTypeRef{Id: &typeID},
		Settings:   settings,
	}
	managed := in.Bool(attrEnterpriseManaged)
	if s.SendEnterpriseManagedAlways || (!managed.IsNull() && !managed.IsUnknown()) {
		pc.IsEnterpriseManaged = boolPtr(managed.ValueBool())
	}

	id := in.String(attrID)
	if !id.IsNull() && !id.IsUnknown() && id.ValueString() != "" {
		n, err := strconv.Atoi(id.ValueString())
		if err != nil {
			diags.AddError("Invalid policy ID",
				fmt.Sprintf("the policy configuration ID %q is not an integer", id.ValueString()))
			return nil, "", diags
		}
		pc.Id = &n
	}
	return pc, projectID, diags
}

// expandFields writes the settings keys of every field into out.
func (s Spec) expandFields(ctx context.Context, container Values, out map[string]any) diag.Diagnostics {
	var diags diag.Diagnostics
	for _, f := range s.Fields {
		diags.Append(f.encode(ctx, container, out)...)
		if diags.HasError() {
			return diags
		}
	}
	return diags
}

func (f Field) encode(ctx context.Context, in Values, out map[string]any) diag.Diagnostics {
	if f.Encode != nil {
		return f.Encode(ctx, in, out)
	}
	var diags diag.Diagnostics
	v := in[f.Attr]
	if f.Nullable && (v == nil || v.IsNull() || v.IsUnknown()) {
		return diags
	}
	switch t := v.(type) {
	case types.Bool:
		out[f.Key] = t.ValueBool()
	case types.Int64:
		out[f.Key] = t.ValueInt64()
	case types.Float64:
		out[f.Key] = t.ValueFloat64()
	case types.String:
		out[f.Key] = t.ValueString()
	case types.List:
		var items []string
		if !t.IsNull() && !t.IsUnknown() {
			diags.Append(t.ElementsAs(ctx, &items, false)...)
		}
		out[f.Key] = items
	default:
		diags.AddError("Unsupported policy attribute",
			fmt.Sprintf("attribute %s holds a %T, which the base has no encoder for", f.Attr, v))
	}
	return diags
}

// Flatten copies a configuration the service returned into a copy of prior. It
// is used for write responses as well as for reads, so no state is ever built
// from a read issued straight after a write.
func (s Spec) Flatten(ctx context.Context, prior Values, pc *policy.PolicyConfiguration, projectID string) (Values, diag.Diagnostics) {
	var diags diag.Diagnostics
	if pc == nil || pc.Id == nil {
		diags.AddError("Invalid policy configuration", "the service returned a policy configuration without an id")
		return nil, diags
	}
	if s.RefuseOtherType != nil && (pc.Type == nil || pc.Type.Id == nil || *pc.Type.Id != s.TypeID) {
		var got *uuid.UUID
		if pc.Type != nil {
			got = pc.Type.Id
		}
		summary, detail := s.RefuseOtherType(*pc.Id, got)
		diags.AddError(summary, detail)
		return nil, diags
	}

	out := prior.With(attrProjectID, types.StringValue(projectID)).
		With(attrID, types.StringValue(strconv.Itoa(*pc.Id))).
		With(attrEnabled, types.BoolValue(pc.IsEnabled != nil && *pc.IsEnabled)).
		With(attrBlocking, types.BoolValue(pc.IsBlocking != nil && *pc.IsBlocking)).
		With(attrEnterpriseManaged, types.BoolValue(pc.IsEnterpriseManaged != nil && *pc.IsEnterpriseManaged))

	revision := types.Int64Null()
	if pc.Revision != nil {
		revision = types.Int64Value(int64(*pc.Revision))
	}
	createdBy := types.StringValue("")
	if pc.CreatedBy != nil && pc.CreatedBy.DisplayName != nil {
		createdBy = types.StringValue(*pc.CreatedBy.DisplayName)
	}
	createdDate := types.StringValue("")
	if pc.CreatedDate != nil {
		layout := s.CreatedDateLayout
		if layout == "" {
			layout = time.RFC3339Nano
		}
		createdDate = types.StringValue(pc.CreatedDate.Time.UTC().Format(layout))
	}
	out = out.With(attrRevision, revision).With(attrCreatedBy, createdBy).With(attrCreatedDate, createdDate)

	settingsJSON, err := json.Marshal(pc.Settings)
	if err != nil {
		diags.AddError("Failed to marshal policy settings", err.Error())
		return nil, diags
	}
	if s.Wire != nil {
		if err := json.Unmarshal(settingsJSON, s.Wire()); err != nil {
			diags.AddError("Failed to unmarshal policy settings", err.Error())
			return nil, diags
		}
	}
	var raw map[string]interface{}
	if err := json.Unmarshal(settingsJSON, &raw); err != nil {
		diags.AddError("Failed to unmarshal policy settings map", err.Error())
		return nil, diags
	}

	diags.Append(s.Layout.flattenSettings(ctx, s, pc, raw, out)...)
	if diags.HasError() {
		return nil, diags
	}
	return out, diags
}

// flattenFields decodes every field from the service's settings.
func (s Spec) flattenFields(ctx context.Context, pc *policy.PolicyConfiguration, raw map[string]any) (Values, diag.Diagnostics) {
	var diags diag.Diagnostics
	values := make(Values, len(s.Fields))
	for _, f := range s.Fields {
		v, d := f.decode(ctx, pc, raw)
		diags.Append(d...)
		if d.HasError() {
			// Every bad setting is reported in one pass, as the copies did.
			continue
		}
		values[f.Attr] = v
	}
	if diags.HasError() {
		return nil, diags
	}
	return values, diags
}

func (f Field) decode(ctx context.Context, pc *policy.PolicyConfiguration, raw map[string]any) (attr.Value, diag.Diagnostics) {
	if f.Decode != nil {
		return f.Decode(ctx, pc, raw)
	}
	var diags diag.Diagnostics
	if f.Nullable {
		return f.decodeNullable(raw)
	}
	v := raw[f.Key]
	switch f.Schema.GetType() {
	case types.BoolType:
		return types.BoolValue(BoolCoerce(v)), diags
	case types.Int64Type:
		return types.Int64Value(int64Coerce(v)), diags
	case types.Float64Type:
		n, ok := v.(float64)
		if !ok {
			diags.AddError("Invalid policy settings", fmt.Sprintf("setting %s is %T, want a number", f.Key, v))
			return nil, diags
		}
		return types.Float64Value(n), diags
	case types.StringType:
		return types.StringValue(StringCoerce(v)), diags
	case types.ListType{ElemType: types.StringType}:
		items := []string{}
		if slice, ok := v.([]interface{}); ok {
			for _, item := range slice {
				items = append(items, StringCoerce(item))
			}
		}
		list, d := types.ListValueFrom(ctx, types.StringType, items)
		diags.Append(d...)
		return list, diags
	}
	diags.AddError("Unsupported policy attribute",
		fmt.Sprintf("attribute %s has no decoder for the service's settings", f.Attr))
	return nil, diags
}

// decodeNullable reads an Optional only bool or int64 setting: a key the
// service holds as null, or does not return, is null; a value of another type
// is refused rather than coerced.
func (f Field) decodeNullable(raw map[string]any) (attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics
	switch f.Schema.GetType() {
	case types.BoolType:
		switch v := raw[f.Key].(type) {
		case nil:
			return types.BoolNull(), diags
		case bool:
			return types.BoolValue(v), diags
		default:
			diags.AddError("Invalid policy settings", fmt.Sprintf("setting %s is %T, want a boolean", f.Key, v))
			return types.BoolNull(), diags
		}
	case types.Int64Type:
		switch v := raw[f.Key].(type) {
		case nil:
			return types.Int64Null(), diags
		case float64:
			if v != math.Trunc(v) {
				diags.AddError("Invalid policy settings", fmt.Sprintf("setting %s is %v, want an integer", f.Key, v))
				return types.Int64Null(), diags
			}
			return types.Int64Value(int64(v)), diags
		default:
			diags.AddError("Invalid policy settings", fmt.Sprintf("setting %s is %T, want an integer", f.Key, v))
			return types.Int64Null(), diags
		}
	}
	diags.AddError("Unsupported policy attribute",
		fmt.Sprintf("attribute %s is nullable but is neither a bool nor an int64", f.Attr))
	return nil, diags
}
