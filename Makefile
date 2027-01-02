.PHONY: generate generate-agent-proto generate-proto build-agents frontend frontend-test frontend-dev test vet check

frontend:
	npm --prefix internal/server/common/front ci
	npm --prefix internal/server/common/front run build

frontend-test:
	npm --prefix internal/server/common/front run test

frontend-dev:
	npm --prefix internal/server/common/front run dev

PROTOC ?= protoc
GOPATH_BIN := $(shell go env GOPATH)/bin
PROTOC_GEN_GO ?= $(GOPATH_BIN)/protoc-gen-go
PROTOC_GEN_GO_GRPC ?= $(GOPATH_BIN)/protoc-gen-go-grpc

PROTO_FILES := proto/geoip.proto proto/agent_common.proto proto/hysteria.proto proto/amnezia.proto proto/masque.proto proto/shoes.proto generated/proto/hysteria/agent.proto generated/proto/amnezia/agent.proto generated/proto/masque/agent.proto generated/proto/shoes/agent.proto
AGENT_CMDS := ./cmd/lazgate-hysteria-agent ./cmd/lazgate-amnezia-agent ./cmd/lazgate-masque-agent ./cmd/lazgate-shoes-agent ./cmd/lazgate-cascade-utils

generate: generate-proto
	go generate ./...

generate-agent-proto:
	go run ./tools/agent-proto-gen -spec internal/common/protocol/hysteria/syncproto/hysteria.json -out generated/proto/hysteria/agent.proto -go-out generated/nodeproto/hysteria/manifest_builder.go
	go run ./tools/agent-proto-gen -spec internal/common/protocol/amnezia/syncproto/amnezia.json -out generated/proto/amnezia/agent.proto -go-out generated/nodeproto/amnezia/manifest_builder.go
	go run ./tools/agent-proto-gen -spec internal/common/protocol/masque/syncproto/masque.json -out generated/proto/masque/agent.proto -go-out generated/nodeproto/masque/manifest_builder.go
	go run ./tools/agent-proto-gen -spec internal/common/protocol/shoes/syncproto/shoes.json -out generated/proto/shoes/agent.proto -go-out generated/nodeproto/shoes/manifest_builder.go

generate-proto: generate-agent-proto
	$(PROTOC) \
		--plugin=protoc-gen-go=$(PROTOC_GEN_GO) \
		--plugin=protoc-gen-go-grpc=$(PROTOC_GEN_GO_GRPC) \
		--go_out=. \
		--go_opt=module=laz \
		--go-grpc_out=. \
		--go-grpc_opt=module=laz \
		$(PROTO_FILES)

.PHONY: build-cascade
build-cascade:
	mkdir -p dist
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o dist/lazgate-cascade-utils-linux-amd64 ./cmd/lazgate-cascade-utils
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o dist/lazgate-cascade-utils-linux-arm64 ./cmd/lazgate-cascade-utils

build-agents:
	go build $(AGENT_CMDS)

test:
	python3 internal/server/agent/provisioning/operation_marker_test.py
	go test ./...

vet:
	go vet ./...

check:
	$(MAKE) frontend
	$(MAKE) frontend-test
	$(MAKE) generate
	$(MAKE) test
	$(MAKE) vet
	$(MAKE) updates-check

.PHONY: installer installer-check
installer:
	python3 deploy/generate-launchers.py --release "$(VERSION)" --output-dir dist
	python3 deploy/generate-server-installer.py --release "$(VERSION)" --output-dir dist
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o dist/lazgate-installer-linux-amd64 ./cmd/lazgate-installer
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o dist/lazgate-installer-linux-arm64 ./cmd/lazgate-installer

installer-check:
	go test -race ./internal/installer ./cmd/lazgate-installer
	python3 deploy/generate-launchers.py --check
	python3 deploy/generate-server-installer.py --check
	python3 deploy/test_shared_installer.py
	python3 deploy/test_installer_release.py
	python3 deploy/test_native_lifecycle.py
	python3 deploy/test_installer_engine.py
	python3 deploy/test_dependency_pins.py
	shellcheck deploy/install.sh deploy/install-server.sh deploy/installer-bootstrap.sh internal/installer/native.sh
	shellcheck -s sh internal/installer/host-lock.sh

.PHONY: updates-check
updates-check:
	python3 deploy/migration_tool.py --check-history
	python3 -m unittest discover -s deploy -p 'test_update*.py'
	go test ./internal/server/agent/updates ./cmd/lazgate-updater
