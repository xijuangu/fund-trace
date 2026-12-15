package fetcher

import (
	"math"
	"testing"
	"time"

	"fund-trace/internal/model"
)

func approxEqual(a, b, eps float64) bool {
	return math.Abs(a-b) <= eps
}

func fundWithNAV(unitNAV float64) *model.RealTimeFund {
	return &model.RealTimeFund{
		Code:      "020602",
		UnitNAV:   unitNAV,
		NAVDate:   "2026-12-14",
		Available: true,
	}
}

func indexMeta(code, secid string, weight float64, conf model.EstimateConfidence) model.FundMeta {
	return model.FundMeta{
		Code:        code,
		IndexCode:   "H30269",
		IndexSecID:  secid,
		IndexWeight: weight,
		Confidence:  conf,
	}
}

var quoteAt = time.Date(2026, 12, 15, 14, 2, 22, 0, time.Local)

func indexQuotes(secid string, change float64) map[string]model.IndexQuote {
	return map[string]model.IndexQuote{
		secid: {Name: "红利低波", Change: change, At: quoteAt},
	}
}

func TestApplyIndexEstimate_DerivesFromIndex(t *testing.T) {
	funds := map[string]*model.RealTimeFund{"020602": fundWithNAV(1.1185)}
	metas := map[string]model.FundMeta{
		"020602": indexMeta("020602", "2.H30269", 0.95, model.ConfidenceStrong),
	}

	if n := ApplyIndexEstimate(funds, metas, indexQuotes("2.H30269", -1.37)); n != 1 {
		t.Fatalf("estimated = %d, want 1", n)
	}

	f := funds["020602"]
	if !f.HasEstimate {
		t.Fatal("HasEstimate = false, want true")
	}
	if f.Confidence != model.ConfidenceStrong {
		t.Errorf("Confidence = %v, want strong", f.Confidence)
	}
	if want := -1.3015; !approxEqual(f.EstChangePct, want, 0.0001) {
		t.Errorf("EstChangePct = %v, want %v", f.EstChangePct, want)
	}
	if want := 1.1039; !approxEqual(f.EstNAV, want, 0.0001) {
		t.Errorf("EstNAV = %v, want %v", f.EstNAV, want)
	}
	if want := -1.37; !approxEqual(f.IndexChangePct, want, 0.0001) {
		t.Errorf("IndexChangePct = %v, want %v", f.IndexChangePct, want)
	}
	if f.IndexName != "红利低波" {
		t.Errorf("IndexName = %q, want 红利低波", f.IndexName)
	}
	if f.IndexTime != "2026-12-15 14:02:22" {
		t.Errorf("IndexTime = %q, want 2026-12-15 14:02:22", f.IndexTime)
	}
}

// A weak benchmark still yields an estimate, but it must be marked so the UI
// can flag it.
func TestApplyIndexEstimate_WeakConfidenceMarked(t *testing.T) {
	funds := map[string]*model.RealTimeFund{"012349": fundWithNAV(0.4873)}
	metas := map[string]model.FundMeta{
		"012349": indexMeta("012349", "124.HSTECH", 0.95, model.ConfidenceWeak),
	}

	if n := ApplyIndexEstimate(funds, metas, indexQuotes("124.HSTECH", -1.27)); n != 1 {
		t.Fatalf("estimated = %d, want 1", n)
	}
	if got := funds["012349"].Confidence; got != model.ConfidenceWeak {
		t.Errorf("Confidence = %v, want weak", got)
	}
}

// Active funds have no benchmark: they are marked and left without an estimate.
func TestApplyIndexEstimate_ActiveFundMarkedNoBenchmark(t *testing.T) {
	funds := map[string]*model.RealTimeFund{"016068": fundWithNAV(1.1027)}
	metas := map[string]model.FundMeta{
		"016068": {Code: "016068", IndexWeight: 0.95, Confidence: model.ConfidenceNone},
	}

	if n := ApplyIndexEstimate(funds, metas, nil); n != 0 {
		t.Fatalf("estimated = %d, want 0", n)
	}
	f := funds["016068"]
	if f.HasEstimate {
		t.Error("HasEstimate = true, want false")
	}
	if !f.NoBenchmark {
		t.Error("NoBenchmark = false, want true")
	}
}

// A benchmark without a quote is not the same as having no benchmark at all.
func TestApplyIndexEstimate_MissingIndexQuote(t *testing.T) {
	funds := map[string]*model.RealTimeFund{"020602": fundWithNAV(1.1185)}
	metas := map[string]model.FundMeta{
		"020602": indexMeta("020602", "2.H30269", 0.95, model.ConfidenceStrong),
	}

	if n := ApplyIndexEstimate(funds, metas, nil); n != 0 {
		t.Fatalf("estimated = %d, want 0", n)
	}
	f := funds["020602"]
	if f.HasEstimate || f.NoBenchmark {
		t.Errorf("want neither estimate nor NoBenchmark, got %+v", f)
	}
}

func TestApplyIndexEstimate_UnavailableFundSkipped(t *testing.T) {
	funds := map[string]*model.RealTimeFund{"020602": {Code: "020602"}}
	metas := map[string]model.FundMeta{
		"020602": indexMeta("020602", "2.H30269", 0.95, model.ConfidenceStrong),
	}

	if n := ApplyIndexEstimate(funds, metas, indexQuotes("2.H30269", -1.37)); n != 0 {
		t.Fatalf("estimated = %d, want 0", n)
	}
	if funds["020602"].HasEstimate {
		t.Error("unavailable fund must not receive an estimate")
	}
}

func TestApplyIndexEstimate_WeightFallback(t *testing.T) {
	funds := map[string]*model.RealTimeFund{"020602": fundWithNAV(1.0)}
	// Zero weight must fall back to the 95% default instead of zeroing rows.
	metas := map[string]model.FundMeta{
		"020602": {Code: "020602", IndexCode: "H30269", IndexSecID: "2.H30269", Confidence: model.ConfidenceStrong},
	}

	ApplyIndexEstimate(funds, metas, indexQuotes("2.H30269", -1.0))
	if want := -0.95; !approxEqual(funds["020602"].EstChangePct, want, 0.0001) {
		t.Errorf("EstChangePct = %v, want %v (95%% default weight)", funds["020602"].EstChangePct, want)
	}
}
