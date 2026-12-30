# OpenTodo

[![Listed on Awesome MyGo](https://awesomemygo.dev/badge.svg)](https://awesomemygo.dev/apps/opentodo)

开源的多端待办清单，Go 写的同步服务可以[自己部署](docs/self-hosting.md)。客户端连同一个账号、用同一种数据：

- **苹果平台（macOS、iOS / iPadOS）用 Swift 原生客户端**（`apple/`），界面用系统自带的组件，像系统的提醒事项和日历。
- **Windows、Linux、Android 用 MyGo 客户端**（`mygo/`），Go 写的，行为照 Swift 版。
- **Flutter 客户端**（`app/`）是最早的一版，现在只留着当参考。

> 早期开发中。Swift 版和 MyGo 版的功能基本一样；Mac 的菜单栏、Siri、分享扩展和 AI 助手的语音输入只在苹果平台上有，桌面小组件在苹果平台和 Android 上有。见[路线图](docs/roadmap.md)。

## 下载

网站：<https://kadaliao.github.io/opentodo/>

macOS 版（macOS 26 起，Apple 芯片和 Intel 都能用）：

```sh
brew install --cask kadaliao/tap/opentodo
```

也可以在[发布页](https://github.com/kadaliao/opentodo/releases)下载 DMG，把 OpenTodo 拖进“应用程序”。安装包用 Developer ID 签名并经过苹果公证，每一版的改动见[更新记录](CHANGELOG.md)。iOS / iPadOS 版目前要自己编（见下面“开发”）。

| 平台 | 要求 | 安装包 | 更新 |
|---|---|---|---|
| macOS | macOS 26 起 | DMG（签名、公证）、Homebrew | 应用里自动更新（0.9.0 和更早的版本要先手动升级一次） |
| iOS / iPadOS | — | 目前要自己编 | — |
| Windows | Windows 10、11，64 位 | 安装程序（装给当前用户，不要管理员）、免安装版 zip | 应用里自动更新 |
| Linux | x86-64，GTK 4.14 起 | `.deb`、`.rpm`、`.tar.gz`（带 `install.sh`）、AUR 的 PKGBUILD | 应用里自动更新（`.deb` / `.rpm` 要输管理员密码，0.10.0 和更早的版本要先手动升级一次）；AUR 的包由包管理器更新 |
| Android | Android 8 起 | APK（arm64-v8a 和 armeabi-v7a 各一个） | 应用里自动更新（0.10.0 和更早的版本要先手动装一次新的 APK） |

Windows、Linux、Android 版从 0.8.0 起在[发布页](https://github.com/kadaliao/opentodo/releases)里。哪边没有改动就不跟着发，所以 DMG 和这几个平台的安装包不一定在同一版里：DMG 在标着 Latest 的那一版，网站的下载区会给每个平台找带着它安装包的最新一版。Windows 的安装包暂时没有代码签名，第一次打开时 SmartScreen 会提示，点“更多信息”再点“仍要运行”。

## 功能

- 智能清单：今天（含已过期）、明天、最近 7 天、收集箱、已完成、垃圾桶
- 自建清单、标签、优先级、子任务、备注
- 分组和看板：清单里可以分组，拖动排序、拖到别的分组，分组本身也能拖着换位置；每个清单可以用列表或看板显示，按自定义、时间、标题（按拼音，中英文一起排）或优先级排序；任务可以置顶；在“今天”“最近7天”里把任务拖到别的日子就改了日期，没有任务的日子也能拖进去
- 快速添加时识别中文日期：输入“明天下午3点开会 #工作 !高”，自动拆出日期、时间、标签和优先级，边输入边高亮；“每周一9点例会”“每月15号还信用卡”会设成重复任务
- 提醒：准时、提前几分钟到几天，可以设多个；到点由系统弹出通知，应用没开着也会提醒；通知上可以直接“完成”或“稍后提醒”
- 时间段：任务可以有开始和结束（“下午3点到5点”），也可以跨几天；日历里按时长显示，拖下边缘改结束时间
- 重复任务：每天、每周几、每月几号或第几个周几、每年、工作日、自定义间隔和结束条件；可以按到期日期或完成日期算下一次；法定工作日（跳过节假日、调休上班照常）和农历每年 / 每月
- 日历：月、周、3 天、日、日程；拖动任务改日期和时间，点空白处新建，按住拖（手机上长按再拖）拖出一段时间来新建；手机上左右划换日期；重复任务会显示以后的日期；标农历、节日和法定节假日的休 / 班
- 多选：电脑上 ⌘ / Shift 点选、⌘A 全选，手机上长按菜单里进“多选”；一起改日期、优先级、清单、标签，一起完成或删除（可撤销），也可以一起拖到别的分组或别的日子
- 搜索：在任务标题、描述、子任务和标签里找，也能找清单、标签和过滤器，命中的词标黄；标题和名字可以用拼音或首字母找（“zhoubao”“zb”都能找到“周报”）；电脑上 ⌘F / Ctrl+F，方向键选、回车打开
- 过滤器：按清单、标签、日期、优先级、内容把任务筛到一起，比如“本周的高优先级工作”；高级模式可以“不包含”、可以“满足任一”；跟着账号同步
- 设置：新任务的默认提醒、时间段默认时长、稍后提醒的时长
- 本地优先：没有网络也能用，联网后自动增量同步；冲突时较新的修改胜出
- 拖到侧栏（Swift 版）：任务拖到清单就移过去，拖到“今天”“明天”改日期，拖到标签加标签，拖到“已完成”“垃圾桶”就完成或删除；子任务也能拖动排序
- 清单图标（Swift 版）：两百多个系统符号和两百多个 emoji，也可以自己输入一两个字；清单可以选颜色
- AI 助手（Swift 版）：打一句字或按住说一句（“明天下午3点和设计组开会 #工作，周五前交水电费”），它建任务、改日期、整理清单，也能打卡习惯、开始专注、回答“这周完成了多少”；做了什么都列在卡片上，可以一行一行撤回。Mac 上 ⌘K 或全局快捷键，iPhone 上标签栏上方的“问点什么…”。经 OpenTodo 服务器用（每天有免费次数），或者在设置里填自己的 OpenAI 兼容服务；只在使用时把相关的任务发给模型，服务器不保存内容
- 外部 agent（Mac、Windows、Linux）：在设置里打开后，这台电脑上的 Claude Code、Codex、Cursor 等可以通过 MCP 查任务、帮你整理；默认关着，打开后默认只读，见[外部 agent（MCP）](docs/mcp.md)
- 今日计划和回顾（Swift 版）：“今天”顶上一张卡片说今天几件、过期几件、平时一天完成几件，“帮我排一下”在本机按规则挑出今天做哪几件、排不下的挪到哪天；回顾页看本周 / 上周 / 本月 / 上月完成了多少、按时完成率、专注时长和一直拖着的任务，“让 AI 看看”给三条“问题：怎么做”。另外有“拆成子任务”、菜单栏的“下一步做什么”、收集箱里猜清单和标签（在本机猜）
- 效率模块（Swift 版）：番茄专注（计时、记录、统计）、习惯打卡（连续天数、月历）、倒数纪念日（农历、生日岁数）、四象限；用不上的可以在设置里单独关掉，数据保留
- 桌面小组件（iPhone、iPad、Mac、Android）：今天、快速添加、倒数日、习惯、专注
- 系统集成（Swift 版）：macOS 菜单栏小窗和全局快捷键快速添加、分享扩展、快捷指令、Spotlight；对 Siri 说“用 OpenTodo 记一下”，控制中心和锁屏的“和 OpenTodo 说”按钮

## 技术栈

| 目录 | 内容 |
|---|---|
| `apple/` | Swift 原生客户端（macOS、iOS / iPadOS），SwiftUI + GRDB（SQLite），XcodeGen 生成工程 |
| `mygo/` | MyGo 客户端（Windows、Linux、Android），Go + MyGo，SQLite；打包和发布见 [docs/mygo.md](docs/mygo.md) |
| `app/` | Flutter 客户端（最早的一版，只留着当参考），drift（SQLite）+ Riverpod |
| `server/` | Go 同步服务和 AI 转发，SQLite，单个可执行文件 |
| `site/` | 产品网站，纯静态页面；截图用 `site/scripts/images.sh` 从演示数据生成 |
| `docs/` | [开发文档](docs/development.md)、[Swift 版](docs/apple.md)、[架构](docs/architecture.md)、[自己部署同步服务](docs/self-hosting.md)、[外部 agent（MCP）](docs/mcp.md)、[路线图](docs/roadmap.md) |

## 开发

Swift 版需要 Xcode 27（macOS 26 / iOS 26 SDK）和 XcodeGen；Flutter 版需要 Flutter 3.50+（Dart 3.14）；同步服务和两个客户端的同步集成测试需要 Go 1.27+。

```sh
# Swift 客户端（在 apple/ 下）
(cd OpenTodoKit && swift build && swift test)   # 逻辑、数据、同步、界面模型的测试
./scripts/build.sh macos                        # 生成工程并编 macOS 调试版
./scripts/build.sh ios                          # iOS 模拟器调试版
open .derived/Build/Products/Debug/OpenTodo.app # 调试版用自己的包名和数据库，不碰正式数据
./scripts/shot.sh macos smart:today shot.png    # 用演示数据打开某个界面并截图

# Flutter 客户端（在 app/ 下）
flutter pub get
dart run build_runner build      # 改了 lib/data/db.dart 的表结构后重新生成代码
flutter analyze
flutter test                     # 同步集成测试会编译并启动一个服务端；没装 Go 时跳过
flutter run -d macos

# 同步服务（在 server/ 下）
go test ./...
go run ./cmd/opentodo-server     # 监听 127.0.0.1:8686，数据在 data/opentodo.db
```

客户端默认连官方同步服务 `https://todo.liaoxingyi.com`。用自己的服务时，在登录框的“服务器”里填地址，比如本地的 `http://127.0.0.1:8686`。

自己部署同步服务（Docker 或直接运行）的步骤见[自己部署同步服务](docs/self-hosting.md)。AI 助手经服务器用时，要在服务器上配好模型的密钥（OpenAI 兼容的接口，默认 DeepSeek，见[架构](docs/architecture.md#ai-转发swift-版的-ai-助手用)）；不配的话 AI 转发是关着的，客户端仍然可以在设置里填自己的服务。

## 许可证

[AGPL-3.0](LICENSE)。可以自由使用、修改和分发；如果把修改后的版本作为网络服务提供给别人，也要公开相应的源代码。

Copyright © 2026 Kada Liao
