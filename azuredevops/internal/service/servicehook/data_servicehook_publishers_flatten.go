package servicehook

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/forminput"
)

// flattenInputDescriptors turns API input descriptors into the data source's
// nested attribute. The result is never nil, so the attribute is an empty list
// rather than null.
func flattenInputDescriptors(ctx context.Context, descriptors *[]forminput.InputDescriptor) ([]inputDescriptorModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := make([]inputDescriptorModel, 0)
	if descriptors == nil {
		return out, diags
	}
	for _, in := range *descriptors {
		dependencies, d := types.ListValueFrom(ctx, types.StringType, derefStrings(in.DependencyInputIds))
		diags.Append(d...)

		m := inputDescriptorModel{
			ID:                         optString(in.Id),
			Name:                       optString(in.Name),
			Description:                optString(in.Description),
			Type:                       optString(in.Type),
			GroupName:                  optString(in.GroupName),
			ValueHint:                  optString(in.ValueHint),
			IsConfidential:             optBool(in.IsConfidential),
			UseInDefaultDescription:    optBool(in.UseInDefaultDescription),
			HasDynamicValueInformation: optBool(in.HasDynamicValueInformation),
			DependencyInputIDs:         dependencies,
			DataType:                   types.StringNull(),
			IsRequired:                 types.BoolNull(),
			MinLength:                  types.Int64Null(),
			MaxLength:                  types.Int64Null(),
			MinValue:                   types.StringNull(),
			MaxValue:                   types.StringNull(),
			Pattern:                    types.StringNull(),
			DefaultValue:               types.StringNull(),
			IsLimitedToPossibleValues:  types.BoolNull(),
		}
		m.InputMode = types.StringNull()
		if in.InputMode != nil {
			m.InputMode = types.StringValue(string(*in.InputMode))
		}
		if v := in.Validation; v != nil {
			if v.DataType != nil {
				m.DataType = types.StringValue(string(*v.DataType))
			}
			m.IsRequired = optBool(v.IsRequired)
			if v.MinLength != nil {
				m.MinLength = types.Int64Value(int64(*v.MinLength))
			}
			if v.MaxLength != nil {
				m.MaxLength = types.Int64Value(int64(*v.MaxLength))
			}
			if v.MinValue != nil {
				m.MinValue = types.StringValue(v.MinValue.Text('f', -1))
			}
			if v.MaxValue != nil {
				m.MaxValue = types.StringValue(v.MaxValue.Text('f', -1))
			}
			m.Pattern = optString(v.Pattern)
		}
		possible := []string{}
		if v := in.Values; v != nil {
			m.DefaultValue = optString(v.DefaultValue)
			m.IsLimitedToPossibleValues = optBool(v.IsLimitedToPossibleValues)
			if v.PossibleValues != nil {
				for _, pv := range *v.PossibleValues {
					if pv.Value != nil {
						possible = append(possible, *pv.Value)
					}
				}
			}
		}
		m.PossibleValues, d = types.ListValueFrom(ctx, types.StringType, possible)
		diags.Append(d...)
		out = append(out, m)
	}
	return out, diags
}

func optString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

func optBool(b *bool) types.Bool {
	if b == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*b)
}

func derefStrings(s *[]string) []string {
	if s == nil {
		return []string{}
	}
	return *s
}
