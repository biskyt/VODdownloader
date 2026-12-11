package netinfo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func TestFallbackAndCache(t *testing.T) {
	var calls atomic.Int32
	limited := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "slow down", http.StatusTooManyRequests)
	}))
	defer limited.Close()
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Write([]byte(`{"ip":"134.23.4.67","country":"FR","org":"AS1 VPN Ltd"}`))
	}))
	defer ok.Close()

	c := New()
	c.MinRefresh = 0
	c.Services = []Service{
		{Name: "limited", URL: limited.URL, Parse: parseIPAPICom},
		{Name: "ok", URL: ok.URL, Parse: parseIPInfo},
	}
	info := c.Get(context.Background(), false)
	if info.IP != "134.23.4.67" || info.Country != "FR" || info.Source != "ok" || info.VPN != nil {
		t.Fatalf("info = %+v", info)
	}
	c.Get(context.Background(), false)
	if calls.Load() != 1 {
		t.Errorf("want a cached result, service called %d times", calls.Load())
	}

	// When all services fail, the last address stays, marked as stale.
	ok.Close()
	c.Services = c.Services[:1]
	info = c.Get(context.Background(), true)
	if info.IP != "134.23.4.67" || !info.Stale || info.Error == "" {
		t.Fatalf("stale info = %+v", info)
	}
}

func TestParseIPAPICom(t *testing.T) {
	info, err := parseIPAPICom([]byte(`{"status":"success","countryCode":"NL","proxy":false,"hosting":true,"query":"1.2.3.4"}`))
	if err != nil {
		t.Fatal(err)
	}
	if info.IP != "1.2.3.4" || info.Country != "NL" || info.VPN == nil || !*info.VPN {
		t.Fatalf("info = %+v", info)
	}
	if _, err := parseIPAPICom([]byte(`{"status":"fail","message":"quota"}`)); err == nil {
		t.Error("want an error for a failed status")
	}
}

func TestLiveServicesParse(t *testing.T) {
	// This test calls the real services. Run it with NETINFO_LIVE=1.
	if os.Getenv("NETINFO_LIVE") == "" {
		t.Skip("set NETINFO_LIVE=1 to call the real services")
	}
	for _, s := range Services {
		c := &Checker{Services: []Service{s}, HTTP: &http.Client{Timeout: 8 * time.Second}}
		info, err := c.lookup(context.Background())
		if err != nil {
			t.Logf("%s: %v (not counted as a failure)", s.Name, err)
			continue
		}
		t.Logf("%s: %s %s vpn=%v", s.Name, info.IP, info.Country, info.VPN)
	}
}
