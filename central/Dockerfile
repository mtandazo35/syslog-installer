FROM golang:1.25.5-alpine@sha256:ac09a5f469f307e5da71e766b0bd59c9c49ea460a528cc3e6686513d64a6f1fb AS compilar
WORKDIR /src
COPY go.mod *.go ./
COPY web ./web
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
# Si las pruebas fallan no hay imagen nueva y sigue corriendo la anterior.
RUN go vet ./... && go test ./... && go build -trimpath -ldflags="-s -w" -o /central .

FROM scratch
COPY --from=compilar /central /central
ENTRYPOINT ["/central"]
