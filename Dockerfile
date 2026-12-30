FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -p 2 -trimpath -o /out/ ./cmd/fizz ./cmd/fizz-server ./cmd/fizz-host ./cmd/fizz-backup && mkdir /data

FROM node:24-alpine AS model
WORKDIR /build
COPY local/model/package*.json ./
RUN npm ci --ignore-scripts --no-fund --no-audit
COPY local/model/*.cjs local/model/onnxruntime.LICENSE ./
RUN mkdir /model && node build.cjs /model && test "$(node --permission --allow-fs-read=/model /model/worker.cjs </dev/null)" = READY

FROM node:24-alpine
RUN apk add --no-cache ffmpeg
COPY --from=build /out/ /usr/local/bin/
COPY --from=model /model /model
COPY --from=build --chown=10001:10001 /data /data
USER 10001:10001
WORKDIR /data
ENTRYPOINT ["fizz-server"]
