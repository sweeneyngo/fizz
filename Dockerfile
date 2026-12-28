FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -o /out/fizz-server ./cmd/fizz-server && mkdir /data
FROM alpine:3.23
COPY --from=build /out/fizz-server /usr/local/bin/
COPY --from=build --chown=10001:10001 /data /data
USER 10001:10001
WORKDIR /data
ENTRYPOINT ["fizz-server"]
