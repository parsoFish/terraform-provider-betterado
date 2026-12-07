//go:build all || location

package location

import (
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func nullStr() types.String { return types.StringNull() }
func nullMap() types.Map    { return types.MapNull(types.StringType) }
func nullInt() types.Int64  { return types.Int64Null() }

func mustServiceDefinitionSet(pairs [][2]string) types.Set {
	values := []attr.Value{}
	for _, p := range pairs {
		obj, d := types.ObjectValue(serviceDefinitionMappingTypes, map[string]attr.Value{
			"access_mapping_moniker": types.StringValue(p[0]),
			"location":               types.StringValue(p[1]),
		})
		if d.HasError() {
			panic(d.Errors()[0].Detail())
		}
		values = append(values, obj)
	}
	set, d := types.SetValue(types.ObjectType{AttrTypes: serviceDefinitionMappingTypes}, values)
	if d.HasError() {
		panic(d.Errors()[0].Detail())
	}
	return set
}

func mustServiceDefinitionMap(m map[string]string) types.Map {
	values := map[string]attr.Value{}
	for k, v := range m {
		values[k] = types.StringValue(v)
	}
	out, d := types.MapValue(types.StringType, values)
	if d.HasError() {
		panic(d.Errors()[0].Detail())
	}
	return out
}

func ptrUUID(u uuid.UUID) *uuid.UUID { return &u }

func pathRoot(name string) path.Path { return path.Root(name) }

type validatorResponse struct{ validator.StringResponse }

func validatorRequest(value string) validator.StringRequest {
	return validator.StringRequest{Path: path.Root("identifier"), ConfigValue: types.StringValue(value)}
}
