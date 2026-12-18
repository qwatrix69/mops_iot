# Централизованное журналирование

## Запуск

Из корня проекта выполните

```sh
docker compose --profile metrics --profile logs up -d --build
docker compose --profile logs wait kibana-init
docker compose --profile logs ps -a
```

Профиль `metrics` можно опустить. Контейнер `logs-init` готовит права на том, а `kibana-init` после запуска Logstash и Kibana создаёт и выбирает представление `mops-logs-*` с полем времени `@timestamp`. Все три контейнера инициализации, включая `elasticsearch-init`, завершаются с кодом 0. Для проверки завершения используйте отдельную команду `wait kibana-init`.

Стенд рассчитан на локальную разработку. Аутентификация отключена. Elasticsearch и Logstash находятся во внутренней сети Docker, порт Kibana опубликован только на 127.0.0.1. Не открывайте его во внешнюю сеть.

## Поиск пакета

Для демонстрации можно отправить **420 пакетов в текущую базу**. Запускайте только один экземпляр симулятора одновременно.

```sh
docker compose --profile simulation run --rm --build --no-deps data-simulator -devices 42 -hz 5 -samples 10 -mode demo
```

В [Discover](http://127.0.0.1:5601/app/discover) выберите интервал прогона и добавьте столбцы `service`, `action`, `packetId`, `deviceId`, `sequence` и `ruleId`. Дайте Logstash несколько секунд на чтение. Примеры KQL

- `deviceId : "42" and sequence : 10` — десятый пакет устройства 42. Если прогонов было несколько, выберите нужное значение `packetId` и оставьте только этот фильтр.
- `action : "rule.triggered" and deviceId : "42"` — сработавшие правила.
- `level : (WARN or ERROR)` — предупреждения и ошибки.

| Сервис | Что подтверждает событие |
| --- | --- |
| Data Simulator | `telemetry.sent` — получен успешный ответ контроллера |
| IoT Controller | `telemetry.accepted` — пакет принят, `outbox.published` — отправлен в RabbitMQ |
| Rule Engine | `delivery.processed` — обработка завершена, `rule.triggered` — срабатывание сохранено в MongoDB |

Записи разных процессов могут появляться в разном порядке. Ключом связи служит `packetId`. Для отклонённого запроса без корректного идентификатора ищите по сервису, уровню и времени.

## Хранение

Адаптеры и точки входа используют `log/slog`. Каждая строка JSON содержит `@timestamp` в UTC, `service`, `level` и `message`. События обработки добавляют `action` и доступные идентификаторы. При локальном запуске логи идут в stderr, итог симулятора остаётся в stdout. Для записи копии задайте `MOPS_LOG_DIR` с путём к существующему доступному каталогу.

В Compose том `service-logs` доступен и без профиля `logs`. На сервис предусмотрены текущий файл и одна предыдущая версия по 16 МиБ. При длительном простое сборщика старые строки могут быть вытеснены. Logstash хранит позиции чтения и дисковую очередь до 256 МБ в `logstash-data`. Отпечаток SHA-256 служит идентификатором документа при повторном чтении.

### Автоматическое удаление индексов

Elasticsearch применяет [политику ILM `mops-logs`](../deploy/logging/ilm.json) к суточным индексам журналов. Через **30 дней после создания индекса** он становится доступен для удаления целиком. ILM проверяет возраст периодически, поэтому удаление может произойти позже. Дата в имени и поле `@timestamp` отдельных событий не задают срок хранения. Поздно доставленная запись может создать новый индекс со старой датой.

При запуске профиля `logs` контейнер `elasticsearch-init` устанавливает политику и [шаблон](../deploy/logging/template.json) до старта Logstash. Он также назначает политику существующим индексам вида `mops-logs-20YY.MM.dd` без собственной политики. **Уже просроченные индексы могут быть удалены сразу после подключения ILM.** Резервируйте этот префикс для журналов сервисов. Настройка `ilm_enabled => false` отключает создание rollover-алиаса плагином Logstash. Удалением управляет сам Elasticsearch.

Проверить работу ILM можно из корня проекта

```sh
docker compose --profile logs exec -T elasticsearch curl -fsS localhost:9200/_ilm/status
docker compose --profile logs exec -T elasticsearch curl -fsS localhost:9200/_ilm/policy/mops-logs
docker compose --profile logs exec -T elasticsearch curl -fsS 'localhost:9200/mops-logs-*/_ilm/explain'
```

Ожидайте `RUNNING` и поля `managed: true`, `policy: mops-logs` у индексов проекта. Для изменения срока отредактируйте `policy.phases.delete.min_age` в `deploy/logging/ilm.json` и выполните `docker compose --profile logs run --rm elasticsearch-init`. Сокращение срока затронет и ранее созданные индексы.


## Проверка без записи в рабочую базу

```sh
go test -tags integration -timeout 9m -count=1 -run '^(TestLogRetention|TestCentralLogging)$' -v ./tests/e2e
```

Тест `TestLogRetention` проверяет назначение политики и удаление индекса возрастом 31 день при сохранении 29-дневного индекса. Ускоренная проверка ILM действует только во временном кластере. Тест `TestCentralLogging` создаёт отдельный проект Compose с временными томами, проверяет представление Kibana и шесть записей одного пакета до и после перезапуска Logstash. После проверки удаляет тестовый стенд.
