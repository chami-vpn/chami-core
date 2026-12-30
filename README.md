<h1 align="center"><img src="docs/assets/chami-core-banner.png" alt="ChaMi Core" width="100%"></h1>

<p align="center">
  <a href="https://github.com/chami-vpn/chami-core/releases/latest"><img alt="Последний релиз" src="https://img.shields.io/github/v/release/chami-vpn/chami-core?style=flat-square&amp;label=release&amp;color=5651E8"></a>
  <a href="https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml?query=branch%3Amain+event%3Apush"><img alt="Сборка и тесты" src="https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml/badge.svg?branch=main&amp;event=push"></a>
  <a href="go.mod"><img alt="Версия Go" src="https://img.shields.io/github/go-mod/go-version/chami-vpn/chami-core?style=flat-square&amp;label=go&amp;color=087F99"></a>
</p>

<p align="center">
  <strong>Русский</strong> · <a href="README.en.md">English</a> &nbsp; | &nbsp; <a href="#быстрый-старт">Быстрый&nbsp;старт</a> · <a href="#сборка">Сборка</a> · <a href="CHANGELOG.md">Изменения</a> · <a href="SECURITY.md">Безопасность</a>
</p>

**ChaMi Core** — кроссплатформенный форк [Xray-core](https://github.com/XTLS/Xray-core). Его можно встроить в приложение на Go или собрать как консольную программу. Основные изменения касаются раздельной маршрутизации UDP, кэширования DNS и восстановления соединений после обрыва.

**Ветка разработки** основана на стабильном [Xray-core v26.12.22](https://github.com/XTLS/Xray-core/releases/tag/v26.12.22) (`cb0b20ee`). При выходе нового стабильного релиза [перепроверяем патчи](CONTRIBUTING.md#обновление-базы-xray) и оставляем те, которые нужны клиентам или для воспроизводимых проверок ядра.

Ниже описан опубликованный выпуск. В этой ветке действуют интерфейсы маршрутизатора и настройки HTTP/2 официального релиза. Правила с условием `userLevel` и отдельные профили HTTP/2 Firefox и Safari из более поздних коммитов Xray в базу не входят.

## [ChaMi Core v26.12.28](https://github.com/chami-vpn/chami-core/releases/tag/v26.12.28) · 28 декабря 2026

- **VLESS Vision** завершает ожидающие UDP-потоки при отмене или закрытии, в том числе после блокировки UDP/443.
- **Прозрачное проксирование** сохраняет имя из TLS и учитывает исходный адрес назначения при перенаправлении.
- **Сервер Hysteria2** закрывает QUIC-соединения удалённого пользователя. **XDrive** очищает пустые каталоги при удалении сеансов из S3.

[Сравнить с v26.12.22](https://github.com/chami-vpn/chami-core/compare/v26.12.22...v26.12.28) · [Исходный код](https://github.com/chami-vpn/chami-core/tree/2e29d58f77ae1af03e0ec79947baaadd9ee14073) · [История версий](CHANGELOG.md) · [Проверки выпуска](https://github.com/chami-vpn/chami-core/actions/runs/52252466987)

## Быстрый старт

**Для сборки из исходников** используйте тег `v26.12.28` из репозитория `chami-vpn/chami-core`. [Перейти к сборке ↓](#сборка)

**Для проекта на Go** укажите коммит выпуска. Если проект уже импортирует Xray-core, выполните команды в каталоге главного модуля.

```sh
go mod edit -replace=github.com/xtls/xray-core=github.com/chami-vpn/chami-core@2e29d58f77ae
go mod tidy
go list -m github.com/xtls/xray-core
```

Go запишет в `go.mod` псевдоверсию. В выводе `go list` проверьте, что замена указывает на `github.com/chami-vpn/chami-core` и заканчивается на `-2e29d58f77ae`. Путь импорта `github.com/xtls/xray-core` остаётся прежним.

<details>
<summary><strong>Go API и профили JSON</strong></summary>

При прямом вызове `Router.PickRoute` создайте контекст через `router.ContextFromSession`. После проверки ошибки читайте теги из полей `route.OutboundTag` и `route.RuleTag`. Изменения конструкторов DNS и gRPC перечислены в [истории версий](CHANGELOG.md#go-api).

Поле `network` в профилях JSON принимает `tcp` и `raw`, а также `splithttp` и `xhttp`. Для XHTTP поверх HTTP/2 доступно поле `h2Params`.

Ядро принимает плоские настройки Xray и [вложенные записи](infra/conf/nested_outbound_test.go) для одного сервера.

| Протокол | Поле | Что можно указать |
| --- | --- | --- |
| VLESS, VMess | `settings.vnext` | Один сервер и один пользователь |
| HTTP, SOCKS | `settings.servers` | Один сервер. Если указан непустой массив `users`, в нём должна быть одна запись |
| Trojan, Shadowsocks | `settings.servers` | Один сервер |

Для нескольких серверов создайте отдельные исходящие подключения. После преобразования действуют штатные проверки конфигурации Xray.

</details>

## Что меняет форк

| Область | Поведение |
| --- | --- |
| [UDP в TUN](proxy/tun/udp_fullcone.go) и [Freedom](proxy/freedom/tun_mapping.go) | Ядро выбирает маршрут отдельно для каждого адресата, даже когда приложение использует один сокет. Для прямого трафика по одному правилу оно может сохранить общий внешний порт. |
| [DNS](app/dns/negative_cache_test.go) | Если запрос A или AAAA завершился ошибкой, успешный ответ другого семейства остаётся доступен. Ядро ограничивает время ожидания и учитывает срок действия отрицательных ответов. |
| [VLESS](proxy/vless/outbound), [Vision](proxy/proxy.go) и [REALITY](transport/internet/reality) | При отмене подключения ядро прерывает ожидание повтора. При ошибке рукопожатия TLS или REALITY оно закрывает сокет. |
| [XHTTP](transport/internet/splithttp) | Смена соединения XMUX учитывает активные запросы `packet-up`. Отмена одного запроса не прерывает параллельные запросы при выборе протокола через ALPN. |
| [Hysteria2](transport/internet/hysteria) и [mKCP](transport/internet/kcp) | Если сессия Hysteria2 перестала отвечать на исходящие пакеты, новое подключение может открыть другую сессию. В mKCP согласованы чтение, тайм-ауты и очистка буферов. |
| [gRPC](transport/internet/grpc) и [TLS](transport/internet/tls/config.go) | Клиент gRPC открывает соединение при первом вызове и согласует отправку с закрытием потока. Обновление сертификатов TLS синхронизировано с их чтением. |
| [Ядро](core/runtime/instance.go), [журнал](app/log/log.go) и [таймеры](common/signal/timer.go) | При остановке временного экземпляра восстанавливаются предыдущие настройки исходящих соединений и журнала. Замена тайм-аута отменяет старую проверку. |

## Сборка

Для версии `v26.12.28` нужны Git и [Go 1.27.5](go.mod). Получите исходники стабильного выпуска и проверьте зависимости.

```sh
git clone --branch v26.12.28 --depth 1 https://github.com/chami-vpn/chami-core.git
cd chami-core
git rev-parse --short=8 HEAD
go mod download
go mod verify
```

Проверьте, что `git rev-parse` вывел `2e29d58f`. Выпуск включает изменения Xray-core по коммит [`cfae0322`](https://github.com/XTLS/Xray-core/commit/cfae0322b45a1b31e774499cd3acfdd1a45d5978) включительно.

**Linux и macOS**

```sh
CGO_ENABLED=0 go build -mod=readonly -trimpath -buildvcs=false -ldflags='-buildid=' -o ./chami-core ./main
./chami-core version
```

**Windows · PowerShell**

```powershell
$env:CGO_ENABLED = "0"
go build -mod=readonly -trimpath -buildvcs=false -ldflags="-buildid=" -o .\chami-core.exe ./main
.\chami-core.exe version
```

Команда `version` выводит версию базового Xray — `Xray 26.12.22`. Версию ChaMi Core определяйте по тегу `v26.12.28` и коммиту `2e29d58f`.

<details>
<summary><strong>Как проверить конфигурацию без запуска сервера</strong></summary>

Пример для Linux и macOS передаёт минимальную конфигурацию через стандартный ввод.

```sh
printf '%s\n' '{"outbounds":[{"protocol":"freedom","settings":{"firewall":[{"action":"block"}]}}]}' |
  ./chami-core run -test -format json -c stdin:
```

Ожидаемый результат — `Configuration OK.`. Для своего файла используйте `./chami-core run -test -c config.json`. Доступность сервера нужно проверить отдельно.

</details>

## Платформы и проверки

[Проверки выпуска](https://github.com/chami-vpn/chami-core/actions/runs/52252466987) включают восемь сборок CLI и отдельный запуск тестов с детектором гонок. [Конфигурация CI](.github/workflows/core-ci.yml) определяет набор пакетов для `go vet` и `go test -race`.

| Платформа | Сборки CLI | Дополнительные проверки |
| --- | --- | --- |
| Linux | x86-64, ARM64 | Тесты с `-race`, включая HTTP, gRPC, VLESS Vision и Shadowsocks UDP |
| macOS | x86-64, ARM64 | `go vet` для ARM64, локальные тесты с `-race` на ARM64 |
| Windows | x86-64, ARM64 | `go vet` для x86-64 |
| FreeBSD | x86-64 | `go vet` для x86-64 |
| Android | ARM64 | `go vet` для ARM64, проверки подключения на физическом телефоне и эмуляторах телефона и ТВ |

Ядро обрабатывает трафик, который передаёт ему система. Правило `direct` отправляет трафик напрямую. На Android до начала передачи через туннель возможны прямые запросы, даже если система уже сообщила о подключении. При смене сервера отдельные запросы TCP и UDP могут потребовать повтора.

[Результаты CI](https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml?query=branch%3Amain+event%3Apush) · [Локальные тесты](CONTRIBUTING.md#проверка) · [Описание выпуска](https://github.com/chami-vpn/chami-core/releases/tag/v26.12.28)

## Участие в проекте

[Сообщить об ошибке или предложить улучшение](https://github.com/chami-vpn/chami-core/issues/new/choose) · [Подготовить изменения](CONTRIBUTING.md) · [Правила сообщества](CODE_OF_CONDUCT.md)

При подозрении на утечку или обход маршрутизации [отправьте закрытый отчёт](https://github.com/chami-vpn/chami-core/security/advisories/new). Удалите из примеров ключи, адреса серверов и ссылки на подписки.

## Авторы и лицензия

<a href="LICENSE"><img alt="Лицензия" src="https://img.shields.io/badge/license-MPL_2.0-46516A?style=flat-square"></a>

В основе ChaMi Core — работа команды [Project X](https://github.com/XTLS) и участников [Xray-core](https://github.com/XTLS/Xray-core). Проект ведёт историю от [V2Ray](https://github.com/v2fly/v2ray-core).

Код распространяется по [Mozilla Public License 2.0](LICENSE). Для [Connect-IP](transport/internet/masque/connectip/LICENSE) и других сторонних компонентов действуют их собственные лицензии.
