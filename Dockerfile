# Renderer service: headless Chrome behind a small Go API.
#
# On reproducibility. The sealed PDF is a legal record, so the same snapshot
# should lay out the same way whenever it is rendered. Two things pin that: the
# Chrome version below, and the fonts installed in this image. Neither is
# pinned by rebuilding — apt packages move — so deploy by image digest and
# treat a rebuild as a change that can shift layout.
#
# That is less alarming than it sounds: a document is rendered once, at seal
# time, and the resulting PDF is stored and signed. Nothing re-renders a sealed
# document, so drift only ever affects documents not yet sealed.

# ---- build ----
FROM golang:1.26-bookworm AS builder

WORKDIR /build

COPY go.mod go.sum ./
RUN go mod download && go mod verify

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags='-w -s' \
    -o app \
    .

# ---- runtime ----
# Pinned to an exact Chrome build. Bump this deliberately, not automatically:
# a Chrome upgrade is a rendering change.
FROM chromedp/headless-shell:151.0.7922.109

ENV DEBIAN_FRONTEND=noninteractive

# Fonts are the other half of reproducible layout. Without them Chrome falls
# back to whatever the base image happens to carry, and text metrics shift.
# Liberation covers the Arial/Times/Courier metric-compatible families the
# usual document font stacks resolve to;
# Carlito and Caladea are the metric twins of Calibri and Cambria, which
# imported .docx files ask for by name; Noto covers everything else, including
# CJK, so a document in another script renders as glyphs rather than boxes.
RUN apt-get update && apt-get install -y --no-install-recommends \
        ca-certificates \
        curl \
        dumb-init \
        fontconfig \
        fonts-liberation \
        fonts-crosextra-carlito \
        fonts-crosextra-caladea \
        fonts-dejavu-core \
        fonts-noto-core \
        fonts-noto-cjk \
        fonts-noto-color-emoji \
    && fc-cache -f \
    && rm -rf /var/lib/apt/lists/*

# Chrome is told not to sandbox (it cannot nest inside the container runtime's
# own sandbox), so running as a normal user is the boundary that remains.
RUN groupadd -g 1000 appuser && \
    useradd -u 1000 -g appuser -m -s /usr/sbin/nologin appuser

WORKDIR /app
COPY --from=builder /build/app .
RUN chown -R appuser:appuser /app

ENV CHROME_PATH=/headless-shell/headless-shell \
    SERVER_HOST=0.0.0.0 \
    PORT=8080

USER appuser

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
    CMD curl -f http://localhost:${PORT:-8080}/health || exit 1

# dumb-init reaps the zombie processes Chrome leaves behind. Without a real
# init, a container that renders for long enough runs out of PIDs.
ENTRYPOINT ["dumb-init", "--"]
CMD ["./app"]
