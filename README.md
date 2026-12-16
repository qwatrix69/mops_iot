# mops_iot

Учебный IoT-проект на Go. [Задание](docs/task.md) · [Модель](docs/domain-model.md) · [Архитектура](docs/architecture.md) · [Стек](docs/stack.md)

## Что работает

Три программы поднимают локальные HTTP-серверы. `GET /healthz` проверяет только работу процесса. Домен и прикладной слой Rule Engine проверяются в памяти на [демонстрационном сценарии](docs/scenarios.md). Генерация телеметрии, приём пакетов, MongoDB, RabbitMQ и мониторинг пока не подключены.

## Быстрый старт

Из корня репозитория с Go 1.27 выполните проверку и сборку.

```sh
go version
go vet ./...
go test ./...
go build ./services/...
```

Запустите нужные команды в отдельных терминалах. Адрес можно изменить флагом `-listen 127.0.0.1:9090` после пути программы. Для остановки нажмите Ctrl+C.

| Сервис | Команда | Проверка |
| --- | --- | --- |
| IoT Controller | `go run ./services/iot-controller/cmd/controller` | [localhost:8080](http://127.0.0.1:8080/healthz) |
| Data Simulator | `go run ./services/data-simulator/cmd/simulator` | [localhost:8081](http://127.0.0.1:8081/healthz) |
| Rule Engine | `go run ./services/rule-engine/cmd/engine` | [localhost:8082](http://127.0.0.1:8082/healthz) |

Ожидаемый ответ контроллера — `{"service":"iot-controller","status":"ok"}`.

Для проверки срабатываний выполните `go test -v ./services/rule-engine/internal/...`. На 22 пакетах ожидаются 21 мгновенное срабатывание и два срабатывания за серию (№ 10 и 22).

## Rule Engine

[EvaluatePacket](services/rule-engine/internal/application/engine.go) принимает проверенное показание. Состояние и оповещение сохраняются вместе для каждой пары «правило и устройство». При повторной доставке уже завершённые проверки пропускаются. Если отсутствует предыдущий номер, пакет попадает в буфер. После устранения пропуска обработчик разбирает буфер по порядку. Для явного повтора отложенной работы есть `ResumePending`.

В [тестах](services/rule-engine/internal/application/engine_test.go) один экземпляр `memory.Store` реализует [три порта](services/rule-engine/internal/application/ports.go). Его можно передать в `application.NewEngine(store, store, store)`. Результат `Completed` означает завершение проверок, `Deferred` — ожидание пропущенного номера. При ошибке требуется повторная доставка. [Хранилище в памяти](services/rule-engine/internal/adapters/outbound/memory/store.go) теряет данные при завершении процесса. Для подтверждения сообщений брокеру потребуется устойчивое хранилище.

## Границы кода

В `internal/health` находится общая техническая проверка процесса. Каждый сервис собирается из своего `cmd`. Предметные пакеты размещаются в `internal` соответствующего сервиса. Вспомогательные пакеты и адаптеры из проекта архитектуры добавляются по мере реализации. Сейчас проект использует только стандартную библиотеку, поэтому `go.sum` отсутствует.
