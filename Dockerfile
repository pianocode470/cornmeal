# syntax=docker/dockerfile:1

# Build stage: cross-compiles on the build machine's own CPU, so x86 and ARM
# images build fast without emulation. Pure Go, CGO off.
ARG GO_VERSION=1.27.5
FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-alpine AS build
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
# Where to look for new versions, and the public key they are signed with.
# Set for releases only; see .github/workflows/release.yml.
ARG UPDATE_SOURCE=
ARG UPDATE_KEY=
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION} -X main.updateSource=${UPDATE_SOURCE} -X main.updateKey=${UPDATE_KEY}" -o /out/cornmeal ./cmd/cornmeal
RUN mkdir -p /out/data /out/recipes

# Final image: nothing but our binary. No shell, no OS packages.
FROM scratch
COPY --from=build --chown=65532:65532 /out/data /data
COPY --from=build --chown=65532:65532 /out/recipes /recipes
COPY --from=build /out/cornmeal /cornmeal
USER 65532:65532
# The app's own defaults (port 8080, folders "data" and "recipes") land on
# /data and /recipes from here. They are not set with ENV, because that would
# win over the FOODSDAY_* names older containers still pass.
WORKDIR /
# Tells the app it can say a new version is out, but not install it.
ENV CORNMEAL_CONTAINER=true
EXPOSE 8080
VOLUME ["/data", "/recipes"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s CMD ["/cornmeal", "healthcheck"]
ENTRYPOINT ["/cornmeal"]
CMD ["serve"]
