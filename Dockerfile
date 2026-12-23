# --- build -------------------------------------------------------------------
# runs on the builder's own platform and cross-compiles for the target's (go-image.yml, ci-templates).
# The digests are updated by Renovate.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src
COPY go.* VERSION ./
RUN go mod download
COPY *.go CHANGELOG.md openapi.yaml ./
COPY internal ./internal
COPY templates ./templates
COPY assets ./assets
ARG BUILD=dev
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w -X main.build=${BUILD}" -o /registra .

# --- runtime -----------------------------------------------------------------
# distroless static: no shell, ca-certs and a nonroot user.
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /registra /registra
USER 65532:65532
# The draft tokens (and the SQLite file when REGISTRA_DB is not set): mount a volume here.
ENV REGISTRA_DATA_DIR=/data
EXPOSE 8080
# -healthcheck follows REGISTRA_LISTEN, so changing the port keeps the check right.
HEALTHCHECK --interval=30s --timeout=3s --retries=3 CMD ["/registra", "-healthcheck"]
ENTRYPOINT ["/registra"]
