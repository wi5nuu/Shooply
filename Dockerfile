# Multi-stage build for optimal image size (< 20MB)
FROM golang:1.22-alpine AS builder

WORKDIR /app

# Install build dependencies
RUN apk add --no-cache git 

# Copy module files first for caching
COPY go.mod go.sum ./
RUN go mod download

# Copy source
COPY . .

# Build binary
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-w -s" -o main cmd/api/main.go

# Final stage: Distroless-like minimalist image
FROM alpine:3.19

WORKDIR /app

# Add non-root user for security
RUN adduser -D user
USER user

# Copy binary and migrations
COPY --from=builder /app/main .
COPY --from=builder /app/migrations ./migrations

EXPOSE 8080 9090

ENTRYPOINT ["./main"]
