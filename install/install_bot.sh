#!/bin/bash
# Скрипт установки бота для нового салона
# Использование: ./install_bot.sh <имя_салона> <admin_id> <bot_token>

set -e

# Проверка аргументов
if [ "$#" -ne 3 ]; then
    echo "Использование: $0 <имя_салона> <admin_id> <bot_token>"
    echo "Пример: $0 salon1 7174341424 123456789:ABCdefGHIjklMNOpqrsTUVwxyz"
    exit 1
fi

SALON_NAME=$1
ADMIN_ID=$2
BOT_TOKEN=$3
INSTALL_DIR="/var/www/bots/$SALON_NAME"

echo "========================================="
echo "🚀 Установка бота для: $SALON_NAME"
echo "========================================="

# Проверка root
if [ "$EUID" -ne 0 ]; then
    echo "❌ Запустите от имени root (sudo $0 ...)"
    exit 1
fi

# Создаём директорию
echo "📁 Создание директории..."
mkdir -p "$INSTALL_DIR"/{logs,data}

# Копируем бинарник
echo "📦 Копирование бота..."
cp bot "$INSTALL_DIR/"

# Создаём env.env
echo "⚙️ Создание конфигурации..."
cat > "$INSTALL_DIR/env.env" << EOF
TELEGRAM_APITOKEN=$BOT_TOKEN
ADMIN_ID=$ADMIN_ID
SALON_ADDRESS=Укажите адрес салона
EOF

# Создаём初次 DB
echo "🗄️ Инициализация базы данных..."
touch "$INSTALL_DIR/data/bot.db"

# Создаём systemd сервис
echo "🔧 Создание systemd сервиса..."
cat > /etc/systemd/system/beauty-bot@$SALON_NAME.service << EOF
[Unit]
Description=Beauty Bot for $SALON_NAME
After=network.target

[Service]
Type=simple
User=www-data
Group=www-data
WorkingDirectory=$INSTALL_DIR
ExecStart=$INSTALL_DIR/bot
Restart=always
RestartSec=10
StandardOutput=append:$INSTALL_DIR/logs/stdout.log
StandardError=append:$INSTALL_DIR/logs/stderr.log

# Ротация логов
StandardOutput=journal
StandardError=journal

[Install]
WantedBy=multi-user.target
EOF

# Перезагружаем systemd
echo "🔄 Перезагрузка systemd..."
systemctl daemon-reload

# Запускаем бота
echo "▶️ Запуск бота..."
systemctl enable beauty-bot@$SALON_NAME
systemctl start beauty-bot@$SALON_NAME

# Проверяем статус
sleep 3
if systemctl is-active --quiet beauty-bot@$SALON_NAME; then
    echo "========================================="
    echo "✅ Бот успешно установлен!"
    echo "========================================="
    echo ""
    echo "📝 Команды управления:"
    echo "   Статус: systemctl status beauty-bot@$SALON_NAME"
    echo "   Логи:   journalctl -u beauty-bot@$SALON_NAME -f"
    echo "   Остановить: systemctl stop beauty-bot@$SALON_NAME"
    echo "   Запустить: systemctl start beauty-bot@$SALON_NAME"
    echo "   Перезагрузить: systemctl restart beauty-bot@$SALON_NAME"
    echo ""
    echo "📁 Файлы бота: $INSTALL_DIR"
else
    echo "❌ Ошибка запуска бота! Проверьте логи:"
    journalctl -u beauty-bot@$SALON_NAME --no-pager -n 20
    exit 1
fi
