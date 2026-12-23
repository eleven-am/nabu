FROM node:26-alpine@sha256:5f34ae846dc28d3666d2929d94301a3cf79ca946c36f467525ee869dfb171e33 AS web

WORKDIR /build

COPY web/package.json web/package-lock.json web/
RUN npm ci --prefix web

COPY web/ web/
COPY internal/store/zz_golem_graphql.schema.graphqls internal/store/zz_golem_client.gen.ts internal/store/
RUN npm run build --prefix web -- --outDir ../internal/webui/dist/app --emptyOutDir

FROM golang:1.26.12-alpine@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe AS builder

ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
ARG GIT_SHA=unknown

WORKDIR /build

RUN apk add --no-cache git ca-certificates tzdata upx

COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=web /build/internal/webui/dist/app ./internal/webui/dist/app

ENV GOMAXPROCS=2 GOFLAGS=-p=2

RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} go build \
    -ldflags="-w -s -extldflags '-static' -X main.version=${VERSION} -X main.commit=${GIT_SHA}" \
    -trimpath \
    -o /out/nabu ./cmd/nabu

RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} go build \
    -ldflags='-w -s -extldflags "-static"' \
    -trimpath \
    -o /out/golem github.com/eleven-am/golem/go/cmd/golem

RUN upx --best --lzma /out/nabu /out/golem

RUN printf 'module nabu\n\ngo 1.26\n' > /out/go.mod
RUN mkdir -p /out/data && chown 65534:65534 /out/data

FROM scratch
WORKDIR /app
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder /usr/share/zoneinfo /usr/share/zoneinfo
COPY --from=builder /out/nabu /out/golem /out/go.mod ./
COPY --from=builder /build/migrations ./migrations
COPY --from=builder --chown=65534:65534 /out/data /data

ENV HOME=/app
ENV NABU_GOLEM_BIN=/app/golem
ENV NABU_DATABASE_PATH=/data/nabu.db
ENV NABU_SQLITE_PROFILE=network
VOLUME /data
EXPOSE 8080
USER 65534:65534
ENTRYPOINT ["/app/nabu"]
