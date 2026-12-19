#!/usr/bin/env bash
# Run against the FFmpeg installation selected on PATH.
set -euo pipefail
ffmpeg -version
ffprobe -version
ffmpeg -hide_banner -encoders
export GOLTER_REQUIRE_TOOLS=1
go test -count=1 -parallel=1 -run '^(Test(Audio|Video)Converter_Convert_Integration_Exhaustive|TestGIFToMKVAlpha|TestWebMAlphaAndMotion|TestMediaPreservation|TestAdvancedAudio|TestAdvancedVideo|TestGIFVariableDelay)$' ./internal/converter
