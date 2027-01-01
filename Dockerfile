FROM node:24-bookworm-slim AS node
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund

FROM python:3.11-slim-bookworm
ENV PYTHONUNBUFFERED=1 PYTHONDONTWRITEBYTECODE=1
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg ca-certificates libstdc++6 \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --create-home --uid 10001 spotgrab
WORKDIR /app
COPY requirements.txt ./
RUN pip install --no-cache-dir -r requirements.txt "yt-dlp[default]"
COPY --from=node /usr/local/bin/node /usr/local/bin/node
COPY --from=node /app/node_modules ./node_modules
COPY app.ts index.html webapp.py spotidl.py ./
USER spotgrab
RUN python -c "import webapp; assert webapp.bundle_js()" && ffmpeg -version && yt-dlp --version
EXPOSE 8765
CMD ["python", "-m", "uvicorn", "webapp:app", "--host", "0.0.0.0", "--port", "8765"]
