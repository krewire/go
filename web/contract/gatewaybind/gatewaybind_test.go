package gatewaybind

import (
	"testing"

	"pkg.krewire.com/go/web/contract"
)

func TestRoutesDerivesSortedAndAuthAnnotatedGatewayRoutes(t *testing.T) {
	doc := &apicontract.Document{
		Service:  "orders",
		BasePath: "/api/v1",
		Endpoints: []apicontract.EndpointDoc{
			{Method: "GET", Path: "/orders/{id}", Auth: apicontract.Auth{Required: false}},
			{Method: "GET", Path: "/orders/{id}/items", Auth: apicontract.Auth{Required: true}},
			{Method: "GET", Path: "/health", Auth: apicontract.Auth{Required: false}},
		},
	}

	routes := Routes(doc, Options{
		Middleware:     []string{"cors"},
		AuthMiddleware: "jwt",
	})
	if len(routes) != 2 {
		t.Fatalf("len(routes) = %d, want 2: %+v", len(routes), routes)
	}
	if routes[0].Path != "/api/v1/health" || routes[0].Prefix || routes[0].Auth {
		t.Fatalf("expected exact unauth health route first, got %+v", routes[0])
	}
	if routes[1].Path != "/api/v1/orders/" || !routes[1].Prefix || !routes[1].Auth {
		t.Fatalf("expected merged auth prefix route second, got %+v", routes[1])
	}
	if routes[1].Service != "orders" {
		t.Fatalf("expected default service orders, got %q", routes[1].Service)
	}
}
