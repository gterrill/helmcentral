# ── Stage 1: build frontend ──────────────────────────────────────────────────
# --platform=$BUILDPLATFORM: the output is static JS/CSS, identical for every
# target arch, so this stage always runs natively on the builder. It also has
# to: node:26-alpine publishes no linux/arm/v7 manifest, so pinning it to the
# target platform breaks the armv7 leg of the multi-arch build outright.
FROM --platform=$BUILDPLATFORM node:26-alpine AS frontend-builder

WORKDIR /app/frontend

COPY frontend/package*.json ./
RUN npm ci

COPY frontend/. ./

# Empty string makes all /api calls relative so they hit the same-origin backend
ENV VITE_API_BASE_URL=""
# The page carries its own build stamp so it can tell when the server has moved
# on. These are the same values the backend stage stamps into /api/health below,
# and sit after the dependency layer so a new tag does not redo `npm ci`.
ARG APP_VERSION=dev
ARG APP_REVISION=unknown
ENV APP_VERSION=${APP_VERSION} APP_REVISION=${APP_REVISION}
RUN npm run build

# ── Stage 2: build backend with embedded frontend ────────────────────────────
# --platform=$BUILDPLATFORM again: CGO is off, so the Go toolchain cross-
# compiles every target natively. Letting buildx pick the target platform here
# instead would compile Go under QEMU emulation for the two arm legs, which is
# an order of magnitude slower for an identical binary.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS backend-builder

WORKDIR /app

ARG APP_VERSION=dev
ARG APP_REVISION=unknown

# Supplied by buildx per target: linux/arm/v7 arrives as arm + v7.
ARG TARGETARCH
ARG TARGETVARIANT

COPY backend/go.mod backend/go.sum ./
# third_party has to land before go mod download: go.mod's local replace
# directive for github.com/ledongthuc/pdf points at
# ./third_party/ledongthuc-pdf, and go mod download resolves replaces
# against the filesystem, not the module proxy.
COPY backend/third_party ./third_party
RUN go mod download

COPY backend/. .

# Replace the empty dist placeholder with the real frontend build
RUN rm -rf dist
COPY --from=frontend-builder /app/frontend/dist ./dist

# Stage the in-app help the assistant's read_help tool and the
# in-app Help sheet's /api/help endpoint embed (backend/assistant_help.go)
# - same reasoning as the dist swap above. docs/index.md lands as page
# "index", the contents page both land on.
RUN rm -rf help
COPY docs/features ./help/features
COPY docs/how-to ./help/how-to
COPY docs/reference ./help/reference
COPY docs/index.md ./help/index.md

# GOARM is set only for 32-bit arm, where it selects the floating-point ABI;
# it is meaningless on amd64 and arm64, so it stays unset there.
RUN set -eu; \
	if [ "$TARGETARCH" = "arm" ]; then export GOARM="${TARGETVARIANT#v}"; fi; \
	CGO_ENABLED=0 GOOS=linux GOARCH="$TARGETARCH" go build -a -installsuffix cgo -trimpath \
		-ldflags "-s -w -X main.buildVersion=${APP_VERSION} -X main.buildRevision=${APP_REVISION}" \
		-o helmcentral .

# ── Stage 3: minimal runtime image ───────────────────────────────────────────
# Pinned rather than :latest, so a rebuild months from now doesn't silently
# pick up a different Alpine major/minor with no record of which.
FROM alpine:3.24

RUN apk --no-cache add ca-certificates

WORKDIR /app

COPY --from=backend-builder /app/helmcentral .

EXPOSE 8080

CMD ["./helmcentral"]
