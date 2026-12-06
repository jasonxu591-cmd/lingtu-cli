.PHONY: build test check

build:
	mkdir -p bin
	go build -trimpath -o bin/lingtu ./cmd/lingtu

test:
	go test -race ./...
	python3 -m unittest discover -s scripts -p 'test_*.py' -v

check:
	python3 scripts/sync_skill_guidance.py
	go vet ./...
	test -z "$$(gofmt -l cmd internal tools assets.go)"
