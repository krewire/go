package commerce_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/krewire/krewire/commerce"
)

// Adapter tests use local httptest servers shaped like the documented
// responses; nothing reaches the network.

func rajaOngkir(t *testing.T, h http.HandlerFunc) *commerce.RajaOngkirProvider {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	p, err := commerce.NewRajaOngkirProvider(commerce.RajaOngkirConfig{APIKey: "k-123", BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRajaOngkirRates(t *testing.T) {
	p := rajaOngkir(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/calculate/domestic-cost" || r.Header.Get("key") != "k-123" ||
			r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			t.Errorf("request: %s %s %v", r.Method, r.URL.Path, r.Header)
		}
		_ = r.ParseForm()
		if r.PostForm.Get("origin") != "31555" || r.PostForm.Get("destination") != "68423" ||
			r.PostForm.Get("weight") != "2000" || r.PostForm.Get("courier") != "jne:sicepat" {
			t.Errorf("form: %v", r.PostForm)
		}
		_, _ = io.WriteString(w, `{"meta":{"message":"Success Calculate Domestic Shipping cost","code":200,"status":"success"},
			"data":[{"name":"Jalur Nugraha Ekakurir (JNE)","code":"jne","service":"REG","description":"Layanan Reguler","cost":24000,"etd":"2-3 day"},
			{"name":"SiCepat Express","code":"sicepat","service":"BEST","description":"Besok Sampai Tujuan","cost":31000,"etd":"1 day"}]}`)
	})
	q, _ := newQuoter(p)
	q.Weights = commerce.WeightRules{Default: &commerce.WeightRule{StepGrams: 1000, ToleranceGrams: 300}}
	rates, err := q.Quote(t.Context(), commerce.RateRequest{Origin: commerce.Address{AreaID: "31555"},
		Destination: commerce.Address{AreaID: "68423"}, Parcel: commerce.Parcel{WeightGrams: 1301},
		Couriers: []string{"jne", "sicepat"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rates) != 2 || rates[0].Courier != "jne" || rates[0].Service != "REG" || rates[0].Price != commerce.IDR(24000) ||
		rates[0].ETA.Min != 2 || rates[0].ETA.Max != 3 || rates[0].Inputs.ChargeableGrams != 2000 ||
		rates[0].Provider != "rajaongkir" {
		t.Fatalf("%+v", rates)
	}
}

func TestRajaOngkirErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		kind   commerce.RateErrorKind
	}{
		{"not found", 400, `{"meta":{"message":"Calculate Domestic Shipping Cost Not Found","code":400,"status":"error"},"data":null}`,
			commerce.RateRejected},
		{"bad courier", 422, `{"meta":{"message":"Invalid courier","code":422,"status":"error"},"data":null}`, commerce.RateRejected},
		{"server", 503, `upstream down`, commerce.RateTransport},
		{"garbage", 200, `<html>`, commerce.RateInvalidResponse},
		{"fractional cost", 200, `{"meta":{"code":200},"data":[{"code":"jne","service":"REG","cost":24000.5}]}`,
			commerce.RateInvalidResponse},
		{"exponent cost", 200, `{"meta":{"code":200},"data":[{"code":"jne","service":"REG","cost":2.4e4}]}`,
			commerce.RateInvalidResponse},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := rajaOngkir(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(c.status)
				_, _ = io.WriteString(w, c.body)
			})
			_, err := p.Rates(t.Context(), commerce.RateRequest{Origin: commerce.Address{AreaID: "1"},
				Destination: commerce.Address{AreaID: "2"}, Parcel: commerce.Parcel{WeightGrams: 1}, Couriers: []string{"jne"}})
			var re *commerce.RateError
			if !errors.As(err, &re) || re.Kind != c.kind {
				t.Fatalf("want %s, got %v", c.kind, err)
			}
		})
	}
	p := rajaOngkir(t, func(http.ResponseWriter, *http.Request) { t.Error("must not be called") })
	if _, err := p.Rates(t.Context(), commerce.RateRequest{Destination: commerce.Address{AreaID: "2"},
		Couriers: []string{"jne"}}); !errors.Is(err, commerce.ErrShippingUnavailable) {
		t.Fatal("missing origin area must be rejected before calling")
	}
	if _, err := commerce.NewRajaOngkirProvider(commerce.RajaOngkirConfig{}); err == nil {
		t.Fatal("API key is required")
	}
}

func TestRajaOngkirTimeout(t *testing.T) {
	block := make(chan struct{})
	p := rajaOngkir(t, func(http.ResponseWriter, *http.Request) { <-block })
	defer close(block)
	q, _ := newQuoter(p)
	q.Timeout = 30 * time.Millisecond
	_, err := q.Quote(t.Context(), commerce.RateRequest{Origin: commerce.Address{AreaID: "1"},
		Destination: commerce.Address{AreaID: "2"}, Parcel: commerce.Parcel{WeightGrams: 1}, Couriers: []string{"jne"}})
	var re *commerce.RateError
	if !errors.As(err, &re) || re.Kind != commerce.RateTimeout {
		t.Fatalf("want timeout, got %v", err)
	}
}

