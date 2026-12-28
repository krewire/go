package bus_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"pkg.krewire.com/go/async/bus"
)

type createUser struct{ Email string }
type getUser struct{ ID string }
type userDTO struct{ ID, Email string }

func TestCommandBusDispatchAndMiddleware(t *testing.T) {
	cb := bus.NewCommandBus()
	var order []string
	cb.Use(func(next func(context.Context, any) error) func(context.Context, any) error {
		return func(ctx context.Context, cmd any) error {
			order = append(order, "mw1-before")
			err := next(ctx, cmd)
			order = append(order, "mw1-after")
			return err
		}
	})
	cb.Use(func(next func(context.Context, any) error) func(context.Context, any) error {
		return func(ctx context.Context, cmd any) error {
			order = append(order, "mw2-before")
			err := next(ctx, cmd)
			order = append(order, "mw2-after")
			return err
		}
	})

	if err := bus.RegisterCommand(cb, func(_ context.Context, cmd createUser) error {
		order = append(order, "handler:"+cmd.Email)
		return nil
	}); err != nil {
		t.Fatalf("RegisterCommand: %v", err)
	}
	if err := bus.RegisterCommand(cb, func(_ context.Context, _ createUser) error { return nil }); err == nil {
		t.Fatal("expected duplicate registration error")
	}

	if err := bus.Dispatch(context.Background(), cb, createUser{Email: "a@b.test"}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	want := []string{"mw1-before", "mw2-before", "handler:a@b.test", "mw2-after", "mw1-after"}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
}

func TestCommandBusMissingHandler(t *testing.T) {
	cb := bus.NewCommandBus()
	if err := bus.Dispatch(context.Background(), cb, createUser{}); err == nil {
		t.Fatal("expected missing handler error")
	}
}

func TestQueryBusAskAndTypeSafety(t *testing.T) {
	qb := bus.NewQueryBus()
	if err := bus.RegisterQuery(qb, func(_ context.Context, q getUser) (userDTO, error) {
		if q.ID == "missing" {
			return userDTO{}, errors.New("not found")
		}
		return userDTO{ID: q.ID, Email: "dev@example.com"}, nil
	}); err != nil {
		t.Fatalf("RegisterQuery: %v", err)
	}

	got, err := bus.Ask[getUser, userDTO](context.Background(), qb, getUser{ID: "u1"})
	if err != nil || got.Email != "dev@example.com" {
		t.Fatalf("Ask = (%+v, %v)", got, err)
	}
	if _, err := bus.Ask[getUser, userDTO](context.Background(), qb, getUser{ID: "missing"}); err == nil {
		t.Fatal("expected handler error")
	}
	if _, err := bus.Ask[getUser, string](context.Background(), qb, getUser{ID: "u1"}); err == nil {
		t.Fatal("expected return type mismatch error")
	}
}
