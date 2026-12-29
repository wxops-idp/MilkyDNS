# One static binary in an empty image: no shell, no package, no other file.
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod *.go ./
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /fleet-server .

FROM scratch
COPY --from=build /fleet-server /fleet-server
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/fleet-server"]
