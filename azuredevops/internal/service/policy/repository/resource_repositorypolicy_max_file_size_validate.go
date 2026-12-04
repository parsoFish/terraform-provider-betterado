package repository

import (
	"context"
	"fmt"
	"math"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// maxFileSizeUnitBytes is 1 MiB in bytes: max_file_size is expressed in MiB and
// the service stores bytes.
const maxFileSizeUnitBytes float64 = 1024 * 1024

// maxFileSizeMiBToBytes converts a size in MiB to the whole number of bytes the
// service stores. It rejects a size that is not positive, not finite, or not a
// whole number of bytes, so that what is written is exactly what is read back.
func maxFileSizeMiBToBytes(mib float64) (int64, error) {
	if math.IsNaN(mib) || math.IsInf(mib, 0) || mib <= 0 {
		return 0, fmt.Errorf("must be greater than 0 MiB, got %v", mib)
	}
	bytes := mib * maxFileSizeUnitBytes
	if bytes != math.Trunc(bytes) {
		return 0, fmt.Errorf("must be a whole number of bytes (a multiple of 1/1048576 MiB), got %v MiB", mib)
	}
	if bytes >= math.MaxInt64 {
		return 0, fmt.Errorf("is too large, got %v MiB", mib)
	}
	return int64(bytes), nil
}

// maxFileSizeMiBValidator accepts the sizes the service accepts: any positive
// size that is a whole number of bytes, not only the sizes the portal offers.
type maxFileSizeMiBValidator struct{}

var _ validator.Float64 = maxFileSizeMiBValidator{}

func (maxFileSizeMiBValidator) Description(_ context.Context) string {
	return "must be greater than 0 and a whole number of bytes (MiB * 1048576)"
}

func (v maxFileSizeMiBValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (maxFileSizeMiBValidator) ValidateFloat64(_ context.Context, req validator.Float64Request, resp *validator.Float64Response) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := maxFileSizeMiBToBytes(req.ConfigValue.ValueFloat64()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid max_file_size", err.Error())
	}
}
