#!/bin/bash
# Скрипт удаления бота салона
# Использование: ./uninstall_bot.sh <имя_салона>

set -e

if [ "$#" -ne 1 ]; then
    echo "Использование: $0 <имя_салона>"
    echo "Пример: $0 salon1"
    exit 1
fi

SALON_NAME=$1
INSTALL_DIR="/var/www/bots/$SALON_NAME"

echo "========================================="
echo "🗑️ Удаление бота: $SALON_NAME"
echo "========================================="

# Проверка root
if [ "$EUID" -ne 0 ]; then
    echo "❌ Запустите от имени root (sudo $0 ...)"
    exit 1
fi

# Останавливаем и отключаем сервис
echo "⏹️ Остановка бота..."
systemctl stop beauty-bot@$SALON_NAME 2>/dev/null || true
systemctl disable beauty-bot@$SALON_NAME 2>/dev/null || true

# Удаляем сервис
echo "🗑️ Удаление сервиса..."
rm -f /etc/systemd/system/beauty-bot@$SALON_NAME.service
systemctl daemon-reload

# Удаляем файлы
echo "🗑️ Удаление файлов..."
rm -rf "$INSTALL_DIR"

echo "✅ Бот $SALON_NAME удалён!"
