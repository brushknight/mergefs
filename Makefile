# mergefs: make test (Go tests on this machine), make test-linux (the same in a Linux container: the copier's
# Linux-only calls), make web, make build, make image, make test-mount, make e2e.
GO_IMAGE ?= golang:1.26-bookworm
IMAGE ?= mergefs:latest
MOUNT_IMAGE ?= mergefs-mount:latest
PLATFORMS ?= linux/amd64,linux/arm64

.PHONY: test test-linux test-mount web build image image-multiarch e2e clean

test:
	@test -z "$$(gofmt -l cmd internal)" || { gofmt -l cmd internal; echo 'gofmt needed'; exit 1; }
	go vet ./...
	go test ./...

test-linux:
	docker run --rm -v $(CURDIR):/src -w /src -v mergefs-gomod:/go/pkg/mod $(GO_IMAGE) sh -c 'go vet ./... && go test ./...'

test-mount:
	deploy/mount/test/run.sh

web:
	cd web && npm ci && npm run build
	rm -rf internal/adapters/http/dist/assets internal/adapters/http/dist/index.html
	cp -R web/dist/. internal/adapters/http/dist/

build: web
	CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o bin/mergefs ./cmd/mergefs

image:
	docker build -t $(IMAGE) .
	docker build -t $(MOUNT_IMAGE) deploy/mount

# Builds both images for amd64 and arm64 (needs a buildx builder; nothing is pushed).
image-multiarch:
	docker buildx build --platform $(PLATFORMS) -t $(IMAGE) .
	docker buildx build --platform $(PLATFORMS) -t $(MOUNT_IMAGE) deploy/mount

e2e:
	web/e2e/run.sh

clean:
	rm -rf bin web/dist
