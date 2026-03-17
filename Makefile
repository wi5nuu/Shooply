.PHONY: run dev build test migrate-up migrate-down compose-up compose-down

run:
	go run cmd/api/main.go

dev:
	air

build:
	go build -o tmp/api cmd/api/main.go

test:
	go test -v -race ./...

migrate-up:
	migrate -path migrations -database "postgres://shopee:password@localhost:5432/shopee_db?sslmode=disable" up

migrate-down:
	migrate -path migrations -database "postgres://shopee:password@localhost:5432/shopee_db?sslmode=disable" down

compose-up:
	docker-compose up -d

compose-down:
	docker-compose down

tidy:
	go mod tidy

generate:
	go generate ./...
