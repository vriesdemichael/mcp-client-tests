# The probe's image: the server built for linux/amd64, in an image with
# nothing else. compose.yaml builds it and runs it as an HTTP server, which
# the harness's proxy reaches.
FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go page.html showcase.html ./
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o /probe-server .

FROM gcr.io/distroless/static-debian12
COPY --from=build /probe-server /usr/local/bin/probe-server
ENTRYPOINT ["/usr/local/bin/probe-server"]
