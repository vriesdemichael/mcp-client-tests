# The probe's image: the server, in an image with nothing else. compose.yaml
# builds it and runs it as an HTTP server, which the harness's proxy reaches;
# a release publishes it for linux/amd64 and linux/arm64, to host the client
# check (README.md). The build stage runs on the builder's own platform and
# cross-compiles, so no platform needs emulating.
FROM --platform=$BUILDPLATFORM golang:1.27 AS build
ARG TARGETOS=linux
ARG TARGETARCH=amd64
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go *.html ./
# The release the image is published as, which the probe names in the first
# line it writes. A build without it says that it has no version.
ARG VERSION=
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-X main.version=$VERSION" -o /probe-server .

FROM gcr.io/distroless/static-debian12
COPY --from=build /probe-server /usr/local/bin/probe-server
ENTRYPOINT ["/usr/local/bin/probe-server"]
