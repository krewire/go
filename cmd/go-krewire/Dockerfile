FROM golang:alpine AS builder

WORKDIR /src
COPY . .

RUN rm -f go.work && go work init ./vanity ./cmd/go-krewire && cd cmd/go-krewire && CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/go-krewire .

FROM alpine:3.21

COPY --from=builder /out/go-krewire /usr/local/bin/go-krewire

ENV ADDR=:8094
EXPOSE 8094

ENTRYPOINT ["/usr/local/bin/go-krewire"]
