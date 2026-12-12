package commerce_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/krewire/krewire/commerce"
	"github.com/krewire/krewire/commerce/commercetest"
)

// Every adapter runs the same provider-neutral contract suite.

func TestProviderContractMidtrans(t *testing.T) {
	native := map[commerce.PaymentStatus]string{commerce.StatusPending: "pending", commerce.StatusSettled: "settlement",
		commerce.StatusExpired: "expire", commerce.StatusCancelled: "cancel"}
	commercetest.RunProviderContract(t, func(t *testing.T) *commercetest.ContractSubject {
		srv, p := midtransFake(t)
		srv.JSON("POST /snap/v1/transactions", http.StatusOK, map[string]string{"token": "tok", "redirect_url": "https://pay"})
		return &commercetest.ContractSubject{Provider: p,
			SetStatus: func(t *testing.T, inv string, st commerce.PaymentStatus) {
				midtransStatus(srv, inv, commercetest.NativeStatus(t, native, st), "150000.00")
			},
			Notification: func(t *testing.T, inv string, st commerce.PaymentStatus, a commerce.Amount) []byte {
				return midtransNotification(inv, commercetest.NativeStatus(t, native, st), a.Decimal()+".00")
			},
			Forged: func(t *testing.T, inv string, st commerce.PaymentStatus, a commerce.Amount) []byte {
				var m map[string]string
				_ = json.Unmarshal(midtransNotification(inv, commercetest.NativeStatus(t, native, st), a.Decimal()+".00"), &m)
				m["signature_key"] = strings.Repeat("0", 128)
				b, _ := json.Marshal(m)
				return b
			},
			FailStatus: func(t *testing.T, inv string) { srv.Fail("GET /v2/"+inv+"/status", http.StatusServiceUnavailable, 1) },
		}
	})
}

func TestProviderContractDOKU(t *testing.T) {
	native := map[commerce.PaymentStatus]string{commerce.StatusPending: "PENDING", commerce.StatusSettled: "SUCCESS",
		commerce.StatusExpired: "EXPIRED", commerce.StatusCancelled: "VOIDED"}
	commercetest.RunProviderContract(t, func(t *testing.T) *commercetest.ContractSubject {
		p, srv, _ := newDOKU(t)
		note := func(t *testing.T, inv string, st commerce.PaymentStatus, a commerce.Amount, forge bool) []byte {
			r := srv.CheckoutNotification("/payments/doku", inv, commercetest.NativeStatus(t, native, st), a.Minor)
			if forge {
				r.Header.Set("Signature", "HMACSHA256=forged")
			}
			b, err := commerce.ReadDOKUNotification(r, 0)
			if err != nil {
				t.Fatal(err)
			}
			return b
		}
		return &commercetest.ContractSubject{Provider: p,
			SetStatus: func(t *testing.T, inv string, st commerce.PaymentStatus) {
				srv.SetStatus(inv, commercetest.NativeStatus(t, native, st))
			},
			Notification: func(t *testing.T, inv string, st commerce.PaymentStatus, a commerce.Amount) []byte {
				return note(t, inv, st, a, false)
			},
			Forged: func(t *testing.T, inv string, st commerce.PaymentStatus, a commerce.Amount) []byte {
				return note(t, inv, st, a, true)
			},
			FailStatus: func(t *testing.T, _ string) {
				srv.Fail("GET /orders/v1/status/{invoice}", http.StatusServiceUnavailable, 1)
			},
		}
	})
}

func TestProviderContractXendit(t *testing.T) {
	native := map[commerce.PaymentStatus]string{}
	for _, m := range commerce.XenditStatusMap {
		native[m.Status] = m.ProviderStatus
	}
	events := map[commerce.PaymentStatus]string{commerce.StatusSettled: commerce.XenditEventSessionCompleted,
		commerce.StatusExpired: commerce.XenditEventSessionExpired}
	commercetest.RunProviderContract(t, func(t *testing.T) *commercetest.ContractSubject {
		p, srv := newXendit(t)
		note := func(t *testing.T, inv string, st commerce.PaymentStatus, token string) []byte {
			b, err := commerce.ReadXenditNotification(srv.Notification(token, events[st], inv, commercetest.NativeStatus(t, native, st)), 0)
			if err != nil {
				t.Fatal(err)
			}
			return b
		}
		return &commercetest.ContractSubject{Provider: p,
			SetStatus: func(t *testing.T, inv string, st commerce.PaymentStatus) {
				srv.SetStatus(inv, commercetest.NativeStatus(t, native, st))
			},
			Notification: func(t *testing.T, inv string, st commerce.PaymentStatus, _ commerce.Amount) []byte {
				return note(t, inv, st, xenditToken)
			},
			Forged: func(t *testing.T, inv string, st commerce.PaymentStatus, _ commerce.Amount) []byte {
				return note(t, inv, st, xenditToken+"x")
			},
			FailStatus: func(t *testing.T, _ string) { srv.Fail("GET /sessions/{id}", http.StatusServiceUnavailable, 1) },
		}
	})
}
