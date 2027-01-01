FROM node:24-bookworm-slim AS ui
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./web/
COPY tsconfig.json ./
RUN npm run build

FROM golang:1.26-bookworm AS backend
WORKDIR /src
COPY go.mod ./
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY tests/*_test.go ./tests/
RUN CGO_ENABLED=0 go test ./... && CGO_ENABLED=0 go build -trimpath -o /spotgrab ./cmd/spotgrab

# Only the external yt-dlp tool uses Python.
FROM python:3.11-slim-bookworm
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg ca-certificates libstdc++6 \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --create-home --uid 10001 spotgrab
WORKDIR /app
RUN pip install --no-cache-dir "yt-dlp[default]>=2025.1.1"
COPY --from=ui /usr/local/bin/node /usr/local/bin/node
COPY --from=ui /app/dist ./dist
COPY --from=backend /spotgrab /usr/local/bin/spotgrab
USER spotgrab
EXPOSE 8765
ENTRYPOINT ["spotgrab"]
CMD ["serve", "--container"]
