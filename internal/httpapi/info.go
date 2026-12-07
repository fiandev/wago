package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// LocationInfo matches the Rust LocationInfo schema for /api/v1/info.
type LocationInfo struct {
	IP          *string  `json:"ip"`
	CountryCode *string  `json:"country_code"`
	CountryName *string  `json:"country_name"`
	City        *string  `json:"city"`
	Region      *string  `json:"region"`
	Latitude    *float64 `json:"latitude"`
	Longitude   *float64 `json:"longitude"`
	Timezone    *string  `json:"timezone"`
}

// ServerInfo matches the Rust ServerInfo schema for /api/v1/info.
type ServerInfo struct {
	Version  string       `json:"version"`
	Location LocationInfo `json:"location"`
}

type infoProvider struct {
	version string
	once    sync.Once
	cached  LocationInfo
}

func newInfoProvider(version string) *infoProvider {
	return &infoProvider{version: version}
}

func (p *infoProvider) get(ctx context.Context) ServerInfo {
	p.once.Do(func() {
		if loc, ok := locationFromEnv(); ok {
			p.cached = loc
			return
		}
		if loc, ok := fetchIPAPI(ctx); ok {
			p.cached = loc
			return
		}
	})
	return ServerInfo{
		Version:  p.version,
		Location: p.cached,
	}
}

func envOpt(key string) *string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return nil
	}
	return &v
}

func envFloatOpt(key string) *float64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return nil
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return nil
	}
	return &f
}

func locationFromEnv() (LocationInfo, bool) {
	code := envOpt("WA_LOCATION_CODE")
	country := envOpt("WA_LOCATION_COUNTRY")
	city := envOpt("WA_LOCATION_CITY")
	region := envOpt("WA_LOCATION_REGION")

	if code == nil && country == nil && city == nil {
		return LocationInfo{}, false
	}
	if region == nil {
		region = city
	}
	return LocationInfo{
		IP:          envOpt("WA_LOCATION_IP"),
		CountryCode: code,
		CountryName: country,
		City:        city,
		Region:      region,
		Latitude:    envFloatOpt("WA_LOCATION_LAT"),
		Longitude:   envFloatOpt("WA_LOCATION_LON"),
		Timezone:    envOpt("WA_LOCATION_TZ"),
	}, true
}

func fetchIPAPI(ctx context.Context) (LocationInfo, bool) {
	if os.Getenv("WAXUM_DISABLE_IPAPI") == "1" {
		return LocationInfo{}, false
	}
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet,
		"http://ip-api.com/json/?fields=status,query,country,countryCode,city,regionName,lat,lon,timezone", nil)
	if err != nil {
		return LocationInfo{}, false
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return LocationInfo{}, false
	}
	defer resp.Body.Close()

	var raw struct {
		Status      string   `json:"status"`
		Query       *string  `json:"query"`
		Country     *string  `json:"country"`
		CountryCode *string  `json:"countryCode"`
		City        *string  `json:"city"`
		RegionName  *string  `json:"regionName"`
		Lat         *float64 `json:"lat"`
		Lon         *float64 `json:"lon"`
		Timezone    *string  `json:"timezone"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil || raw.Status != "success" {
		return LocationInfo{}, false
	}
	return LocationInfo{
		IP:          raw.Query,
		CountryCode: raw.CountryCode,
		CountryName: raw.Country,
		City:        raw.City,
		Region:      raw.RegionName,
		Latitude:    raw.Lat,
		Longitude:   raw.Lon,
		Timezone:    raw.Timezone,
	}, true
}
