#!/bin/sh
# Generates shell completion files into ./completions for release archives.
set -eu
rm -rf completions
mkdir -p completions
go run ./cmd/selectel completion bash > completions/selectel.bash
go run ./cmd/selectel completion zsh > completions/_selectel
go run ./cmd/selectel completion fish > completions/selectel.fish
