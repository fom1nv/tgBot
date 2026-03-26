# 🤖 Beauty Bot - Инструкция по установке на VPS

## Требования

- **VPS** с Ubuntu 20.04+ или Debian 10+
- **Go 1.20+** (для сборки)
- ** systemd** (обычно уже есть)

---

## Быстрая установка (всего 3 шага)

### Шаг 1: Скачай и собери

```bash
# Скачай проект
git clone https://github.com/твой-репозиторий/beauty-bot.git
cd beauty-bot

# Собери бота
cd cmd/bot
go build -o bot .
cd ../..
```

### Шаг 2: Установи бота для салона

```bash
cd install

# Сделай скрипты исполняемыми
chmod +x install_bot.sh uninstall_bot.sh monitor.sh

# Установи бота (от root)
sudo ./install_bot.sh salon1 7174341424 "ТОКЕН_БОТА"
```

Готово! Бот установлен и работает!

---

## Команды управления

```bash
# Статус конкретного бота
sudo systemctl status beauty-bot@salon1

# Логи (в реальном времени)
sudo journalctl -u beauty-bot@salon1 -f

# Остановить/Запустить/Перезагрузить
sudo systemctl stop beauty-bot@salon1
sudo systemctl start beauty-bot@salon1
sudo systemctl restart beauty-bot@salon1

# Все боты
systemctl list-units 'beauty-bot@*'
```

---

## Структура файлов

```
/var/www/bots/
├── salon1/
│   ├── bot              # Исполняемый файл
│   ├── env.env          # Конфиг (токен, admin_id)
│   ├── data/
│   │   └── bot.db       # База данных
│   └── logs/
│       └── bot.log      # Логи
├── salon2/
│   └── ...
└── monitor.sh           # Скрипт мониторинга
```

---

## Автоматический мониторинг

Добавь в cron (проверка каждые 5 минут):

```bash
sudo crontab -e

# Добавь строку:
*/5 * * * * /var/www/bots/monitor.sh >> /var/www/bots/monitor.log 2>&1
```

---

## Удаление бота

```bash
cd install
sudo ./uninstall_bot.sh salon1
```

---

## Установка на локальный ПК (для тестирования)

```bash
cd cmd/bot

# Создай env.env
echo 'TELEGRAM_APITOKEN=твой_токен' > env.env
echo 'ADMIN_ID=твой_id' >> env.env

# Запусти
go run .
```

---

## Возможные проблемы

### Бот не запускается
```bash
# Проверь логи
journalctl -u beauty-bot@salon1 --no-pager -n 50

# Проверь токен
cat /var/www/bots/salon1/env.env
```

### Ошибка подключения к Telegram
- Проверь что VPN включен на VPS
- Проверь токен бота

### База данных повреждена
```bash
# Удали старую БД и перезапусти
sudo rm /var/www/bots/salon1/data/bot.db
sudo systemctl restart beauty-bot@salon1
```

---

## Что внутри

### Для клиента:
- 📅 Запись на услуги
- 🖼 Портфолио  
- 👑 Elite Club (подписка)
- 📊 Мои записи

### Для мастера (/admin):
- 📊 Статистика
- 💰 Финансы
- 📅 Управление слотами
- 📢 Рассылка
- 🖼 Добавить в портфолио

---

## Обновление бота

```bash
# Собери новую версию
cd beauty-bot/cmd/bot
go build -o bot .

# Перезапусти все боты
for bot in salon1 salon2 salon3; do
    systemctl restart beauty-bot@$bot
done
```

---

## 🐳 Установка через Docker

### Требования
- **Docker** + **Docker Compose**

### Быстрая установка

```bash
# 1. Скопируй и настрой конфиг
cp env.docker.example env.env
nano env.env

# 2. Создай папки
mkdir -p data logs

# 3. Запусти
docker-compose up -d

# 4. Смотри логи
docker-compose logs -f
```

### Команды Docker

```bash
# Запуск
docker-compose up -d

# Остановка
docker-compose down

# Перезапуск
docker-compose restart

# Логи
docker-compose logs -f

# Логи конкретного сервиса
docker-compose logs -f bot

# Обновить и перезапустить
docker-compose build --no-cache
docker-compose up -d
```

### Структура с Docker

```
beauty-bot/
├── bot              # Бинарник (не нужен для Docker)
├── env.env          # Конфиг
├── data/            # База данных
├── logs/            # Логи
├── Dockerfile
├── docker-compose.yml
└── ...
```

---

## 🐳 Преимущества Docker

| Плюс | Описание |
|------|----------|
| Изоляция | Бот работает в своём контейнере |
| Удобство | Одна команда для запуска |
| Переносимость | Работает везде где есть Docker |
| Безопасность | Изолирован от системы |

---

## Сравнение: systemd vs Docker

| Критерий | systemd | Docker |
|----------|---------|--------|
| Сложность настройки | Средняя | Простая |
| Изоляция | Нет | Да |
| Потребление ресурсов | Меньше | Чуть больше |
| Для продажи | ✅ | ✅ |
| Мониторинг | Ручной | Встроенный |
