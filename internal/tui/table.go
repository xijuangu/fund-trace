package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"fund-trace/internal/model"
)

// RenderAssetTable renders a colored table of mixed fund and stock data.
// trendHistory is optional: if non-nil, the Trend column shows sparklines
// using historical daily change values keyed by model.QuoteKey.
func RenderAssetTable(rows []AssetRow, trendHistory map[string][]float64, cursor int, scrollOffset int, maxVisible int, termWidth int) string {
	if len(rows) == 0 {
		return LoadingStyle.Render("  Loading asset data...")
	}

	var sb strings.Builder

	// Column widths (in terminal display columns, CJK-aware).
	const (
		rowNumW  = 4
		typeW    = 6
		mktW     = 4
		codeW    = 8
		valueW   = 10
		estW     = 10
		indexW   = 10
		trendW   = 10
		updatedW = 10
		gaps     = 18 // 9 gaps × 2 spaces
	)
	const nameMin = 8
	fixedW := rowNumW + typeW + mktW + codeW + valueW + estW + indexW + trendW + updatedW + gaps
	nameW := max(nameMin, termWidth-fixedW)

	// ------ Header ------
	sb.WriteString(HeaderStyle.Render(
		padLeft("#", rowNumW) + "  " +
			padRight("Type", typeW) + "  " +
			padRight("Mkt.", mktW) + "  " +
			padRight("Code", codeW) + "  " +
			padRight("Name", nameW) + "  " +
			padRight("NAV/Price", valueW) + "  " +
			padRight("估算%", estW) + "  " +
			padRight("指数%", indexW) + "  " +
			padRight("Trend", trendW) + "  " +
			padRight("Updated", updatedW),
	))
	sb.WriteString("\n")

	// Separator.
	sepLen := fixedW + nameW
	sb.WriteString(strings.Repeat("─", sepLen))
	sb.WriteString("\n")

	// ------ Rows ------
	start := scrollOffset
	end := min(scrollOffset+maxVisible, len(rows))
	for i := start; i < end; i++ {
		r := rows[i]
		typeStr := "Fund"
		mktStr := "—"
		if r.Kind == model.AssetKindStock {
			typeStr = "Stock"
			mktStr = r.Market
		}

		name := truncateByWidth(r.Name, nameW)

		var valueStr string
		if !r.Available {
			valueStr = "—"
		} else if r.Kind == model.AssetKindStock {
			valueStr = fmt.Sprintf("%.2f", r.Value)
		} else {
			valueStr = fmt.Sprintf("%.4f", r.Value)
		}

		trendStr := "—"
		if trendHistory != nil {
			if history, ok := trendHistory[model.QuoteKey(r.Kind, r.Market, r.Code)]; ok {
				trendStr = renderSparkline(history, trendW)
			}
		}

		rowNumStr := fmt.Sprintf("%*d", rowNumW, i+1)

		row := padRight(rowNumStr, rowNumW) + "  " +
			padRight(typeStr, typeW) + "  " +
			padRight(mktStr, mktW) + "  " +
			padRight(r.Code, codeW) + "  " +
			padRight(name, nameW) + "  " +
			padRight(valueStr, valueW) + "  " +
			padRight(estimateCell(r), estW) + "  " +
			padRight(indexCell(r), indexW) + "  " +
			padRight(trendStr, trendW) + "  " +
			padRight(updatedCell(r), updatedW)

		if i == cursor {
			row = CursorStyle.Render(row)
		}
		sb.WriteString(row + "\n")
	}

	return sb.String()
}

func renderSparkline(history []float64, width int) string {
	blocks := Sparkline(history, width)
	var sb strings.Builder
	for _, b := range blocks {
		if b.Char == '▄' {
			sb.WriteString(ZeroStyle.Render(string(b.Char)))
		} else {
			sb.WriteString(ColorizeChange(b.Value, string(b.Char)))
		}
	}
	return sb.String()
}

// estimateCell renders the intraday change. Stocks show their real-time move;
// funds show the index-derived estimate, flagged when the benchmark is only a
// loose proxy or absent altogether.
func estimateCell(r AssetRow) string {
	if r.Kind == model.AssetKindStock {
		if !r.Available {
			return ZeroStyle.Render("—")
		}
		return RenderChange(r.ChangePct)
	}
	if !r.Available {
		return ZeroStyle.Render("—")
	}

	switch {
	case r.HasEstimate && r.WeakEstimate:
		return "≈" + RenderChange(r.EstChangePct)
	case r.HasEstimate:
		return RenderChange(r.EstChangePct)
	case r.NoBenchmark:
		return ZeroStyle.Render("无基准")
	default:
		return ZeroStyle.Render("—")
	}
}

// indexCell renders the benchmark index's own intraday move, which is what the
// fund estimate is derived from. Stocks have no benchmark.
func indexCell(r AssetRow) string {
	if r.Kind != model.AssetKindFund || !r.Available || !r.HasEstimate {
		return ZeroStyle.Render("—")
	}
	return RenderChange(r.IndexChangePct)
}

// updatedCell shows when the number in the row was actually produced: the
// index quote time for funds with an estimate, the NAV date otherwise.
func updatedCell(r AssetRow) string {
	raw := r.UpdateTime
	if r.Kind == model.AssetKindFund {
		if r.HasEstimate {
			raw = r.IndexTime
		} else {
			raw = r.NAVDate
		}
	}

	s := shortUpdateTime(raw)
	if r.Kind == model.AssetKindFund && r.IndexStale {
		return ZeroStyle.Render(s)
	}
	return s
}

// shortUpdateTime keeps only the clock portion of a quote timestamp so the
// Updated column stays narrow.
func shortUpdateTime(updateTime string) string {
	s := strings.TrimSpace(updateTime)
	if s == "" {
		return "—"
	}
	if i := strings.LastIndex(s, " "); i >= 0 && i < len(s)-1 {
		return s[i+1:]
	}
	return s
}

// displayWidth returns the number of terminal columns a string occupies.
// Chinese characters and other wide runes count as 2 columns.
func displayWidth(s string) int {
	return lipgloss.Width(s)
}

// padRight returns s padded with trailing spaces to reach 'width' display columns.
func padRight(s string, width int) string {
	dw := displayWidth(s)
	if dw >= width {
		return s
	}
	return s + strings.Repeat(" ", width-dw)
}

// padLeft returns s padded with leading spaces to reach 'width' display columns.
func padLeft(s string, width int) string {
	dw := displayWidth(s)
	if dw >= width {
		return s
	}
	return strings.Repeat(" ", width-dw) + s
}

// truncateByWidth truncates a string so that its display width does not exceed maxWidth.
// If truncation occurs, the last display column is replaced with '…'.
func truncateByWidth(s string, maxWidth int) string {
	if displayWidth(s) <= maxWidth {
		return s
	}
	runes := []rune(s)
	for i := len(runes) - 1; i >= 1; i-- {
		candidate := string(runes[:i]) + "…"
		if displayWidth(candidate) <= maxWidth {
			return candidate
		}
	}
	return ""
}
