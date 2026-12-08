FROM golang:1.27.4-alpine3.24 AS builder

ARG VERSION=dev

WORKDIR /app

COPY go.mod go.sum .

RUN go mod download

COPY . .

RUN CGO_ENABLED=0 go build -o vayzur-dash -trimpath -ldflags="-s -w -X main.version=${VERSION}" .

FROM alpine:3.24 AS prod

WORKDIR /app

COPY --from=builder /app/vayzur-dash .

ENTRYPOINT ["./vayzur-dash"]
