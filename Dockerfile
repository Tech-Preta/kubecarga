# Build the binary
FROM golang:1.26-alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY kubecarga.go ./
RUN CGO_ENABLED=0 go build -trimpath -o kubecarga .

# Minimal final image
FROM alpine:3.22

RUN apk add --no-cache ca-certificates \
    && addgroup -S appgroup \
    && adduser -S appuser -G appgroup

WORKDIR /app
COPY --from=builder /app/kubecarga .

USER appuser

ENTRYPOINT ["/app/kubecarga"]
