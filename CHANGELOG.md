# Изменения · Changelog

[Русский](#chami-core-v261222) · [English](#english) · [Сборка](README.md#сборка) · [GitHub Releases](https://github.com/chami-vpn/chami-core/releases/latest)

## Chami-core v26.12.22

[Исходный код](https://github.com/chami-vpn/chami-core/tree/chami-v26.12.22) · [Xray-core v26.12.22](https://github.com/XTLS/Xray-core/releases/tag/v26.12.22) · [Сравнение с базой](https://github.com/chami-vpn/chami-core/compare/cb0b20ee851d7fd68a903756b0c6ae3cd6486349...chami-v26.12.22)

Тег выпуска — **`chami-v26.12.22`**. Основа — стабильный выпуск Xray-core [`cb0b20ee`](https://github.com/XTLS/Xray-core/commit/cb0b20ee851d7fd68a903756b0c6ae3cd6486349). С этого выпуска базу обновляем по стабильным релизам XTLS. При обновлении отдельно проверяем, какие исправления уже есть в Xray.

### Отличия от официального выпуска

**Маршрутизация и DNS**

- **UDP в TUN.** Пакеты с одного сокета к разным адресатам получают независимые маршруты. Если балансировщик не вернул маршрут, ядро не перенаправляет пакет через выход по умолчанию. В рамках одного фиксированного правила прямые соединения могут использовать общий порт.
- **DNS.** Временная ошибка допускает быстрый повтор запроса. При частичном сбое A или AAAA сохраняется успешный ответ другого семейства. Отмена запроса освобождает ожидающие операции. У локального резолвера есть срок ожидания по умолчанию.

**Соединения и транспорты**

- **VLESS, Vision и REALITY.** Обработка двух направлений передачи согласована. Отмена прекращает повторные попытки, а ошибка при установке защищённого соединения закрывает сокет.
- **XHTTP и HTTP/2.** Закрытие загрузки и отправки учитывает активные запросы XMUX. Если один клиент отменяет подключение, остальные могут завершить согласование протокола.
- **Hysteria2.** После потери ответов на старом пути новый запрос может открыть отдельную сессию. Уже отменённый запрос не создаёт новый поток.
- **gRPC.** Закрытие соединения освобождает ожидающие чтение и запись в обычном и многопоточном режимах.
- **mKCP.** Изменение срока ожидания действует на выполняющуюся операцию. Чтение согласовано с освобождением буферов.
- **TLS и ECH.** Обновление сертификатов на сервере синхронизировано с рукопожатиями. Клиент принимает более крупные DNS-ответы при получении настроек ECH.

**Встраивание в приложения**

- **Жизненный цикл.** При замене таймера запоздавшая проверка не отменяет действующее соединение. Остановка экземпляра прерывает ожидающее чтение и освобождает его обработчики.
- **Конфигурации и ресурсы.** Сохранены функции чтения ресурсов, регистрации журнала и проверки JSON и правил Geo. Поддерживаются одноадресные вложенные настройки `vnext` и `servers` наряду с плоским форматом Xray.

### Совместимость

> **Перед обновлением проверьте `routing.rules[].userLevel`.** Маршрутизатор этой базы не учитывает уровень пользователя. Если в правиле есть домен и уровень, оно может сработать для всех уровней. Если это единственное условие, маршрутизатор отклонит правило при запуске. Поле `inbounds[].settings.userLevel` имеет другое назначение.

- Отпечатки TLS Firefox и Safari доступны. Специальные профили HTTP/2 этих браузеров из более поздних коммитов XTLS в выпуск не входят.
- Применяется поведение официального релиза для многодокументного YAML и выбора адреса входящего SOCKS. Перед переходом проверьте такие конфигурации отдельно.
- Для вызова `Router.PickRoute` используйте [`session.AsRoutingContext`](app/router/session/context.go). Результат предоставляет методы `GetOutboundTag()` и `GetRuleTag()`. [`NewXmuxManager`](transport/internet/splithttp/mux.go) принимает указатель на настройки XMUX.
- Команда `version` выводит `Xray 26.12.22`. Для привязки исходников используйте тег форка с префиксом `chami-`.

### Проверка

[Инструкция для локального запуска](CONTRIBUTING.md#проверка) · [Проверки GitHub Actions](https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml?query=branch%3Amain+event%3Apush) · [Пример интеграции в Go](README.md#интеграция-в-go)

Проверки охватывают запуск, передачу данных, смену сервера и повторное подключение. При разрыве соединения пакеты могут быть потеряны. Маршрут до установки системного туннеля определяет операционная система.

---

## English

**[Chami-core v26.12.22](https://github.com/chami-vpn/chami-core/releases/tag/chami-v26.12.22)** follows the stable [Xray-core v26.12.22](https://github.com/XTLS/Xray-core/releases/tag/v26.12.22) release at `cb0b20ee`. Use the fork tag **`chami-v26.12.22`**. Each upstream upgrade starts from a stable release and includes a review of the remaining patches.

### Changes from upstream

- **TUN UDP and DNS.** The router selects a path per destination, even when destinations share a socket. A failed balancer cannot silently fall back to the default outbound. Temporary DNS failures allow early retries. A successful A or AAAA response remains usable if the other lookup fails.
- **VLESS Vision, REALITY and XHTTP.** Cancellation stops pending retries and releases failed connections. HTTP/2 negotiation can continue for other callers when one request is canceled. XMUX accounts for active transfers during cleanup.
- **Hysteria2, gRPC and mKCP.** New Hysteria2 requests can move to a fresh session after path loss. Closing gRPC streams unblocks pending work. mKCP honors revised deadlines and coordinates reads with buffer release.
- **TLS and ECH.** Certificate reloads are synchronized with server handshakes. The client handles larger DNS responses when looking up ECH settings.
- **Embedding.** Pending reads and stale timer callbacks respect shutdown and restart. Applications can supply file readers and log handlers, validate JSON and Geo rules, and load nested single-server profiles.

### Before upgrading

The router ignores `routing.rules[].userLevel`. A domain rule with that field may match every user level. A rule with no other condition fails during router initialization. The inbound setting `inbounds[].settings.userLevel` is separate.

Firefox and Safari TLS fingerprints remain available. The separate HTTP/2 browser profiles added after the upstream release are outside this baseline. Check multi-document YAML and SOCKS inbound addresses when migrating from a newer snapshot.

With the Go API, pass [`session.AsRoutingContext`](app/router/session/context.go) to `Router.PickRoute`, then call `GetOutboundTag()` and `GetRuleTag()` on the result. `NewXmuxManager` takes a pointer to the XMUX settings.

[Build and integration](README.en.md) · [Source tree](https://github.com/chami-vpn/chami-core/tree/chami-v26.12.22) · [CI](https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml)
