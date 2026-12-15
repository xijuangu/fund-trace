package quotes

import (
	"errors"
	"math"
	"testing"
	"time"

	"fund-trace/internal/model"
)

type fakeFetcher struct {
	fundsFn    func() map[string]*model.RealTimeFund
	metas      map[string]*model.FundMeta
	quotes     map[string]model.IndexQuote
	indexErr   error
	indexCalls int
	metaCalls  int
}

func (f *fakeFetcher) FetchFundNAVs(codes []string) map[string]*model.RealTimeFund {
	if f.fundsFn == nil {
		return map[string]*model.RealTimeFund{}
	}
	return f.fundsFn()
}

func (f *fakeFetcher) FetchFundMeta(code string) (*model.FundMeta, error) {
	f.metaCalls++
	if meta, ok := f.metas[code]; ok {
		return meta, nil
	}
	return &model.FundMeta{Code: code, IndexWeight: 0.95}, nil
}

func (f *fakeFetcher) FetchIndexQuotes(secids []string) (map[string]model.IndexQuote, error) {
	f.indexCalls++
	if f.indexErr != nil {
		return nil, f.indexErr
	}
	return f.quotes, nil
}

func indexFund() map[string]*model.RealTimeFund {
	return map[string]*model.RealTimeFund{
		"020602": {
			Code:          "020602",
			UnitNAV:       1.1185,
			PrevChangePct: 0.0341,
			NAVDate:       "2026-12-14",
			Available:     true,
		},
	}
}

func indexFundMeta() map[string]*model.FundMeta {
	return map[string]*model.FundMeta{
		"020602": {
			Code:        "020602",
			IndexCode:   "H30269",
			IndexSecID:  "2.H30269",
			IndexWeight: 0.95,
			Confidence:  model.ConfidenceStrong,
		},
	}
}

func redDividendIndexQuotes() map[string]model.IndexQuote {
	return map[string]model.IndexQuote{
		"2.H30269": {Name: "红利低波", Change: -1.37, At: time.Now()},
	}
}

// The estimate is always derived from the index: there is no upstream
// valuation left to reconcile against.
func TestFundQuotesDerivesFromIndex(t *testing.T) {
	f := &fakeFetcher{
		fundsFn: indexFund,
		metas:   indexFundMeta(),
		quotes:  redDividendIndexQuotes(),
	}
	s := New(f, nil)

	got := s.FundQuotes([]string{"020602"})["020602"]
	if !got.HasEstimate {
		t.Fatal("HasEstimate = false, want true")
	}
	if want := -1.3015; math.Abs(got.EstChangePct-want) > 0.0001 {
		t.Errorf("EstChangePct = %v, want %v", got.EstChangePct, want)
	}
	if got.IndexStale {
		t.Error("IndexStale = true, want false for a fresh snapshot")
	}
}

// A failing index endpoint must not blank the estimates while a snapshot is
// still reusable.
func TestFundQuotesUsesCachedSnapshotOnFailure(t *testing.T) {
	f := &fakeFetcher{
		fundsFn: indexFund,
		metas:   indexFundMeta(),
		quotes:  redDividendIndexQuotes(),
	}
	s := New(f, nil)

	if got := s.FundQuotes([]string{"020602"})["020602"]; !got.HasEstimate {
		t.Fatal("first call: HasEstimate = false, want true")
	}

	f.indexErr = errors.New("EOF")
	got := s.FundQuotes([]string{"020602"})["020602"]
	if !got.HasEstimate {
		t.Fatal("second call: estimate should still come from the cached snapshot")
	}
	if want := -1.3015; math.Abs(got.EstChangePct-want) > 0.0001 {
		t.Errorf("EstChangePct = %v, want %v", got.EstChangePct, want)
	}
}

func TestFundQuotesNoSnapshotNoEstimate(t *testing.T) {
	f := &fakeFetcher{
		fundsFn:  indexFund,
		metas:    indexFundMeta(),
		indexErr: errors.New("EOF"),
	}
	s := New(f, nil)

	got := s.FundQuotes([]string{"020602"})["020602"]
	if got.HasEstimate {
		t.Fatal("HasEstimate = true without any index snapshot")
	}
	if got.NoBenchmark {
		t.Error("NoBenchmark must stay false: the fund does have a benchmark")
	}
	if got.UnitNAV != 1.1185 {
		t.Errorf("UnitNAV = %v, want the confirmed NAV", got.UnitNAV)
	}
}

