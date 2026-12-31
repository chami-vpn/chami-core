<h1 align="center"><img src="docs/assets/chami-core-banner.png" alt="ChaMi Core" width="100%"></h1>

<p align="center">
  <a href="https://github.com/chami-vpn/chami-core/releases/tag/core-v26.12.22"><img alt="Chami-core v26.12.22" src="https://img.shields.io/badge/release-v26.12.22-5651E8?style=flat-square"></a>
  <a href="https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml?query=branch%3Amain+event%3Apush"><img alt="Проверки main" src="https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml/badge.svg?branch=main&amp;event=push"></a>
  <a href="go.mod"><img alt="Go 1.27.5" src="https://img.shields.io/badge/Go-1.27.5-087F99?style=flat-square"></a>
  <a href="LICENSE"><img alt="MPL 2.0" src="https://img.shields.io/badge/license-MPL_2.0-45536A?style=flat-square"></a>
</p>

<p align="center">
  <strong>Русский</strong> · <a href="README.en.md">English</a> &nbsp; | &nbsp; <a href="#сборка">Сборка</a> · <a href="#интеграция-в-go">Интеграция в Go</a> · <a href="CHANGELOG.md">Изменения</a> · <a href="SECURITY.md">Безопасность</a>
</p>

**ChaMi Core** — кроссплатформенное сетевое ядро на Go для встраивания в приложения и запуска из командной строки. Проект основан на стабильных выпусках [Xray-core](https://github.com/XTLS/Xray-core). В центре внимания — выбор маршрута для каждого пакета UDP, работа DNS после временных ошибок и восстановление соединений при смене сети или сервера.

**[Chami-core v26.12.22](https://github.com/chami-vpn/chami-core/releases/tag/core-v26.12.22)** · [База Xray-core v26.12.22](https://github.com/XTLS/Xray-core/releases/tag/v26.12.22) · [Отличия от Xray](https://github.com/chami-vpn/chami-core/compare/cb0b20ee851d7fd68a903756b0c6ae3cd6486349...core-v26.12.22)

> **Тег для Git и Go** — `core-v26.12.22`. Номер совпадает с версией Xray. Префикс `core-` позволяет Go получить исходники по тегу и сохранить путь импорта `github.com/xtls/xray-core`.

## Что меняется для клиента

| Область | Поведение |
| --- | --- |
| [UDP в TUN](proxy/tun/udp_fullcone.go) | Если приложение отправляет пакеты разным получателям через один сокет, каждый адрес назначения получает свой маршрут. При [прямом выходе](proxy/freedom/tun_mapping.go) по одному правилу можно сохранить общий исходный порт. |
| [DNS](app/dns/negative_cache_test.go) | После временной ошибки возможен быстрый повтор запроса. При частичном сбое A или AAAA успешный ответ другого семейства остаётся доступен. |
| [VLESS Vision](proxy/vless/outbound) и [REALITY](transport/internet/reality) | Отмена останавливает повторные попытки подключения. Если рукопожатие сорвалось, ядро закрывает сокет. |
| [XHTTP](transport/internet/splithttp) и [HTTP/2](common/http2) | При закрытии запросов учитываются активные потоки. Отмена одного запроса не прерывает согласование протокола для остальных клиентов. |
| [Hysteria2](transport/internet/hysteria) | Если старый путь перестал отвечать, новое подключение может открыть отдельную сессию. |
| [gRPC](transport/internet/grpc/encoding) и [mKCP](transport/internet/kcp) | При закрытии соединения разблокируются ожидающие операции. mKCP учитывает изменения срока ожидания во время чтения. |

[Полный список изменений и условия совместимости](CHANGELOG.md) · [Порядок обновления базы](CONTRIBUTING.md#обновление-базы-xray)

## Сборка

Выпуск распространяется в исходниках. Понадобятся Git и [Go 1.27.5](go.mod).

```sh
git clone --branch core-v26.12.22 --depth 1 https://github.com/chami-vpn/chami-core.git
cd chami-core
git describe --tags --exact-match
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

Команда `version` показывает базовую версию `Xray 26.12.22`. Точный выпуск форка определяйте по тегу Git. Для проверки своего файла конфигурации выполните `./chami-core run -test -c config.json`.

<details>
<summary><strong>Проверить сборку без подключения к сети</strong></summary>

В Linux и macOS передайте минимальную конфигурацию на стандартный ввод.

```sh
printf '%s\n' '{"outbounds":[{"protocol":"freedom","settings":{"firewall":[{"action":"block"}]}}]}' |
  ./chami-core run -test -format json -c stdin:
```

Сообщение `Configuration OK.` подтверждает, что ядро принимает конфигурацию. Проверка не открывает соединение с сервером.

</details>

## Интеграция в Go

Если приложение уже использует `github.com/xtls/xray-core`, выполните команды в каталоге главного модуля. Путь импорта остаётся прежним.

```sh
go mod edit -replace=github.com/xtls/xray-core=github.com/chami-vpn/chami-core@core-v26.12.22
go mod tidy
go list -m github.com/xtls/xray-core
go mod verify
```

Go запишет в `go.mod` псевдоверсию. В выводе `go list` проверьте, что замена указывает на `github.com/chami-vpn/chami-core`, а суффикс совпадает с первыми 12 символами коммита выпуска. Сохраните `go.mod` и `go.sum` в своём проекте для повторной сборки.

- [Проверка JSON](infra/conf/serial/loader.go) доступна через `ValidateJSONConfig` без изменения переменных окружения процесса.
- [Чтение ресурсов](common/platform/filesystem/file.go) можно передать приложению через `SetFileReader`.
- Для [вложенных профилей](infra/conf/nested_outbound_test.go) поддерживаются `settings.vnext` и `settings.servers` с одним сервером. Для нескольких серверов создайте отдельные исходящие подключения.

> Если в правилах есть `routing.rules[].userLevel`, прочитайте [примечания к переходу](CHANGELOG.md#совместимость) до обновления. В этой базе уровень пользователя не участвует в выборе маршрута.

## Проверки и участие

[GitHub Actions](.github/workflows/core-ci.yml) проверяет код с детектором гонок Go на Linux и собирает консольное ядро для Linux, Windows и macOS на amd64 и arm64, Android на arm64 и FreeBSD на amd64. Кросс-сборка подтверждает компиляцию. Проверки на устройстве проводятся отдельно.

Ядро обрабатывает трафик, который ему передаёт система. Правило `direct` разрешает прямое соединение. До установки туннеля трафик может идти через исходную сеть. Во время обрыва часть запросов может потребовать повтора.

[Проверить изменения локально](CONTRIBUTING.md#проверка) · [Сообщить об ошибке](https://github.com/chami-vpn/chami-core/issues/new/choose) · [Сообщить об уязвимости](SECURITY.md)

---

В основе проекта — работа команды [Project X](https://github.com/XTLS) и участников [Xray-core](https://github.com/XTLS/Xray-core) и [V2Ray](https://github.com/v2fly/v2ray-core). Код распространяется по [Mozilla Public License 2.0](LICENSE). Для [Connect-IP](transport/internet/masque/connectip/LICENSE) и других сторонних компонентов действуют их собственные лицензии.
