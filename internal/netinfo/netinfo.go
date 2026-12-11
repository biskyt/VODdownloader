// Package netinfo finds the external IP address and country of the app.
// It shows if the traffic goes through a VPN.
package netinfo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Info is the result of a lookup.
type Info struct {
	IP      string `json:"ip"`
	Country string `json:"country"`
	// VPN is true when the service reports a proxy, VPN or data-centre
	// address, false when it reports a normal address, and nil when the
	// service does not report it.
	VPN       *bool  `json:"vpn"`
	VPNReason string `json:"vpn_reason,omitempty"`
	Org       string `json:"org,omitempty"`
	Source    string `json:"source"`
	CheckedAt int64  `json:"checked_at"`
	Error     string `json:"error,omitempty"`
	Stale     bool   `json:"stale,omitempty"`
}

// Service is one IP lookup service.
type Service struct {
	Name  string
	URL   string
	Parse func([]byte) (*Info, error)
}

// Services are tried in order until one works. The first one reports
// proxy and hosting (data centre) flags.
var Services = []Service{
	{Name: "ip-api.com", URL: "http://ip-api.com/json/?fields=status,message,query,countryCode,proxy,hosting,org", Parse: parseIPAPICom},
	{Name: "ipinfo.io", URL: "https://ipinfo.io/json", Parse: parseIPInfo},
	{Name: "ipwho.is", URL: "https://ipwho.is/", Parse: parseIPWhoIs},
	{Name: "ipapi.co", URL: "https://ipapi.co/json/", Parse: parseIPAPICo},
}

func parseIPAPICom(b []byte) (*Info, error) {
	var r struct {
		Status, Message, Query, CountryCode, Org string
		Proxy, Hosting                           bool
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	if r.Status != "success" {
		return nil, fmt.Errorf("%s", r.Message)
	}
	vpn := r.Proxy || r.Hosting
	reason := ""
	switch {
	case r.Proxy:
		reason = "proxy or VPN address"
	case r.Hosting:
		reason = "data centre address (usual for a VPN)"
	}
	return &Info{IP: r.Query, Country: r.CountryCode, VPN: &vpn, VPNReason: reason, Org: r.Org}, nil
}

func parseIPInfo(b []byte) (*Info, error) {
	var r struct{ IP, Country, Org string }
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	return &Info{IP: r.IP, Country: r.Country, Org: r.Org}, nil
}

func parseIPWhoIs(b []byte) (*Info, error) {
	var r struct {
		Success     bool   `json:"success"`
		Message     string `json:"message"`
		IP          string `json:"ip"`
		CountryCode string `json:"country_code"`
		Connection  struct {
			Org string `json:"org"`
		} `json:"connection"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	if !r.Success {
		return nil, fmt.Errorf("%s", r.Message)
	}
	return &Info{IP: r.IP, Country: r.CountryCode, Org: r.Connection.Org}, nil
}

func parseIPAPICo(b []byte) (*Info, error) {
	var r struct {
		IP          string `json:"ip"`
		CountryCode string `json:"country_code"`
		Org         string `json:"org"`
		Error       bool   `json:"error"`
		Reason      string `json:"reason"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	if r.Error {
		return nil, fmt.Errorf("%s", r.Reason)
	}
	return &Info{IP: r.IP, Country: r.CountryCode, Org: r.Org}, nil
}

// Checker caches the last lookup.
type Checker struct {
	Services []Service
	TTL      time.Duration
	// MinRefresh is the shortest time between two forced lookups.
	MinRefresh time.Duration
	HTTP       *http.Client

	mu   sync.Mutex
	last *Info
}

// New returns a checker that uses the default services.
func New() *Checker {
	return &Checker{Services: Services, TTL: 10 * time.Minute, MinRefresh: 30 * time.Second,
		HTTP: &http.Client{Timeout: 8 * time.Second}}
}

// Get returns the cached result, or does a new lookup when the cache is
// old. With force, it does a new lookup unless the last one is very recent.
func (c *Checker) Get(ctx context.Context, force bool) Info {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.last != nil {
		age := time.Since(time.Unix(c.last.CheckedAt, 0))
		if age < c.MinRefresh || (!force && age < c.TTL && c.last.Error == "") {
			return *c.last
		}
	}
	info, err := c.lookup(ctx)
	if err != nil {
		if c.last != nil && c.last.IP != "" {
			// Keep the last known address, but mark it as old.
			old := *c.last
			old.Stale = true
			old.Error = err.Error()
			old.CheckedAt = time.Now().Unix()
			c.last = &old
		} else {
			c.last = &Info{Error: err.Error(), CheckedAt: time.Now().Unix()}
		}
		return *c.last
	}
	c.last = info
	return *info
}

func (c *Checker) lookup(ctx context.Context) (*Info, error) {
	var errs []string
	for _, s := range c.Services {
		info, err := c.try(ctx, s)
		if err == nil {
			info.Source = s.Name
			info.CheckedAt = time.Now().Unix()
			return info, nil
		}
		errs = append(errs, s.Name+": "+err.Error())
	}
	return nil, fmt.Errorf("all IP lookup services failed (%s)", strings.Join(errs, "; "))
}

func (c *Checker) try(ctx context.Context, s Service) (*Info, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "voddownloader")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, err
	}
	info, err := s.Parse(b)
	if err != nil {
		return nil, err
	}
	if info.IP == "" {
		return nil, fmt.Errorf("no IP address in the response")
	}
	return info, nil
}
