package commerce

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/krewire/krewire/errs"
)

// Biteship reference adapter, written from the official docs:
//
//   - auth: https://biteship.com/en/docs/api/authentication ("authorization"
//     header holding the API key; "Bearer <key>" is also accepted; keys are
//     prefixed biteship_test. or biteship_live.)
//   - rates: https://biteship.com/en/docs/api/rates/retrieve (POST
//     /v1/rates/couriers; origin_area_id/destination_area_id or
//     origin_postal_code/destination_postal_code; couriers comma-separated;
//     items[]{name,value,quantity,weight in grams,length/width/height in cm};
//     response pricing[]{courier_code,courier_name,courier_service_code,
//     courier_service_name,price,currency,duration,shipment_duration_range,
//     shipment_duration_unit})
//   - areas: https://biteship.com/en/docs/api/maps/search_area (GET
//     /v1/maps/areas?countries=ID&input=…&type=single; areas[]{id,name,
//     administrative_division_level_1..3_name,postal_code})
//
// The host https://api.biteship.com comes from the docs' example request.
// The error body is not documented on those pages: the adapter reads
// "error"/"message" and "code" and must be verified against provider docs.
const (
	ProviderBiteship     = "biteship"
	DefaultBiteshipBase  = "https://api.biteship.com"
	biteshipRatesPath    = "/v1/rates/couriers"
	biteshipAreasPath    = "/v1/maps/areas"
	biteshipItemName     = "parcel"
	biteshipCurrency     = CurrencyIDR
	biteshipAuthHeader   = "authorization"
	biteshipAreaCountry  = "ID"
	biteshipAreaTypeName = "single"
)

// BiteshipConfig configures NewBiteshipProvider.
type BiteshipConfig struct {
	APIKey string
	// BaseURL defaults to DefaultBiteshipBase.
	BaseURL string
	// Couriers are used when a RateRequest names none; the endpoint
	// requires at least one.
	Couriers   []string
	HTTPClient *http.Client
}

// BiteshipProvider is a RateProvider and AreaSearcher for Biteship. Area IDs
// are Biteship area IDs; postal codes are used when an address has none.
type BiteshipProvider struct{ cfg BiteshipConfig }

// NewBiteshipProvider validates cfg and applies defaults.
func NewBiteshipProvider(cfg BiteshipConfig) (*BiteshipProvider, error) {
	if cfg.APIKey == "" {
		return nil, errs.UsageError("biteship: APIKey is required")
	}
	cfg.BaseURL = strings.TrimRight(cmpOr(cfg.BaseURL, DefaultBiteshipBase), "/")
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: DefaultShippingTimeout}
	}
	return &BiteshipProvider{cfg: cfg}, nil
}

// Name returns "biteship".
func (p *BiteshipProvider) Name() string { return ProviderBiteship }

type biteshipItem struct {
	Name     string `json:"name"`
	Value    int64  `json:"value"`
	Quantity int    `json:"quantity"`
	Weight   int64  `json:"weight"`
	Length   int64  `json:"length,omitempty"`
	Width    int64  `json:"width,omitempty"`
	Height   int64  `json:"height,omitempty"`
}

