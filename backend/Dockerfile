FROM golang:1.26-bookworm AS builder

WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/cmd ./cmd
COPY backend/internal ./internal
RUN CGO_ENABLED=0 go build -o /out/cognity-server ./cmd/server

FROM python:3.12-slim

ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    PIP_NO_CACHE_DIR=1 \
    HOME=/tmp \
    PORT=8000

WORKDIR /app/backend

RUN apt-get update && apt-get install -y --no-install-recommends \
    curl \
    libgl1 \
    libglib2.0-0 \
    && rm -rf /var/lib/apt/lists/*

COPY backend/workers/requirements.txt /app/backend/workers/requirements.txt
RUN pip install --upgrade pip && pip install -r /app/backend/workers/requirements.txt

COPY backend/workers /app/backend/workers
COPY --from=builder /out/cognity-server /app/backend/cognity-server

EXPOSE 8000

CMD ["/app/backend/cognity-server"]
