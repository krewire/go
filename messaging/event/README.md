# event

Go-First, generics-based in-process event and listener bus with synchronous/asynchronous dispatch and `Fake`/`Spy` test recorders.

## Usage

```go
bus := event.NewBus()
event.Listen(bus, func(ctx context.Context, ev UserRegistered) error {
    return nil
})
_ = event.Dispatch(ctx, bus, UserRegistered{ID: 1})
```
