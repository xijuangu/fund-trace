package tui

import (
	"strings"
	"testing"

	"fund-trace/internal/model"
)

func TestRenderAssetTableRendersStockTrend(t *testing.T) {
	rows := []AssetRow{{
		Kind:      model.AssetKindStock,
		Market:    "sh",
		Code:      "600519",
		Name:      "贵州茅台",
		Available: true,
		Value:     1290.20,
		ChangePct: -1.59,
	}}

	trends := map[string][]float64{
		model.QuoteKey(model.AssetKindStock, "sh", "600519"): {-1.2, 0.3, -0.8, 1.1, -1.59},
	}

	out := RenderAssetTable(rows, trends, -1, 0, 20, 120)
	if strings.Contains(out, "  —\n") {
		t.Fatalf("expected stock row to render sparkline trend, got:\n%s", out)
	}
	if !strings.ContainsAny(out, "▁▂▃▄▅▆▇█") {
		t.Fatalf("expected sparkline block in stock trend, got:\n%s", out)
	}
}

func TestEstimateCellFlags(t *testing.T) {
	strong := estimateCell(AssetRow{
		Kind: model.AssetKindFund, Available: true, HasEstimate: true, EstChangePct: 0.69,
	})
	if strings.ContainsAny(strong, "≈") || !strings.Contains(strong, "+0.69%") {
		t.Errorf("strong cell = %q, want a plain +0.69%%", strong)
	}

	weak := estimateCell(AssetRow{
		Kind: model.AssetKindFund, Available: true, HasEstimate: true, WeakEstimate: true, EstChangePct: -0.65,
	})
	if !strings.HasPrefix(weak, "≈") || !strings.Contains(weak, "-0.65%") {
		t.Errorf("weak cell = %q, want a ≈ prefix", weak)
	}

	noBenchmark := estimateCell(AssetRow{
		Kind: model.AssetKindFund, Available: true, NoBenchmark: true,
	})
	if !strings.Contains(noBenchmark, "无基准") {
		t.Errorf("no-benchmark cell = %q, want 无基准", noBenchmark)
	}

	missing := estimateCell(AssetRow{Kind: model.AssetKindFund, Available: true})
	if !strings.Contains(missing, "—") {
		t.Errorf("missing-quote cell = %q, want —", missing)
	}
}

func TestIndexCell(t *testing.T) {
	fund := indexCell(AssetRow{
		Kind: model.AssetKindFund, Available: true, HasEstimate: true, IndexChangePct: -1.37,
	})
	if !strings.Contains(fund, "-1.37%") {
		t.Errorf("fund index cell = %q, want -1.37%%", fund)
	}

	stock := indexCell(AssetRow{Kind: model.AssetKindStock, Available: true, ChangePct: 1.5})
	if !strings.Contains(stock, "—") {
		t.Errorf("stock index cell = %q, want —", stock)
	}
}

func TestUpdatedCellPrefersIndexTime(t *testing.T) {
	withEstimate := updatedCell(AssetRow{
		Kind:        model.AssetKindFund,
		Available:   true,
		HasEstimate: true,
		IndexTime:   "2026-12-15 14:02:22",
		NAVDate:     "2026-12-14",
	})
	if withEstimate != "14:02:22" {
		t.Errorf("updated = %q, want the index quote time", withEstimate)
	}

	withoutEstimate := updatedCell(AssetRow{
		Kind:      model.AssetKindFund,
		Available: true,
		NAVDate:   "2026-12-14",
	})
	if withoutEstimate != "2026-12-14" {
		t.Errorf("updated = %q, want the NAV date", withoutEstimate)
	}
}

