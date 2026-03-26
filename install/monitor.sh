#!/bin/bash
# Скрипт мониторинга всех ботов
# Добавить в cron: */5 * * * * /var/www/bots/monitor.sh

BOTS_DIR="/var/www/bots"
LOG_FILE="$BOTS_DIR/monitor.log"

echo "=========================================" >> "$LOG_FILE"
echo "🔍 Проверка ботов: $(date)" >> "$LOG_FILE"
echo "=========================================" >> "$LOG_FILE"

FAILED=0

for service in $(systemctl list-units 'beauty-bot@*' --state=active --plain --no-legend 2>/dev/null | awk '{print $1}'); do
    BOT_NAME=${service#beauty-bot@}
    
    if systemctl is-active --quiet $service; then
        echo "✅ $BOT_NAME работает" >> "$LOG_FILE"
    else
        echo "❌ $BOT_NAME УПАЛ! Перезапуск..." >> "$LOG_FILE"
        systemctl restart $service
        FAILED=$((FAILED + 1))
    fi
done

# Проверка неактивных ботов
for service in $(systemctl list-units 'beauty-bot@*' --state=inactive --plain --no-legend 2>/dev/null | awk '{print $1}'); do
    BOT_NAME=${service#beauty-bot@}
    echo "⚠️ $BOT_NAME не запущен" >> "$LOG_FILE"
done

echo "Проверка завершена. Упавших ботов: $FAILED" >> "$LOG_FILE"
echo "" >> "$LOG_FILE"

if [ $FAILED -gt 0 ]; then
    # Можно отправить уведомление админу
    echo "⚠️ Было перезапущено $FAILED ботов"
fi
