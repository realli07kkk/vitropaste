export CGO_ENABLED := 0

.PHONY: check generate run

check:
	GOOS=darwin GOARCH=arm64 go build ./...
	GOOS=darwin GOARCH=amd64 go build ./...
	GOOS=windows GOARCH=amd64 go build ./...
	GOOS=windows GOARCH=arm64 go build ./...
	go vet ./...
	go test ./...

generate:
	go generate ./internal/ui

run:
	go run ./cmd/vitropaste

.PHONY: release
release:
	./build/release.sh

.PHONY: release-local
release-local:
	MAC_SIGN_IDENTITY="$${MAC_SIGN_IDENTITY:-Apple Development}" MAC_LOCAL_DEVELOPMENT=1 ./build/release.sh