// Rates posts /v1/rates/couriers with the parcel as one item.
func (p *BiteshipProvider) Rates(ctx context.Context, req RateRequest) ([]Rate, error) {
	couriers := req.Couriers
	if len(couriers) == 0 {
		couriers = p.cfg.Couriers
	}
	if len(couriers) == 0 {
		return nil, &RateError{Provider: p.Name(), Kind: RateRejected, Message: "at least one courier is required"}
	}
	if !req.Parcel.Value.IsZero() && req.Parcel.Value.Currency != biteshipCurrency {
		return nil, &RateError{Provider: p.Name(), Kind: RateRejected, Message: "parcel value must be in IDR"}
	}
	body := map[string]any{"couriers": strings.Join(couriers, ","), "items": []biteshipItem{{
		Name: biteshipItemName, Value: req.Parcel.Value.Minor, Quantity: 1, Weight: req.Parcel.WeightGrams,
		Length: mmToCM(req.Parcel.LengthMM), Width: mmToCM(req.Parcel.WidthMM), Height: mmToCM(req.Parcel.HeightMM)}}}
	for side, a := range map[string]Address{"origin": req.Origin, "destination": req.Destination} {
		switch {
		case a.AreaID != "":
			body[side+"_area_id"] = a.AreaID
		case a.PostalCode != "":
			pc, err := strconv.ParseInt(strings.TrimSpace(a.PostalCode), 10, 64)
			if err != nil {
				return nil, &RateError{Provider: p.Name(), Kind: RateRejected, Message: side + " postal code is not numeric"}
			}
			body[side+"_postal_code"] = pc
		}
	}
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.BaseURL+biteshipRatesPath, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	hreq.Header.Set("Content-Type", "application/json")
	var res struct {
		Pricing []struct {
			CourierCode   string      `json:"courier_code"`
			CourierName   string      `json:"courier_name"`
			ServiceCode   string      `json:"courier_service_code"`
			ServiceName   string      `json:"courier_service_name"`
			Price         json.Number `json:"price"`
			Currency      string      `json:"currency"`
			Duration      string      `json:"duration"`
			DurationRange string      `json:"shipment_duration_range"`
			DurationUnit  string      `json:"shipment_duration_unit"`
		} `json:"pricing"`
	}
	if err := p.do(hreq, &res); err != nil {
		return nil, err
	}
	out := make([]Rate, 0, len(res.Pricing))
	for _, r := range res.Pricing {
		price, err := strictMinor(r.Price)
		if err != nil {
			return nil, &RateError{Provider: p.Name(), Kind: RateInvalidResponse, Message: "price: " + err.Error()}
		}
		cur := Currency(strings.ToUpper(cmpOr(r.Currency, string(biteshipCurrency))))
		eta := ParseETA(cmpOr(r.DurationRange, r.Duration), r.DurationUnit)
		eta.Text = cmpOr(r.Duration, eta.Text)
		out = append(out, Rate{Courier: r.CourierCode, CourierName: r.CourierName, Service: r.ServiceCode,
			ServiceName: r.ServiceName, Price: NewAmount(price, cur), ETA: eta})
	}
	return out, nil
}

// SearchAreas queries /v1/maps/areas for Indonesian areas.
func (p *BiteshipProvider) SearchAreas(ctx context.Context, query string, limit int) ([]Area, error) {
	q := url.Values{"countries": {biteshipAreaCountry}, "input": {query}, "type": {biteshipAreaTypeName}}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodGet, p.cfg.BaseURL+biteshipAreasPath+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	var res struct {
		Areas []struct {
			ID       string     `json:"id"`
			Name     string     `json:"name"`
			Level1   string     `json:"administrative_division_level_1_name"`
			Level2   string     `json:"administrative_division_level_2_name"`
			Level3   string     `json:"administrative_division_level_3_name"`
			Postcode flexString `json:"postal_code"`
		} `json:"areas"`
	}
	if err := p.do(hreq, &res); err != nil {
		return nil, err
	}
	out := make([]Area, 0, len(res.Areas))
	for _, a := range res.Areas {
		if limit > 0 && len(out) == limit {
			break
		}
		out = append(out, Area{ID: a.ID, Label: a.Name, Province: a.Level1, City: a.Level2, District: a.Level3,
			PostalCode: string(a.Postcode)})
	}
	return out, nil
}

func (p *BiteshipProvider) do(hreq *http.Request, v any) error {
	hreq.Header.Set(biteshipAuthHeader, p.cfg.APIKey)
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
	var head struct {
		Success *bool  `json:"success"`
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	derr := decodeNumbers(body, &head)
	if res.StatusCode != http.StatusOK || derr == nil && head.Success != nil && !*head.Success {
		kind := RateRejected
		if res.StatusCode >= 500 {
			kind = RateTransport
		}
		return &RateError{Provider: p.Name(), Kind: kind, Status: res.StatusCode,
			Message: cmpOr(cmpOr(head.Error, head.Message), http.StatusText(res.StatusCode))}
	}
	if derr == nil {
		derr = decodeNumbers(body, v)
	}
	if derr != nil {
		return &RateError{Provider: p.Name(), Kind: RateInvalidResponse, Status: res.StatusCode, Message: derr.Error()}
	}
	return nil
}

// mmToCM converts millimetres to whole centimetres, rounding up.
func mmToCM(mm int64) int64 {
	if mm <= 0 {
		return 0
	}
	return (mm + 9) / 10
}
