#!/usr/bin/env bash
set -euo pipefail
VERSION="${1:?release version required}"
[[ "$VERSION" =~ ^v[0-9]+\.[0-9]+\.[0-9]+([.-][a-zA-Z0-9.-]+)?$ ]] || { echo 'Select a release tag to build installers'; exit 1; }
mkdir -p dist
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o dist/laz-linux-amd64 ./cmd/laz
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o dist/lazgate-hysteria-agent-linux-amd64 ./cmd/lazgate-hysteria-agent
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o dist/lazgate-amnezia-agent-linux-amd64 ./cmd/lazgate-amnezia-agent
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o dist/lazgate-masque-agent-linux-amd64 ./cmd/lazgate-masque-agent
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o dist/lazgate-shoes-agent-linux-amd64 ./cmd/lazgate-shoes-agent
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o dist/lazgate-installer-linux-amd64 ./cmd/lazgate-installer
python3 deploy/generate-launchers.py --release "$VERSION" --output-dir dist
python3 deploy/generate-server-installer.py --release "$VERSION" --output-dir dist
cp deploy/uninstall.sh dist/
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o dist/lazgate-cascade-utils-linux-amd64 ./cmd/lazgate-cascade-utils
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o dist/lazgate-updater-linux-amd64 ./cmd/lazgate-updater
python3 deploy/build-update-release.py --version "$VERSION" --output dist
