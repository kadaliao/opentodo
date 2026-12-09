# MyGo 版（`mygo/`）

Windows、Linux、Android 的客户端，用 [MyGo](https://github.com/egoist/mygo)（Go 写的跨平台框架，界面由它自己在 GPU 上画）做。苹果平台仍然是 Swift 版（`apple/`）。

这一版的行为照 Swift 版：数据库结构、同步格式、每条规则都一样，三个客户端可以同时连一个账号。**规格是 Swift 版的代码和测试**（`apple/OpenTodoKit/`），不是 Flutter 版。

开始于 2026-12-09。

## 1. 结构

```
mygo/
  main.go                入口：开主窗口
  mygo.json              应用名、包名、版本（Android 包名 com.liaoxingyi.opentodo，其余平台 com.liaoxingyi.opentodo.mygo）
  resources/icon.png     图标（和 Swift 版同一张）
  internal/domain/       规则，纯函数：照 OpenTodoDomain 逐个文件移植，不引用 MyGo
  internal/data/         数据库、仓库、codec、同步引擎：照 OpenTodoData 移植，不引用 MyGo
  internal/ui/           界面（MyGo 的原生 UI）
```

`domain` 和 `data` 不引用 MyGo：框架还在测试版、改动很频繁，规则和数据要能脱离它单独编、单独测。

## 2. 命令

```sh
cd mygo
go vet ./... && go test ./...                 # 改完都要跑
go tool mygo dev                              # 在这台 Mac 上开着看（改了自动重启）
go tool mygo build -platform windows/amd64,linux/amd64 -skip-installer
go tool mygo build -platform android/arm64    # 要 Android SDK 和 NDK
```

桌面三个平台在 Mac 上直接交叉编译，不需要 Windows 或 Linux 机器。

## 3. 移植约定

每个 Go 文件对应一个 Swift 文件，文件头注明来源；声明的顺序、注释、测试用例都照着来，方便以后 Swift 版改了规则时对着改。

- **包**：`domain` 是一个平铺的包（`package domain`），文件名是 Swift 文件名的小写蛇形（`QuickAddParser.swift` → `quick_add_parser.go`），测试是 `_test.go`。
- **测试**：`apple/OpenTodoKit/Tests/` 里对应的测试一条不落地搬过来，用标准库 `testing`，不引第三方测试库。Swift 测试的名字写在 Go 测试名或注释里。
- **命名**：导出的名字按 Go 的习惯（`dueDate` → `DueDate`，`TodoTask` → `Task`）。枚举是带类型的整数常量，数值和 Swift 的 `rawValue` 一样（这些数存在库里、走同步）。
- **可空值**：Swift 的 `T?` 写成 `Opt[T]`（`domain/opt.go`：`Some(v)`、`None[T]()`、`.OK`、`.V`），不用指针。这样结构体能用 `==` 比较，测试好写；`0` 和“没有”也分得清（`dueTime` 的 0 是零点）。
- **数字**：毫秒时间戳一律 `int64`（Android 还有 32 位的 ABI，`int` 不够）；别的整数用 `int`。
- **时间**：`domain` 里不调 `time.Now()`，不碰时区，“今天”“现在”都由调用方传进来（`Day`、`LocalDateTime`），和 Swift 版一样。
- **错误**：Swift 的 `throws` 写成返回 `error`。
- **文字**：界面上的中文和 Swift 版一字不差。注释用英文（和 Swift 版一致）。
- **字符串位置**：Swift 按字符（字素）数，Go 的字符串是字节。给界面用的位置（快速添加的高亮、搜索标黄）用**字节偏移**，注释里写明。
- **正则**：Go 的 `regexp` 是 RE2，没有前后向断言；Swift 里用到的要改写成等价的写法，测试照样要过。
- **依赖**：`domain` 只用标准库。`data` 用 `database/sql` 加 `modernc.org/sqlite`（纯 Go，桌面和 Android 都验证过；用它而不是 MyGo 的 SQLite 插件，是因为插件只有批量事务，同步引擎要在一个事务里先读后写）。
- **格式**：`gofmt`，`go vet ./...` 没有警告。

### 地基怎么用（`internal/domain`，移植别的文件前先读这几个文件的开头）

- `opt.go`：`Opt[T]`。Swift 的可空值不管是字段、参数还是返回值都写成它，不用指针，也不用 `(T, bool)`。Swift 里默认是 `nil` 的参数要明写：`DueLabel(day, Some(540), today, None[int]())`。
- `day.go`：`Day`（儒略日，`type Day int`）和 `LocalDateTime`（分钟，`type LocalDateTime int64`）都是整数类型，能直接 `==`、`<`、加常数、当 map 的键。文件头有 Swift 写法到 Go 写法的对照表。
- `models.go`：记录和枚举。`TodoTask` 叫 `Task`；字段用 Go 的缩写习惯（`ID`、`ListID`）。Swift 默认值不是零值的（`dirty = true`、收集箱、`rule = "{}"`）用 `NewTask(id)` 这类构造函数。`Task` 里有切片，比较用 `Equal`，别的记录直接 `==`。枚举读库、读同步数据时用 `TaskStatusOf`、`ClampPriority`、`RepeatFromOf`（不认识的数按 Swift 的规则落到默认值）。
- `json_value.go`、`json_extras.go`：保持键顺序的 JSON 值（`ParseJSON`、`JSONFields`、`v.Get("a")`、`v.StringValue()`…）。不要让它过 `encoding/json`（会转义 `<>&`，字节就变了），用它自己的 `Encoded()`。
- `characters.go`：按“用户看到的字符”（字素）数数和截取，和 Swift 的 `String` 一致；要照 Swift 的 `count`、`prefix` 时用它。

## 4. 数据

- 表结构和 Swift 版的 `Schema.swift` 一字不差（schema 8），`PRAGMA user_version` 一样。以后加表加列：两边一起加，版本加一、写迁移。
- 要同步的字段改动，三个 codec 都要改：Swift（`Codec.swift`）、Flutter（`codec.dart`）、这里（`internal/data/codec.go`），读的一侧给默认值。
- 同步引擎先应用拉回的记录，再标记推送成功，顺序不能反。
- 数据库文件在系统给应用的数据目录里（MyGo 的 `PathUserData`）。在 Mac 上开发时用的是 `com.liaoxingyi.opentodo.mygo` 自己的目录，碰不到 Swift 版的数据。
- 测试用内存数据库或临时文件。

## 5. 平台上要另做的

MyGo 目前没有的，要用原生模块（Kotlin）或者换办法：

| 功能 | 现状 | 打算 |
|---|---|---|
| 定时提醒（Android） | MyGo 的通知只能立即弹 | Kotlin 写的插件，用 AlarmManager，见下面“Android 上应用没运行时的提醒” |
| 通知上的“完成”“稍后提醒” | 没有 | Android 在插件里做；Windows / Linux 先不做 |
| 定时提醒（Windows / Linux） | 同上 | 数据层的 `TimerReminderBackend`（`reminder_timer_backend.go`）：应用开着时计时器到点弹（常驻托盘）；待发的存在 `key_values`，应用没开、电脑睡着时到期的，下次启动或醒来时补弹一次（只补 12 小时以内的）。应用层还没接 |
| 专注结束的通知 | 同上 | `TimerFocusEndNotifier`（`focus_end_notifier.go`），同样靠计时器 |
| Android 桌面小组件 | 没有 | 原生模块，后做 |
| 系统符号图标（`sf:<名字>`） | SF Symbols 只能在苹果平台用 | 对应到一套开源图标，对应不上的用通用图标 |

### Android 上应用没运行时的提醒（打算，还没做）

照 MyGo v1.0.0-beta.9 自带的文档（`docs/native-modules.md`、`docs/mobile/plugins.md`、`docs/mobile/README.md`、`docs/native.md`、`docs/configuration.md`）核对过的：

- MyGo 的通知只能立即弹，没有定时、没有按钮；点击经 `App.OnNotificationClick(id)` 回来（在 `Run` 之前登记，启动应用的那一下也收得到）。
- 原生代码有两种写法：类型化的原生模块（`//mygo:native` 的 Go 接口，`kotlin/` 下的 Android 库实现，`Native.context` 是应用的 Context），和 JSON 插件（`mygo-plugin.json` 的 `mobile.android`：`sources`、`class`、`permissions`、`dependencies`，还有 `application`：往清单的 `<application>` 里加元素；Go 用 `mygo.Native("<id>").Call(ctx, 方法, 参数, nil)` 调，Kotlin 用 `PluginHost.emit` 发事件、`requestPermissions` 申请权限）。**只有 JSON 插件的文档写了怎么往清单里加组件**，`BroadcastReceiver` 必须登记在清单里，所以用 JSON 插件。
- `android.permissions`（`mygo.config`）在 INTERNET 和通知之外再声明清单权限。
- 进后台是 `Power.OnSuspend`，回来是 `"resume"` 和 `App.OnActivate`；系统可能在后台把应用结束掉。官方 `background` 插件（WorkManager）能在应用没开时“由系统找时间”跑 Go 代码，不准时，不能代替闹钟。

做法：

1. Go 侧写一个 `ReminderBackend`，每个方法转成插件调用。`ReminderController` 交下来的 `ScheduledReminder` 就是 Kotlin 要的全部：`id`（31 位，直接当通知 id 和 PendingIntent 的 requestCode）、`at`（毫秒时刻，交给 `setExactAndAllowWhileIdle(RTC_WAKEUP, …)`，没有精确闹钟权限时用 `setAndAllowWhileIdle`，会晚几分钟）、`title`、`body`（文字已按 Swift 版定好，Kotlin 不拼）、`kind`、`taskId`。另外交：按钮标题 `ReminderDoneTitle`、`ReminderSnoozeTitle`，分组 `ReminderThreadFor(kind)`，稍后提醒的分钟数（`AppSettings.SnoozeMinutes`，改了要再交），宽限 `DefaultReminderGrace`。`Pending` 由 Kotlin 从自己存的表里读。
2. Kotlin 把待发列表存进 SharedPreferences（闹钟在重启后全丢，要靠它重排）。到点的 receiver：从表里删掉这条，`NotificationManager.notify(id, …)` 弹出；任务的通知带“完成”“稍后提醒”两个按钮，习惯、倒数日、周回顾的不带。点通知本身打开应用，带上 `ReminderNotificationID` 格式的 id。
3. receiver 里跑不了 Go（文档没说 receiver 被系统拉起时 Go 运行时会不会跟着起来），所以按钮和点击都先记进一个队列：“完成”记下并收起通知；“稍后提醒”记下，同时 Kotlin 自己按交下来的分钟数再排一个闹钟。应用下次运行时，**在 `ReminderController.Start` 之前**经插件取走队列：稍后提醒写进 `Snoozes.Put`（不写的话控制器会把那个闹钟当多余的取消），“完成”走 `ReminderController.Handle` 或 `RunReminderAction`，点击用 `ReminderResponseForNotification` 转成打开的响应。
4. 开机：清单里登记 `BOOT_COMPLETED` 的 receiver（`android.permissions` 加 `RECEIVE_BOOT_COMPLETED`，精确闹钟再加 `SCHEDULE_EXACT_ALARM`），从表里把闹钟全部重排；开机时已经过点的，和桌面一样只补弹 12 小时以内的、每条一次，更早的丢掉。时区变了要等应用下次运行重排（和 Swift 版一样，`at` 是时刻）。
5. 已知限制和 Swift 版、Flutter 版一样：任务在别的设备上完成后，这台要等应用运行、同步之后才取消它的提醒。

动手前先在模拟器上试两件文档没写的事：插件的 `application` 能不能放 `<receiver>`（文档的例子是 `<service>`），以及 MyGo 的 `App.OnNotificationClick` 收不收得到 Kotlin 自己弹的通知的点击（收得到就不用经队列）。

## 6. 做到哪了

| 阶段 | 状态 | 内容 |
|---|---|---|
| 骨架 | 完成 | 目录、能开窗口、四个平台能编 |
| 领域：日期和模型 | 完成 | `Day`、`Dates`、`Models`、`JSONValue`、`ListIcon`、`Modules`、`TaskDefaults`，加上 `Opt`、按字素数字符的 `characters.go` |
| 领域：重复、提醒、快速添加 | 完成 | 农历、节假日、重复规则（含艾宾浩斯）、提醒、快速添加；和 Swift 版在 40 万行生成的用例上逐行比过，输出一样 |
| 领域：拼音、搜索、过滤器、排序 | 完成 | 拼音表由 `pinyin_table_test.go` 从 Swift 源文件生成并每次核对 |
| 领域：视图、日历、时间线 | 完成 | `views.go`、`timeline.go`、`calendar*.go`；各自和编译后的 Swift 代码在生成的用例上逐行比过（视图 478 万行、日历 157 万行），输出一样 |
| 领域：效率模块、统计 | 未开始 | |
| 数据：库 | 完成 | 建表、迁移、读写事务、`key_values` |
| 数据：codec、同步 | 完成 | 记录和表的映射、codec、账号、令牌存储（接口，系统钥匙串由应用层给）、同步引擎；集成测试对着本地编出来的服务端跑 |
| 数据：仓库（任务、效率） | 未开始 | |
| 界面：外壳 | 完成（演示数据） | 主题、Lucide 图标、侧栏、任务列表、任务详情、宽屏三栏 / 中屏两栏 / 手机单栏；组件吃的是 `viewmodel.go` 里的普通结构体，还没接真数据 |
| 界面：任务接真数据 | 未开始 | |
| 界面：日历、看板、时间线 | 未开始 | |
| 界面：效率模块、设置、账号 | 未开始 | |
| AI 助手 | 未开始 | |
| 提醒：数据层 | 完成 | `ReminderBackend`（加测试用的 `MemoryReminderBackend`）、`ReminderScheduler`、`ReminderController`、`ReminderActions`（稍后提醒、完成、`RunReminderAction`）；没有定时能力的平台用 `TimerReminderBackend`，专注结束用 `TimerFocusEndNotifier`。`ReminderTests.swift` 18 条全移植，计时器另有测试（假时钟，不睡） |
| 提醒（应用层）、托盘、全局快捷键 | 未开始 | |
| 打包发布 | 未开始 | |

## 7. 踩过的坑

- 写 Go 源码时，字符串里的 `\uXXXX` 转义可能被写文件的工具直接换成那个字符（有一次还换错了）。要保留转义就用脚本写那几行，写完 `grep` 核对。

- Android 上输入法还在组合的词不在输入框的值里：输入 “buy milk” 后直接点按钮，只拿到 “buy”（2026-12-09 在模拟器上用 adb 输入看到的）。提交前要先结束组合。
- Linux 的包要求 GTK 4.14 以上（Ubuntu 22.04、Debian 12 自带的不够）。
- MyGo 更新很勤，常有破坏性改动：版本钉在 `go.mod` 里，升级单独做、升完全部重测。
