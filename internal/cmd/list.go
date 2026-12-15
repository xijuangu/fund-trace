package cmd

import (
	"fmt"
	"os"
	"sort"

	"fund-trace/internal/model"
	quoteSvc "fund-trace/internal/quotes"
	"fund-trace/internal/tui"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

var listCmd = &cobra.Command{
	Use:   "list",
	Short: "List all tracked funds and stocks with current real-time data",
	RunE: func(cmd *cobra.Command, args []string) error {
		codes := cfg.FundCodes()
		funds := quoteSvc.New(fc, st).FundQuotes(codes)
		dbFunds, _ := st.ListFunds()
		dbNames := make(map[string]string, len(dbFunds))
		for _, f := range dbFunds {
			dbNames[f.Code] = f.Name
		}

		rows := make([]tui.AssetRow, 0, len(codes))
		for _, code := range codes {
			rt := funds[code]
			if rt == nil {
				rt = &model.RealTimeFund{Code: code}
			}
			name := rt.Name
			if name == "" {
				name = dbNames[code]
			}
			rows = append(rows, tui.AssetRow{
				Kind:           model.AssetKindFund,
				Code:           code,
				Name:           name,
				Available:      rt.Available,
				Value:          rt.UnitNAV,
				NAVDate:        rt.NAVDate,
				HasEstimate:    rt.HasEstimate,
				WeakEstimate:   rt.Confidence == model.ConfidenceWeak,
				NoBenchmark:    rt.NoBenchmark,
				EstChangePct:   rt.EstChangePct,
				IndexChangePct: rt.IndexChangePct,
				IndexTime:      rt.IndexTime,
				IndexStale:     rt.IndexStale,
			})
		}
		sort.Slice(rows, func(i, j int) bool {
			return rows[i].Code < rows[j].Code
		})

		termW, _, err := term.GetSize(int(os.Stdout.Fd()))
		if err != nil || termW == 0 {
			termW = 120
		}
		fmt.Print(tui.RenderAssetTable(rows, nil, -1, 0, len(rows), termW))
		fmt.Println()

		stockEntries := cfg.StockEntries()
		if len(stockEntries) > 0 {
			symbols := make([]string, len(stockEntries))
			for i, e := range stockEntries {
				symbols[i] = e.Market + e.Code
			}
			quotes, err := fc.FetchStockQuotes(symbols)
			if err != nil {
				fmt.Printf("Stocks: fetch error: %v\n", err)
			} else {
				fmt.Println("=== Stocks ===")
				fmt.Printf("%-4s %-8s %-20s %10s %10s %10s %10s\n", "Mkt", "Code", "Name", "Price", "Prev", "Chg%", "Update")
				fmt.Println("──────────────────────────────────────────────────────────────────────────")
				sortedSym := make([]string, 0, len(quotes))
				for s := range quotes {
					sortedSym = append(sortedSym, s)
				}
				sort.Strings(sortedSym)
				for _, sym := range sortedSym {
					q := quotes[sym]
					chg := tui.RenderChange(q.ChangePct)
					fmt.Printf("%-4s %-8s %-20s %10.2f %10.2f %s %10s\n",
						q.Market, q.Code, q.Name, q.Value, q.Previous, chg, q.UpdateTime)
				}
			}
		}
		return nil
	},
}
