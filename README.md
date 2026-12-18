<h1 align="center"><img src="docs/assets/chami-core-banner.png" alt="ChaMi Core" width="100%"></h1>

<p align="center">
  <a href="https://github.com/chami-vpn/chami-core/releases/latest"><img alt="Последний релиз" src="https://img.shields.io/github/v/release/chami-vpn/chami-core?style=flat-square&amp;label=release&amp;color=5651E8"></a>
  <a href="https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml?query=branch%3Amain+event%3Apush"><img alt="Сборка и тесты" src="https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml/badge.svg?branch=main&amp;event=push"></a>
  <a href="go.mod"><img alt="Версия Go" src="https://img.shields.io/github/go-mod/go-version/chami-vpn/chami-core?style=flat-square&amp;label=go&amp;color=087F99"></a>
</p>

<p align="center">
  <strong>Русский</strong> · <a href="README.en.md">English</a> &nbsp; | &nbsp; <a href="#быстрый-старт">Быстрый&nbsp;старт</a> · <a href="#сборка">Сборка</a> · <a href="CHANGELOG.md">Изменения</a> · <a href="SECURITY.md">Безопасность</a>
</p>

**ChaMi Core** — форк [Xray-core](https://github.com/XTLS/Xray-core) для встраивания в приложения и запуска из командной строки. Ядро написано на Go. Основные изменения касаются раздельной маршрутизации UDP, кэширования DNS и восстановления связи после обрыва.

[**Версия 1.1.1**](https://github.com/chami-vpn/chami-core/releases/tag/v1.1.1) основана на [Xray-core `88227214`](https://github.com/XTLS/Xray-core/commit/8822721443495f2e03a5eb468924d522b87d6b7d). Релиз содержит исходный код. [Сравнить с 1.0.1 →](https://github.com/chami-vpn/chami-core/compare/v1.0.1...v1.1.1)

В **1.1.1** при остановке XHTTP завершаются и задачи, ожидающие данных для отправки. Если один из DNS-запросов A или AAAA завершается ошибкой, ядро сохраняет адреса из успешного ответа. Перед обновлением Go-интеграции проверьте [изменения API](CHANGELOG.md).

## Быстрый старт

Если ваш проект уже импортирует Xray-core, откройте каталог главного модуля и выполните три команды.

```sh
go mod edit -replace=github.com/xtls/xray-core=github.com/chami-vpn/chami-core@v1.1.1
go mod tidy
go list -m github.com/xtls/xray-core
```

В выводе должна появиться строка с `=> github.com/chami-vpn/chami-core v1.1.1`. Путь импорта `github.com/xtls/xray-core` остаётся прежним.

<details>
<summary><strong>Переход с 1.0.1 · Go API и профили JSON</strong></summary>

В [таблице транспортов](core/transports.go) используются имена `raw` и `xhttp`. В JSON по-прежнему допустимы `tcp`, `raw`, `splithttp` и `xhttp`. Переименовывать их в профилях не нужно.

Если вы напрямую импортируете `transport/internet/tcp`, замените путь на `transport/internet/raw`. Для собственных транспортов проверьте `NewDialer`, а для обработчиков — сигнатуры `proxy.Outbound.Process`, `core.NewInboundProxy` и `core.NewOutboundProxy`. [Подробнее об изменениях API](CHANGELOG.md).

Ядро принимает плоские настройки Xray и [вложенные записи](infra/conf/nested_outbound_test.go) для одного сервера.

| Протокол | Поле | Что можно указать |
| --- | --- | --- |
| VLESS, VMess | `settings.vnext` | Один сервер и один пользователь |
| HTTP, SOCKS | `settings.servers` | Один сервер. Если есть массив `users`, в нём должна быть одна запись |
| Trojan, Shadowsocks | `settings.servers` | Один сервер |

Для нескольких серверов создайте отдельные исходящие подключения. После преобразования действуют штатные проверки конфигурации Xray.

</details>

## Что меняет форк

| Область | Поведение |
| --- | --- |
| [UDP в TUN](proxy/tun/udp_fullcone.go) | Ядро выбирает маршрут для каждого адресата. Если один сокет отправляет пакеты напрямую и через прокси, маршрут первого адресата не переходит ко второму. |
| [DNS](app/dns/negative_cache_test.go) | Пустой ответ без SOA не мешает повторному поиску. При запросе A и AAAA ядро может сразу вернуть действующий адрес и в фоне обновить просроченный отрицательный ответ второго семейства. |
| [VLESS](proxy/vless/outbound) и [REALITY](transport/internet/reality) | Отмена запроса прерывает ожидание между попытками. При ошибке установки защищённого соединения ядро закрывает сокет. |
| [XHTTP](transport/internet/splithttp) | В режиме `packet-up` ядро проверяет ответы сервера и ограничивает число одновременных отправок. При остановке отменяет запросы и завершает ожидание данных для отправки. |
| [Hysteria2](transport/internet/hysteria) | Если QUIC-сессия перестала отвечать, следующие соединения могут перейти на новую сессию. Активные потоки получают время на завершение. |
| [gRPC](transport/internet/grpc) | Закрытие туннеля отменяет его поток. При остановке исходящего подключения ядро освобождает его пул соединений. |
| [Тайм-ауты](common/signal/timer.go) | После смены тайм-аута старый таймер не прерывает действующее соединение. |

## Сборка

Для версии 1.1.1 нужны Git и [Go 1.27.5](go.mod). Получите исходники стабильного выпуска и проверьте зависимости.

```sh
git clone --branch v1.1.1 --depth 1 https://github.com/chami-vpn/chami-core.git
cd chami-core
go mod download
go mod verify
```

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

Команда `version` показывает версию базового Xray. В чистой копии репозитория `git describe --tags --exact-match` покажет тег ChaMi Core.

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

| Платформа | Что проверено для 1.1.1 |
| --- | --- |
| Linux и macOS | Сборка для x86-64 и ARM64. Выбранные тесты с `-race` на обеих ОС |
| Windows | Кросс-сборка для x86-64 и ARM64 |
| Android и Android TV | На эмуляторах проверены подключение, смена сервера, восстановление и раздельные маршруты UDP. На физическом телефоне по Wi-Fi и LTE проверены VLESS/REALITY, XHTTP и Hysteria2 |

Ядро обрабатывает трафик, который передаёт ему система. Правило `direct` отправляет трафик напрямую. На Android до начала передачи через туннель возможны прямые запросы, даже если система уже сообщила о подключении. При смене сервера отдельные запросы TCP и UDP могут потребовать повтора.

[Результаты CI](https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml?query=branch%3Amain+event%3Apush) · [Локальные тесты](CONTRIBUTING.md#проверка) · [Условия проверки релиза](https://github.com/chami-vpn/chami-core/releases/tag/v1.1.1)

## Участие в проекте

[Сообщить об ошибке или предложить улучшение](https://github.com/chami-vpn/chami-core/issues/new/choose) · [Подготовить изменения](CONTRIBUTING.md) · [Правила сообщества](CODE_OF_CONDUCT.md)

При подозрении на утечку или обход маршрутизации [отправьте закрытый отчёт](https://github.com/chami-vpn/chami-core/security/advisories/new). Удалите из примеров ключи, адреса серверов и ссылки на подписки.

## Авторы и лицензия

<a href="LICENSE"><img alt="Лицензия" src="https://img.shields.io/badge/license-MPL_2.0-46516A?style=flat-square"></a>

В основе ChaMi Core — работа команды [Project X](https://github.com/XTLS) и участников [Xray-core](https://github.com/XTLS/Xray-core). Проект ведёт историю от [V2Ray](https://github.com/v2fly/v2ray-core).

Код распространяется по [Mozilla Public License 2.0](LICENSE). Для [Connect-IP](transport/internet/masque/connectip/LICENSE) и других сторонних компонентов действуют их собственные лицензии.
