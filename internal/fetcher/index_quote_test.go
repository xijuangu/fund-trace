package fetcher

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// Captured from push2.eastmoney.com/api/qt/ulist.np/get. f3 is scaled by 100
// and is "-" for instruments without a quote; f124 is a unix timestamp.
const indexQuoteSample = `{"rc":0,"data":{"total":3,"diff":[
	{"f2":1119222,"f3":-137,"f12":"H30269","f13":2,"f14":"红利低波","f124":1797314414},
	{"f2":505780,"f3":250,"f12":"980030","f13":0,"f14":"消费电子","f124":1797314415},
	{"f2":0,"f3":"-","f12":"399999","f13":0,"f14":"停牌指数","f124":0}
]}}`

func TestFetchPush2IndexQuotes(t *testing.T) {
	var gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.RawQuery
		fmt.Fprint(w, indexQuoteSample)
	}))
	defer server.Close()

	client := New(2)
	quotes, err := client.fetchPush2IndexQuotes(
		[]string{server.URL + "/q?secids=%s&fields=f2,f3,f12,f13,f14,f124"},
		[]string{"2.H30269", "0.980030", "0.399999", "2.H30269"})
	if err != nil {
		t.Fatalf("fetchPush2IndexQuotes: %v", err)
	}

	q := quotes["2.H30269"]
	if q.Change != -1.37 {
		t.Errorf("H30269 change = %v, want -1.37", q.Change)
	}
	if q.Name != "红利低波" {
		t.Errorf("H30269 name = %q, want 红利低波", q.Name)
	}
	if want := time.Unix(1797314414, 0); !q.At.Equal(want) {
		t.Errorf("H30269 at = %v, want %v", q.At, want)
	}
	if got := quotes["0.980030"].Change; got != 2.5 {
		t.Errorf("980030 change = %v, want 2.5", got)
	}
	if _, ok := quotes["0.399999"]; ok {
		t.Error("suspended index must not produce a quote")
	}

	// Duplicate secids must be sent only once.
	if n := countOccurrences(gotPath, "2.H30269"); n != 1 {
		t.Errorf("duplicate secid sent %d times, want 1 (query=%s)", n, gotPath)
	}
}

func TestFetchPush2IndexQuotes_Empty(t *testing.T) {
	client := New(2)
	quotes, err := client.fetchPush2IndexQuotes([]string{"http://127.0.0.1:1/q?secids=%s"}, nil)
	if err != nil {
		t.Fatalf("expected no error for empty input, got %v", err)
	}
	if len(quotes) != 0 {
		t.Errorf("expected empty map, got %v", quotes)
	}
}

// The primary host drops connections often enough that a single dead host
// must not cost the whole batch.
func TestFetchPush2IndexQuotes_FallsThroughHosts(t *testing.T) {
	var attempts []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts = append(attempts, r.Host)
		fmt.Fprint(w, indexQuoteSample)
	}))
	defer server.Close()

	client := New(2)
	quotes, err := client.fetchPush2IndexQuotes(
		[]string{"http://127.0.0.1:1/q?secids=%s", server.URL + "/q?secids=%s"},
		[]string{"2.H30269"})
	if err != nil {
		t.Fatalf("fetchPush2IndexQuotes: %v", err)
	}
	if len(attempts) != 1 {
		t.Fatalf("second host was queried %d times, want 1", len(attempts))
	}
	if got := quotes["2.H30269"].Change; got != -1.37 {
		t.Errorf("change = %v, want -1.37 from the fallback host", got)
	}
}

func TestFetchPush2IndexQuotes_AllHostsFail(t *testing.T) {
	client := New(2)
	quotes, err := client.fetchPush2IndexQuotes(
		[]string{"http://127.0.0.1:1/q?secids=%s"}, []string{"2.H30269"})
	if err == nil {
		t.Fatal("expected an error when every host fails")
	}
	if len(quotes) != 0 {
		t.Errorf("expected empty map, got %v", quotes)
	}
}

// Captured from qt.gtimg.cn/q=s_sz399976,s_hkHSTECH.
const tencentIndexSample = "v_s_sz399976=\"51~CS新能车~399976~2912.07~16.04~0.55~9150375~2883180~~28922.96~ZS~\";\n" +
	"v_s_hkHSTECH=\"100~恒生科技指数~HSTECH~3594.070~-38.750~-1.07~3135984.3546~3135984.355~~0\";\n"

func TestFetchTencentIndexQuotes(t *testing.T) {
	var gotQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		w.Write(gbkBytes(t, tencentIndexSample))
	}))
	defer server.Close()

	client := New(2)
	quotes, err := client.fetchTencentIndexQuotes(server.URL+"/q?q=%s", []string{"0.399976", "124.HSTECH"})
	if err != nil {
		t.Fatalf("fetchTencentIndexQuotes: %v", err)
	}

	if got := quotes["0.399976"].Change; got != 0.55 {
		t.Errorf("399976 change = %v, want 0.55", got)
	}
	if got := quotes["0.399976"].Name; got != "CS新能车" {
		t.Errorf("399976 name = %q, want CS新能车", got)
	}
	if got := quotes["124.HSTECH"].Change; got != -1.07 {
		t.Errorf("HSTECH change = %v, want -1.07", got)
	}
	if gotQuery != "q=s_sz399976,s_hkHSTECH" {
		t.Errorf("query = %q, want q=s_sz399976,s_hkHSTECH", gotQuery)
	}
}

// CSI indices and gold spot are not served by Tencent, so they must not even
// be requested.
func TestFetchTencentIndexQuotes_UnsupportedMarketsSkipped(t *testing.T) {
	var requested bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested = true
		fmt.Fprint(w, tencentIndexSample)
	}))
	defer server.Close()

	client := New(2)
	quotes, err := client.fetchTencentIndexQuotes(server.URL+"/q?q=%s", []string{"2.931079", "118.AU9999"})
	if err != nil {
		t.Fatalf("fetchTencentIndexQuotes: %v", err)
	}
	if requested {
		t.Error("unsupported markets must not trigger a request")
	}
	if len(quotes) != 0 {
		t.Errorf("expected empty map, got %v", quotes)
	}
}

func TestTencentIndexSymbol(t *testing.T) {
	cases := map[string]string{
		"0.399976":   "s_sz399976",
		"1.000001":   "s_sh000001",
		"124.HSTECH": "s_hkHSTECH",
		"2.931079":   "",
		"118.AU9999": "",
		"399976":     "",
		"":           "",
	}
	for secid, want := range cases {
		if got := tencentIndexSymbol(secid); got != want {
			t.Errorf("tencentIndexSymbol(%q) = %q, want %q", secid, got, want)
		}
	}
}

func TestFlexFloat(t *testing.T) {
	var v flexFloat
	if err := v.UnmarshalJSON([]byte(`-1.37`)); err != nil || !v.Valid || v.Value != -1.37 {
		t.Errorf("number: got %+v, err %v", v, err)
	}
	if err := v.UnmarshalJSON([]byte(`"-"`)); err != nil || v.Valid || v.Value != 0 {
		t.Errorf("dash: got %+v, err %v", v, err)
	}
	if err := v.UnmarshalJSON([]byte(`null`)); err != nil || v.Valid {
		t.Errorf("null: got %+v, err %v", v, err)
	}
}

func countOccurrences(s, sub string) int {
	n := 0
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			n++
		}
	}
	return n
}
