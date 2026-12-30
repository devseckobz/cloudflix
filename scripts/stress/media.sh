#!/bin/bash
# Generate a fixed high-motion workload in an empty, disposable Docker volume.
set -eu
cd /bench
ffmpeg -v error -nostdin -f lavfi -i testsrc2=size=1280x720:rate=24 -f lavfi -i sine=frequency=440:sample_rate=48000 \
 -t 124 -c:v libx264 -threads 3 -preset veryfast -pix_fmt yuv420p -g 96 -sc_threshold 0 -bf 2 -b:v 2700k -maxrate 3300k -bufsize 5400k \
 -ac 2 -c:a ac3 -b:a 192k source.mkv
ffmpeg -v error -nostdin -i source.mkv -c:v copy -threads 1 -ac 2 -c:a aac -b:a 160k -movflags +faststart source.mp4
ls -lh source.*
