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

[**Версия 1.2.4**](https://github.com/chami-vpn/chami-core/releases/tag/v1.2.4) основана на [Xray-core `v26.12.22`](https://github.com/XTLS/Xray-core/releases/tag/v26.12.22) ([`cb0b20ee`](https://github.com/XTLS/Xray-core/commit/cb0b20ee851d7fd68a903756b0c6ae3cd6486349)). Релиз содержит исходный код. [Сравнить с 1.2.3 →](https://github.com/chami-vpn/chami-core/compare/v1.2.3...v1.2.4)

В **1.2.4** выполнен глубокий многоэтапный аудит безопасности и стабильности ядра: устранены nil-паники и DoS-векторы в `infra/conf` (`PortList`, `SplitHTTP` `sessionIDLength`, `dialerProxy` DFS за `O(V+E)`, `sendThrough` CIDR, `ReadCert`), добавлены безпобочная валидация `ValidateJSONConfig` и реестронезависимые `geodata.ValidateIPRules`/`ValidateDomainRules`, исправлены VLESS `testpre`, TUN `t.raw.Control` и дроп UDP на `EAGAIN`/`ENOBUFS`, Hysteria2 + ECH, HTTP/3 `clientCtx`, утечки буферов mKCP/MASQUE/gRPC, `QUICNameServer` (`DialSystem` + `DialerInterfaceGeneration`), таймаут `NewLocalDNSClient`, `TimeoutWrapperReader`, `task.Periodic`, `app/log`/`common/log`, а в CI добавлены полный прогон `./infra/conf`, кросс-платформенный `go vet` и сборка `freebsd/amd64`. Подробнее в [истории версий](CHANGELOG.md).

## Быстрый старт

Если ваш проект уже импортирует Xray-core, откройте каталог главного модуля и выполните три команды.

```sh
go mod edit -replace=github.com/xtls/xray-core=github.com/chami-vpn/chami-core@v1.2.4
go mod tidy
go list -m github.com/xtls/xray-core
```

В выводе должна появиться строка с `=> github.com/chami-vpn/chami-core v1.2.4`. Путь импорта `github.com/xtls/xray-core` остаётся прежним.

<details>
<summary><strong>Переход с 1.1.1 · Go API и профили JSON</strong></summary>

Профили JSON полностью совместимы с 1.1.1: в поле `network` по-прежнему работают `tcp`/`raw` и `splithttp`/`xhttp`, а для XHTTP/2 добавлена поддержка `h2Params`. В Go API клиенты XHTTP/2, DoH и REALITY переведены на внутренний пакет `common/http2`, удалены `reality.UConn.SuppressCloseNotify` и `tls.UConn.SuppressCloseNotify` (подавление включено всегда), а `tls.GeneraticUClient` заменён на `tls.ChromeClient`. [Подробнее об изменениях API](CHANGELOG.md).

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
| [UDP в TUN](proxy/tun/udp_fullcone.go) и [Freedom](proxy/freedom/tun_mapping.go) | Раздельная маршрутизация для каждого адресата с попоточным лимитом очереди и LRU-вытеснением; общий внешний UDP-сокет работает через единый демультиплексор без дублирования FD; `tun_android.go` проверяет FD и не закрывает дескриптор приложения. |
| [DNS](app/dns/negative_cache_test.go) | Пустой ответ без SOA и `SERVFAIL`/`REFUSED`/`FORMERR` не кэшируются на `DefaultTTL`; общий запрос ограничен по времени; DoH/QUIC/TCP/UDP освобождают ресурсы и сериализуют запись кэша при отмене; при запросе A и AAAA сохраняется действующее семейство. |
| [VLESS](proxy/vless/outbound), [Vision](proxy/proxy.go) и [REALITY](transport/internet/reality) | Отмена прерывает ожидание ретраев; `testpre` использует backoff, ожидание спроса и wall-clock проверку срока; синхронизация Vision с быстрым lock-free путём; закрытие сокета при ошибке TLS/REALITY. |
| [XHTTP](transport/internet/splithttp) | Работает поверх `common/http2` с сохранением `ConnectionState()` для ALPN и защитой от отмены лидера `ALPNTransport`. В `packet-up` учитываются активные загрузки при ротации XMUX, отключены редиректы 3xx, проверяются ответы сервера и освобождаются буферы при ошибке. |
| [Hysteria2](transport/internet/hysteria) и [mKCP](transport/internet/kcp) | Вызов `dialer.Close()` прерывает активный dial Hysteria2, сохраняя `draining`-потоки до успешной авторизации новой сессии; в mKCP синхронизированы чтение, буферы и дедлайны. |
| [gRPC](transport/internet/grpc) и [TLS](transport/internet/tls/config.go) | Отложенное подключение до первого RPC с проверками отмены; закрытие туннеля и пула без утечек; атомарное обновление TLS/OCSP-сертификатов с автоостановкой тикера. |
| [Ядро](core/runtime/instance.go), [логгер](app/log/log.go) и [тайм-ауты](common/signal/timer.go) | LIFO-стек глобальных `SystemDialer` и `logHandler` при `Close()` с сохранением `RestartLogger`, защита от повторного `Start()`, атомарный `filesystem.SetFileReader`, устойчивые `ActivityTimer`. |

## Сборка

Для версии 1.2.4 нужны Git и [Go 1.27.5](go.mod). Получите исходники стабильного выпуска и проверьте зависимости.

```sh
git clone --branch v1.2.4 --depth 1 https://github.com/chami-vpn/chami-core.git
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

| Платформа | Что проверено для 1.2.4 |
| --- | --- |
| Linux | Сборка для x86-64 и ARM64; `go vet` и пакетные/сквозные тесты с `-race` в CI по всем 39 изменённым пакетам (включая полный `./infra/conf`, `app/dns`, `app/router`, `common/buf`, `common/net`, `common/signal/pubsub`, `common/geodata`, `common/http2`, `splithttp`, `proxy/tun`, `proxy/freedom`, `grpc`, `hysteria`, `kcp`, Vision и Shadowsocks UDP) |
| macOS | Кросс-сборка для x86-64 и ARM64 и cross-OS `go vet` в CI; локальные тесты с `-race` на macOS ARM64 |
| Windows | Кросс-сборка для x86-64 и ARM64 и cross-OS `go vet` в CI |
| FreeBSD | Кросс-сборка для x86-64 и cross-OS `go vet` в CI |
| Android | Кросс-сборка `android/arm64` (`-checklinkname=0`) и cross-OS `go vet` в CI; локальные тесты `libv2ray` с `-race` и сборка `libv2ray.aar` по всем 4 ABI |

Ядро обрабатывает трафик, который передаёт ему система. Правило `direct` отправляет трафик напрямую. На Android до начала передачи через туннель возможны прямые запросы, даже если система уже сообщила о подключении. При смене сервера отдельные запросы TCP и UDP могут потребовать повтора.

[Результаты CI](https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml?query=branch%3Amain+event%3Apush) · [Локальные тесты](CONTRIBUTING.md#проверка) · [Условия проверки релиза](https://github.com/chami-vpn/chami-core/releases/tag/v1.2.4)

## Участие в проекте

[Сообщить об ошибке или предложить улучшение](https://github.com/chami-vpn/chami-core/issues/new/choose) · [Подготовить изменения](CONTRIBUTING.md) · [Правила сообщества](CODE_OF_CONDUCT.md)

При подозрении на утечку или обход маршрутизации [отправьте закрытый отчёт](https://github.com/chami-vpn/chami-core/security/advisories/new). Удалите из примеров ключи, адреса серверов и ссылки на подписки.

## Авторы и лицензия

<a href="LICENSE"><img alt="Лицензия" src="https://img.shields.io/badge/license-MPL_2.0-46516A?style=flat-square"></a>

В основе ChaMi Core — работа команды [Project X](https://github.com/XTLS) и участников [Xray-core](https://github.com/XTLS/Xray-core). Проект ведёт историю от [V2Ray](https://github.com/v2fly/v2ray-core).

Код распространяется по [Mozilla Public License 2.0](LICENSE). Для [Connect-IP](transport/internet/masque/connectip/LICENSE) и других сторонних компонентов действуют их собственные лицензии.
