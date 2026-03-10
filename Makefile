ifdef QUIET
Q := @
MAKEFLAGS += --no-print-directory
endif

MAJOR ?= 0
MINOR ?= 0
PATCH ?= 99999+local-$(shell git rev-parse --abbrev-ref 2>/dev/null || echo unknown)-$(shell git rev-list --count HEAD 2>/dev/null || echo 0)-$(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
VERSION := $(MAJOR).$(MINOR).$(PATCH)

MODULE := $(shell grep ^module go.mod | awk '{print $$2}')
EXECUTABLE := ssh-man

.PHONY: build version link unlink clean nuke

build: bin/$(EXECUTABLE)

bin/$(EXECUTABLE): $(shell find . -name '*.go' -not -path './vendor/*') go.mod Makefile
	$(Q)mkdir -p bin
	$(Q)go build -ldflags="-X '$(MODULE)/consts.Version=$(VERSION)'" -o bin/$(EXECUTABLE) .
	$(Q)chmod +x bin/$(EXECUTABLE)

version:
	$(Q)printf '%s\n' '$(VERSION)'

link: bin/$(EXECUTABLE)
	$(Q)mkdir -p ~/.bin
	$(Q)ln -sf "$(shell pwd)/bin/$(EXECUTABLE)" ~/.bin/$(EXECUTABLE)

unlink:
	$(Q)rm -f ~/.bin/$(EXECUTABLE)

clean:
	$(Q)rm -rf bin

nuke: clean
	$(Q)go clean -cache
