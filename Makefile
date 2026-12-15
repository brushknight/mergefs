# mergefs: make test (Go tests here), make test-linux (the same in a Linux container: the copier's Linux-only calls),
# make e2e (Playwright on the real binary), make test-mount and make test-stack (containers on a throwaway Docker
# host), make build (web app embedded), make image, make image-multiarch, make mac (the macOS app, unsigned, into
# bin/mergefs.app) and make test-mac (its Swift tests against a stub server).
GO_IMAGE ?= golang:1.26-bookworm
IMAGE ?= mergefs:latest
MOUNT_IMAGE ?= mergefs-mount:latest
PLATFORMS ?= linux/amd64,linux/arm64
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: test test-linux test-mount test-stack web build image image-multiarch e2e hero clean mac test-mac

test:
	@test -z "$$(gofmt -l cmd internal)" || { gofmt -l cmd internal; echo 'gofmt needed'; exit 1; }
	go vet ./...
	go test ./...

test-linux:
	docker run --rm -v $(CURDIR):/src -w /src -v mergefs-gomod:/go/pkg/mod $(GO_IMAGE) sh -c 'go vet ./... && go test -race -count=1 ./...'

test-mount:
	deploy/mount/test/run.sh

# Both containers on a throwaway Docker host (docker:dind): see deploy/test/inside.sh.
test-stack:
	deploy/test/run.sh

web:
	cd web && npm ci && npm run build
	rm -rf internal/adapters/http/dist/assets internal/adapters/http/dist/index.html
	cp -R web/dist/. internal/adapters/http/dist/

build: web
	CGO_ENABLED=0 go build -trimpath -ldflags='-s -w -X main.version=$(VERSION)' -o bin/mergefs ./cmd/mergefs

image:
	docker build --build-arg VERSION=$(VERSION) -t $(IMAGE) .
	docker build -t $(MOUNT_IMAGE) deploy/mount

# Builds both images for amd64 and arm64 (needs a buildx builder; nothing is pushed).
image-multiarch:
	docker buildx build --platform $(PLATFORMS) --build-arg VERSION=$(VERSION) -t $(IMAGE) .
	docker buildx build --platform $(PLATFORMS) -t $(MOUNT_IMAGE) deploy/mount

e2e:
	web/e2e/run.sh

# The README's animated hero: renders assets/src/hero.html at 15 fps for 18 s (Playwright from web/), then
# assets/hero.webp (loops) and assets/hero.png (the still at 10.4 s, for reduced motion).
HERO_TMP ?= $(CURDIR)/bin/hero-frames
hero:
	test -d web/node_modules || (cd web && npm ci && npx playwright install chromium)
	rm -rf $(HERO_TMP)
	node assets/src/render.cjs $(HERO_TMP)
	img2webp -loop 0 -mixed -d 67 -q 80 -o assets/hero.webp $(HERO_TMP)/f*.png
	cp $(HERO_TMP)/still.png assets/hero.png
	@ls -l assets/hero.webp assets/hero.png

mac:
	cd mac && swift build -c release --product mergefs
	mkdir -p bin/mergefs.app/Contents/MacOS
	cp "$$(cd mac && swift build -c release --show-bin-path)/mergefs" bin/mergefs.app/Contents/MacOS/mergefs
	sed 's/VERSION/$(patsubst v%,%,$(VERSION))/' mac/app/Info.plist > bin/mergefs.app/Contents/Info.plist
	@echo "bin/mergefs.app (unsigned: right-click, Open, the first time)"

test-mac:
	cd mac && swift test

clean:
	rm -rf bin web/dist
