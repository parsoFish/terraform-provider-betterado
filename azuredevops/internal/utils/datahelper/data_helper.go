package datahelper

import (
	"fmt"

	"github.com/ahmetb/go-linq"
)

// JoinMap converts a map into a string by a give key/value separator
func JoinMap(permissions map[string]string, keyValueSeparator string, elementSeparator string) string {
	return linq.From(permissions).
		Select(func(i interface{}) interface{} {
			kv := i.(linq.KeyValue)
			return fmt.Sprintf(`%s %s "%s"`, kv.Key, keyValueSeparator, kv.Value)
		}).
		Aggregate(func(r interface{}, i interface{}) interface{} {
			if r.(string) == "" {
				return i
			}
			return r.(string) + elementSeparator + i.(string)
		}).(string)
}
