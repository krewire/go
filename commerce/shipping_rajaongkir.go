package commerce

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/krewire/krewire/errs"
)

// RajaOngkir (by Komerce) reference adapter, written from the official docs:
//
//   - base URL and methods: https://rajaongkir.com/docs/shipping-cost/getting_started/endpoint
//     (https://rajaongkir.komerce.id/api/v1/; GET destination/domestic-destination,
//     POST calculate/domestic-cost)
//   - cost: https://rajaongkir.com/docs/shipping-cost/endpoint-rajaongkir-for-search-base/calculate-domestic-cost
//     (form fields origin, destination, weight in grams, courier; response
//     meta{message,code,status} and data[]{name,code,service,description,cost,etd})
//   - area search: https://www.rajaongkir.com/docs/shipping-cost/endpoint-rajaongkir-for-search-base/search-destination-rajaongkir
//     (query search, limit, offset; data[]{id,label,province_name,city_name,
//     district_name,subdistrict_name,zip_code})
//
// The docs name the API-key header "key" in their header table but mention
// "Authorization: Bearer" in a tip, and give no separator for several
// couriers: both stay configurable and must be verified against provider docs.
const (
	ProviderRajaOngkir           = "rajaongkir"
	DefaultRajaOngkirBase        = "https://rajaongkir.komerce.id/api/v1"
	rajaOngkirCostPath           = "/calculate/domestic-cost"
	rajaOngkirDestinationPath    = "/destination/domestic-destination"
	defaultRajaOngkirAuthHeader  = "key"
	defaultRajaOngkirCourierJoin = ":" // verify against provider docs
	maxShippingResponse          = 1 << 20
)

// RajaOngkirConfig configures NewRajaOngkirProvider.
type RajaOngkirConfig struct {
	APIKey string
	// BaseURL defaults to DefaultRajaOngkirBase (point it at an httptest
	// server in tests).
	BaseURL string
	// AuthHeader defaults to "key" (verify against provider docs).
	AuthHeader string
	// CourierSeparator joins several courier codes; default ":" (verify
	// against provider docs).
	CourierSeparator string
	// Couriers are used when a RateRequest names none; the endpoint
	// requires at least one.
	Couriers   []string
	HTTPClient *http.Client
}

// RajaOngkirProvider is a RateProvider and AreaSearcher for RajaOngkir.
// Area IDs are RajaOngkir destination IDs.
type RajaOngkirProvider struct{ cfg RajaOngkirConfig }

// NewRajaOngkirProvider validates cfg and applies defaults.
func NewRajaOngkirProvider(cfg RajaOngkirConfig) (*RajaOngkirProvider, error) {
	if cfg.APIKey == "" {
		return nil, errs.UsageError("rajaongkir: APIKey is required")
	}
	cfg.BaseURL = strings.TrimRight(cmpOr(cfg.BaseURL, DefaultRajaOngkirBase), "/")
	cfg.AuthHeader = cmpOr(cfg.AuthHeader, defaultRajaOngkirAuthHeader)
	cfg.CourierSeparator = cmpOr(cfg.CourierSeparator, defaultRajaOngkirCourierJoin)
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: DefaultShippingTimeout}
	}
	return &RajaOngkirProvider{cfg: cfg}, nil
}

// Name returns "rajaongkir".
func (p *RajaOngkirProvider) Name() string { return ProviderRajaOngkir }

type rajaOngkirEnvelope struct {
	Meta struct {
		Message string `json:"message"`
		Code    int    `json:"code"`
		Status  string `json:"status"`
	} `json:"meta"`
	Data json.RawMessage `json:"data"`
}

