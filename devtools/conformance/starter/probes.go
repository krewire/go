package starter

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
)

type probe struct {
	id, desc string
	run      func(*shopClient) error
}

const (
	productPath = "/products/conformance-mug"
	productJSON = `{"name":"Conformance mug","kind":"digital","price":{"minor":50000,"currency":"IDR"},"delivery_url":"https://example.com/mug"}`
	// checkoutJSON claims a total of 1 rupiah; the server must charge 100000.
	checkoutJSON = `{"idempotency_key":"conformance-1","cart":{"lines":[{"product_id":"conformance-mug","quantity":2,` +
		`"client_unit_price":{"minor":1,"currency":"IDR"}}],"client_total":{"minor":1,"currency":"IDR"}},` +
		`"buyer":{"name":"Siti Aminah","phone":"081234567890","email":"siti@example.com"}}`
)

// probes is the smoke test of the store starter: it creates a product, checks
// out, sends fake notifications and sees the order paid exactly once.
func (r *run) probes() []probe {
	var owner, invoice, order string
	var notification []byte
	stillPending := func(c *shopClient) error {
		_, err := c.expect("GET", store, "/orders/"+order+"?status=success&transaction_status=settlement", "", nil, 200, `"paid":false`)
		return err
	}
	return []probe{
		{"home", "the home page is a rendered landing page", func(c *shopClient) error {
			res, err := c.expect("GET", store, "/", "", nil, 200, "Hand-drawn batik")
			if err == nil && !bytes.Contains(res.body, []byte(`data-kiw-component="SectionOrderForm"`)) {
				err = errors.New("the home page has no landing section")
			}
			return err
		}},
		{"product", "a product page of the store", func(c *shopClient) error {
			_, err := c.expect("GET", store, "/products/batik-shirt", "", nil, 200, `name="idempotency_key"`)
			return err
		}},
		{"reserved_subdomain", "a reserved subdomain never serves a store", func(c *shopClient) error {
			res, err := c.expect("GET", "admin.localhost", "/", "", nil, 200, "")
			if err == nil && bytes.Contains(res.body, []byte("Hand-drawn batik")) {
				err = errors.New("admin.localhost serves a store")
			}
			_, err2 := c.expect("GET", "admin.localhost", "/products/batik-shirt", "", nil, 404, "")
			return errors.Join(err, err2)
		}},
		{"unknown_tenant", "unknown hosts are 404, not another store", func(c *shopClient) error {
			_, err := c.expect("GET", "nobody.localhost", "/", "", nil, 404, "store not found")
			_, err2 := c.expect("GET", "store.example", "/", "", nil, 404, "store not found")
			return errors.Join(err, err2)
		}},
		{"roles", "store roles guard the staff API", func(c *shopClient) error {
			cs, err := c.token("cs")
			if err != nil {
				return err
			}
			other, err := c.token("kopi-owner")
			if err != nil {
				return err
			}
			_, e1 := c.expect("PUT", store, "/admin"+productPath, "", []byte(productJSON), 401, "")
			_, e2 := c.expect("PUT", store, "/admin"+productPath, cs, []byte(productJSON), 403, "")
			_, e3 := c.expect("PUT", store, "/admin"+productPath, other, []byte(productJSON), 404, "")
			return errors.Join(e1, e2, e3)
		}},
		{"create_product", "the owner creates a product", func(c *shopClient) (err error) {
			if owner, err = c.token("owner"); err != nil {
				return err
			}
			if _, err = c.expect("PUT", store, "/admin"+productPath, owner, []byte(productJSON), 200, "conformance-mug"); err != nil {
				return err
			}
			_, err = c.expect("GET", store, productPath, "", nil, 200, "Conformance mug")
			return err
		}},
		{"checkout", "checkout charges server prices and is idempotent", func(c *shopClient) error {
			for _, status := range []int{201, 200} { // the second submit replays the first
				res, err := c.expect("POST", store, "/checkout", "", []byte(checkoutJSON), status, `"pending_payment"`)
				if err != nil {
					return err
				}
				var out struct {
					OrderID   string `json:"order_id"`
					InvoiceID string `json:"invoice_id"`
					Total     struct{ Minor int64 }
				}
				if err := json.Unmarshal(res.body, &out); err != nil {
					return err
				}
				if out.Total.Minor != 100_000 {
					return fmt.Errorf("charged %d, want the server price 100000", out.Total.Minor)
				}
				if order != "" && out.OrderID != order {
					return fmt.Errorf("the repeated submit created order %s besides %s", out.OrderID, order)
				}
				order, invoice = out.OrderID, out.InvoiceID
			}
			return stillPending(c)
		}},
		{"settlement_requires_confirmation", "nothing but a provider-confirmed status marks an order paid", func(c *shopClient) error {
			res, err := c.expect("POST", site, "/dev/notifications/"+invoice, "", nil, 200, invoice)
			if err != nil {
				return err
			}
			notification = res.body
			forged := bytes.Replace(notification, []byte("100000"), []byte("100001"), 1)
			_, e1 := c.expect("POST", site, "/webhooks/payment", "", forged, 401, "signature_invalid")
			_, e2 := c.expect("POST", site, "/webhooks/payment", "", notification, 503, "status_not_confirmed")
			_, e3 := c.expect("POST", store, "/admin/orders/"+order+"/status", owner, []byte(`{"status":"paid","reason":"trust me"}`), 409, "")
			return errors.Join(e1, e2, e3, stillPending(c))
		}},
		{"paid_exactly_once", "concurrent and repeated notifications settle the order once", func(c *shopClient) error {
			if _, err := c.expect("POST", site, "/dev/notifications/"+invoice+"?settle=true", "", nil, 200, invoice); err != nil {
				return err
			}
			var wg sync.WaitGroup
			var mu sync.Mutex
			var applied int
			var failures []error
			for range 10 {
				wg.Go(func() {
					res, err := c.expect("POST", site, "/webhooks/payment", "", notification, 200, "")
					mu.Lock()
					defer mu.Unlock()
					if err != nil {
						failures = append(failures, err)
					} else if bytes.Contains(res.body, []byte(`"applied":true`)) {
						applied++
					}
				})
			}
			wg.Wait()
			if err := errors.Join(failures...); err != nil {
				return err
			}
			if applied != 1 {
				return fmt.Errorf("%d of 10 notifications settled the order, want exactly 1", applied)
			}
			return checkPaidOrder(c, order, owner)
		}},
	}
}

// checkPaidOrder reads the order history: one transition to paid, taken by the
// provider's confirmed status, and one receipt.
func checkPaidOrder(c *shopClient, order, owner string) error {
	res, err := c.expect("GET", store, "/admin/orders/"+order, owner, nil, 200, `"status":"paid"`)
	if err != nil {
		return err
	}
	var o struct {
		History []struct {
			Actor, To string
			Data      map[string]string
		}
	}
	if err := json.Unmarshal(res.body, &o); err != nil {
		return err
	}
	paid := 0
	for _, e := range o.History {
		if e.To != "paid" {
			continue
		}
		paid++
		if e.Actor != "provider:fake" || e.Data["status_source"] != "status_query" {
			return fmt.Errorf("order was paid by %s from %q, not by a confirmed status", e.Actor, e.Data["status_source"])
		}
	}
	if paid != 1 {
		return fmt.Errorf("the order has %d transitions to paid, want 1", paid)
	}
	if res, err = c.expect("GET", site, "/dev/mail", "", nil, 200, order); err != nil {
		return err
	}
	if n := strings.Count(string(res.body), `"subject"`); n != 1 {
		return fmt.Errorf("%d receipts sent, want 1", n)
	}
	return nil
}
