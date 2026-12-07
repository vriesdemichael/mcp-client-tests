# The example server's image: the server built for linux/amd64, in an image
# with nothing else. compose.yaml builds it; the harness's relay, mounted from
# the harness image, starts it once for each connection a client makes.
FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go card.html ./
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o /example-server .

FROM gcr.io/distroless/static-debian12
COPY --from=build /example-server /usr/local/bin/example-server
