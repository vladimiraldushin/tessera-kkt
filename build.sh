#!/usr/bin/env bash
set -euo pipefail
export CGO_ENABLED=0
mkdir -p dist
x86_64-w64-mingw32-windres --preprocessor=cpp -i version.rc -O coff -o version_windows_amd64.syso
go test .
GOOS=windows GOARCH=amd64 go vet .
GOOS=windows GOARCH=amd64 go build -buildvcs=false -trimpath -o dist/Tessera-KKT.exe .
cp LICENSE README.md PRIVACY.md SIGNING.md GO-LICENSE.txt dist/
(cd dist && sha256sum Tessera-KKT.exe > SHA256SUMS)