// After a failure the service backs off instead of hammering the endpoint.
func TestFundQuotesBacksOffAfterFailure(t *testing.T) {
	f := &fakeFetcher{
		fundsFn: indexFund,
		metas:   indexFundMeta(),
		quotes:  redDividendIndexQuotes(),
	}
	s := New(f, nil)
	s.FundQuotes([]string{"020602"}) // call 1: success

	f.indexErr = errors.New("EOF")
	s.FundQuotes([]string{"020602"}) // call 2: failure, starts backoff
	if f.indexCalls != 2 {
		t.Fatalf("indexCalls = %d, want 2", f.indexCalls)
	}

	s.FundQuotes([]string{"020602"}) // call 3: inside backoff, no request
	if f.indexCalls != 2 {
		t.Fatalf("indexCalls = %d, want 2 while backing off", f.indexCalls)
	}
}

// Past the fresh window the estimate is still shown, but flagged.
func TestFundQuotesMarksStaleSnapshot(t *testing.T) {
	f := &fakeFetcher{
		fundsFn: indexFund,
		metas:   indexFundMeta(),
		quotes:  redDividendIndexQuotes(),
	}
	s := New(f, nil)
	s.freshTTL = time.Nanosecond
	s.retryBackoff = time.Hour

	s.FundQuotes([]string{"020602"}) // warm snapshot

	f.indexErr = errors.New("EOF")
	got := s.FundQuotes([]string{"020602"})["020602"]
	if !got.HasEstimate {
		t.Fatal("HasEstimate = false, want the cached snapshot to be used")
	}
	if !got.IndexStale {
		t.Error("IndexStale = false, want true past the fresh window")
	}
}

// Past the maximum age the estimate is dropped rather than shown as live.
func TestFundQuotesDropsTooOldSnapshot(t *testing.T) {
	f := &fakeFetcher{
		fundsFn: indexFund,
		metas:   indexFundMeta(),
		quotes:  redDividendIndexQuotes(),
	}
	s := New(f, nil)
	s.freshTTL = time.Nanosecond
	s.maxTTL = time.Nanosecond
	s.retryBackoff = time.Hour

	s.FundQuotes([]string{"020602"}) // warm snapshot

	f.indexErr = errors.New("EOF")
	if got := s.FundQuotes([]string{"020602"})["020602"]; got.HasEstimate {
		t.Error("HasEstimate = true, want the too-old snapshot to be dropped")
	}
}

func TestFundQuotesMarksActiveFundNoBenchmark(t *testing.T) {
	f := &fakeFetcher{
		fundsFn: func() map[string]*model.RealTimeFund {
			return map[string]*model.RealTimeFund{
				"016068": {Code: "016068", UnitNAV: 1.1027, NAVDate: "2026-12-14", Available: true},
			}
		},
		metas: map[string]*model.FundMeta{
			"016068": {Code: "016068", IndexWeight: 0.95, Confidence: model.ConfidenceNone},
		},
		quotes: redDividendIndexQuotes(),
	}
	s := New(f, nil)

	got := s.FundQuotes([]string{"016068"})["016068"]
	if got.HasEstimate {
		t.Error("HasEstimate = true, want false for an active fund")
	}
	if !got.NoBenchmark {
		t.Error("NoBenchmark = false, want true")
	}
}

func TestFundQuotesFetchesMetaOnce(t *testing.T) {
	f := &fakeFetcher{
		fundsFn: indexFund,
		metas:   indexFundMeta(),
		quotes:  redDividendIndexQuotes(),
	}
	s := New(f, nil)

	s.FundQuotes([]string{"020602"})
	s.FundQuotes([]string{"020602"})
	if f.metaCalls != 1 {
		t.Errorf("metaCalls = %d, want 1 (metadata must be cached)", f.metaCalls)
	}
}
