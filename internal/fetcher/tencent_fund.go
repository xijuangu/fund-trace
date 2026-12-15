package fetcher

import (
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	"fund-trace/internal/model"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// 腾讯财经基金净值接口:
// https://qt.gtimg.cn/q=jj011513,jj012734
// 返回(GBK 编码，每只基金一行):
//
//	v_jj011513="011513~天弘中证新能源车C~0.0000~0.0000~~0.8379~0.8379~1.7116~2026-12-14~";
//
// 字段: 代码,名称,估算净值,估算涨跌,空,单位净值,累计净值,日涨跌%,净值日期
//
// 第 3/4 字段是盘中估值位，各平台已按监管要求下线盘中估值，恒为 0.0000。
// 因此这里只取 T-1 确认净值，盘中涨跌由基准指数推算（见 ApplyIndexEstimate）。
//
// 无效代码不会出现在响应里（也不返回 v_pv_none_match），只能按缺失处理。
const tencentFundURL = "https://qt.gtimg.cn/q=%s"

var tencentFundLineRE = regexp.MustCompile(`^v_jj(\d{6})="(.*)";$`)

// tencentFundMinFields is the smallest payload that still carries a NAV date.
const tencentFundMinFields = 9

// ParseTencentFundQuote parses a single line from the Tencent fund response.
// Returns (nil, false) if the line does not match the expected format.
// Returns (&RealTimeFund{Available: false}, true) when the payload carries no
// usable NAV.
func ParseTencentFundQuote(line string) (*model.RealTimeFund, bool) {
	m := tencentFundLineRE.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return nil, false
	}

	code := m[1]
	fields := strings.Split(m[2], "~")
	if len(fields) < tencentFundMinFields {
		return &model.RealTimeFund{Code: code}, true
	}

	unitNAV := parseFloatSafe(fields[5])
	if unitNAV <= 0 {
		return &model.RealTimeFund{Code: code}, true
	}

	return &model.RealTimeFund{
		Code:           code,
		Name:           fields[1],
		UnitNAV:        unitNAV,
		AccumulatedNAV: parseFloatSafe(fields[6]),
		PrevChangePct:  parseFloatSafe(fields[7]),
		NAVDate:        fields[8],
		Available:      true,
	}, true
}

// FetchFundNAVs fetches the latest confirmed NAV of every fund in a single
// batch request. Codes missing from the response are returned unavailable.
func (c *Client) FetchFundNAVs(codes []string) map[string]*model.RealTimeFund {
	return c.fetchFundNAVs(tencentFundURL, codes)
}

func (c *Client) fetchFundNAVs(urlFormat string, codes []string) map[string]*model.RealTimeFund {
	funds := make(map[string]*model.RealTimeFund, len(codes))
	if len(codes) == 0 {
		return funds
	}

	symbols := make([]string, len(codes))
	for i, code := range codes {
		symbols[i] = "jj" + code
	}

	req, err := http.NewRequest(http.MethodGet, fmt.Sprintf(urlFormat, strings.Join(symbols, ",")), nil)
	if err != nil {
		c.markAllUnavailable(funds, codes)
		return funds
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	req.Header.Set("Referer", "https://finance.qq.com/")

	resp, err := c.DoWithRetry(req, 3)
	if err != nil {
		c.logger.Warn("tencent fund nav fetch failed", "error", err)
		c.markAllUnavailable(funds, codes)
		return funds
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		c.logger.Warn("tencent fund nav read failed", "error", err)
		c.markAllUnavailable(funds, codes)
		return funds
	}

	decoded, err := simplifiedchinese.GBK.NewDecoder().Bytes(raw)
	if err != nil {
		decoded = raw // fallback: treat as UTF-8
	}

	for _, line := range strings.Split(string(decoded), "\n") {
		if rt, ok := ParseTencentFundQuote(line); ok {
			funds[rt.Code] = rt
		}
	}

	for _, code := range codes {
		if _, exists := funds[code]; !exists {
			funds[code] = &model.RealTimeFund{Code: code}
		}
	}
	return funds
}

func (c *Client) markAllUnavailable(funds map[string]*model.RealTimeFund, codes []string) {
	for _, code := range codes {
		funds[code] = &model.RealTimeFund{Code: code}
	}
}