// Rates posts calculate/domestic-cost. Origin and destination must carry
// RajaOngkir destination IDs in AreaID; weight is the chargeable grams.
func (p *RajaOngkirProvider) Rates(ctx context.Context, req RateRequest) ([]Rate, error) {
	if req.Origin.AreaID == "" || req.Destination.AreaID == "" {
		return nil, &RateError{Provider: p.Name(), Kind: RateRejected,
			Message: "origin and destination need RajaOngkir destination IDs (AreaID)"}
	}
	couriers := req.Couriers
	if len(couriers) == 0 {
		couriers = p.cfg.Couriers
	}
	if len(couriers) == 0 {
		return nil, &RateError{Provider: p.Name(), Kind: RateRejected, Message: "at least one courier is required"}
	}
	form := url.Values{"origin": {req.Origin.AreaID}, "destination": {req.Destination.AreaID},
		"weight":  {strconv.FormatInt(req.Parcel.WeightGrams, 10)},
		"courier": {strings.Join(couriers, p.cfg.CourierSeparator)}}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.BaseURL+rajaOngkirCostPath,
		strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	hreq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var rows []struct {
		Name    string      `json:"name"`
		Code    string      `json:"code"`
		Service string      `json:"service"`
		Desc    string      `json:"description"`
		Cost    json.Number `json:"cost"`
		ETD     string      `json:"etd"`
	}
	if err := p.do(hreq, &rows); err != nil {
		return nil, err
	}
	out := make([]Rate, 0, len(rows))
	for _, r := range rows {
		cost, err := strictMinor(r.Cost)
		if err != nil {
			return nil, &RateError{Provider: p.Name(), Kind: RateInvalidResponse, Message: "cost: " + err.Error()}
		}
		out = append(out, Rate{Courier: r.Code, CourierName: r.Name, Service: r.Service, ServiceName: r.Desc,
			Price: IDR(cost), ETA: ParseETA(r.ETD, "days")})
	}
	return out, nil
}

// SearchAreas queries destination/domestic-destination.
func (p *RajaOngkirProvider) SearchAreas(ctx context.Context, query string, limit int) ([]Area, error) {
	q := url.Values{"search": {query}, "offset": {"0"}}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodGet, p.cfg.BaseURL+rajaOngkirDestinationPath+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID          flexString `json:"id"`
		Label       string     `json:"label"`
		Province    string     `json:"province_name"`
		City        string     `json:"city_name"`
		District    string     `json:"district_name"`
		Subdistrict string     `json:"subdistrict_name"`
		Zip         flexString `json:"zip_code"`
	}
	if err := p.do(hreq, &rows); err != nil {
		return nil, err
	}
	out := make([]Area, 0, len(rows))
	for _, r := range rows {
		out = append(out, Area{ID: string(r.ID), Label: r.Label, Province: r.Province, City: r.City,
			District: strings.TrimSpace(strings.Join([]string{r.District, r.Subdistrict}, " ")), PostalCode: string(r.Zip)})
	}
	return out, nil
}

func (p *RajaOngkirProvider) do(hreq *http.Request, data any) error {
	hreq.Header.Set(p.cfg.AuthHeader, p.cfg.APIKey)
	hreq.Header.Set("Accept", "application/json")
	res, err := p.cfg.HTTPClient.Do(hreq)
	if err != nil {
		return rateErrorOf(p.Name(), err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxShippingResponse))
	if err != nil {
		return rateErrorOf(p.Name(), err)
	}
	var env rajaOngkirEnvelope
	derr := decodeNumbers(body, &env)
	if res.StatusCode != http.StatusOK || derr == nil && env.Meta.Code != 0 && env.Meta.Code != http.StatusOK {
		kind := RateRejected
		if res.StatusCode >= 500 {
			kind = RateTransport
		}
		return &RateError{Provider: p.Name(), Kind: kind, Status: res.StatusCode,
			Message: cmpOr(env.Meta.Message, http.StatusText(res.StatusCode))}
	}
	if derr != nil {
		return &RateError{Provider: p.Name(), Kind: RateInvalidResponse, Status: res.StatusCode, Message: derr.Error()}
	}
	if err := decodeNumbers(env.Data, data); err != nil {
		return &RateError{Provider: p.Name(), Kind: RateInvalidResponse, Status: res.StatusCode, Message: err.Error()}
	}
	return nil
}

// decodeNumbers decodes JSON keeping numbers exact (no float64).
func decodeNumbers(b []byte, v any) error {
	if len(bytes.TrimSpace(b)) == 0 || string(bytes.TrimSpace(b)) == "null" {
		return fmt.Errorf("empty response body")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	return d.Decode(v)
}

// strictMinor parses an integer money value, rejecting fractions and
// exponents so prices never pass through floating point.
func strictMinor(n json.Number) (int64, error) {
	v, err := strconv.ParseInt(n.String(), 10, 64)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("%q is not a non-negative integer amount", n.String())
	}
	return v, nil
}

func cmpOr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// flexString accepts a JSON string or number (providers differ on IDs and
// postal codes).
type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*f = flexString(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*f = flexString(n.String())
	return nil
}
