package cmd

import (
	"encoding/csv"
	"fmt"
	"html"
	"os"
	"sort"
	"time"

	"fund-trace/internal/model"
	quoteSvc "fund-trace/internal/quotes"

	"github.com/spf13/cobra"
)

var exportFormat string

var exportCmd = &cobra.Command{
	Use:   "export",
	Short: "Export fund and stock data (CSV or HTML)",
	RunE: func(cmd *cobra.Command, args []string) error {
		codes := cfg.FundCodes()
		funds := quoteSvc.New(fc, st).FundQuotes(codes)
		var rtFunds []model.RealTimeFund
		for _, code := range codes {
			if rt, ok := funds[code]; ok && rt != nil {
				rtFunds = append(rtFunds, *rt)
			} else {
				rtFunds = append(rtFunds, model.RealTimeFund{Code: code})
			}
		}
		sort.Slice(rtFunds, func(i, j int) bool {
			return rtFunds[i].Code < rtFunds[j].Code
		})

		stockEntries := cfg.StockEntries()
		var stockQuotes []model.Quote
		if len(stockEntries) > 0 {
			symbols := make([]string, len(stockEntries))
			for i, e := range stockEntries {
				symbols[i] = e.Market + e.Code
			}
			quotes, err := fc.FetchStockQuotes(symbols)
			if err == nil {
				for _, q := range quotes {
					if q != nil {
						stockQuotes = append(stockQuotes, *q)
					}
				}
			}
		}

		switch exportFormat {
		case "csv":
			return exportCSV(rtFunds, stockQuotes)
		case "html":
			return exportHTML(rtFunds, stockQuotes)
		default:
			return fmt.Errorf("unsupported format: %s (use csv or html)", exportFormat)
		}
	},
}

func init() {
	exportCmd.Flags().StringVarP(&exportFormat, "format", "f", "csv", "export format: csv or html")
}

// fundUpdateTime is when the exported estimate was produced: the index quote
// time when there is an estimate, the NAV date otherwise.
func fundUpdateTime(rtf model.RealTimeFund) string {
	if rtf.HasEstimate {
		return rtf.IndexTime
	}
	return rtf.NAVDate
}

func exportCSV(funds []model.RealTimeFund, stocks []model.Quote) error {
	now := time.Now()
	filename := fmt.Sprintf("fund-data-%04d-%02d-%02d.csv", now.Year(), now.Month(), now.Day())
	f, err := os.Create(filename)
	if err != nil {
		return fmt.Errorf("create csv: %w", err)
	}
	defer f.Close()

	w := csv.NewWriter(f)
	w.Write([]string{"Type", "Market", "Code", "Name", "NAV/Price", "NAVDate", "Est%", "Index%", "UpdateTime"})
	for _, rtf := range funds {
		nav := ""
		navDate := ""
		est := ""
		index := ""
		if rtf.Available {
			nav = fmt.Sprintf("%.4f", rtf.UnitNAV)
			navDate = rtf.NAVDate
		}
		if rtf.HasEstimate {
			est = fmt.Sprintf("%.2f%%", rtf.EstChangePct)
			index = fmt.Sprintf("%.2f%%", rtf.IndexChangePct)
		}
		w.Write([]string{"Fund", "", rtf.Code, rtf.Name, nav, navDate, est, index, fundUpdateTime(rtf)})
	}
	for _, q := range stocks {
		val := ""
		change := ""
		if q.Available {
			val = fmt.Sprintf("%.2f", q.Value)
			change = fmt.Sprintf("%.2f%%", q.ChangePct)
		}
		w.Write([]string{"Stock", q.Market, q.Code, q.Name, val, "", change, "", q.UpdateTime})
	}
	w.Flush()
	fmt.Printf("Exported to %s\n", filename)
	return nil
}

func exportHTML(funds []model.RealTimeFund, stocks []model.Quote) error {
	now := time.Now()
	filename := fmt.Sprintf("fund-data-%04d-%02d-%02d.html", now.Year(), now.Month(), now.Day())
	f, err := os.Create(filename)
	if err != nil {
		return fmt.Errorf("create html: %w", err)
	}
	defer f.Close()

	f.WriteString("<html><head><meta charset='utf-8'><title>Fund & Stock Data</title>")
	f.WriteString("<style>body{font-family:sans-serif} table{border-collapse:collapse} td,th{border:1px solid #ccc;padding:8px} .up{color:green} .down{color:red} .muted{color:#888}</style>")
	f.WriteString("</head><body><h1>Fund & Stock Data</h1><table><tr><th>Type</th><th>Market</th><th>Code</th><th>Name</th><th>NAV/Price</th><th>NAVDate</th><th>Est%</th><th>Index%</th><th>Update</th></tr>")

	for _, rtf := range funds {
		nav := "—"
		navDate := ""
		est := "<span class='muted'>—</span>"
		index := "<span class='muted'>—</span>"
		if rtf.Available {
			nav = fmt.Sprintf("%.4f", rtf.UnitNAV)
			navDate = rtf.NAVDate
		}
		if rtf.HasEstimate {
			est = changeSpan(rtf.EstChangePct)
			index = changeSpan(rtf.IndexChangePct)
		} else if rtf.NoBenchmark {
			est = "<span class='muted'>无基准</span>"
		}
		f.WriteString(fmt.Sprintf("<tr><td>Fund</td><td></td><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>",
			html.EscapeString(rtf.Code), html.EscapeString(rtf.Name), nav, navDate, est, index, fundUpdateTime(rtf)))
	}
	for _, q := range stocks {
		val := "—"
		change := "<span class='muted'>—</span>"
		if q.Available {
			val = fmt.Sprintf("%.2f", q.Value)
			change = changeSpan(q.ChangePct)
		}
		f.WriteString(fmt.Sprintf("<tr><td>Stock</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td></td><td>%s</td><td><span class='muted'>—</span></td><td>%s</td></tr>",
			html.EscapeString(q.Market), html.EscapeString(q.Code), html.EscapeString(q.Name), val, change, q.UpdateTime))
	}
	f.WriteString("</table></body></html>")
	fmt.Printf("Exported to %s\n", filename)
	return nil
}

func changeSpan(pct float64) string {
	cls := ""
	switch {
	case pct > 0:
		cls = "up"
	case pct < 0:
		cls = "down"
	}
	return fmt.Sprintf("<span class='%s'>%.2f%%</span>", cls, pct)
}
