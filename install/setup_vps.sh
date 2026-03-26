#!/bin/bash
# Скрипт подготовки VPS к установке ботов
# Запустить: sudo ./setup_vps.sh

set -e

echo "========================================="
echo "⚙️ Подготовка VPS для ботов"
echo "========================================="

# Проверка root
if [ "$EUID" -ne 0 ]; then
    echo "❌ Запустите от имени root"
    exit 1
fi

# Обновление системы
echo "📦 Обновление системы..."
apt update && apt upgrade -y

# Установка необходимых пакетов
echo "📦 Установка пакетов..."
apt install -y curl wget git nano ufw fail2ban

# Установка Go
if ! command -v go &> /dev/null; then
    echo "📦 Установка Go..."
    wget https://go.dev/dl/go1.21.0.linux-amd64.tar.gz
    tar -C /usr/local -xzf go1.21.0.linux-amd64.tar.gz
    rm go1.21.0.linux-amd64.tar.gz
    
    # Добавляем в PATH
    echo 'export PATH=$PATH:/usr/local/go/bin' >> ~/.bashrc
    export PATH=$PATH:/usr/local/go/bin
fi

# Проверка Go
echo "✅ Go версия: $(go version)"

# Создаём пользователя www-data если нет
echo "👤 Настройка пользователя..."
id -u www-data &>/dev/null || useradd -r -s /bin/false www-data

# Создаём директорию для ботов
echo "📁 Создание директорий..."
mkdir -p /var/www/bots
chown -R www-data:www-data /var/www/bots
chmod -R 755 /var/www/bots

# Настройка firewall
echo "🔥 Настройка firewall..."
ufw allow 22    # SSH
ufw allow 80    # HTTP
ufw allow 443   # HTTPS
ufw --force enable

# Защита SSH
echo "🔒 Настройка fail2ban..."
systemctl enable fail2ban
systemctl start fail2ban

echo "========================================="
echo "✅ VPS готов!"
echo "========================================="
echo ""
echo "📝 Следующие шаги:"
echo "1. Загрузи код бота на сервер"
echo "2. Собери бота: cd cmd/bot && go build -o bot ."
echo "3. Установи: cd ../install && ./install_bot.sh salon1 123456789 'token'"
