package core

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A set with a null element does not decode into strings, and a write that took the result
// for an empty set removed every member, administrator or tag: the plan must reject it.
func TestSetsThatReplaceWhatTheServiceHolds_rejectANullElement(t *testing.T) {
	for _, tc := range []struct {
		name, attribute string
		resource        resource.Resource
	}{
		{"team", "members", NewTeamResource()},
		{"team", "administrators", NewTeamResource()},
		{"team_members", "members", NewTeamMembersResource()},
		{"team_administrators", "administrators", NewTeamAdministratorsResource()},
		{"project_tags", "tags", NewProjectTagsResource()},
	} {
		t.Run(tc.name+"/"+tc.attribute, func(t *testing.T) {
			var schemaResp resource.SchemaResponse
			tc.resource.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
			set, ok := schemaResp.Schema.Attributes[tc.attribute].(schema.SetAttribute)
			require.True(t, ok)
			rejects := func(values ...attr.Value) bool {
				resp := validator.SetResponse{}
				for _, v := range set.Validators {
					v.ValidateSet(context.Background(), validator.SetRequest{
						Path:        path.Root(tc.attribute),
						ConfigValue: types.SetValueMust(types.StringType, values),
					}, &resp)
				}
				return resp.Diagnostics.HasError()
			}
			assert.True(t, rejects(types.StringValue("a"), types.StringNull()), "a null element")
			assert.False(t, rejects(types.StringValue("a"), types.StringUnknown()), "an element not known yet")
		})
	}
}
