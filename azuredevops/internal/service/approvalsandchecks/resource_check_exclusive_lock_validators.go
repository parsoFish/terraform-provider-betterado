package approvalsandchecks

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

const (
	exclusiveLockTimeoutMinMinutes = 1
	exclusiveLockTimeoutMaxMinutes = 43200

	// exclusiveLockDefaultTimeoutMinutes is the timeout the check gets when none is configured.
	exclusiveLockDefaultTimeoutMinutes = exclusiveLockTimeoutMaxMinutes

	// exclusiveLockBehaviorSequential queues every run behind the one holding the lock.
	exclusiveLockBehaviorSequential = "sequential"
	// exclusiveLockBehaviorRunLatest keeps only the latest queued run and cancels the older ones.
	exclusiveLockBehaviorRunLatest = "runLatest"
)

var (
	exclusiveLockNonBlankPattern = regexp.MustCompile(`\S`)

	// exclusiveLockTargetResourceTypes are the resource types a check can be configured on.
	exclusiveLockTargetResourceTypes = []string{"endpoint", "environment", "queue", "repository", "securefile", "variablegroup"}
)

func exclusiveLockProjectIDValidators() []validator.String {
	return []validator.String{validate.UUIDStringCanonical()}
}

func exclusiveLockNonBlankValidators() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(exclusiveLockNonBlankPattern, "must not be empty or blank")}
}

func exclusiveLockTargetResourceTypeValidators() []validator.String {
	return []validator.String{stringvalidator.OneOf(exclusiveLockTargetResourceTypes...)}
}

func exclusiveLockBehaviorValidators() []validator.String {
	return []validator.String{stringvalidator.OneOf(exclusiveLockBehaviorSequential, exclusiveLockBehaviorRunLatest)}
}

func exclusiveLockTimeoutValidators() []validator.Int64 {
	return []validator.Int64{int64validator.Between(exclusiveLockTimeoutMinMinutes, exclusiveLockTimeoutMaxMinutes)}
}
