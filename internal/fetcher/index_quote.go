package fetcher

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"fund-trace/internal/model"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// East Money batch quote endpoint. One request can resolve many indices, which
// keeps the intraday estimate to a single extra HTTP call per refresh cycle.
// The host is picked from push2Hosts because the primary one drops connections
// intermittently; every host serves the same API.
var push2Hosts = []string{
	"https://push2.eastmoney.com",
	"https://82.push2.eastmoney.com",
	"https://48.push2.eastmoney.com",
}

const indexQuotePath = "/api/qt/ulist.np/get?secids=%s&fields=f2,f3,f12,f13,f14,f124"

// Tencent's simplified index feed. It answers reliably but only covers A-share
// and Hong Kong indices, so it is used to fill the gaps East Money leaves.
const tencentIndexURL = "https://qt.gtimg.cn/q=%s"

// indexQuoteBatch caps how many secids go into one request.
const indexQuoteBatch = 50

type indexQuoteResponse struct {
	Data struct {
		Diff []struct {
			Code   string    `json:"f12"`
			Market int       `json:"f13"`
			Name   string    `json:"f14"`
			Change flexFloat `json:"f3"`
			Time   int64     `json:"f124"`
		} `json:"diff"`
	} `json:"data"`
}

// flexFloat accepts both JSON numbers and the "-" placeholder East Money uses
// for instruments without a quote. Valid stays false for the placeholder so a
// suspended index is not mistaken for a flat one.
type flexFloat struct {
	Value float64
	Valid bool
}

func (f *flexFloat) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "-" || s == "null" {
		*f = flexFloat{}
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return err
	}
	*f = flexFloat{Value: v, Valid: true}
	return nil
}

var tencentIndexLineRE = regexp.MustCompile(`^v_(s_\w+)="(.*)";$`)

// tencentIndexMinFields is the smallest simplified payload that still carries
// a change percentage.
const tencentIndexMinFields = 6

// FetchIndexQuotes returns the intraday move of each index keyed by its secid
// (e.g. "2.H30269"). East Money covers every secid but drops connections
// often, so whatever it misses is retried against Tencent's simplified feed.
// A non-nil error means at least one source failed; the returned map may still
// hold partial results.
func (c *Client) FetchIndexQuotes(secids []string) (map[string]model.IndexQuote, error) {
	unique := dedupeStrings(secids)
	quotes := make(map[string]model.IndexQuote, len(unique))
	if len(unique) == 0 {
		return quotes, nil
	}

	primary, primaryErr := c.fetchPush2IndexQuotes(push2URLs(), unique)
	for secid, quote := range primary {
		quotes[secid] = quote
	}

	var missing []string
	for _, secid := range unique {
		if _, ok := quotes[secid]; !ok {
			missing = append(missing, secid)
		}
	}
	if len(missing) == 0 {
		return quotes, nil
	}

	fallback, fallbackErr := c.fetchTencentIndexQuotes(tencentIndexURL, missing)
	for secid, quote := range fallback {
		quotes[secid] = quote
	}

	return quotes, firstError(primaryErr, fallbackErr)
}

func push2URLs() []string {
	urls := make([]string, len(push2Hosts))
	for i, host := range push2Hosts {
		urls[i] = host + indexQuotePath
	}
	return urls
}

