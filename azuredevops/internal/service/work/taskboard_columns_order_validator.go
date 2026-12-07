package work

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

// taskboardColumnsOrderMatchesPosition rejects a column whose configured
// `order` differs from its position in the list. The service stores the columns
// in the sequence sent and numbers them from 0 whatever order was sent, so any
// other value is never read back and an apply would wait out its poll and fail.
type taskboardColumnsOrderMatchesPosition struct{}

func (taskboardColumnsOrderMatchesPosition) Description(context.Context) string {
	return "each `order` must equal the column's zero-based position in the list"
}

func (v taskboardColumnsOrderMatchesPosition) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (taskboardColumnsOrderMatchesPosition) ValidateList(_ context.Context, req validator.ListRequest, resp *validator.ListResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	for i, elem := range req.ConfigValue.Elements() {
		obj, ok := elem.(basetypes.ObjectValue)
		if !ok || obj.IsNull() || obj.IsUnknown() {
			continue
		}
		order, ok := obj.Attributes()["order"].(basetypes.Int64Value)
		if !ok || order.IsNull() || order.IsUnknown() {
			continue
		}
		if order.ValueInt64() != int64(i) {
			resp.Diagnostics.AddAttributeError(
				req.Path,
				"Invalid taskboard column order",
				fmt.Sprintf("columns[%d].order is %d, but the service numbers the columns from 0 in the sequence given, so the order of this column can only be %d. Omit order, or list the columns in the order you want.", i, order.ValueInt64(), i),
			)
		}
	}
}

var _ validator.List = taskboardColumnsOrderMatchesPosition{}
