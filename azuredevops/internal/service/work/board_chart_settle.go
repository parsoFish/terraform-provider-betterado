package work

// boardChartDefaultSettle: three reads in a row, because the replicas catch up one at a time.
var boardChartDefaultSettle = boardChartSettleConfig{stableReads: 3}
