package fetcher

import (
	"math"

	"fund-trace/internal/model"
)

// indexTimeLayout is how an index quote timestamp is rendered for display.
const indexTimeLayout = "2006-01-02 15:04:05"

// ApplyIndexEstimate derives each fund's intraday move from its benchmark
// index:
//
//	EstChangePct = IndexChangePct × benchmark weight
//	EstNAV       = UnitNAV × (1 + EstChangePct/100)
//
// This is the only intraday source left: fund companies no longer publish
// intraday valuations, so there is nothing to reconcile the estimate against.
// Funds without a benchmark index are marked NoBenchmark and left without an
// estimate; funds whose index has no quote are simply skipped. It mutates
// funds in place and returns the number of rows that received an estimate.
func ApplyIndexEstimate(
	funds map[string]*model.RealTimeFund,
	metas map[string]model.FundMeta,
	quotes map[string]model.IndexQuote,
) int {
	estimated := 0
	for code, fund := range funds {
		if fund == nil || !fund.Available {
			continue
		}

		meta, ok := metas[code]
		if !ok {
			continue
		}
		if meta.Confidence == model.ConfidenceNone || meta.IndexSecID == "" {
			fund.NoBenchmark = true
			continue
		}

		quote, ok := quotes[meta.IndexSecID]
		if !ok {
			continue
		}

		weight := meta.IndexWeight
		if weight <= 0 || weight > 1 {
			weight = DefaultIndexWeight
		}
		implied := quote.Change * weight

		fund.HasEstimate = true
		fund.Confidence = meta.Confidence
		fund.IndexName = quote.Name
		fund.IndexChangePct = roundTo(quote.Change, 4)
		fund.EstChangePct = roundTo(implied, 4)
		fund.EstNAV = roundTo(fund.UnitNAV*(1+implied/100), 4)
		fund.IndexTime = quote.At.Format(indexTimeLayout)
		estimated++
	}
	return estimated
}

func roundTo(v float64, digits int) float64 {
	pow := math.Pow(10, float64(digits))
	return math.Round(v*pow) / pow
}
