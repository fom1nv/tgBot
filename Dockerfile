# Сборка образа
FROM golang:1.21-alpine AS builder

# Устанавливаем зависимости
RUN apk add --no-cache gcc musl-dev

WORKDIR /app

# Копируем go mod
COPY go.mod go.sum ./
RUN go mod download

# Копируем исходники
COPY . .

# Собираем бота
RUN CGO_ENABLED=1 GOOS=linux go build -o bot ./cmd/bot

# Финальный образ
FROM alpine:latest

# Устанавливаем минимум для SQLite
RUN apk add --no-cache ca-certificates tzdata

WORKDIR /app

# Копируем бинарник из builder
COPY --from=builder /app/bot .
COPY --from=builder /app/cmd/bot/env.env .

# Создаём папки
RUN mkdir -p /app/logs /app/data

# Запуск
CMD ["./bot"]
