APP_NAME := app

.PHONY: run build test lint loadtest docker-build docker-up clean

run:
	go run ./cmd/server

build:
	mkdir -p bin
	go build -o bin/$(APP_NAME) ./cmd/server

test:
	go test ./...

lint:
	golangci-lint run ./...

loadtest:
	go run ./loadtest

docker-build:
	docker build -t $(APP_NAME) .

docker-up:
	docker compose up --build

clean:
	rm -rf bin
