//go:build all || provider_framework

package provider

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	servedResourceCount   = 299
	servedDataSourceCount = 522
)

func TestServedCounts(t *testing.T) {
	p := &BetteradoFrameworkProvider{}
	require.Len(t, p.Resources(context.Background()), servedResourceCount)
	require.Len(t, p.DataSources(context.Background()), servedDataSourceCount)
}
