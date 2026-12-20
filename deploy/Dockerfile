# Stage 1: Build embedded React admin SPA
FROM node:22-alpine AS frontend-builder
WORKDIR /src/web/admin

COPY web/admin/package.json web/admin/package-lock.json ./
RUN npm ci

COPY web/admin/ ./
RUN npm run build

# Stage 2: Build static Go binary (CGO_ENABLED=0)
FROM golang:1.27-alpine AS go-builder
WORKDIR /src

ARG VERSION=dev
ARG COMMIT=none
ARG BUILD_DATE=unknown

COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=frontend-builder /src/web/admin/dist ./web/admin/dist

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath \
    -ldflags="-s -w \
      -X github.com/ahmadmirzamasood/zeroblocks/internal/config.Version=${VERSION} \
      -X github.com/ahmadmirzamasood/zeroblocks/internal/config.Commit=${COMMIT} \
      -X github.com/ahmadmirzamasood/zeroblocks/internal/config.BuildDate=${BUILD_DATE}" \
    -o /out/zeroblocks ./cmd/zeroblocks

# Stage 3: Minimal non-root runtime image
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=go-builder /out/zeroblocks /usr/local/bin/zeroblocks

EXPOSE 8080
USER nonroot:nonroot

ENTRYPOINT ["/usr/local/bin/zeroblocks"]
CMD ["serve"]