func TestRajaOngkirSearchAreas(t *testing.T) {
	p := rajaOngkir(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/destination/domestic-destination" ||
			r.URL.Query().Get("search") != "pesanggrahan" || r.URL.Query().Get("limit") != "5" {
			t.Errorf("request: %s %s", r.Method, r.URL)
		}
		_, _ = io.WriteString(w, `{"meta":{"code":200,"status":"success"},"data":[{"id":17473,"label":"PESANGGRAHAN, PESANGGRAHAN, JAKARTA SELATAN, DKI JAKARTA, 12320",
			"province_name":"DKI JAKARTA","city_name":"JAKARTA SELATAN","district_name":"PESANGGRAHAN","subdistrict_name":"PESANGGRAHAN","zip_code":"12320"}]}`)
	})
	var s commerce.AreaSearcher = p
	areas, err := s.SearchAreas(t.Context(), "pesanggrahan", 5)
	if err != nil || len(areas) != 1 || areas[0].ID != "17473" || areas[0].PostalCode != "12320" || areas[0].City != "JAKARTA SELATAN" {
		t.Fatalf("%+v %v", areas, err)
	}
}

func biteship(t *testing.T, h http.HandlerFunc) *commerce.BiteshipProvider {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	p, err := commerce.NewBiteshipProvider(commerce.BiteshipConfig{APIKey: "biteship_test.abc", BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBiteshipRates(t *testing.T) {
	p := biteship(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/rates/couriers" ||
			r.Header.Get("Authorization") != "biteship_test.abc" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("request: %s %s %v", r.Method, r.URL.Path, r.Header)
		}
		var body map[string]any
		d := json.NewDecoder(r.Body)
		d.UseNumber()
		_ = d.Decode(&body)
		items, _ := body["items"].([]any)
		item, _ := items[0].(map[string]any)
		if body["origin_area_id"] != "IDNP6IDNC148IDND843IDZ12250" || body["destination_postal_code"] != json.Number("40111") ||
			body["couriers"] != "jne,sicepat" || item["weight"] != json.Number("1250") || item["value"] != json.Number("100000") ||
			item["length"] != json.Number("31") || item["quantity"] != json.Number("1") {
			t.Errorf("body: %v", body)
		}
		_, _ = io.WriteString(w, `{"success":true,"object":"courier_pricing","message":"Success to retrieve courier pricing","code":20001003,
			"pricing":[{"available_collection_method":["pickup"],"company":"jne","courier_name":"JNE","courier_code":"jne",
			"courier_service_name":"Reguler","courier_service_code":"reg","currency":"IDR","duration":"2 - 3 days",
			"shipment_duration_range":"2 - 3","shipment_duration_unit":"days","service_type":"standard","shipping_type":"parcel",
			"shipping_fee":11000,"insurance_fee":0,"cash_on_delivery_fee":0,"price":11000,"type":"reg"}]}`)
	})
	rates, err := p.Rates(t.Context(), commerce.RateRequest{
		Origin:      commerce.Address{AreaID: "IDNP6IDNC148IDND843IDZ12250", PostalCode: "12250"},
		Destination: commerce.Address{PostalCode: "40111"},
		Parcel: commerce.Parcel{WeightGrams: 1250, LengthMM: 301, WidthMM: 200, HeightMM: 100,
			Value: commerce.IDR(100000)}, Couriers: []string{"jne", "sicepat"}})
	want := commerce.ETA{Min: 2, Max: 3, Unit: "days", Text: "2 - 3 days"}
	if err != nil || len(rates) != 1 || rates[0].Courier != "jne" || rates[0].Service != "reg" ||
		rates[0].Price != commerce.IDR(11000) || rates[0].ETA != want {
		t.Fatalf("%+v %v", rates, err)
	}
}

func TestBiteshipErrorsAndAreas(t *testing.T) {
	p := biteship(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/maps/areas" {
			q := r.URL.Query()
			if r.Method != http.MethodGet || q.Get("countries") != "ID" || q.Get("input") != "Jakarta Selatan" || q.Get("type") != "single" {
				t.Errorf("areas request: %s", r.URL)
			}
			_, _ = io.WriteString(w, `{"success":true,"areas":[{"id":"IDNP6IDNC148IDND843IDZ12250","name":"Pesanggrahan, Jakarta Selatan, DKI Jakarta. 12250",
				"country_name":"Indonesia","country_code":"ID","administrative_division_level_1_name":"DKI Jakarta",
				"administrative_division_level_2_name":"Jakarta Selatan","administrative_division_level_3_name":"Pesanggrahan","postal_code":12250},
				{"id":"B","name":"b","postal_code":12260}]}`)
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"success":false,"error":"Invalid area","code":40001001}`)
	})
	areas, err := p.SearchAreas(t.Context(), "Jakarta Selatan", 1)
	if err != nil || len(areas) != 1 || areas[0].PostalCode != "12250" || areas[0].District != "Pesanggrahan" {
		t.Fatalf("%+v %v", areas, err)
	}
	_, err = p.Rates(t.Context(), commerce.RateRequest{Origin: commerce.Address{AreaID: "x"},
		Destination: commerce.Address{AreaID: "y"}, Parcel: commerce.Parcel{WeightGrams: 1}, Couriers: []string{"jne"}})
	var re *commerce.RateError
	if !errors.As(err, &re) || re.Kind != commerce.RateRejected || re.Status != 400 || re.Message != "Invalid area" {
		t.Fatalf("%v", err)
	}
	_, err = p.Rates(t.Context(), commerce.RateRequest{Origin: commerce.Address{PostalCode: "12x"},
		Destination: commerce.Address{AreaID: "y"}, Parcel: commerce.Parcel{WeightGrams: 1}, Couriers: []string{"jne"}})
	if !errors.As(err, &re) || re.Kind != commerce.RateRejected {
		t.Fatalf("non-numeric postal code: %v", err)
	}
}
