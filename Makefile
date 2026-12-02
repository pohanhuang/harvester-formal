COMPONENT ?= installer
# Source root; specs/<component>/hformal.json "dir" is relative to it.
SRC ?= $(HOME)/harvester/harvester

.PHONY: build analyze check test install
build:
	go build -o bin/hformal ./cmd/hformal

analyze: build
	bin/hformal analyze specs/$(COMPONENT) --src $(SRC)

check: build
	bin/hformal check specs/$(COMPONENT) --src $(SRC)

test:
	go test ./...

# Installs hformal with the built-in components (e.g. `hformal check installer`).
install:
	go install ./cmd/hformal
