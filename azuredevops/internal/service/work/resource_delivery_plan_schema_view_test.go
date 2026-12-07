//go:build all || work

package work

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func deliveryPlanViewTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewDeliveryPlanResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func TestDeliveryPlanResource_Schema_ViewAttributes(t *testing.T) {
	s := deliveryPlanViewTestSchema(t)

	for _, name := range []string{"description", "criteria", "markers", "style_settings"} {
		assert.True(t, s.Attributes[name].IsOptional() && s.Attributes[name].IsComputed(), name)
	}
	for _, name := range []string{"created_date", "modified_date", "revision", "created_by", "modified_by"} {
		assert.True(t, s.Attributes[name].IsComputed() && !s.Attributes[name].IsOptional(), name)
	}
	for _, role := range []string{"created_by", "modified_by"} {
		identity := s.Attributes[role].(schema.SingleNestedAttribute).Attributes
		assert.True(t, identity["id"].IsComputed() && identity["display_name"].IsComputed(), role)
		assert.NotContains(t, identity, "descriptor", "the service sends no descriptor")
		assert.NotContains(t, identity, "is_deleted_in_origin", "the service sends no isDeletedInOrigin")
	}

	clause := s.Attributes["criteria"].(schema.ListNestedAttribute).NestedObject.Attributes
	for _, name := range []string{"field_name", "operator", "value"} {
		assert.True(t, clause[name].IsRequired(), name)
	}
	for _, name := range []string{"index", "logical_operator"} {
		assert.True(t, clause[name].IsOptional() && clause[name].IsComputed(), name)
	}

	marker := s.Attributes["markers"].(schema.ListNestedAttribute).NestedObject.Attributes
	for _, name := range []string{"color", "date", "label"} {
		assert.True(t, marker[name].IsRequired(), name)
	}

	rule := s.Attributes["style_settings"].(schema.ListNestedAttribute).NestedObject.Attributes
	assert.True(t, rule["name"].IsRequired())
	for _, name := range []string{"is_enabled", "filter", "clauses"} {
		assert.True(t, rule[name].IsOptional() && rule[name].IsComputed(), name)
	}
	assert.True(t, rule["settings"].IsOptional() && !rule["settings"].IsComputed())
	ruleClause := rule["clauses"].(schema.ListNestedAttribute).NestedObject.Attributes
	assert.True(t, ruleClause["field_name"].IsRequired())
}

// A rule the plan says no more about is on, matches every card and has no
// clauses: the defaults keep a replaced rule from inheriting the old one's.
func TestDeliveryPlanResource_Schema_StyleRuleDefaults(t *testing.T) {
	rule := deliveryPlanViewTestSchema(t).Attributes["style_settings"].(schema.ListNestedAttribute).NestedObject.Attributes
	assert.NotNil(t, rule["is_enabled"].(schema.BoolAttribute).Default)
	assert.NotNil(t, rule["filter"].(schema.StringAttribute).Default)
	clauses := rule["clauses"].(schema.ListNestedAttribute)
	require.NotNil(t, clauses.Default)

	var resp defaults.ListResponse
	clauses.Default.DefaultList(context.Background(), defaults.ListRequest{}, &resp)
	assert.False(t, resp.PlanValue.IsNull())
	assert.Empty(t, resp.PlanValue.Elements())
}

func TestDeliveryPlanResource_Schema_ViewValidators(t *testing.T) {
	s := deliveryPlanViewTestSchema(t)

	date := s.Attributes["markers"].(schema.ListNestedAttribute).NestedObject.Attributes["date"].(schema.StringAttribute).Validators
	for _, ok := range []string{"2031-01-31T00:00:00Z", "2031-01-31T02:00:00+02:00", "2031-01-31T00:00:00.5Z"} {
		assert.True(t, deliveryPlanTestValidate(t, date, ok), ok)
	}
	for _, bad := range []string{"", "2031-01-31", "2031-13-31T00:00:00Z", "31 Jan 2031", "2031-01-31T00:00:00"} {
		assert.False(t, deliveryPlanTestValidate(t, date, bad), bad)
	}
	assert.Contains(t, deliveryPlanRFC3339Validator().Description(context.Background()), "RFC 3339")
	assert.Equal(t, deliveryPlanRFC3339Validator().Description(context.Background()), deliveryPlanRFC3339Validator().MarkdownDescription(context.Background()))

	color := s.Attributes["markers"].(schema.ListNestedAttribute).NestedObject.Attributes["color"].(schema.StringAttribute).Validators
	assert.True(t, deliveryPlanTestValidate(t, color, "#ff0000"))
	assert.False(t, deliveryPlanTestValidate(t, color, " "))

	field := s.Attributes["criteria"].(schema.ListNestedAttribute).NestedObject.Attributes["field_name"].(schema.StringAttribute).Validators
	assert.True(t, deliveryPlanTestValidate(t, field, "System.Tags"))
	assert.False(t, deliveryPlanTestValidate(t, field, ""))
	operator := s.Attributes["criteria"].(schema.ListNestedAttribute).NestedObject.Attributes["operator"].(schema.StringAttribute).Validators
	assert.False(t, deliveryPlanTestValidate(t, operator, "  "))

	ruleName := s.Attributes["style_settings"].(schema.ListNestedAttribute).NestedObject.Attributes["name"].(schema.StringAttribute).Validators
	assert.True(t, deliveryPlanTestValidate(t, ruleName, "Urgent"))
	assert.False(t, deliveryPlanTestValidate(t, ruleName, ""))
}

func TestDeliveryPlanDataSource_Read_ViewSettings(t *testing.T) {
	work := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	plan := deliveryPlanViewTestAPIPlan(t, 6, "roadmap")
	plan.Description = nil
	work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(plan, nil)

	resp := deliveryPlanTestReadDataSource(t, work, deliveryPlanTestProjectID.String(), deliveryPlanTestPlanID.String())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var m deliveryPlanModel
	require.False(t, resp.State.Get(context.Background(), &m).HasError())
	assert.Equal(t, int64(6), m.Revision.ValueInt64())
	assert.Len(t, m.Criteria.Elements(), 1)
	assert.Len(t, m.Markers.Elements(), 1)
	assert.Len(t, m.StyleSettings.Elements(), 1)
	assert.Equal(t, "Fabrikam Admin", m.ModifiedBy.Attributes()["display_name"].(types.String).ValueString())
	assert.True(t, m.Description.IsNull())
}

func TestDeliveryPlanDataSource_Schema_ViewAttributesAreComputed(t *testing.T) {
	var resp datasource.SchemaResponse
	(&DeliveryPlanDataSource{}).Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	for _, name := range []string{"description", "criteria", "markers", "style_settings", "created_date", "modified_date", "revision", "created_by", "modified_by"} {
		assert.True(t, resp.Schema.Attributes[name].IsComputed(), name)
	}
}
