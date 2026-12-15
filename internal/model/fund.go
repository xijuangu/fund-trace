package model

import "time"

type FundType int

const (
	FundMixed FundType = iota
	FundStock
	FundBond
	FundIndex
	FundUnknown
)

type Fund struct {
	Code    string
	Name    string
	Type    FundType
	AddedAt time.Time
}

// EstimateConfidence grades how much trust an intraday estimate deserves.
type EstimateConfidence int

const (
	// ConfidenceNone means the fund has no usable benchmark index, so no
	// intraday estimate can be produced at all.
	ConfidenceNone EstimateConfidence = iota
	// ConfidenceStrong is a domestic equity index fund whose NAV tracks its
	// benchmark almost one-to-one.
	ConfidenceStrong
	// ConfidenceWeak is a QDII or commodity fund: FX settlement, NAV lag and
	// tracking error make the index move only a loose proxy.
	ConfidenceWeak
)

// IndexQuote is one benchmark index's intraday move.
type IndexQuote struct {
	Name   string
	Change float64 // percent
	At     time.Time
}

// RealTimeFund is one fund's latest confirmed NAV plus an optional intraday
// estimate.
//
// Public fund intraday valuations were withdrawn industry-wide, so the only
// authoritative number is the previous trading day's NAV (UnitNAV). The
// intraday part is derived from the benchmark index:
//
//	EstChangePct = IndexChangePct × benchmark weight
//	EstNAV       = UnitNAV × (1 + EstChangePct/100)
//
// HasEstimate stays false when the fund has no benchmark (NoBenchmark) or when
// no index quote could be obtained; in that case only the confirmed NAV and
// its own daily change are meaningful.
type RealTimeFund struct {
	Code      string
	Name      string
	Available bool // false when the confirmed NAV could not be fetched

	UnitNAV        float64 // 单位净值 (T-1)
	AccumulatedNAV float64 // 累计净值 (T-1)
	PrevChangePct  float64 // T-1 日涨跌%
	NAVDate        string  // 净值日期

	// Intraday estimate. Meaningful only when HasEstimate is true.
	HasEstimate    bool
	NoBenchmark    bool // active fund: no benchmark index to derive from
	Confidence     EstimateConfidence
	IndexName      string
	IndexChangePct float64
	EstChangePct   float64
	EstNAV         float64
	IndexTime      string // 指数行情时间
	IndexStale     bool   // 指数快照已超过新鲜期
}

// FundMeta describes how a fund tracks its benchmark index.
// It is cached in the funds table so the lookup only happens once per fund.
type FundMeta struct {
	Code        string
	IndexCode   string  // benchmark index code, e.g. "H30269"; empty for active funds
	IndexSecID  string  // East Money secid, e.g. "2.H30269"
	IndexWeight float64 // benchmark weight of the index, e.g. 0.95
	Confidence  EstimateConfidence
}
