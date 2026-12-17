FROM golang:alpine AS builder

WORKDIR /src
COPY . .

RUN rm -f go.work && go work init ./web/vanity ./core/version ./cmd/krewire-go && cd cmd/krewire-go && CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/krewire-go .

FROM alpine:3.21

COPY --from=builder /out/krewire-go /usr/local/bin/krewire-go

ENV ADDR=:8094
EXPOSE 8094

ENTRYPOINT ["/usr/local/bin/krewire-go"]
