.PHONY: all generate build run test test-integration

all: generate build

generate:
	go generate

build: generate
	go build

run: generate
	@go run . || true

test:
	go test ./...

# Also runs the tests that need the ClickHouse instance of the compose stack in the .dev directory
test-integration:
	EXPLORVIZ_TEST_DB_ADDR=localhost:19000 go test ./...
