#!/bin/sh
# Copies gtflib from the gtfparser2 version go.mod names.
set -eu
cd "$(dirname "$0")"
src=$(GOWORK=off go list -m -f '{{.Dir}}' github.com/waypointmu/gtfparser2/v2)
rm -f files/*.tf
cp "$src"/gtflib/*.tf files/
cp "$src"/LICENSE files/LICENSE
chmod u+w files/*
