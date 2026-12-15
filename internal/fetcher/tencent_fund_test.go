package fetcher

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// Real captured samples from qt.gtimg.cn (2026-12-15, GBK-decoded).
const tencentFundSampleNormal = `v_jj011513="011513~天弘中证新能源车C~0.0000~0.0000~~0.8379~0.8379~1.7116~2026-12-14~";`
const tencentFundSampleAccumulated = `v_jj018536="018536~汇添富上证指数C~0.0000~0.0000~~1.1020~1.2820~0.1818~2026-12-14~";`
const tencentFundSampleEmpty = `v_jj110037="";`

// gbkBytes encodes a payload the way qt.gtimg.cn actually serves it. Decoding
// UTF-8 as GBK can swallow the "~" separator that follows a CJK character, so
// the fetch tests must go through a faithful encoding.
func gbkBytes(t *testing.T, s string) []byte {
	t.Helper()
	b, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(s))
	if err != nil {
		t.Fatalf("encode gbk: %v", err)
	}
	return b
}

func TestParseTencentFundQuote_Normal(t *testing.T) {
	rt, ok := ParseTencentFundQuote(tencentFundSampleNormal)
	if !ok {
		t.Fatal("ParseTencentFundQuote returned ok=false")
	}
	if rt.Code != "011513" {
		t.Errorf("Code = %q, want 011513", rt.Code)
	}
	if rt.Name != "天弘中证新能源车C" {
		t.Errorf("Name = %q", rt.Name)
	}
	if rt.UnitNAV != 0.8379 {
		t.Errorf("UnitNAV = %f, want 0.8379", rt.UnitNAV)
	}
	if rt.AccumulatedNAV != 0.8379 {
		t.Errorf("AccumulatedNAV = %f, want 0.8379", rt.AccumulatedNAV)
	}
	if rt.PrevChangePct != 1.7116 {
		t.Errorf("PrevChangePct = %f, want 1.7116", rt.PrevChangePct)
	}
	if rt.NAVDate != "2026-12-14" {
		t.Errorf("NAVDate = %q, want 2026-12-14", rt.NAVDate)
	}
	if !rt.Available {
		t.Error("Available = false, want true")
	}
	if rt.HasEstimate {
		t.Error("HasEstimate must stay false: the payload carries no intraday valuation")
	}
}

func TestParseTencentFundQuote_AccumulatedDiffers(t *testing.T) {
	rt, ok := ParseTencentFundQuote(tencentFundSampleAccumulated)
	if !ok {
		t.Fatal("ParseTencentFundQuote returned ok=false")
	}
	if rt.UnitNAV != 1.1020 {
		t.Errorf("UnitNAV = %f, want 1.1020", rt.UnitNAV)
	}
	if rt.AccumulatedNAV != 1.2820 {
		t.Errorf("AccumulatedNAV = %f, want 1.2820", rt.AccumulatedNAV)
	}
}

func TestParseTencentFundQuote_EmptyPayload(t *testing.T) {
	rt, ok := ParseTencentFundQuote(tencentFundSampleEmpty)
	if !ok {
		t.Fatal("ParseTencentFundQuote returned ok=false")
	}
	if rt.Available {
		t.Error("Available = true, want false for an empty payload")
	}
}

func TestParseTencentFundQuote_MalformedLines(t *testing.T) {
	cases := []string{
		``,
		`v_pv_none_match="1";`,
		`v_jj011513="011513~天弘中证新能源车C~0.0000";`,
		`v_jj011513="011513~名称~0~0~~0~0~0~2026-12-14~";`,
	}
	for _, line := range cases {
		rt, ok := ParseTencentFundQuote(line)
		if !ok {
			continue // not a fund line at all
		}
		if rt.Available {
			t.Errorf("line %q: Available = true, want false", line)
		}
	}
}

func TestFetchFundNAVs_BatchRequest(t *testing.T) {
	var gotQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		w.Write(gbkBytes(t, tencentFundSampleNormal+"\n"+tencentFundSampleAccumulated+"\n"+tencentFundSampleEmpty+"\n"))
	}))
	defer server.Close()

	client := New(2)
	funds := client.fetchFundNAVs(server.URL+"/q?q=%s", []string{"011513", "018536", "110037"})

	if gotQuery != "q=jj011513,jj018536,jj110037" {
		t.Errorf("query = %q, want q=jj011513,jj018536,jj110037", gotQuery)
	}
	if len(funds) != 3 {
		t.Fatalf("got %d funds, want 3", len(funds))
	}
	if !funds["011513"].Available || funds["011513"].UnitNAV != 0.8379 {
		t.Errorf("011513 = %+v", funds["011513"])
	}
	if !funds["018536"].Available || funds["018536"].AccumulatedNAV != 1.2820 {
		t.Errorf("018536 = %+v", funds["018536"])
	}
	if funds["110037"].Available {
		t.Error("110037 should be unavailable")
	}
}

func TestFetchFundNAVs_MissingCodesMarkedUnavailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(gbkBytes(t, tencentFundSampleNormal+"\n"))
	}))
	defer server.Close()

	client := New(2)
	funds := client.fetchFundNAVs(server.URL+"/q?q=%s", []string{"011513", "999999"})

	if !funds["011513"].Available {
		t.Error("011513 should be available")
	}
	if funds["999999"].Available {
		t.Error("999999 is absent from the response and must be unavailable")
	}
}

func TestFetchFundNAVs_ServerError_AllUnavailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, "Forbidden")
	}))
	defer server.Close()

	client := New(2)
	funds := client.fetchFundNAVs(server.URL+"/q?q=%s", []string{"011513", "018536"})

	if len(funds) != 2 {
		t.Fatalf("got %d funds, want 2", len(funds))
	}
	for code, fund := range funds {
		if fund.Available {
			t.Errorf("%s should be unavailable after a 403", code)
		}
	}
}

func TestFetchFundNAVs_EmptyCodes(t *testing.T) {
	client := New(2)
	if funds := client.FetchFundNAVs(nil); len(funds) != 0 {
		t.Errorf("expected empty map, got %v", funds)
	}
}
