package memberentitlementmanagement

import (
	"fmt"

	linq "github.com/ahmetb/go-linq"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
)

// operationErrorMessage formats the errors of the failed results of a bulk entitlement operation. The three
// result types carry the same two fields, which the accessors expose.
func operationErrorMessage[T any](results *[]T, isSuccess func(T) *bool, errs func(T) *[]azuredevops.KeyValuePair) string {
	errMsg := "Unknown API error"
	if results != nil && len(*results) > 0 {
		errMsg = linq.From(*results).
			Where(func(elem interface{}) bool {
				return !*isSuccess(elem.(T))
			}).
			SelectMany(func(elem interface{}) linq.Query {
				failed := errs(elem.(T))
				if failed == nil {
					key := interface{}("0000")
					value := interface{}("Unknown API error")
					return linq.From([]azuredevops.KeyValuePair{
						{
							Key:   &key,
							Value: &value,
						},
					})
				}
				return linq.From(*failed)
			}).
			SelectT(func(err azuredevops.KeyValuePair) string {
				return fmt.Sprintf("(%v) %s", *err.Key, *err.Value)
			}).
			AggregateT(func(agg string, elem string) string {
				return agg + "\n" + elem
			}).(string)
	}
	return errMsg
}

// getUserEntitlementAPIErrorMessage formats API error messages for user entitlement operations.
func getUserEntitlementAPIErrorMessage(operationResults *[]memberentitlementmanagement.UserEntitlementOperationResult) string {
	return operationErrorMessage(operationResults,
		func(r memberentitlementmanagement.UserEntitlementOperationResult) *bool { return r.IsSuccess },
		func(r memberentitlementmanagement.UserEntitlementOperationResult) *[]azuredevops.KeyValuePair {
			return r.Errors
		})
}

// getGroupEntitlementAPIErrorMessage formats API error messages for group entitlement operations.
func getGroupEntitlementAPIErrorMessage(operationResults *[]memberentitlementmanagement.GroupOperationResult) string {
	return operationErrorMessage(operationResults,
		func(r memberentitlementmanagement.GroupOperationResult) *bool { return r.IsSuccess },
		func(r memberentitlementmanagement.GroupOperationResult) *[]azuredevops.KeyValuePair { return r.Errors })
}

// getServicePrincipalEntitlementAPIErrorMessage formats API error messages for service principal entitlement operations.
func getServicePrincipalEntitlementAPIErrorMessage(operationResults *[]memberentitlementmanagement.ServicePrincipalEntitlementOperationResult) string {
	return operationErrorMessage(operationResults,
		func(r memberentitlementmanagement.ServicePrincipalEntitlementOperationResult) *bool {
			return r.IsSuccess
		},
		func(r memberentitlementmanagement.ServicePrincipalEntitlementOperationResult) *[]azuredevops.KeyValuePair {
			return r.Errors
		})
}
