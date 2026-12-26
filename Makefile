.PHONY: build test web serve migrate
build:
	go build -trimpath -o bin/pqcpay ./cmd/pqcpay
test:
	go test ./...
	go test -race ./...
	go vet ./...
	cd web && npm ci && npm test && npm run build
web:
	cd web && npm ci && npm run dev
serve: build
	bin/pqcpay serve
migrate: build
	bin/pqcpay migrate
