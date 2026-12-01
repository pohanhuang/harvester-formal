COMPONENT ?= installer
INSTALLER_DIR ?= $(HOME)/harvester/harvester/pkg/installer/console

# Per-component analyze flags.
installer_ARGS = $(INSTALLER_DIR) --entry layoutInstall --nav showNext --fixed alreadyInstalled

.PHONY: analyze check test
analyze:
	go run ./cmd/hformal analyze $($(COMPONENT)_ARGS) -o specs/$(COMPONENT)

check: analyze
	go run ./cmd/hformal check specs/$(COMPONENT)

test:
	go test ./...
