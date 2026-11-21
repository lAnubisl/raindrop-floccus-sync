#!/bin/sh
set -eu
umask 077

mkdir -p artifacts
cd src/go
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=6 \
    go build -trimpath -buildvcs=false -o ../../artifacts/application ./cmd/raindrop-to-floccus
cd ../../artifacts
sha256sum application > SHA256SUMS