func TestShortUpdateTime(t *testing.T) {
	cases := map[string]string{
		"2026-10-20 11:33:00": "11:33:00",
		"2026/05/22 16:08:22": "16:08:22",
		"15:00:00":            "15:00:00",
		"":                    "—",
	}
	for in, want := range cases {
		if got := shortUpdateTime(in); got != want {
			t.Errorf("shortUpdateTime(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRenderAssetTableShowsEstimateAndIndexColumns(t *testing.T) {
	rows := []AssetRow{{
		Kind:           model.AssetKindFund,
		Code:           "012969",
		Name:           "鹏华国证半导体芯片ETF联接A",
		Available:      true,
		Value:          1.0820,
		NAVDate:        "2026-12-14",
		HasEstimate:    true,
		EstChangePct:   0.69,
		IndexChangePct: 0.73,
		IndexTime:      "2026-12-15 14:02:22",
	}}

	out := RenderAssetTable(rows, nil, -1, 0, 20, 160)
	for _, want := range []string{"估算%", "指数%", "1.0820", "+0.69%", "+0.73%", "14:02:22"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in the row, got:\n%s", want, out)
		}
	}
}

func TestRenderAssetTableMarksFundWithoutBenchmark(t *testing.T) {
	rows := []AssetRow{{
		Kind:        model.AssetKindFund,
		Code:        "016068",
		Name:        "鹏华新能源汽车主题混合C",
		Available:   true,
		Value:       1.1027,
		NAVDate:     "2026-12-14",
		NoBenchmark: true,
	}}

	out := RenderAssetTable(rows, nil, -1, 0, 20, 160)
	if !strings.Contains(out, "无基准") {
		t.Fatalf("expected a 无基准 marker, got:\n%s", out)
	}
	if !strings.Contains(out, "2026-12-14") {
		t.Fatalf("expected the NAV date in the Updated column, got:\n%s", out)
	}
}

// A styled cell ends with a reset that would also cancel the row highlight,
// leaving only the leading plain text highlighted.
func TestReassertReverseKeepsHighlightAcrossStyledCells(t *testing.T) {
	row := "plain \x1b[38;5;35m+1.50%" + ansiReset + " tail"
	want := "plain \x1b[38;5;35m+1.50%" + ansiReset + ansiReverse + " tail"
	if got := reassertReverse(row); got != want {
		t.Fatalf("reassertReverse = %q, want %q", got, want)
	}
}

func TestReassertReverseCoversEveryReset(t *testing.T) {
	got := reassertReverse("a" + ansiReset + "b" + ansiReset + "c")
	for idx := 0; ; {
		i := strings.Index(got[idx:], ansiReset)
		if i < 0 {
			break
		}
		pos := idx + i + len(ansiReset)
		if !strings.HasPrefix(got[pos:], ansiReverse) {
			t.Fatalf("reset at %d is not followed by reverse: %q", pos, got)
		}
		idx = pos
	}
}

func TestReassertReverseLeavesPlainRowsAlone(t *testing.T) {
	if got := reassertReverse("no ansi here"); got != "no ansi here" {
		t.Errorf("plain row changed: %q", got)
	}
}

// The cursor row must span the same width as the table, otherwise the
// highlight stops short of the right edge.
func TestRenderAssetTableRowsMatchTableWidth(t *testing.T) {
	rows := []AssetRow{{
		Kind:           model.AssetKindFund,
		Code:           "011513",
		Name:           "天弘中证新能源车C",
		Available:      true,
		Value:          0.8379,
		NAVDate:        "2026-12-14",
		HasEstimate:    true,
		EstChangePct:   0.46,
		IndexChangePct: 0.48,
		IndexTime:      "2026-12-15 14:02:22",
	}}

	out := RenderAssetTable(rows, nil, 0, 0, 20, 160)
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) < 3 {
		t.Fatalf("expected header, separator and one row, got:\n%s", out)
	}

	sepWidth := displayWidth(lines[1])
	rowWidth := displayWidth(lines[2])
	if rowWidth != sepWidth {
		t.Errorf("row width %d != table width %d", rowWidth, sepWidth)
	}
}
