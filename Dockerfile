FROM golang:1.26-alpine AS builder
WORKDIR /src
COPY shared/ shared/
COPY services/webhook-service/ services/webhook-service/
WORKDIR /src/services/webhook-service
RUN go mod download && CGO_ENABLED=0 go build -ldflags="-s -w" -o /webhook-service ./cmd

FROM alpine:3.21
RUN apk add --no-cache ca-certificates
WORKDIR /app
COPY --from=builder /webhook-service .
EXPOSE 8081
CMD ["./webhook-service"]
