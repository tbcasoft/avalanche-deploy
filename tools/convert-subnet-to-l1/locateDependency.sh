#!/bin/bash

PACKAGE="vms/platformvm/txs"
# version of avalanchego
VERSIONS=("v1.14.1" "v1.14.2" "v1.15.0" "v1.15.1" "v1.15.2" "v1.15.3")

for VERSION in "${VERSIONS[@]}"; do
    go mod download "github.com/ava-labs/avalanchego@$VERSION" >/dev/null 2>&1

    DIR="(goenvGOPATH)/pkg/mod/github.com/ava-labs/avalanchego@VERSION/$PACKAGE"

    if [ -d "DIR" ] && compgen -G "DIR/*.go" >/dev/null; then
        echo "$VERSION: PACKAGE EXISTS"
    else
        echo "$VERSION: PACKAGE NOT FOUND"
    fi
done