// fetchPush2IndexQuotes queries each batch of secids, falling through the
// host list until one answers.
func (c *Client) fetchPush2IndexQuotes(urlFormats []string, secids []string) (map[string]model.IndexQuote, error) {
	secids = dedupeStrings(secids)
	quotes := make(map[string]model.IndexQuote, len(secids))
	var firstErr error

	for start := 0; start < len(secids); start += indexQuoteBatch {
		end := min(start+indexQuoteBatch, len(secids))
		batch := strings.Join(secids[start:end], ",")

		var batchErr error
		for _, urlFormat := range urlFormats {
			req, err := http.NewRequest(http.MethodGet, fmt.Sprintf(urlFormat, batch), nil)
			if err != nil {
				return quotes, fmt.Errorf("create index quote request: %w", err)
			}
			req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
			req.Header.Set("Referer", "https://quote.eastmoney.com/")

			// The endpoint drops connections constantly: measured ~20% success
			// per attempt from this network. Four attempts across three hosts
			// lift the per-cycle success rate to roughly 90%. The quotes
			// service caches the last good snapshot and backs off after
			// failures, so the extra attempts are cheap.
			resp, err := c.DoWithRetry(req, 3)
			if err != nil {
				batchErr = firstError(batchErr, fmt.Errorf("fetch index quotes: %w", err))
				continue
			}

			var payload indexQuoteResponse
			decodeErr := json.NewDecoder(resp.Body).Decode(&payload)
			resp.Body.Close()
			if decodeErr != nil {
				batchErr = firstError(batchErr, fmt.Errorf("decode index quotes: %w", decodeErr))
				continue
			}

			batchErr = nil
			for _, d := range payload.Data.Diff {
				if !d.Change.Valid {
					continue
				}
				at := time.Now()
				if d.Time > 0 {
					at = time.Unix(d.Time, 0)
				}
				quotes[fmt.Sprintf("%d.%s", d.Market, d.Code)] = model.IndexQuote{
					Name:   d.Name,
					Change: d.Change.Value / 100,
					At:     at,
				}
			}
			break
		}
		firstErr = firstError(firstErr, batchErr)
	}
	return quotes, firstErr
}

func (c *Client) fetchTencentIndexQuotes(urlFormat string, secids []string) (map[string]model.IndexQuote, error) {
	quotes := make(map[string]model.IndexQuote, len(secids))

	symbols := make([]string, 0, len(secids))
	bySymbol := make(map[string]string, len(secids))
	for _, secid := range secids {
		symbol := tencentIndexSymbol(secid)
		if symbol == "" {
			continue
		}
		symbols = append(symbols, symbol)
		bySymbol[symbol] = secid
	}
	if len(symbols) == 0 {
		return quotes, nil
	}

	req, err := http.NewRequest(http.MethodGet, fmt.Sprintf(urlFormat, strings.Join(symbols, ",")), nil)
	if err != nil {
		return quotes, fmt.Errorf("create tencent index quote request: %w", err)
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	req.Header.Set("Referer", "https://finance.qq.com/")

	resp, err := c.DoWithRetry(req, 3)
	if err != nil {
		return quotes, fmt.Errorf("fetch tencent index quotes: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return quotes, fmt.Errorf("read tencent index quotes: %w", err)
	}
	decoded, err := simplifiedchinese.GBK.NewDecoder().Bytes(raw)
	if err != nil {
		decoded = raw
	}

	now := time.Now()
	for _, line := range strings.Split(string(decoded), "\n") {
		m := tencentIndexLineRE.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		secid, ok := bySymbol[m[1]]
		if !ok {
			continue
		}
		fields := strings.Split(m[2], "~")
		if len(fields) < tencentIndexMinFields || parseFloatSafe(fields[3]) <= 0 {
			continue
		}
		quotes[secid] = model.IndexQuote{
			Name:   fields[1],
			Change: parseFloatSafe(fields[5]),
			At:     now, // the simplified feed carries no timestamp
		}
	}
	return quotes, nil
}

// tencentIndexSymbol maps an East Money secid to Tencent's simplified index
// symbol. Market 2 (CSI indices) and 118 (Shanghai Gold Exchange spot) are not
// served by Tencent, so they return an empty symbol.
func tencentIndexSymbol(secid string) string {
	market, code, ok := strings.Cut(secid, ".")
	if !ok || code == "" {
		return ""
	}
	switch market {
	case "0":
		return "s_sz" + code
	case "1":
		return "s_sh" + code
	case "124":
		return "s_hk" + code
	}
	return ""
}

func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func dedupeStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, v := range values {
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}
