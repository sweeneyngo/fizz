#!/bin/sh
set -eu
mkdir -p samples
for n in astronaut brick camera chelsea coffee coins grass gravel moon horse; do
 curl -fsSL --retry 2 "https://raw.githubusercontent.com/scikit-image/scikit-image/e8a42ba85aaf5fd9322ef9ca51bc21063b22fcae/skimage/data/$n.png" -o "samples/$n.png"
done
for n in 1f3ca 1f3c4 1f9d8 1f3cb 1f469-200d-1f680 1f91d; do
 curl -fsSL --retry 2 "https://raw.githubusercontent.com/twitter/twemoji/v14.0.2/assets/72x72/$n.png" -o "samples/$n.png"
done
