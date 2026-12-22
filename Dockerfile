# Controller image.
FROM --platform=$BUILDPLATFORM golang:1.26 AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY api api
COPY cmd cmd
COPY internal internal
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/kube-agent-workspaces ./cmd/kube-agent-workspaces

FROM gcr.io/distroless/static-debian12:nonroot
# GitHub links the package to this repository; the base image's label names its own.
LABEL org.opencontainers.image.source=https://github.com/lhns/kube-agent-workspaces
COPY --from=build /out/kube-agent-workspaces /kube-agent-workspaces
USER 65532:65532
ENTRYPOINT ["/kube-agent-workspaces"]
