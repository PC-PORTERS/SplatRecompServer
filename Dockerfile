FROM golang:1.27.4-bookworm AS Build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY src ./src
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false -o /out/splatrecomp ./src/Main

FROM alpine:3.21
RUN apk add --no-cache ca-certificates
COPY --from=Build /out/splatrecomp /usr/local/bin/splatrecomp
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/splatrecomp"]
