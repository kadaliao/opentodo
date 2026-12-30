# Swift 原生版（苹果平台）

2026-11-26 起，苹果平台（macOS、iOS）的客户端改用 Swift 原生重写，代码在 `apple/`。Flutter 版（`app/`）留在仓库里：它是这次重写的**规格**（每个功能照它的行为做，测试照它的测试移植），以后做别的平台时也还要用。服务端（`server/`）和同步协议不变，两个客户端可以同时连同一个账号。

为什么重写：Flutter 画出来的界面不像苹果自己的应用。所以这一版的界面原则是**用系统自带的东西**，看起来、用起来像系统自带的提醒事项和日历，而不是把 Material 的布局搬过来。功能和数据逻辑照 Flutter 版，界面按苹果的习惯重新设计。

## 1. 目录

```
apple/
  project.yml               XcodeGen 的工程描述；OpenTodo.xcodeproj 是生成的，不进仓库
  App/                      应用外壳：@main、Info.plist、图标、entitlements、App Shortcuts、Siri 的“记一下”（很薄，逻辑都在包里）
  Widgets/  ShareExtension/ 小组件扩展、分享扩展（第 9 节）
  Intents/                  App Intents，应用和小组件扩展都编进去
  Extensions/               扩展的 entitlements
  OpenTodoKit/              Swift 包，六个库
    Sources/OpenTodoDomain/ 纯逻辑，只依赖 Foundation：数据模型（Models.swift）、Day / LocalDateTime（Day.swift）、
                            日期工具（Dates.swift）、农历、节假日、重复、提醒、快速添加、过滤器、搜索、视图分组、排序、日历、时间线
    Sources/OpenTodoData/   GRDB（SQLite）：数据库和迁移、TaskRepo / EfficiencyRepo（所有写操作的入口）、TaskData（界面读的快照）、
                            本机设置、同步（codec / 引擎 / 账号 / SyncController）、提醒调度、AppServices（启动器）
    Sources/OpenTodoUI/     SwiftUI，按功能分目录（第 7 节）：App/（根视图、DebugLaunch、Snapshot）、Model/（AppModel 和子模型）、
                            Shell/（外壳、对话框、菜单命令）、Components/、Tasks/、Schedule/、Batch/、Search/、Filters/、
                            Board/、Drag/、Timeline/、Calendar/、Efficiency/、Settings/、Account/、System/
    Sources/OpenTodoSystem/ 应用和扩展共用的系统集成部分：应用链接、小组件内容、扩展写库、分享转任务、全局快捷键的值
    Sources/OpenTodoAssistant/ AI 助手：模型客户端、工具、执行、撤销、会话循环（第 10 节），不含界面（界面在 OpenTodoUI/Assistant/）
    Sources/OpenTodoUpdates/ Mac 版自动更新（Sparkle，第 9 节）；iOS 上是空的
    Tests/                  每个库一个测试目标（Swift Testing）：OpenTodoDomainTests / OpenTodoDataTests / OpenTodoUITests / OpenTodoSystemTests / OpenTodoAssistantTests
  UITestsIOS/               iOS 的 XCUITest（在模拟器里点界面）
  scripts/                  generate.sh、build.sh、shot.sh（还有 shot.sh 用的 windowid.swift）、make_icon.swift（应用图标）、release.sh（发布，第 9 节；它用的 sign-sparkle.sh、update-key.swift）、ai-eval.sh（AI 助手评测，第 10 节）
  .derived/                 build.sh 的 DerivedData 和日志，不进仓库
```

对应关系：`app/lib/domain/*.dart` → `OpenTodoDomain`；`app/lib/data`、`app/lib/sync`、`app/lib/notify` 里和界面无关的部分 → `OpenTodoData`；`app/lib/state`、`app/lib/ui` → `OpenTodoUI`。移植时文件名跟着 Dart 的走（`recurrence.dart` → `Recurrence.swift`），好对照。

## 2. 技术选择

- **Swift 6 语言模式**，严格并发检查。最低系统 **macOS 26 / iOS 26**，用 Xcode 27 编。包是 `swift-tools-version: 6.2`；所有目标开了 `NonisolatedNonsendingByDefault` 和 `InferIsolatedConformances`，`OpenTodoUI`（和它的测试）默认隔离在 `MainActor`（`defaultIsolation`），Domain 和 Data 不是。
- - 模拟器的命令都加超时（`perl -e 'alarm 120; exec @ARGV' xcrun simctl …`），一次只跑一条。几个模拟器同时开、再加上编译时，机器负载上到几百到上千，`simctl boot` 停在 Booting、`launch` / `io screenshot` / `shutdown` 都不返回；只开一个、别人不编译时，boot 6 秒、launch 和截图各 10 秒左右。
- `coreaudiod` 会被不停发声的进程（比如终端的音效插件）拖垮：攒下几千个线程、几百个没释放的防休眠占用（`pmset -g assertions` 能看到），负载数字从此降不下来，模拟器启动越来越慢；占用满了以后 `xcodebuild test` 直接报 “Failed to prevent system sleep during UI testing”，界面测试跑不起来。关掉那个插件不够，要 `sudo killall coreaudiod`（系统会自己重启它）。
- 新建的模拟器第一次弹出键盘会盖一层“滑动输入”的教程，截图里键盘位置全被挡住。新建后先写 `xcrun simctl spawn <udid> defaults write com.apple.keyboard.preferences DidShowContinuousPathIntroduction -bool true`，再重启一次模拟器。
- 想看应用里的值又截不到时，在代码里临时 `NSLog("%@", "QADBG …")`，跑完用 `xcrun simctl spawn <udid> log show --last 30s --predicate 'process == "OpenTodo"'` 读（`print` 在 `simctl launch --console` 下有缓冲，被杀掉时什么也看不到），看完删掉。

**SwiftUI**，一个多平台应用目标（macOS + iOS）。只在 SwiftUI 做不到时才用 AppKit / UIKit，包在很小的桥接里。
- **GRDB 7**（SwiftPM 从 github.com/groue/GRDB.swift 取，`Package.resolved` 进仓库）读写 SQLite。界面用 `ValueObservation` 订阅数据库。
- **Sparkle**（只有 macOS 版链接）做自动更新。理由：沙盒应用替换自己要经一个沙盒外的安装器，还要验签名、做增量包、出错能退回，自己写容易出安全问题；它是 Mac 上的通行做法，带简体中文。
- **XcodeGen** 生成工程：改 `project.yml`，不手改工程文件。
- **Swift Testing**（`import Testing`）写测试。
- 界面文字直接写中文（开发语言 zh-Hans），和 Flutter 版一样，暂不做多语言。
- 不引入别的第三方库，除非先在本文档里写明理由。

## 3. 数据和兼容（不能破坏的约定）

- **数据库结构和 Flutter 版（drift，schema 7）完全一样**：表名、列名、类型、默认值都照 `app/lib/data/db.dart` 生成的结果（`task_lists`、`tasks`、`checklist_items`、`task_filters`、`list_sections`、`key_values`，列名是下划线小写）。正式版和 Flutter 版用同一个包名 `com.liaoxingyi.opentodo`，装上 Swift 版直接接着用原来的数据：数据库现在放在 App Group 容器里（应用和扩展共用，第 9 节），第一次启动时把 Flutter 版位置（macOS：`Application Support/com.liaoxingyi.opentodo/opentodo.sqlite`；iOS：`Library/Application Support/opentodo.sqlite`）的库复制进去，老文件留着；Swift 版第一次打开 Flutter 的库时还会在旁边留一份 `opentodo.sqlite.before-swift`。
- 版本号继续用 `PRAGMA user_version`：7 及以前是 Flutter 版的迁移（Swift 版也要能从 1–6 升上来，照 `db.dart` 的 `onUpgrade`），8 起是 Swift 版加的（schema 8 效率模块，schema 9 任务附件，schema 10 工作记录；附件文件按内容哈希存在 App Group 容器里数据库旁的 `attachments/` 目录）。加表、加列的规矩和以前一样：版本加一、写迁移、不能删库重建。
- **`key_values` 里的 JSON 格式也照旧**（设置、每个视图的分组和排序、日历和时间线的选项、稍后提醒、种子数据 ID），键名见 `app/lib/data/keys.dart`。读不出来或字段不认识时用默认值。
- **同步的网络格式逐字段照 `app/lib/sync/codec.dart`**，读的一侧给默认值。同步引擎先应用拉回的记录、再标记推送成功。新加一种要同步的数据时，先部署服务端。
- **调试版用另一个包名 `com.liaoxingyi.opentodo.dev`**，碰不到正式数据。测试和截图用的数据库放临时目录。
- 模型类型放在 `OpenTodoDomain/Models.swift`（纯结构体，`Sendable`、`Hashable`、`Codable`、`Identifiable`）：`TodoTask`（不叫 `Task`，避开并发库的 `Task`）、`TaskList`、`ChecklistItem`、`ListSection`、`TaskFilter`，还有 `inboxListId`。字段名就是 Dart 的驼峰名；时间戳是毫秒 `Int`，`sortOrder` 是 `Double`，`tags` 是 `[String]`，`reminders` 是 `[Int]`，`TodoTask.dueDate` 是 `Day?`；`status` / `priority` / `repeatFrom` 是 `TaskStatus` / `Priority` / `RepeatFrom` 枚举（原始值和 Dart 的数字一样，读到不认识的数字回落到默认值）。每个初始化方法的参数都有默认值，测试只写关心的字段。GRDB 的读写协议在 `OpenTodoData` 里用扩展加。
- 日期（`Day.swift` 文件头有完整用法）：`Day` 是纯的日历日期（存儒略日，对应数据库里的 `YYYY-MM-DD`），`LocalDateTime` 是 `Day` 加当天的分钟数，都不带时区，算术全是整数，结果不随机器时区变。Dart 里表示日期或“墙上时间”的本地 `DateTime` 分别对应这两个；`DateTime(y, m, d, 0, 分钟)` 那种越界进位用 `Day(y, m, d)` / `LocalDateTime(day, minute:)` 照样进位。只有和 `Date` 互转（`Day(date, in:)`、`Day.today(in:now:)`、`LocalDateTime.now(in:now:)`、`.date(in:)`）才带 `TimeZone`，默认当前时区。“现在”由调用方传进纯函数，和 Dart 版传 `now` 一样，测试才能固定时间。`Dates.swift` 是 `dates.dart` 的移植，函数名照旧（`dateKey` → `day.key`、`daysBetween(a, b)` → `a.days(to: b)` 这类对照写在文件头）。
- Swift 版新加的本机数据和格式：最近搜索存在 `key_values` 的 `search.recent`（JSON 字符串数组，最新的在前，最多 10 条，不同步；`RecentSearches`）。过滤器日期条件的“自定义范围”作为日期条件的一个值存成 `"2026-11-01~2026-11-30"`（`FilterDateRange`）：Flutter 版遇到不认识的日期值时匹配时跳过、编辑框里原样显示、保存时原样写回，所以旧版本不会出错，只是不按这个范围筛。
- 登录令牌存系统钥匙串（Flutter 版存在 `key_values` 的 `account.token`，第一次启动时搬过去并从库里删掉）。

## 4. 界面原则

- 像系统应用：macOS 用 `NavigationSplitView`（侧栏 / 列表 / 详情）、工具栏、菜单栏命令和快捷键、设置窗口、右键菜单；iOS 用 `TabView` + `NavigationStack`、半屏 sheet、滑动操作、长按菜单。控件、间距、字体、图标（SF Symbols）、材质都用系统默认的，不自己画一套。
- **界面大小**（macOS，设置 → 通用，显示菜单 ⌘+ / ⌘- / ⌘0）：小 / 标准 / 大 / 特大，存在本机 UserDefaults（`InterfacePrefs`）。macOS 的系统文字样式不跟 `.dynamicTypeSize` 变，`@ScaledMetric` 也不变，所以缩放是一个环境值 `uiScale`，只在每个窗口的根上由 `.interfaceScaleRoot()` 设一次（主窗口、设置窗口、菜单栏小窗、快速添加面板；同时设默认字体、控件大小、侧栏行高）。写界面照这个约定，就会跟着变（`Components/InterfaceScale.swift` 文件头有例子）：
  - 字体用 `.uiFont(.body)`、`.uiFont(.caption, weight: .semibold)`、`.uiFont(size: 11)`，不用 `.font(…)`；要 `Font` 值（`Text` 里拼 `Text`、Canvas）用 `Font.ui(.caption, scale: s)`。没写字体的文字跟根上的默认字体走。
  - 写死的尺寸（frame、padding、spacing、圆角、图标框、行高）乘 `@Environment(\.uiScale) private var s`：`.frame(width: 16 * s)`；存起来的尺寸可以用 `@UIScaled private var box: CGFloat = 16`。窗口最小尺寸、分栏的最小宽度、日历每小时的高度、时间线的行高和每天的宽度不乘。
  - 系统自己定字体的文字（`Section` 的 header / footer、侧栏分组标题）加 `.uiDefaultFont(.headline)` 之类：标准档什么都不做，别的档给一个跟着变的字体（否则会变成和行一样大）。
  - 标准档时这些帮手返回的就是原来的字体和尺寸，根上什么都不设，所以默认外观一个像素都不变；iOS 上 `uiScale` 恒为 1，照旧跟系统的动态字体走。
- 深色模式、动态字体、VoiceOver 标签要正常。强调色是 `#14A38B`（Assets 里的 AccentColor），优先级颜色照 `app/lib/ui/theme.dart`。
- 状态放在 `@Observable` 的模型里（`AppModel` 经 `.environment` 传下去），视图里不直接碰数据库；写操作都走 `TaskRepo`。
- 竞品截图在 `reference/dida-app/`（不进仓库；用 worktree 时它只在主工作区里，位置见 `CLAUDE.local.md`），只看功能怎么组织；名字、图标、文案、配色不能用。
- 调试入口（只在调试版里，应用外壳用 `#if DEBUG` 把 `DebugLaunch.current` 传给 `RootView`）：`-OTDatabasePath <文件>` 指定数据库（这时通知放内存、令牌放库里、不注册全局快捷键）、`-OTSeed demo` 填演示数据、`-OTOpen <路由>` 直接打开某个界面、`-OTAppearance light|dark`、`-OTQuickAdd <文字>` 预填快速添加、`-OTFakeSpeech <文字>` 语音输入用假的识别（照这段文字一个字一个字出，第 9 节“语音”）、`-OTScriptLatency <秒>` AI 助手调试路由里按剧本回答的模型每次先等这么久、回答几个字几个字地出，像真模型一样（看等待和吐字时面板怎么变，第 10 节）、`-OTTime HH:MM` 应用的时钟停在今天的这个时刻（截图不随截的时间变，`shot.sh` 用 `OT_TIME` 传）、`-OTInterfaceSize small|standard|large|extraLarge`（macOS）这次运行用的界面大小（不管存的是什么）、`-OTMCPToken <令牌>` / `-OTMCPPort <端口>` / `-OTMCPWrite yes`（macOS，要带 `-OTDatabasePath`）让外部 agent 用这个令牌连上来（[mcp.md](mcp.md)）、`-OTHiddenWindows yes`（macOS）窗口都放到桌面后面（第 5 节）、`-OTSnapshot <png>`（macOS）窗口出来、数据到了以后自己画成 PNG 再退出。路由（`smart:today`、`list:<id>`、`task:<id>`、`calendar:month`，各功能的演示路由）的完整列表在 `OpenTodoUI/App/DebugLaunch.swift` 文件头。macOS 版开了沙盒，只能写自己的容器，所以文件参数写相对路径时落在应用的临时目录（`~/Library/Containers/com.liaoxingyi.opentodo.dev/Data/tmp/`），脚本都这么传。

## 5. 怎么验证

```sh
cd apple/OpenTodoKit && swift build && swift test      # 领域、数据、系统集成、界面模型四组（同步集成测试会编译并启动 server/ 里的 Go 服务）
cd apple && ./scripts/generate.sh                      # 生成 OpenTodo.xcodeproj（build.sh 也会先跑它）
./scripts/build.sh macos                               # 编 macOS 调试版 → .derived/Build/Products/Debug/OpenTodo.app
./scripts/build.sh ios                                 # 编 iOS 模拟器调试版 → .derived/Build/Products/Debug-iphonesimulator/
./scripts/shot.sh ios <模拟器名> <路由> <输出.png>       # 编、装到模拟器（没有这个名字就新建）、按路由打开、等画面不再变、截图
./scripts/shot.sh macos <路由> <输出.png>               # 编、启动 macOS 调试版（临时数据库）、截窗口后退出
```

- 脚本按自己所在的位置找路径，在哪个 worktree 里都能原样用。build.sh 失败时只打印错误，完整日志在 `.derived/build-<平台>.log`。
- shot.sh 的选项可以写成环境变量，也可以写在命令最后（`./scripts/shot.sh macos smart:today a.png OT_UNSIGNED=1 OT_APPEARANCE=dark`；自动维护的命令白名单只认后一种）：`OT_NO_BUILD=1` 不重新编；`OT_INTERFACE_SIZE=large` 界面大小（macOS，经 `-OTInterfaceSize`）；`OT_APPEARANCE=dark` 深色；`OT_SEED=` 不填演示数据（默认 `demo`）；`OT_QUICKADD=<文字>` 预填快速添加；`OT_SIM_TYPE` 新建模拟器的机型（默认 iPhone 18 Pro）。iOS 截图会把状态栏固定成 9:41、满电，模拟器截完不关。macOS 另有 `OT_WINDOW_SIZE=760x460` 窗口内容尺寸（默认 1180x760，经 `-OTWindowSize`，不用上次记住的大小）；`OT_MAC_METHOD=app` 用 ScreenCaptureKit 截应用自己的全部窗口，popover 和 sheet 叠在窗口上一起截出来（`OT_SHOT_WINDOW=settings` 截设置窗口，`self` 也认，配 `settings:<页>` 路由：general / tasks / notifications / focus / quickAdd / account / about）。
- macOS 截图有两种办法（`OT_MAC_METHOD`）：`window` 是 `screencapture -l<窗口号>`，要终端有“屏幕录制”权限，截出来和屏幕上一模一样（窗口不在前台，所以红绿灯是灰的）；`self` 是应用自己用 `-OTSnapshot` 截自己的窗口（`Snapshot.swift`，运行时找 `CGWindowListCreateImageFromArray`），不要权限，样子和 `window` 一样，开着的 sheet、popover 会叠在窗口上一起截（`OT_SHOT_WINDOW=settings` 截设置窗口）。不指定时脚本先问系统有没有权限（`CGPreflightScreenCaptureAccess`），有就用 `window`，没有就退回 `self`。两种办法的限制见第 11 节。
- macOS 调试版用 `open -g -n -F` 在后台启动（不抢前台、不恢复旧窗口），截完自动退出。脚本默认还带 `-OTHiddenWindows yes`：调试版的每个窗口（主窗口、设置、弹出框、sheet、面板）一出来就放到桌面图片下面一层（`DebugHiddenWindows`，交换了 `NSWindow.order(_:relativeTo:)`），用户看不见窗口开开关关，`screencapture -l` 和 ScreenCaptureKit 照样截得到。要看得见就 `OT_VISIBLE=1`。放到所有屏幕之外不行：窗口能挪出去，但两种截图方法都截不到（“could not create image from window”、SCStream -3811）。`OT_MAC_METHOD=app` 现在逐个窗口截（`desktopIndependentWindow`）再按位置叠起来；弹出框这样截，顶上的玻璃底会画成整个窗口的缩略图，要看弹出框用 `OT_VISIBLE=1`。
- 经 ssh 登进来的会话（比如 herdr 远程连回本机）没有“屏幕录制”权限，`screencapture -l` 报 “could not create image from window”，脚本改让应用截自己的窗口（`self`）；登录钥匙串在那种会话里也可能锁着，codesign 报 errSecInternalComponent，这时用 `OT_UNSIGNED=1 ./scripts/build.sh macos` 编不签名的调试版（没有沙盒和 App Group，带 `-OTDatabasePath` 的截图和自检够用）。
- 脚本启动的窗口会排到别的窗口后面（`-OTWindowSize` 时，`DebugWindowSizer`），不挡用户正在用的窗口；用户在全屏应用里时它开在桌面那个空间，`screencapture -l` 照样截得到（`windowid` 也找别的空间里的窗口），但 `OT_MAC_METHOD=app`（ScreenCaptureKit）截不到，popover 和设置窗口要等用户回到桌面再截。屏幕锁着时什么都截不到（“could not create image from window”），要等解锁；判断锁屏看 `CGSessionCopyCurrentDictionary()` 的 `CGSSessionScreenIsLocked`。

- Flutter 版的每个单元测试都要有对应的 Swift 测试（测试名和用例照搬），这是“行为一样”的凭据。
- 界面改动要看截图：浅色、深色，手机和电脑。截图放 `apple/.shots/`（不进仓库）。
- 别用模拟键盘鼠标去点真实窗口（会落进用户正在用的别的窗口）。要点界面，用模拟器里的 XCUITest，或者用 `-OTOpen` 直接打开那个状态再截图。
- Mac 上要验证点了会怎样：用辅助功能接口操作藏在桌面后面的调试版窗口（选中列表行 `AXSelectedRows`、按按钮 `AXPress`、往输入框填字 `AXValue`），再读界面结构看结果，不碰真鼠标键盘。它不经过鼠标事件，单击被拦掉这类问题（第 11 节）查不出来；那种要在一个小程序里把视图放进窗口、在进程里合成点击：`NSApplication` 子类的 `isActive` 返回 true，窗口子类的 `isKeyWindow` / `isMainWindow` 返回 true，先 `makeKey()`，再 `postEvent` 按下和抬起（再去改 `NSApp.keyWindow` 反而一点都点不中）。终端没有“屏幕录制”权限时也只能这样看。
- iOS 的界面测试（XCUITest）在工程的 `OpenTodoUITestsIOS` 目标里，代码在 `apple/UITestsIOS/<功能>/`，只放非手指不可的（拖动、长按、滑动），能在 AppModel 上说清的放包里的测试。用 `XCUIApplication.launchOpenTodo(route:)` 启动（新的临时库、`-OTSeed demo`、`-OTOpen` 路由），怎么加、怎么跑见 `UITestsIOS/Support/LaunchOpenTodo.swift`。
- 几个人（agent）同时干活时各用各的 git worktree。**同一时间最多一个人开 iOS 模拟器**（名字 `OT-<自己的名字>`，不动别人的），其余只跑 `build.sh ios`；七个模拟器同时开把机器拖垮过（第 11 节）。

## 6. 做到哪了

| 阶段 | 状态 | 内容 |
|---|---|---|
| 基础 | 完成 | 包和工程骨架、模型、`Day` 和日期工具、编译和截图脚本、应用图标 |
| 领域层 | 完成 | `app/lib/domain` 全部移植，测试照搬；另加艾宾浩斯重复、年视图 / 多周 / 跨天条的排布、效率模块的逻辑 |
| 数据和同步 | 完成 | 数据库（schema 10）、迁移、TaskRepo、EfficiencyRepo、附件存储与传输、工作记录、本机设置、同步、钥匙串、提醒调度、AppServices；同步集成测试对着真实 Go 服务跑 |
| 界面 | 完成 | 任务模块（侧栏、列表、快速添加、详情、菜单、多选和批量）、日期对话框、看板、时间线、日历、搜索和过滤器、效率模块、设置和账号，都接在真实数据上（第 7、8 节） |
| 系统集成 | 完成 | App Group、小组件、菜单栏小窗、全局快捷键快速添加、分享扩展、快捷指令、Spotlight（第 9 节） |
| AI 助手 | 0.6.0 发了指令和语音，0.7.0 发了推荐、复盘和系统入口；0.7.1 按钮改 fast 档，0.7.2 排今天改在本机，0.7.3 回答变短，0.7.4 修 iPhone 面板被挤出屏幕 | `OpenTodoAssistant`：模型客户端、工具、执行、确认、撤销、会话循环、没有窗口时跑一句（`BackgroundCommand`）、离线评测；界面：Mac 的 ⌘K 面板、全局快捷键浮窗、菜单栏麦克风和“下一步做什么”，iOS 标签栏上方的输入条和面板，设置 → AI 助手（第 10 节）。统计和计划：领域层 `Insights/`（完成统计、今日候选、空档、过期摊开、我有 N 分钟、本地猜清单），统计、日程、排今天、习惯打卡、习惯和倒数日的增改删、专注、改设置 8 个工具，评测 63 条；“帮我排一下”和“整理过期”0.7.2 起在本机按规则排（`DayPlan.swift`、`LocalPlan.swift`），不经模型；界面上的今日计划卡片、拆成子任务、回顾页、收集箱猜清单、周日回顾提醒（第 10 节“界面”）。系统入口：Siri / 快捷指令“用 OpenTodo 记一下”（后台跑完整的一轮）、控制中心 / 锁屏控件“和 OpenTodo 说”、今天小组件（中号、大号）的麦克风（第 9 节“AI 助手的系统入口”），真机还没试 |
| 验收 | 模拟器和 Mac 真窗口都逐屏看过，真机还没看 | 和 Flutter 版逐项对照的结果在 [apple-parity.md](apple-parity.md)（“还没补的”“待确认”）。2026-11-26 在 iPhone 17 和 iPad Air 13 寸模拟器上，用演示数据和 `-OTOpen` 路由把主要界面逐屏截了浅色、深色（iPhone 另抽查了最大的动态字体），修了这几类问题：启动路由丢失（种子数据没写完就交出空快照）、内容被导航栏压住（时间线）、标题被别的视图的标题顶掉（日历）、窄屏挤在一起（周视图日期头；窄屏不再提供周和多周）、功能入口看不见（效率模块的切换菜单）、看起来像不能点（过滤器的菜单和选中状态）、popover 太矮（iPad 日期对话框）。同一天收尾时在 Mac 上用 `screencapture -l` 截了集成后的真窗口（任务三栏、清单分组、详情、多选和批量面板、看板、时间线、搜索、过滤器、日期对话框、日历七种视图和卡片、效率四个模块、设置各页、账号、菜单栏小窗和快速添加面板；浅色、深色，1180 宽为主、760 宽抽查），又修了：侧栏的账号行和列表叠在一起、搜索按钮位置、没开详情也显示“关闭详情”、选中行绿底绿字、效率模块的次要按钮挤在工具栏中间、时间线常常打开在十年前、窗口 760 宽时三栏互相压住、窄窗口日历的工具栏全收进 »、批量面板的图标风格；iPad 深色过了一遍。iOS 界面冒烟测试（[development.md](development.md) 第 7 节）跑通。还没做的：真机（通知按钮、手势）和 apple-parity.md 的 8 行待确认 |

## 7. 界面结构和共用组件

代码在 `apple/OpenTodoKit/Sources/OpenTodoUI/`，外壳和任务模块在前几个目录，其余每个功能一个目录：

```
App/         RootView（窗口的根）、DebugLaunch、Snapshot
Model/       AppModel（核心）和它的子模型：SelectionModel、Notices、Presentation、SearchState、TaskListState；
             AppModel+Actions（带提示 / 撤销 / 确认的写操作）、AppModel+Batch（多选和批量）、
             AppLaunch（AppServices 和窗口的模型）、AppModule、DemoData
Shell/       外壳：MacShell（Mac 的窗口：一个侧栏加右边的内容）、ModuleScreen / TasksScreen（iOS 的标签）、CalendarScreen、DialogHost（应用的对话框）、
             NoticeBanner（撤销提示）、QuickAddSheet、SettingsView（包一层 Settings/ 的设置界面）、AppCommands（菜单栏）、
             WindowRestoration
Components/  共用组件（下面的表）
Tasks/       任务模块：ViewsList（侧栏 / 手机首页）、TaskListArea（列表区域：布局切换、标题、工具栏、显示选项）、
             TaskListView、TaskListPicking（多选）、QuickAddField、TaskMenu（右键菜单 / 滑动）、TaskDetailView
Schedule/    日期对话框            Batch/      批量操作（面板、操作栏）
Search/      搜索（macOS 浮层、iOS 标签页；SearchApp 接进 AppModel）
Filters/     过滤器编辑器、可单独嵌入的规则编辑器
Board/ Drag/ 看板、列表和看板的拖动    Timeline/   时间线（TaskTimeline 接进列表区域）
Calendar/    日历（CalendarWiring 接进 AppModel）    Efficiency/ 四象限、专注、习惯、倒数日（Efficiency/App 接进应用）
Settings/ Account/  设置的各页、账号和登录         System/     菜单栏窗口、全局快速添加和 AI 浮窗（第 9 节）
Assistant/   AI 助手的界面（AssistantModel、面板、卡片、iOS 输入条、设置页、调试路由）和 Voice/ 语音（第 10 节）
```

### 窗口的结构

- **模块**：任务、日历、四象限、专注、习惯、倒数日（`AppModule`，这个顺序）。后四个能在设置里单独关掉（第 8 节“模块开关”），下面说的侧栏、菜单、标签都只列打开的（`model.enabledModules`）。
- **macOS**（`Shell/MacShell.swift`）：整个窗口**只有一个侧栏**，不管右边显示什么它都不变：最上面是“搜索”（样子像搜索框，点了打开浮在窗口上的搜索，⌘F，任何模块都能用）；智能清单；日历、四象限、专注、习惯、倒数日各占一行，带图标和名字，行尾一个词说近况（习惯 `2/5`、`专注中`、有倒数日到了写“今天”；`moduleBadge`，鼠标停一下显示完整的一句和 ⌘ 数字）；然后是清单、过滤器、标签、已完成 / 垃圾桶；最底下是账号行。选中的是 `SidebarItem`（一个视图，或者一个模块）：`model.sidebarSelection` / `model.choose(_:)`。点视图就是任务模块，点模块行就是那个模块；“显示”菜单里每个模块一项 ⌘1–⌘6（⌘1 回到上次的视图；数字是固定的，关掉别的模块也不变）。唯一会出现和消失的是账号行上面的小月历：日历在屏幕上、窗口又够高（侧栏 620 点以上）时才有。
  - 整个窗口是**一个** `NavigationSplitView`（侧栏 + 右边），换模块只换右边，所以侧栏的宽度、滚动位置、选中都留着。不要再给哪个模块单独套一层分栏。
  - 任务模块在右边自己分两半（`MacTasksSplit`）：`TaskListArea`，右边是详情（多选时是批量面板）。列表布局时详情一直在；看板和时间线要宽度，有任务打开（或多选）时才出现，标题行里有关闭按钮。中间的分隔线能拖（自己占 9 点宽，见第 11 节；详情 280–560，存在 `ot.taskDetailWidth`，双击回到 380，VoiceOver 里是一个可调的“详情宽度”），窗口窄时详情先让（`TaskSplitLogic.detailWidth`：列表至少 280，详情最少 220）。详情作为旁边的一栏时，“更多”菜单和关闭按钮在它自己的标题行里（环境值 `taskDetailChrome`，日历旁边的详情也是），窗口的工具栏只归列表：列表的按钮后面垫了一个和详情一样宽的空白项（`toolbarTrailingInset`），所以它们停在列表上方。
  - 日历在右边是 `CalendarPane`：日历，旁边是打开的任务或批量面板（放不下时改成 sheet / 底部操作栏）。要显示哪些清单、显示已完成 / 农历这些开关在工具栏的“更多”里。
  - 日历的小时格（日、3天、周，`Calendar/TimeGrid.swift`）空白处能拖出一段时间来新建（issue #39，`Calendar/CalendarGestures.swift` 的 `SlotDrag`）：鼠标按住就拖（时间线的 `PressDrag`），手指先长按 0.35 秒（UIKit 的长按识别器，原因见第 11 节）；算哪一段是 `CalendarLogic.draggedSlot`（15 分钟一格，至少一格，不出当天），松手打开新建面板，时长放在 `CalendarNewTask.duration`、`QuickAddTarget.duration`，输入的文字里写了日期或时间就不用它。单击还是从那个半点开始。iPhone 上日、3天、月视图左右划一下翻一页（`calendarSwipe`，算法是 `CalendarLogic.swipeTurn`）。看样子用 `calendar-demo:slot`、`calendar-demo:slotDrag`，手势在 `UITestsIOS/Calendar/CalendarTouchUITests.swift` 里测。
  - 效率的四个模块各自占满右边（自己的 `NavigationStack`）。
  - 窗口最小 760×460，默认 1180×760。
- **iOS / iPadOS**：`TabView`，宽屏每个模块一个标签（`Shell/ModuleScreen.swift`）；iPhone 上打开的效率模块有一两个时也各占一个标签，三个以上合成一个“效率”标签（导航标题是切换菜单，`AppModule.folds`）；最后是“搜索”标签。每个标签自己占满：iPad 上任务是三栏 `NavigationSplitView`（`TasksSplitView`；看板和时间线时两栏加 `.inspector`），日历是两栏（`CalendarSidebar`：小月历、要显示的清单、显示开关），效率模块没有侧栏（标签已经是它们了）；iPhone 和窄窗口是导航栈。宽度由 `horizontalSizeClass` 决定（`AppModel.width`）。两种布局之间切换时打开的视图和任务保留。设置：iPhone 在任务首页右上角，iPad 在任务侧栏的工具栏。
- **衔接的规矩**：
  - 换视图、换模块时清空多选（`model.selection`）；换模块在宽屏上还关掉打开的任务（Flutter 版如此），手机上各标签的页面栈保留。日历打开的任务在 `model.calendar.openTaskId`，和任务模块的 `selectedTaskId` 分开。
  - 应用层面的对话框（确认、单行输入、清单编辑、从菜单打开的日期对话框、过滤器编辑器、设置、快速添加）都经 `model.present` 由 `DialogHost` 显示；组件内部指着自己控件的弹出框（日期对话框的 popover、批量面板的标签、看板分组的改名等）留在组件里。
  - 工具栏：每个模块只在自己的视图上加按钮，外壳不加通用按钮（Mac 的搜索在侧栏顶上）。
- **菜单栏命令**（`AppCommands`，经 `.focusedSceneValue(\.appModel, …)` 找到当前窗口，文件头有完整的表）：
  - 文件 › 新建任务 ⌘N、新建清单 ⇧⌘N；编辑 › 搜索 ⌘F、AI 助手 ⌘K（AI 助手关着时灰掉；⌘A、Esc 归列表和日历自己）。
  - 显示 › 各模块 ⌘1–⌘6；任务模块的显示为列表 / 看板 / 时间线 ⌃⌘1–3、显示已完成 ⇧⌘H；日历的日 / 3天 / 周 / 月 / 日程 ⌃⌘1–5、年、多周；放大 ⌘+（⌘= 也行，`InterfaceSizeKeys`）、缩小 ⌘-、实际大小 ⌘0（界面大小，不要窗口在前台）。
  - 前往 › 今天 / 明天 / 最近7天 / 收集箱 ⇧⌘1–4、各清单、已完成、垃圾桶；日历的回到今天 ⌃⌘T、上一页 ⌃⌘←、下一页 ⌃⌘→。
  - 任务 › 完成 ⌘↩、日期（今天 ⌃⌘T、明天 ⌃⌘M、下周一、选择日期… ⌘D、清除日期）、优先级 ⌥⌘1/2/3/0、置顶 ⇧⌘P、跳过此次、创建副本、删除 ⌘⌫。对打开的任务（在日历里是日历打开的），有多选时完成、日期、优先级、置顶、删除对所选的（跳过此次、创建副本只对单个，多选时不可用）。
  - 清单 › 编辑清单、添加分组、删除清单（当前清单）。
  - 两个模块共用的快捷键（⌃⌘1–3、⌃⌘T）同一时间只有一个可用；日历的单键（D W M A T ← →）只在日历有焦点时生效，不进菜单，所以不会抢输入框里的字。撤销提示同时登记到窗口的 `UndoManager`，⌘Z 也能撤销。新命令加在 `AppCommands` 对应的菜单里，先查这张表别撞键。
- **窗口恢复**（`Shell/WindowRestoration.swift`）：每个窗口用 `@SceneStorage` 记住模块、视图和打开的任务，数据到了以后恢复；有 `-OTOpen` 时不恢复。日历的模式和效率模块的状态在各自的本机设置里，不靠这个。

任务模块（规格是 Flutter 版的 sidebar / task_list_pane / task_tile / task_detail / quick_add_field / task_actions / section_actions）：

- **侧栏**（`Tasks/ViewsList.swift`，Mac 上也是整个窗口的侧栏，见上）：智能清单、（Mac：其他模块各一行）、清单（标题旁的 + 添加；右键 / 长按编辑、删除（先确认）；拖动排序）、过滤器（+ 和“编辑”打开过滤器编辑器）、标签、已完成 / 垃圾桶，每项带未完成数。Mac 上任务（列表、看板、时间线里拖起来的，多选的一起）能放到侧栏的行上（`Drag/SidebarDrop.swift`）：清单 / 收集箱是移过去，今天 / 明天是改日期（时间不变），标签是加上它，已完成是完成，垃圾桶是删除；最近7天和过滤器不收。侧栏在拖起来的那个拖放区域外面，拖的是什么经窗口的 `model.dragHandoff` 交过去（`DragSource` 开始拖时写），放下时核对收到的文字是不是这次拖的，别处拖来的文字不算。
- **清单编辑**（`Tasks/ListEditor.swift`）：名称、图标、颜色。图标还存在 `emoji` 列里（表结构、同步格式都没变）：emoji 或自己输入的一两个字原样存，系统符号存成 `sf:<名字>`（`OpenTodoDomain/ListIcon.swift`，`list.icon` / `list.textEmoji`）；符号用清单的颜色（`color` 列）画。可选的符号和 emoji 按类别列在 `Components/ListIconCatalog.swift`，加符号前确认最低系统上有（`ListIconCatalogTests` 会逐个查）。在菜单和选择器里显示清单用 `listMenuLabel(l)`，拼进文字用 `l.textEmoji`，别直接用 `l.emoji`（会把 `sf:…` 原样显示出来）。Flutter 版把 `sf:` 开头的当成没有图标（`app/lib/domain/list_icon.dart`）。颜色用 `ColorDotsPicker`（和习惯、倒数日共用）：12 个预设，加一行“自定义颜色”打开系统的 `ColorPicker`；存进库的是不透明的 ARGB（`Color.opaqueARGB`），日历里的任务也用这个颜色。
- **列表**（`TaskListArea` → `LayoutContent` → `TaskListView`）：按视图的 `ViewPrefs`（分组、排序、布局）显示，“显示选项”（⋯）里改，存在 `key_values`；“显示已完成”只在这个窗口有效（Flutter 版没有这一项，没存进 `ViewPrefs`）。分组可折叠；清单的自定义分组标题带 ⋯（重命名、上移、下移、删除分组）；今天 / 最近7天里空的日子也显示（不带数字、灰色）。垃圾桶有“清空”（先确认）和底部说明。拖动（`Drag/TaskListDrag.swift`）：排序靠每行右端的 ≡ 把手（`SortHandle`，两个平台一样）：按住它，任务只跟着上下走、不会左右漂，限在本分组的行之间，经过的行让开位置、松手滑进空出来的地方（和子任务一样用 `StackDrag` 算，`DragController.beginLift` / `moveLift(by:)` / `dropLift()`）。拖的时候本分组的行整组由拖放区域画在列表上面（`Lift.rows`、`liftPlaces`），列表自己的这几行藏起来、留在原处继续量位置（列表行挪出自己的格子会被裁掉，所以不在列表里挪）；松手后这层留到列表按新顺序排好（`settle()`，最多一秒）再撤，不会闪回原位。iOS 上这些拖着画的行也带 ≡（`SortHandleGlyph`，不然排序时一拖所有把手都闪没了），拖的过程有触感（`reorderFeedback`，`Components/ReorderStack.swift`，子任务和四象限也用：拿起一下、每越过一行一下 `.selection`、放下一下；任务列表按 `DragController.liftPosition` 触发）。同一分组内的排序只改 `sortOrder`（目标是 `.order`），跨好几天的任务在“今天”里排序不会被改日期。Mac 上鼠标停在手动排序分组的行上时显示把手，鼠标离开这一行进到行和行之间的空隙时把手不消失，到了下一行、分组标题或离开列表才换（`DragController.pointerRow`，和子任务一样一直看得见）；行的其他地方照旧能自由拖到别的位置、别的分组（改日期 / 清单 / 优先级）和侧栏，多选的一起走。iOS 和 iPadOS 上要先进“排序”：在手动排序的分组里长按任务行的右端（最后 64 点），这些行右边出现把手，右上角“完成”退出（离开这个视图也会退出）；长按行的其他地方还是菜单（第 11 节）。系统列表的 `onMove` 不再用：拖起来的行会左右漂（用户不要）。今天 / 明天 / 最近7天 / 标签 / 过滤器的排序选项里也有“自定义”（排在最后，默认还是时间）：在不是自定义的视图里按下把手，`model.sortByHand(view)` 先按看到的顺序重写这些任务的 `sortOrder`（`ordersFollowing`：只在它们自己原有的值之间重新分配，不影响别处），再把视图改成自定义，然后照常拖（`handleGroup`）。`sortOrder` 只有一个，所以在“今天”里排的顺序也会体现在各自清单的自定义顺序里。iOS 列表行里的手势读不到拖放区域的命名坐标系（读到的是自己的局部坐标），所以把手按位移算：从行的中线出发加上手指移动的距离。
- **快速添加**（`QuickAddField`）：边输入边高亮识别出的日期、时间、重复、#标签、!优先级，末尾显示识别出的日期；回车添加，带上当前视图的默认值（`quickAddDefaults`），有日期时加上设置里的默认提醒；新任务不在当前视图里时提示加到了哪。Mac 和 iPad 在列表顶上（⌘N 让它获得焦点），iPhone 是导航栏“+”弹出的 sheet。
- **详情**：标题、标签（点掉 / 添加）、描述（停 0.4 秒或离开时保存）；日期一行（点开日期对话框，重复和提醒的文字列在下面）；清单、优先级、置顶；子任务（勾选、改名、删除、拖动排序、添加；排序也是 ≡ 把手、只能上下：子任务排成表单里一行中的一摞（`ChecklistStack`），拖着的那条跟手上下走，经过的让开位置，松手写库；Mac 上一直是这一摞，鼠标停在行上显示把手；iOS 上点分组标题旁的“排序”（或长按菜单里的“排序”）才换成这一摞，平时是能左滑删除的普通行）；垃圾桶里的任务只读，可以恢复 / 永久删除。
- **右键菜单 / 长按菜单**（`TaskMenu`，也是详情的“更多”）：完成；今天 / 明天 / 下周一 / 选择日期… / 清除日期 / 跳过此次；优先级；移到清单；标签；置顶；多选；复制（`taskText`：标题，有描述时换行接上描述，不带日期、标签和子任务）；创建副本；删除。iOS 滑动：左滑出“完成”，右滑出“删除 / 置顶 / 明天”。完成重复任务、删除、跳过此次之后底部有提示，前两种带“撤销”。点的那个任务是多选里的一个（选了不止一个）时，菜单换成 `PickedTasksMenu`，每一项对所选的全部生效（`model.picked(with:)` 决定，走 `performBatch`，和批量面板同一套规则）：完成、今天 / 明天 / 下周一 / 选择日期… / 清除日期（各自的时间不变）、优先级和移到清单（都一样才打勾）、标签（都有打勾，部分有是横线，点一下全加上、都有时全去掉）、新标签…、置顶、取消选择、复制标题（每行一个）、删除；开始专注、拆成子任务、跳过此次、创建副本只对单个，不在里面。点多选以外的任务还是它自己的菜单。详情的“更多”始终是这一个任务的（`TaskMenu(task:alone: true)`）。
- **多选**（`Tasks/TaskListPicking.swift`、`Model/AppModel+Batch.swift`）：列表用系统 List 自带的集合选择，⌘ 点选（第一次带上正开着的任务）、Shift 连选（按显示顺序，折叠的分组不在里面）、⌘A（光标在输入框里时归输入框），结果放进 `model.selection`；不带修饰键点一个就是打开它，Esc 取消。iPhone 在长按菜单里点“多选”进入列表的编辑模式，之后点一下选一个，右上角“完成”退出。垃圾桶里不能多选。打开的任务是 `model.selectedTaskId`，和多选分开：有多选时行的高亮看多选。看板、时间线、日历也用 `model.selection.tap(_:modifiers:order:current:)`，顺序用自己屏幕上的顺序（列表的是 `model.shownOrder(in:)`）。
- **批量操作**：有多选时宽屏右边的详情换成 `BatchPanel`（`BatchDetail`），iPhone 底部是 `batchBottomBar`（这时不显示加号）。每个 `BatchAction` 在 `model.performBatch(_:)` 里一个一个调 TaskRepo；完成和删除之后清空选择，底部提示可以撤销（重复任务的完成用 `undoRepeatCompletion` 撤回）。

### AppModel：状态放哪

`AppModel`（`@Observable`，一个窗口一个；`RootView` 用 `.environment` 传下去，视图里 `@Environment(AppModel.self)` 取）只放共用的东西：服务（`database`、`repo`、`settings`）、位置（`module`、`view`、`selectedTaskId`、`width`、`phonePath`）、数据（`data`、`now`）。每个功能自己的状态是一个 `@Observable` 子模型，一个文件，挂在 `AppModel` 上一个 `let`：

| 子模型 | 管什么 |
|---|---|
| `model.selection`（`SelectionModel`） | 多选：包领域层的 `TaskSelection`，`tap(_:modifiers:order:current:)`、`replace(with:)`、`selectAll`、`clear`、iOS 的 `isPicking`；换视图、换模块时清空 |
| `model.notices`（`Notices`） | 底部提示和撤销（`show(_:undo:)`） |
| `model.present`（`Presentation`） | 要显示的对话框：确认、单行输入、清单编辑、日期对话框、过滤器编辑、设置、快速添加 |
| `model.search`（`SearchState`） | 搜索是否打开（macOS 浮层 / iOS 搜索标签页）、最近搜索；打开结果用 `model.openSearchResult(_:)` |
| `model.taskList`（`TaskListState`） | 分组折叠、显示已完成、快速添加的焦点 |
| `model.calendar`（`CalendarModel`） | 日历的模式、锚点、打开的任务、手机上的页面栈（`Calendar/CalendarWiring.swift` 接到数据） |
| `model.efficiency`（`EfficiencyModel`） | 效率模块：上次用的模块、要打开的习惯 / 倒数日（`Efficiency/App/`） |
| `model.workLogs`（`WorkLogsModel`） | 工作记录：任务详情和回顾第一次用到时才开始读，按任务取、增改删和撤销、服务端太旧时的提示；编辑器用 `model.present.workLog` 打开（`WorkLogs/`） |
| `model.assistant`（`AssistantModel`） | AI 助手：会话、这几句的状态（在听 / 在想 / 待确认 / 在问 / 结果 / 出错）、语音、撤销、实现 `UIBridge`（`Assistant/`，第 10 节） |

新功能照这个样子加自己的子模型，不往 `AppModel` 里塞字段，几个人同时加也不会改到同一处。

### 读数据

- `AppModel.start()` 先跑准备工作（种子数据），再用 `database.observeTaskData()`（`OpenTodoData/TaskData.swift`：一个 GRDB 观察一次读五张表）订阅，最新快照在 `model.data`（`lists`、`tasks`（含垃圾桶）、`checklistItems`、`sections`、`filters`）。
- 界面用派生值：`lists` / `listsById`、`filters` / `filtersById` / `filterRules`、`sectionsByList`、`tags`、`task(_:)`、`selectedTask`、`checklist(of:)`、`checklistProgress(of:)`、`count(of:)`、`sections(for:)`（按 `ViewPrefs` 分组排序，领域层的 `buildSections`）、`prefs(for:)`、`title(of:)`、`showsList(in:)`、`today` / `now` / `timeZone`。都是快照的纯函数，数据一变界面自己重算。
- 设置和每个视图的偏好在 `model.settings`（`LocalSettings`，数据层的）：`settings.settings.defaults`、`settings.viewPrefs(for:)`，改用 `setGrouping` / `setSort` / `setLayout` / `setDefaults`。
- 需要别的数据（比如日历的范围查询）：在 `OpenTodoData` 加观察，在自己的子模型里订阅，不要往 `TaskData` 里加。

### 写数据（TaskRepo）

- 直接调 `model.repo` 的方法，包在 `model.run { try await model.repo.setPriority(id, .high) }` 里（失败会在底部提示，不会悄悄丢掉）。写完不用刷新，改动经观察回来。
- 写完还要显示点什么的，用 `AppModel+Actions.swift` 里现成的：`setDone`（重复任务带撤销）、`trash`（带撤销）、`restore`、`purge`、`askEmptyTrash`、`skip`、`setQuickDate`、`setSchedule(_:_:)`（日期对话框的结果）、`toggleTag` / `askNewTag`、`duplicate`、`quickAdd(_:target:)`、`addList` / `askDeleteList` / `moveList`、`editFilter` / `askDeleteFilter`、`askAddSection` / `askRenameSection` / `askDeleteSection` / `moveSection`、`moveChecklistItem`。新的带提示的操作也加在这里，名字照 Dart 版的处理函数。
- 要问一句再做的：`model.present.confirm = ConfirmRequest(title:message:action:destructive:) { … }`；要输入一行字：`model.present.textPrompt = TextPromptRequest(…) { text in … }`；底部提示：`model.notices.show("…", undo: { … })`。

### 打开某个任务（revealTask）

`model.revealTask(id)`：切到任务模块，任务在当前视图里就留在这里，否则去它所属的地方（`viewForTask`：今天 / 已完成 / 垃圾桶 / 它的清单），然后打开它（宽屏在详情栏，手机上推一页）。搜索、日历、提醒通知、看板都用它。数据还没来时会等第一份快照。

### 弹日期对话框

- 有按钮可以指着的（详情的日期行、工具栏按钮）：在按钮上加 `.scheduleEditor(isPresented:schedule:defaults:onCommit:)`（`Schedule/SchedulePresentation.swift`），`schedule` 用 `ScheduleDraft(task:)`，`onCommit` 里 `model.run { await model.setSchedule(task.id, draft) }`。
- 没有按钮的（右键菜单、菜单栏的“选择日期…”）：`model.present.schedule = ScheduleRequest(taskId:)`，`DialogHost` 用 sheet 显示，确定后自动写回。批量改日期用批量面板自己的选日子框（`Batch/`），每个任务保留各自的时间；多选时右键菜单和菜单栏的“选择日期…”没有按钮可以挂 popover，用 `model.present.batchDay = BatchDayRequest(taskIds:)`，`DialogHost` 用 sheet 显示同一个 `DayPickerView`。

### 在列表区域换布局（看板、时间线）

`Tasks/TaskListArea.swift` 的 `LayoutContent` 按 `ListLayout` 分三支：列表 `TaskListView`、看板 `ListBoard`、时间线 `TaskTimeline`，新布局在这里加一行。哪些视图提供哪些布局看 `layouts(for:)`（清单：列表 / 看板 / 时间线；其他视图：列表 / 时间线；已完成和垃圾桶只有列表），“显示选项”里的布局选择、分组和排序会跟着变（看板不给分组，时间线用 `timelineGroupingsFor`）。你的视图从 `model.sections(for:)` 或 `model.data` 取任务，写操作同上；要带默认值加任务用 `QuickAddField(target: QuickAddTarget(listId:sectionId:…))`。

### 加一个模块

1. `Model/AppModule.swift` 加一个 case，写上 `title`、`symbol`、`tint`（Mac 侧栏里图标的颜色）。顺序就是侧栏、标签和 ⌘ 数字的顺序（现在六个，⌘1–⌘6，再加就到 ⌘7）。
2. 写这个模块的界面：一个占满所给空间的视图，自己带 `NavigationStack`（标题、工具栏按钮都在里面），窄屏（`model.width == .compact`）也是它。状态放自己的子模型。不要自己套 `NavigationSplitView`，也不要自己的侧栏：Mac 上侧栏是整个窗口的。
3. `Shell/MacShell.swift` 的 `detail` 里和 `Shell/ModuleScreen.swift`（iOS 的标签）的 `switch` 里各加一行返回它。Mac 的侧栏、“显示”菜单、iOS 的标签都会自动出现。能关掉的模块还要在 `FeatureModule` 里加一个 case，由 `AppModule.feature` 对应上（第 8 节“模块开关”）。想在侧栏那一行的行尾说点什么，在 `moduleBadge` 里加。

### 加一个对话框

`Model/Presentation.swift` 加一个请求类型和属性，`Shell/DialogHost.swift` 加一个 `.sheet(item:)`。过滤器编辑器是 `FilterEditorSheet`（`Filters/FilterActions.swift`）。别的功能要编辑一条过滤规则（四象限、日历按过滤器筛），用 `FilterRuleRow` / `FilterRuleEditor`，用法见 `Filters/FilterRuleEditor.swift` 文件头。

### 加一个路由（-OTOpen）

1. `App/DebugLaunch.swift`：`DebugRoute` 加 case，`init?(_:)` 解析、`text` 写回（`DebugLaunchTests` 的往返用例加一条）。
2. `AppModel.apply(_:)` 里处理它（设好 `module` / `view` / 选中 / 某个 `present` 请求）；只属于一个功能的（比如 `schedule:`）由那个功能自己的调试展示器处理。路由在第一份快照到了以后才执行。
3. `AppModelTests` 加一个用例，再用 `scripts/shot.sh` 截一张看看。

### 启动和演示数据

- **AppServices**（数据层的启动器）：应用外壳（`App/OpenTodoApp.swift`）启动时用 `AppModel.launchServices(debug)`（`Model/AppLaunch.swift`）建一次，所有窗口和设置窗口共用。正式运行是真数据库（`AppServices.launch()`：系统通知、钥匙串）；调试启动带 `-OTDatabasePath` 时打开那个文件，通知放内存、令牌放库里，截图和界面测试不会弹系统对话框。打不开数据库时用内存库，窗口里提示一句。
- 每个窗口的 `AppModel.forLaunch(debug, services:)` 从它取 `repo` / `settings`，`model.services` 里还有 `sync`、`reminders`、`efficiency`。`start()` 时先跑 `services.start()`（打开已经在用的模块、提醒、新装时的欢迎清单、同步；重复调用无害）；`-OTSeed demo` 时不放欢迎清单，改填演示数据，并打开全部模块。
- `RootView` 把回前台 / 进后台告诉 services（`appDidBecomeActive` / `appDidEnterBackground`），从通知打开的东西交给 `model.handle(_:)`（任务用 `revealTask`，习惯和倒数日打开效率模块的那一项）。
- 设置：macOS 的设置窗口和 iOS 的设置 sheet 都是 `Settings/` 的 `OpenTodoSettingsView`（通用、任务、通知、专注、快速添加、账号、关于；`Shell/SettingsView.swift` 包了一层）；Mac 侧栏底部是账号行（`AccountSidebarItem`），点它打开设置。
- 演示数据（`Model/DemoData.swift`）经 `TaskRepo` 写进打开的那个库（库里已有任务就不写），和真实数据走同一条路；`DemoData.make(today:now:)` 给只要画东西的调试页一份同样的纯内存数据。五个清单（`work` 工作（分组“进行中 / 待安排”）、`life`、`shopping`、`reading`、`fitness`），二十几个任务，日期相对“今天”，各种情况都有，一个过滤器 `important-week`。ID 固定：`-OTOpen list:work`、`-OTOpen task:report`。

### 共用组件（`Components/`）

组件只吃模型（`TodoTask`、`TaskList`……）和简单值，不碰 `AppModel` 和数据源，哪个界面都能用。

| 组件 | 用途 |
|---|---|
| `TaskRow` | 任务行：优先级勾选框、标题（最多两行）、下面一行小字（日期、所在清单、子任务进度、标签）、置顶的图钉；完成的变灰，过期的日期标红。`TaskRow(task, now:, list:, showList:, checklist:) { 勾选 }`；选中、滑动、右键菜单由外面的列表加 |
| `PriorityCheckbox` | 圆形勾选框：圈是优先级颜色（无优先级是灰的，其他带一点底色），完成后是灰色实心带勾。点击区域 iOS 至少 28pt、Mac 20pt |
| `DueLabel` | 日期小标签：`dueLabel` 的文字（今天的只显示时间），后面跟重复、提醒的小图标；过期红色，其余灰色。`DueLabel(task, now:)` |
| `TagLabel` / `TagChips` | 标签：行里写成 `#工作`（强调色文字），详情里是胶囊 |
| `GroupHeader` | 分组标题：标题、个数（nil 不显示）、可选的折叠箭头；`alert` 时标题红色（已过期），`dimmed` 时灰色（空的日子） |
| `EmptyState` | 空状态：`EmptyState.forView(view)` 按视图给图标和文案（照 Flutter 版），`.noTaskSelected` 是详情栏的一行灰字 |
| `ViewIcon` | 智能清单 / 清单 / 过滤器 / 标签的图标：清单有 emoji 用 emoji，否则 SF Symbol。`.plain` 用在侧栏（颜色由行的 `.listItemTint(icon.tint)` 给，选中时系统会反白），`.badge` 用在 iOS 列表（彩色圆底白图标） |
| `Palette` | 强调色、优先级颜色（照 `app/lib/ui/theme.dart`）、过期红、清单颜色（ARGB 整数转 `Color`）；`SmartKind` 的 `title` / `symbol` / `tint` 也在这里 |

字号和间距只在 `TaskRow.Metrics` 里分平台定一次（标题 `.body`、小字 `.subheadline`，都是标准档的，经 `uiFont` / `uiScale` 跟着界面大小变），其余都用系统默认：列表样式（Mac `.inset`、iPhone `.plain`、侧栏 `.sidebar`、详情 `Form` 的 `.grouped`）、工具栏、标签栏的 Liquid Glass 都是系统自己画的，不要自己仿。

### 应用图标

`apple/scripts/make_icon.swift` 画出来（`swift apple/scripts/make_icon.swift`，加 `--preview <目录>` 另存一份 1024 的看）：青绿渐变底（#14A38B 上下各浅一点深一点），白色的三行清单，第一行的圆圈打了勾。iOS 是三张 1024 满版（浅色、深色、着色），macOS 是画好圆角方块和阴影的 16–1024 各尺寸，都写进 `App/Assets.xcassets/AppIcon.appiconset`。改图标就改脚本再跑一遍，不要手改 PNG。

## 8. 效率模块

习惯打卡、番茄专注、倒数纪念日、四象限是 Swift 版新加的（路线图 M5），Flutter 版没有。领域层在 `OpenTodoDomain/Efficiency/`（`Habits.swift`、`Focus.swift`、`Countdowns.swift`、`Matrix.swift`，名字算 ID 用的 `UUIDv5.swift`），测试是同名的 `*Tests.swift`。数据层：schema 8 的四张表（`habits`、`habit_checkins`、`focus_sessions`、`countdowns`），写操作走 `EfficiencyRepo`，同步记录类型 `habit`、`checkin`、`focus`、`countdown`（服务端白名单要先部署）；习惯和倒数日的提醒和任务的一起排（`EfficiencyReminders.swift`）。界面见本节末尾。

**共同约定**：记录和 `Models.swift` 一样是纯结构体，带 `createdAt` / `updatedAt` / `deletedAt` / `serverVersion` / `dirty`，字段只用简单的 JSON 类型（字符串、数字、布尔、数字数组；日期是 `Day`，存 `YYYY-MM-DD`；时刻是毫秒）；枚举存数字，读到不认识的数字回落到默认值。“今天”“现在”由调用方传入。用户新建的记录（习惯、倒数日）ID 照旧用 UUID v7；**由内容决定的记录 ID 用 UUID v5**（`uuidV5(namespace:name:)`，和 Dart `uuid` 包的 `v5` 结果一样），两台设备离线时各自记下的“同一件事”同步后只剩一条（后写的覆盖先写的）。只存本机的设置是 `key_values` 里的 JSON，读不出来或缺字段时用默认值。

### 习惯

- `Habit`：`name`、`emoji`、`color`（ARGB）、`goalKind`（0 打卡一次即完成 / 1 计数）、`goal`（计数时每天的目标量）、`step`（点一下加多少）、`unit`、`frequency`、`reminders`（当天的分钟数）、`startDate`、`section`（0 任意 / 1 上午 / 2 下午 / 3 晚上，页面上按上午、下午、晚上、任意排）、`archivedAt`、`sortOrder`。
- `frequency` 存成 RRULE 风格的文字：`FREQ=DAILY`、`FREQ=WEEKLY;BYDAY=MO,WE,FR`（每周指定几天）、`FREQ=WEEKLY;TIMES=3`（每周任意 3 天）。读不懂的当每天。
- `HabitCheckin`：`habitId`、`day`、`value`（当天记下的量）、`status`（0 记了但没完成 / 1 完成 / 2 放弃这天）。**ID = UUID v5(`habitCheckinNamespace`, `<habitId>/<YYYY-MM-DD>`)**，一个习惯一天一条。取消打卡写删除标记，再打卡时同一 ID 覆盖回来。计数的打卡在写入时按目标算出 `status`，之后改目标不回头改旧记录；“完成”只看 `status`。
- 该不该打卡：开始日期以前都不算；每周指定几天的只在那几天；每周 N 次的每天都可以打。
- **连续天数**：按天的习惯（每天、每周指定几天），连续是一串完成的日子，中间没有“该打卡却没完成”的日子：不该打卡的日子不打断（那天打了卡也算一天），今天还没打不打断，放弃和只完成一部分算没完成。当前连续是到今天（今天还没打就到昨天）为止的那一串。每周 N 次的习惯按周算（周一起），一周完成 N 天算保持，单位是周；开始那一周只要求剩下的天数；本周没过完不打断。
- 月完成率：从开始日期（或月初）到今天，完成的应打卡日 ÷ 应打卡日；每周 N 次的每周最多要求 N 天（月初月末的半周按天数封顶）。不该打卡的日子打了卡不计入。
- 今天的打卡列表：没删、没归档、已开始、今天该打卡的习惯，按分区分组、组内按 `sortOrder`；每周 N 次的本周已经够了就不再出现（今天打过的除外）。

### 专注

- `FocusSession`：`startedAt` / `endedAt`（毫秒）、`duration`（秒，有效专注时长，不含暂停）、`kind`（0 番茄 / 1 正计时）、`completed`、`taskId` / `habitId`（可空）、`note`。**ID = UUID v5(`focusSessionNamespace`, 开始的毫秒数)**：同一次计时不管保存几次都是一条。
- **怎么算有效**：有效时长不足 5 分钟（`focusMinimumSeconds`）的放弃或提前完成不记录；番茄走满设定时长的总是记录（哪怕设成了 2 分钟）。放弃的番茄（满 5 分钟）记一条 `completed = false`，算专注时长、不算番茄数；“番茄数”只数 `kind = 0` 且 `completed` 的。正计时结束就是完成。
- 计时器 `FocusTimer` 是纯值（`Codable`，存本机），时间由调用方传入；只存“这段从什么时候开始跑”和“之前累计了多少毫秒”，不存“还剩几秒”，应用被杀掉后读回来调 `tick(at:)` 就能补上：走完的番茄按它走完的那一刻记录，打开了自动开始的话下一段从那一刻接着开始。每 `longBreakEvery` 个番茄后是长休息，休息不能暂停。休息走完时 `tick` 不记录什么，但计时器变了（没开自动开始：回到空闲、下一个是专注，番茄数不变；开了：下一个番茄从休息结束那一刻开始）：`FocusTimerStore.catchUp` 照样保留、存下、通知界面，只是不响提示音，也不动已经排好的通知（休息结束那条正该弹出）。0.7.6 及以前这一下被丢掉，休息走完后界面一直停在“休息中”。
- `FocusSettings`：番茄 25、短休息 5、长休息 15（分钟），每 4 个一次长休息，自动开始下一个默认关；另有声音设置 `focusEndSound`（番茄结束提示音）、`breakEndSound`（休息结束提示音，可选颂钵 / 木琴 / 竖琴 / 八音盒 / 风铃 / 水滴或“无”）、`ambientSound`（专注背景音，可选和弦 / 琴声 / 雨夜 / 深空 / 雨声 / 溪流 / 海浪 / 篝火 / 棕噪音 / 时钟，空的是“无”）、`ambientVolume`（1–100，默认 60）；存 `key_values` 的 `focus.settings`，JSON 键名和 MyGo 版一致。
- 声音（`FocusSounds`、`FocusSoundPlayer`、`apple/App/Sounds/`）：提示音 `.caf` 和循环背景音 `.m4a` 由 `apple/scripts/sounds.sh` 从 MyGo 版的合成器（`mygo/internal/sounds/cmd/gensounds`）导出，打进应用包根目录（`UNNotificationSound(named:)` 要求在根目录）。`FocusSoundPlayer.shared.install` 在应用启动时挂到 `FocusTimerStore`：番茄或休息走完时播放对应提示音（10 秒前的旧结束不补响；iPhone 在前台时通知不带系统音，免得和应用里的提示音叠在一起，退到后台则由通知发声）；专注或正计时运行中循环播放背景音并渐入渐出，iOS 上开 `UIBackgroundModes: [audio]` 锁屏继续播放。
  - 选背景音的地方有两处，改的是同一个设置：专注页计时器下面的 `FocusAmbientPanel`（一种一个图块，加音量），和专注设置里的菜单。没在专注时点了试听 8 秒，专注中直接换。
  - **循环的接缝**：AAC 会把文件最前和最后一小段压糊，直接首尾相接有一声“咔”（琴声最明显）。所以每个 `.m4a` 前后各多带 8192 帧循环里的内容（`gensounds -around`，`FocusSounds.loopMargin`，两边要一致），`FocusLoop` 读进内存时用前面那段和循环末尾交叉淡化再切掉。`FocusLoopTests` 对着包里的文件逐个查长度和接缝。
  - 截图和界面测试用 `focus:sound` 路由：番茄在跑、选了琴声，但不出声。
- 统计按开始时刻所在的那一天算（跨午夜的算前一天），时区由调用方传入。按天 / 周（周一起）/ 月的柱状图序列包括空的那几格；按任务 / 清单的分布从大到小，没有任务的归到 nil；某天的时间轴把跨午夜的截到当天。

### 倒数纪念日

- `Countdown`：`title`、`kind`（0 倒数日 / 1 纪念日 / 2 生日 / 3 节日）、`date`（事件本身的公历日期，农历的也存公历）、`lunar`、`repeats`（0 不重复 / 1 每年 / 2 每月）、`emoji`、`color`、`showInToday`、`reminders`、`pinnedAt`、`sortOrder`。`reminders` 和全天任务的提醒一样是相对那天 0 点的分钟数（提前 1 天 9:00 是 `-900`）。
- 下一次：还没到就是 `date` 本身；重复的取今天或以后的第一次。公历每年 / 每月遇到没有那一天的月份取月底（2月29日在平年是 28 日）。农历照重复任务的规矩：每年的取普通月（闰月出生的在那个月份的普通月过），没有三十的取二十九；每月的闰月也算一个月。
- 显示：纪念日到了以后从 `date` 往上数（已经 N 天）；其余数到下一次（还有 N 天），不重复的过了就数过了几天。格式有天数、年月天（按日对日数整月，月底照 `addingMonths` 封顶）、周天，零的部分不写，当天是“今天”。
- 岁数是周岁；农历生日过了农历生日才长一岁。
- 列表：置顶在前；每部分里还没到的按剩余天数从少到多，过了的按过去天数从少到多。“今天”里显示勾了 `showInToday`、下一次就是今天的。

### 四象限

- `MatrixPrefs` 存 `key_values` 的 `matrix.prefs`：四个象限，每个是名字加过滤规则（规则是和 `TaskFilter.rule` 一样的 JSON 文字）。默认按优先级：高 / 中 / 低 / 无。缺的象限用默认值补齐，多的丢掉。
- 分象限：未完成、没进垃圾桶、没删除的任务，放进第一个符合的象限，都不符合的不显示；象限内排序和列表按时间排一样（置顶在前，然后日期、时间、优先级）。
- 任务行（`MatrixTaskRow`）：标题下面一行是日期、清单，后面跟标签（和任务列表一样写成 `#工作`，最多三个）。象限块的宽度跟着窗口变，这一行用 `ViewThatFits` 从三个标签试到零个，放不下的标签整个不显示，不截断。iPhone 的四个小块每个任务只有一行标题，没有这一行；进了象限页有。
- 样子（`MatrixStyle`）：四块各是一块象限色的色块，红、橙、蓝、绿按位置（`tint`）。卡片色上铺一层象限色（`fillOpacity`：浅色 10%、深色 12%；拖任务到上面时 18% / 22%），四周一圈 1pt 的象限色细边（`edgeOpacity`：浅色 26%、深色 30%），拖到上面时换成 2.5pt 的实色边。象限名用象限色（`title`：浅色往黑里压，橙、绿压得多一些，免得在色块上发虚；深色往白里提一点），数量和箭头照旧是次要色。iPhone 的紧凑四格是同一个 `MatrixBlock`，样子一样。点进象限的页不铺色：Mac 上标题前多一个象限色的数字圆点，iOS 上标题是数字圆点加象限色的名字。
- 拖进某个象限：用过滤器快速添加的那套提示（规则是“且”、某个字段只指定了一个值时才用）改清单（换清单时清掉分组）、日期（保留时间和时间段）、标签（加上）、优先级。改完不一定满足象限的全部条件。

### 四象限的排序

每个象限默认按时间排；按住任务右端的 ≡ 上下拖（`Components/ReorderStack.swift`，子任务也用同一套“只能上下”的拖法；每行整行都是鼠标停留的区域，`contentShape` 盖住把手的位置，不然把手藏着时不参与命中，鼠标移到把手上反而算离开了这一行，把手一闪就没）以后，四个象限都改成按 `sortOrder` 排（`MatrixPrefs.manualOrder`，存在 `matrix.prefs` 里，Flutter 版读不到这个字段就照旧按时间）。第一次切换时四个象限都先按看到的顺序重写 `sortOrder`（`matrixReorder`），先写库再改设置，免得闪一下。Mac 和 iPad 在象限块里拖，iPhone 进象限页点“排序”。

### 界面组件

`OpenTodoUI/Efficiency/` 里每个模块一个根视图，都是自包含的：输入是值，改动以“整条要写的记录”经回调交出去（删除、取消打卡就是带 `deletedAt` 的记录），自己不碰数据库。导航怎么挂由调用方决定。

- `HabitsRootView(habits:checkins:today:onSaveHabit:onSaveCheckin:newId:)`：周条（最近 7 天，点一天可补打卡）、按时段分组的打卡列表（打卡一次的点一下切换，计数的点一下加一步，右键 / 长按输入数量、放弃这天、取消打卡）、详情（统计、月历、热力图、归档、删除）、全部习惯、编辑器。
- `FocusRootView(timer:settings:sessions:tasks:lists:timeZone:onTimerChange:onSaveSession:onSettingsChange:onPickTask:onCreateTask:onEndScheduled:)`：计时器状态每次变化都经 `onTimerChange` 交出去保存，下次启动传回来就接着算；`onEndScheduled` 给出这一段结束的时刻（nil 表示没有在跑），调用方用它排通知；`onPickTask` 为 nil 时用内置的简单任务列表。内置的选任务框（`FocusTaskPicker`）上面一个输入框，既搜索也给新任务起名：给了 `onCreateTask`（调用方按快速添加的文字建任务、把建好的交回来）时，输入的名称没有同名的未完成任务就在列表第一行显示“新建任务”，回车或点它就建好并选中；有同名的，回车选中那个。列什么、回车做什么在 `focusPickList`（`FocusModel.swift`，有测试）。Mac 上打开就让输入框获得焦点，iPhone 上不（键盘会盖住半个列表）。
- `CountdownsRootView(countdowns:today:onSave:formats:onFormatChange:newId:)`：卡片的显示格式点数字切换，想记住就接 `onFormatChange`。
- `MatrixRootView(tasks:prefs:now:lists:onToggleDone:onOpenTask:onMoveTask:onQuickAdd:onPrefsChange:ruleEditor:)`：`onMoveTask(旧, 新)` 给出拖进别的象限后该保存的任务；`onQuickAdd(标题, QuickAddDefaults)`；`ruleEditor` 是规则编辑器的插槽，不给时用只选优先级的简单版。

调试路由 `-OTOpen habits|focus|countdowns|matrix[:状态]` 用内存里的演示数据打开，状态见 `EfficiencyDebug.swift` 文件头。

### 接入应用

- 四个模块是 `AppModule` 的 `matrix`、`focus`、`habits`、`countdowns`（⌘3–⌘6），`MacShell` 和 `ModuleScreen` 都交给 `EfficiencyScreen`（`Efficiency/App/`），它只管把模块自己的界面接到数据上，不带侧栏：Mac 上四个模块是窗口侧栏里的四行（行尾的近况是 `moduleBadge`，鼠标停一下的那句是 `efficiencySummary`：今天的打卡、今天的专注、最近的倒数日、紧急的任务数），iPad 上每个打开的模块一个标签。iPhone 上打开了一两个时也各占一个标签；三个以上合成一个“效率”标签（任务 / 日历 / 效率 / 搜索），显示上次用的那个，导航栏标题是切换模块的菜单（`toolbarTitleMenu`，只列打开的）。
- 状态在 `model.efficiency`（`EfficiencyModel`）：四个观察（第一次需要时启动，`RootView` 上的 `EfficiencyDebugPresenter` 在窗口出现时启动）、写操作（界面交出来的整条记录转成 `EfficiencyRepo` 调用；删除倒数日和专注记录带撤销）、专注计时器（每次变化存 `LocalSettings.setFocusTimer`，启动时读回并补算；别的模块在前台时每 5 秒看一次钟，走完的番茄照样记录）。
- 计时器关联的任务被删掉（进垃圾桶、永久删除，或者整行没了）时，`FocusTimerStore` 把 `taskId` 清掉（`watchTask`：按这个任务的 ID 观察数据库，换了任务就换着看），正在跑的照常跑、记下来的记录不带任务，下一次专注也不会落在已经删掉的任务上；从垃圾桶恢复不会自动关联回来。任务完成（或标为不做）时，专注中或暂停中保留关联让这段专注照常记在它名下，空闲（包括等着开始休息）和休息中自动取消关联（重复任务完成一次后本身仍是未完成，关联保留）。放在数据层是因为计时器整个应用只有一份，没有窗口开着时也要成立；界面这边圆环只认 `tasks` 里有的任务，找不到就显示“选择任务”（刚在选任务框里新建、快照还没到的那一下用 `added` 垫着，快照到了就丢掉，否则删了以后还会一直显示它的标题）。
- 专注结束的通知由 `FocusEndNotifier` 用固定 ID `opentodo.focus.end` 排（提醒调度只管数字 ID，不会动它），每次计时器变化重排或取消。
- 任务的右键菜单 / 详情的“更多”里有“开始专注”（`StartFocusButton`）：空闲时开始一个番茄并关联这个任务，已经在专注就改关联，然后切到专注模块。
- 专注里选任务时新建的任务走 `EfficiencyModel.addFocusTask`：`model.quickAdd` 带一个目标（收集箱、今天；文字里写了别的日期用文字的），所以不换视图、不打开任务、不出提示。
- “今天”智能清单顶上一行显示勾了“显示在今天”、今天正好是那天的倒数日（`TodayCountdownsRow`，在 `TaskListView` 里挂一行），点了打开倒数日详情。
- 四象限：任务来自 `model.data`，勾选走 `model.setDone`，点开走 `revealTask`，拖到别的象限写 `TaskRepo.updateTask`，块里的快速添加走 `model.quickAdd`（会识别日期等），象限的名字和规则用过滤器编辑器（`FilterEditor`）改，`MatrixPrefs` 存本机。
- `-OTSeed demo` 时 `EfficiencyDemo.seed` 经 `EfficiencyRepo` 写演示数据（六个习惯和几个月的打卡、最近十周的专注记录、七个倒数日），库里已有习惯就不写。

### 模块开关

设置里的“功能模块”（`ModulesSection`；Mac 在“通用”页，iOS 在账号下面、第一屏就能看到），四个效率模块各一个开关。

- **存在哪**：`FeatureModule`（`OpenTodoDomain/Modules.swift`）→ `AppSettings.modules`，即 `key_values` 的 `settings` 里的 `"modules":{"matrix":false,"habits":true}`。只在本机，不同步。只记选过的；没选过的只有专注算打开（`AppSettings.isOn`），读不出来的当没选过。有没有 `modules` 这个键（`modulesResolved`）表示自动打开的判断做过没有，还没做过时存别的设置不会写出这个键。
- **自动打开**（`adoptModules`，只开不关，选过的不动）：习惯、倒数日只要有没删除的记录就打开（归档的习惯也算）；四象限没有自己的数据，只在第一次判断时看库里有没有任务（从旧版本升级的有，新装的没有）。`AppServices.start()` 一开头用一个观察盯着，第一次在返回前就判断完，早于提醒和欢迎清单（欢迎清单里的任务不能算数）；以后同步拉回第一条习惯或倒数日时再判断一次。没有变化就不写库：退出登录会清空 `key_values`，下次启动要重新判断。
- **关掉以后**：入口都按 `model.enabledModules` 列；`switchTo` 不切到关着的模块，所以链接、窗口恢复都留在原处，旧通知由 `EfficiencyModel.open` 挡住。开关变了，`RootView` 调 `modulesChanged()`，正在看的模块被关掉就回到任务。别处的东西用 `model.isOn(_:)` 判断（“开始专注”、“今天”顶上的倒数日、菜单栏小窗的“今日专注”），设置里的专注看 `settings.isOn(.focus)`。桌面小组件不受影响。
- **提醒**：`reminderEvents(_:settings:…)` 先去掉关着的模块的习惯和倒数日。改了开关要调 `ReminderController.settingsChanged()` 重排，设置界面已经调了。专注结束的通知不归它管，所以计时没结束时（暂停、休息也算）专注的开关点不动。
- **调试入口**：`-OTOpen habits|focus|countdowns|matrix` 会先打开那个模块，`-OTSeed demo` 每次启动都打开全部四个。要看关掉以后的样子，不带 `-OTSeed` 启动：空库就是新装的样子（只有专注）；要有数据，先用 `-OTSeed demo` 填好一个库，再不带它打开同一个库，在设置里关。

## 9. 系统集成

小组件、分享扩展、快捷指令 / Siri、Spotlight、macOS 菜单栏小窗和全局快捷键。和扩展共用的逻辑在 `OpenTodoSystem`（有测试），应用这边的在 `OpenTodoUI/System/`。

### 目标和 entitlement

| 目标 | 包名（调试版 / 正式版） | 内容 |
|---|---|---|
| `OpenTodo` | `com.liaoxingyi.opentodo.dev` / `com.liaoxingyi.opentodo` | 应用；`Intents/`、`App/AppShortcuts.swift` 和 `App/AssistantIntent.swift`（Siri 的“记一下”，只在应用里） |
| `OpenTodoWidgets` | `….widgets` | 小组件：今天（小 / 中 / 大，中大号带麦克风）、快速添加、倒数日（可选哪个）、习惯、专注（小 / 中）；iPhone 上今天、倒数日、习惯、专注另有锁屏 / StandBy 的尺寸；专注的实时活动（只 iPhone）；控件“和 OpenTodo 说”“专注”；`Intents/` |
| `OpenTodoShare` | `….share` | 分享扩展：文字 / 链接存成任务 |

- 三个目标都有 App Group entitlement，组名是构建设置 `OT_APP_GROUP`（`project.yml` 顶上）：iOS 是 `group.com.liaoxingyi.opentodo`，调试版加 `.dev`；macOS 带团队前缀 `$(TeamIdentifierPrefix)group.com.liaoxingyi.opentodo(.dev)`。组名也写进各自 Info.plist 的 `OTAppGroup`，数据层的 `AppDatabase.defaultURL()` 读它。
- 链接的 scheme 是构建设置 `OT_URL_SCHEME`：正式版 `opentodo`，调试版 `opentodo-dev`（两个版本能同时装）。写在 Info.plist 的 `CFBundleURLTypes` 和 `OTURLScheme`。
- macOS 的应用和扩展都开沙盒（扩展必须）；应用另有 `network.client`，和给外部 agent 监听本机端口用的 `network.server`（[mcp.md](mcp.md)）。

### 数据怎么共享

- 数据库在 App Group 容器里（`Library/Application Support/opentodo.sqlite`）。第一次在容器里打开时，把老位置（Flutter 版或没有 App Group 时的 Swift 版）的库复制进去，老文件留着当备份（`AppDatabase.moveIntoGroup`）。
- 小组件只读打开（`WidgetStore`，没有库时当作空的）。小组件上的勾选、分享扩展、快捷指令用 `SharedWriter` 经 `TaskRepo` 写，行照常标记待同步，应用下次同步时发出去。
- 写完发一个 Darwin 通知（`ChangeSignal`，名字以组名开头，macOS 沙盒才放行）；应用收到、或回到前台时，进程级的 `SystemSync` 读一遍数据交给登记过的每个 `AppModel`（各窗口的、菜单栏小窗和快速添加面板共用的那个；GRDB 的观察看不到别的进程的提交）。窗口全关了也照样（macOS 上应用还开着菜单栏和快捷键）。iOS 退到后台时应用让 GRDB 放开文件（`AppServices.appDidEnterBackground`），否则会被系统杀掉（0xdead10cc）。
- 同一个进程里所有窗口、菜单栏小窗、快速添加面板共用应用的 `AppServices`（一个数据库连接池），一处改了处处看得到。
- 数据变了（应用里写的，或别的进程写的），1 秒后（防抖）`WidgetCenter.shared.reloadAllTimelines()`，同时重建 Spotlight 索引；这也在 `SystemSync` 里，盯的是数据库本身，不靠窗口（未完成的任务，标题、清单、日期、备注第一行，标签当关键词）。今天小组件的时间线按“今天的任务到点变红的时刻”和零点刷新（`widgetRefreshTimes`）。`SystemSync` 只看任务那几张表（`TaskData`），专注计时器（`key_values`）和专注记录变了不会经它刷新，专注小组件和控件由 `FocusSystem` 自己刷新（见下面“专注”）。

### 链接

`opentodo://task/<id>`、`list/<id>`、`today`、`quickadd`、`habits`、`countdowns`、`focus`、`review`（`AppLink`）。小组件点任务、Spotlight 结果、“打开清单”快捷指令、菜单栏小窗点任务都走它，由根视图的 `SystemIntegration` 交给 `model.open(_:)` 打开；习惯、倒数日、专注切到对应的效率模块（习惯小组件、倒数日小组件、菜单栏的“今日专注”），模块关着时留在原处；`review` 打开回顾（`model.openReview()`，周日的回顾提醒点开也走它）。

给 AI 助手的 `navigate` 用的几种（Mac 上助手在全局浮窗里跑，用的是菜单栏那个看不见窗口的 `AppModel`，只能经链接打开主窗口）：

- `opentodo://view/<smart>`：today / tomorrow / next7 / inbox / completed / trash（`SmartKind` 的名字），切到任务模块的那个视图。
- `opentodo://tag/<名字>`、`opentodo://filter/<id>`：标签、过滤器。名字和 ID 做百分号编码。
- `opentodo://review`：回顾（`navigate` 的 `view` 填 `review`，`NavigationTarget.review`）。
- `opentodo://calendar`：日历，停在上次的日子和模式；`opentodo://calendar/<YYYY-MM-DD>?mode=<模式>` 设锚点和模式（`CalendarMode` 的名字：day / threeDays / week / month / agenda / year / multiWeek，`threeDay` 也认），两个都可以单给（`calendar?mode=week`）。日期或模式不认识时整条链接不认。

AI 助手的面板（`opentodo://assistant`，由 `AppModel.openAssistant(listen:text:)` 打开）：

- `opentodo://assistant?listen=1`：打开面板并马上开始听，轻按模式，安静 1.5 秒自动发送（和点面板上的麦克风一样，`assistant.startListening(endsBySilence: true)`）。控制中心控件和今天小组件的麦克风用它。AI 助手关着也照样听，发出去后照规矩存进收集箱。
- `opentodo://assistant?text=<原话>`：打开面板，原话放在输入框里、不发送（Siri 说“需要在应用里确认 / 接着说”之后打开应用用它），用户看一眼再发。正在处理一句时不改输入框。
- `opentodo://assistant`：打开面板，准备打字。`listen` 认 `1` / `true` / `yes`；原话里的 `&`、`=`、`+` 也编码。

生成链接用 `AppLink.….url()`，别自己拼。

### App Intents

“添加任务”（标题、可选日期、可选时间、可选清单，不打开应用；只给时间就是今天，`intentDue`）、“打开清单”、“完成任务”（只给小组件按钮用）。应用自带 App Shortcuts 短语（“用 OpenTodo 添加任务”）。倒数日小组件的“选择倒数日”也是一个 intent。AI 助手的两个（“用 OpenTodo 记一下”、“和 OpenTodo 说”）见下面。

### AI 助手的系统入口

**Siri / 快捷指令“用 OpenTodo 记一下”**（`App/AssistantIntent.swift` 的 `AssistantCommandIntent`）：

- 参数是一段文字。对 Siri 说“用 OpenTodo 记一下”，它追问“要记什么？”；快捷指令里可以直接传文字。App Shortcuts 短语（`App/AppShortcuts.swift`，排第一个）：“用 OpenTodo 记一下 / 记个事”“OpenTodo 记一下”“让 OpenTodo 帮我（记一下）”“告诉 OpenTodo”“和 OpenTodo 说”。短语里放不了任意文字，所以都是 Siri 追问内容。系统上限是 10 个 App Shortcuts、共 1000 条短语，现在 3 个。
- 放在 `App/`，**不放 `Intents/`**：`Intents/` 也编进小组件扩展，扩展读不到钥匙串里的登录令牌和自定义密钥。所以它总在应用的进程里跑（应用没开时系统在后台启动它，`OpenTodoApp.init` 照常执行），用的是应用自己的 `AppServices`：`OpenTodoApp.init` 里 `BackgroundAssistant.register(services)`，intent 调 `BackgroundAssistant.run(text)`（`OpenTodoUI/System/BackgroundAssistant.swift`）。
- `supportedModes = [.background, .foreground(.dynamic)]`：在后台跑，不打开应用（iOS 26 起代替 `openAppWhenRun = false`）。
- 一轮的规矩在 `BackgroundCommand`（`OpenTodoAssistant`，有测试），见第 10 节“Siri 里跑一句”。结果是 `BackgroundOutcome`：`.done`（念模型最后的回答）、`.needsApp`（要确认、追问、建议）、`.savedToInbox`（念“AI 暂时用不了，已经存进收集箱”）、`.failed`。
- `.needsApp` 时 Siri 念出原因（“‘…’需要在应用里确认。”或者追问的问题和选项，加“请在应用里接着说”），再问“要打开 OpenTodo 吗？”（`continueInForeground`，用户说不就到此为止）；同意就打开 `opentodo://assistant?text=<原话>`，面板里放着原话，用户自己再发一次，确认卡片或追问在应用里照常出。不能转到前台的场合（`canContinueInForeground` 为假）只念原因。
- **提醒**：intent 和窗口用同一个连接池，写完窗口、小组件、Spotlight 马上看得到（`SystemSync`）。iOS 上应用在后台时数据库是挂起的，所以整句在 `lifecycle.awake("用 OpenTodo 记一下")` 里跑（和通知按钮一样：恢复数据库、拿一个后台任务，完了再挂起）；最后 `reminders.scheduleNow()` 不等防抖、不管提醒有没有 `start` 过，按库里现在的数据把提醒交给系统，所以新任务的提醒当场就排上，不用等应用下次运行。（分享扩展、小组件写的还是要等应用下次运行，它们在别的进程里。）
- 写完调 `WidgetCenter.shared.reloadAllTimelines()`，不等 `SystemSync` 的 1 秒防抖（进程可能马上被挂起）。
- Mac 上同一个 intent，快捷指令和 Siri 都能用（应用目标两个平台共用）。

**控制中心 / 锁屏控件“和 OpenTodo 说”**（`Widgets/AssistantControl.swift`，iOS 18+ / macOS 26 的 `ControlWidget`，kind `assistant`）：一个按钮，动作是 `ListenToAssistantIntent`（`Intents/AssistantIntents.swift`，`supportedModes = .foreground(.immediate)`：先把应用调到前台，在应用的进程里跑），它打开 `opentodo://assistant?listen=1`。iPhone 上可以放控制中心、锁屏底部、操作按钮；Mac 上放控制中心或菜单栏。

**今天小组件的麦克风**：中号、大号的标题行右边一个麦克风（`Link` 到 `opentodo://assistant?listen=1`）；小号放不下，不加。

### 专注：实时活动、小组件和控件

番茄计时器整个应用只有一份（`AppServices.focusTimer`，第 8 节），系统里看得到它的地方都跟着它走，按钮也都改它，不在扩展里另存一份计时状态。

- **一处驱动**：`FocusSystem`（`OpenTodoUI/System/FocusSystem.swift`），`OpenTodoApp.init` 里 `FocusSystem.shared.start(services:)`。它用 `Observations { store.timer }` 盯着计时器：不管是专注页、菜单栏、任务的“开始专注”还是下面的按钮改的，每次变化都 `reloadTimelines(ofKind: "focus")`、`ControlCenter.shared.reloadControls(ofKind: "focus")`，iPhone 上再同步实时活动；专注记录写进库时也刷新小组件（今天的番茄数）。启动时先同步一次，上次进程留下的实时活动在这里更新或结束。
- **显示什么**在 `OpenTodoSystem/FocusWidgetContent.swift`（有测试，`FocusWidgetTests.swift`）：`focusLiveState(timer, taskTitle:, now:)` 是实时活动的内容（`FocusLiveState`：阶段 专注 / 短休息 / 长休息 / 正计时、暂停没有、计时的起止、暂停时停住的秒数和进度、任务标题、按钮）；空闲时为 nil。倒计时的起点按暂停挪后（`end - 时长`），所以 `ProgressView(timerInterval:)` 画出来的进度是去掉暂停的。
- **按钮**（`Intents/FocusIntents.swift`）：`ToggleFocusIntent`（空闲开始一个番茄、专注中暂停、暂停时继续）、`EndFocusIntent`（和应用里第二个按钮一样：番茄是放弃，满 5 分钟记下专注时长、不算番茄；正计时是结束）、`SkipBreakIntent`、控件的 `SetFocusRunningIntent`（`SetValueIntent`：开 = 开始 / 继续，关 = 暂停；休息中关掉是结束休息，开了自动开始也不接着开番茄）。规则是纯函数 `applyFocusRemote`。iOS 上它们是 `LiveActivityIntent`：系统在**应用的进程**里跑（没运行就在后台启动它，不调到前台），经 `FocusRemote.handler`（`FocusSystem` 登记，和 `BackgroundAssistant.register` 一样的做法）拿到应用的 `FocusTimerStore`；整段在 `lifecycle.awake("专注")` 里（后台时数据库是挂起的），先存这一下结束的记录、再存计时器，最后同步实时活动和小组件，然后才返回。从外面开始专注而专注模块关着时，顺手把模块打开。
- **macOS 没有 `LiveActivityIntent`**（SDK 里标着 `macOS, unavailable`，ActivityKit 也是），所以 Mac 上小组件和控件的按钮做不到“不打开应用就改计时器”：同样几个 intent 在 macOS 上是普通的 `AppIntent`，`supportedModes = .foreground(.immediate)`，把应用调到前台、在应用的进程里改计时器，再打开专注页（`opentodo://focus`）。万一在扩展里跑了（没有登记的 handler），也只是打开专注页。真桌面上还没点过。
- **实时活动**（只 iPhone，`Widgets/FocusLiveActivity.swift`；属性 `FocusActivityAttributes` 在 `OpenTodoSystem`，`#if os(iOS)`，应用和扩展共用；`NSSupportsLiveActivities` 在 `project.yml` 的应用 Info.plist 里）：番茄、休息、正计时在跑（或暂停）时有一个，锁屏和灵动岛显示阶段、倒计时（`Text(timerInterval:)`，暂停时是停住的数字）、进度条、任务标题、正在放的背景音（`FocusLiveState.soundId`，所以 `FocusSystem` 也盯着 `ambientSound`），灵动岛收起时左边是跟着走的进度环（`FocusRingMark`），展开时最高 160pt、超出的部分系统直接切掉（先切到的是按钮下沿，加内容或放大字号后要看截图），按钮暂停 / 继续、放弃（正计时是结束），休息时只有跳过休息。同一时间只留一个，内容变了才 `update`。空闲了就结束：番茄走完（下一个是休息）留一句“番茄完成，休息一下吧”、休息走完留“休息结束”，10 分钟后消失（`focusLiveEnding`、`focusLiveLingerSeconds`）；手动放弃、跳过、结束的马上消失；下一段开始时留着的那句先撤掉。应用挂起时一段走完，没人更新它：`staleDate` 设成这段的结束时刻，过了这个点视图看 `context.isStale` 显示“番茄完成 / 休息结束”，应用下次运行时 `FocusTimerStore` 补算，`FocusSystem` 跟着更新或结束它。
- **专注小组件**（`Widgets/FocusWidget.swift`，kind `focus`，iOS 主屏和 Mac 桌面的小 / 中号，iPhone 还有锁屏的圆形和矩形）：空闲时今天的番茄数、专注时长和“开始专注”；跑着时阶段、走着的倒计时、任务、进度条和暂停 / 继续（休息是跳过休息；中号另有放弃 / 结束）。只读：从 `key_values` 的 `focus.timer` 读计时器（`WidgetStore.focusTimer`），自己用 `tick` 算出后面几段：时间线在每段结束的时刻和零点各有一条（`focusWidgetEntries`，最多 8 条，`.atEnd`），应用没运行时也能接着走对（番茄走完、休息开始、今天的番茄数加一）。
- **控件“专注”**（`Widgets/FocusControl.swift`，`ControlWidgetToggle`，kind `focus`）：iPhone 的控制中心、锁屏底部、操作按钮，Mac 的控制中心和菜单栏。开着 = 番茄、休息或正计时在跑（暂停算关）；值从存着的计时器补算（`focusControlValue`），旁边一行字是“专注中 / 短休息 / 已暂停 / 开始专注”。
- **锁屏和 StandBy 的小组件**（只 iPhone，`Widgets/AccessoryWidgets.swift`，文字在 `OpenTodoSystem/AccessoryContent.swift`）：今天（圆形：剩下几件，外圈是今天完成的比例，`todayDoneCount`；矩形：接下来两件；一行：“今天还有 N 件”）、习惯（圆形：今天打卡的进度）、倒数日（圆形 / 矩形 / 一行）、专注（见上）。锁屏是单色的（`widgetRenderingMode == .vibrant`），意思靠形状和粗细，不靠颜色；圆形底下垫 `AccessoryWidgetBackground()`；该着色的部分 `widgetAccentable()`；只有全彩（`.fullColor`）时才用强调色和过期的红。StandBy 用的是主屏的小号小组件（背景系统会去掉）。
- 截图和测试：`UITestsIOS/Efficiency/FocusLiveActivityUITests.swift` 在模拟器里开始专注，截灵动岛（收起、展开）和锁屏，再在锁屏的实时活动上点“暂停”，看应用的计时器停了（活动换成“继续”），点“放弃”活动消失；截图在测试结果的附件里（`xcrun xcresulttool export attachments`）。锁屏小组件模拟器里要手动摆上去才看得到。

### macOS：菜单栏和快捷键

- 菜单栏小窗（`MenuBarExtra`，窗口样式）：今天的任务（勾选完成、点一下在主窗口打开）、一行快速添加（加到今天）、今天的专注时长（专注关着时没有）、底部一个麦克风（AI 助手关着时没有）：点了浮出 AI 浮窗开始听，说完停一下自动发送。
- 全局快捷键有两个，用 Carbon 的 `RegisterEventHotKey`（沙盒里能用，不要辅助功能权限）：
  - **快速添加**，默认 ⌃⇧A。按下后屏幕上方浮出一行快速添加（非激活的 `NSPanel`，像 Spotlight），就是任务模块的快速添加输入框，带解析高亮；回车添加到收集箱（写了日期就按日期）并消失，Esc 或点别处取消。
  - **AI 助手**，默认 ⌃⇧Space（`HotKey.assistantDefault`）：按住说话、松开发送，轻按打开指令条。
- `GlobalHotKey`：每个快捷键用自己的 ID 注册（`HotKeyRole`：快速添加 1、AI 助手 2，签名都是 `'OTqa'`）。整个应用只装一个事件处理函数，同时收按下和松开（`kEventHotKeyPressed` / `kEventHotKeyReleased`），用 `GetEventParameter(kEventParamDirectObject, typeEventHotKeyID)` 读出是哪个键再分发；不是自己的键返回 `eventNotHandledErr`。以前所有键共用 ID 1、每个键各装一个处理函数，后装的会把两个键都吃掉。
- **按住说话的判定**是纯值 `PushToTalk`（`OpenTodoSystem`，时间由调用方传）：按下后 0.3 秒内松开是 `.tap`；按住到 0.3 秒（`SystemServices` 按下时起一个计时器）是 `.holdBegan`，开始录音；之后松开是 `.holdEnded`，结束并发送。按住时键盘自动重复的按下、没按下就来的松开、上一次按下留下的计时器都忽略；计时器还没跑（主线程忙）就松开的，算轻按。
- `SystemServices` 两个快捷键各记各的状态（`HotKeyStatus`：关着 / 已注册 / 被别的应用占用 / 重复）。两个设成同一组键时快速添加保留，AI 助手的不注册、记成“重复”（`HotKeyPlan`），设置里提示“和快速添加的快捷键重复”，不说成被别的应用占用。改设置时先注销变了的、再注册新的，所以两个键可以互换。
- AI 助手快捷键的动作是注入的回调：`SystemServices.shared.onAssistantTap`（打开指令条）、`onAssistantHoldBegan`（开始听）、`onAssistantHoldEnded`（结束并发送）。`SystemServices.start` 里由 `AssistantPanelController.shared.install()`（`System/AssistantFloatingPanel.swift`）接上；AI 助手关着时按了什么也不做。
- 设置 → 快速添加：菜单栏开关；快速添加、AI 助手各一组：开关、快捷键录制（`HotKeyRecorder`，“恢复默认”回到各自的默认键）、冲突提示。存在本机 UserDefaults（`IntegrationPrefs`：`OTQuickAddHotKey(Enabled)`、`OTAssistantHotKey(Enabled)`），不同步。
- 脚本启动的调试版（带 `-OTDatabasePath`）两个快捷键都不注册，免得抢走用户的键。截图用 `-OTOpen system:menubar|quickpanel|settings` 把它们摆进主窗口。

### macOS：外部 agent（MCP）

规则、工具、协议和两个客户端的文件对照见 [mcp.md](mcp.md)。Swift 版这边：

- `MCPService`（`OpenTodoUI/System/`，主 actor）由 `SystemServices.start` 建，一直活到应用退出，窗口全关了也能连；设置 → AI 助手 的最后一节（`MCPSettingsSection`）读它的状态。开关和端口在 `IntegrationPrefs`（`OTMCPEnabled`、`OTMCPCanWrite`、`OTMCPPort`），令牌在钥匙串（`KeychainTokenStore.usable`，和自定义 AI 服务的密钥一样先试数据保护钥匙串、再试登录钥匙串）。改了什么都排进一条任务链，朝最新的选择收敛（`apply`），所以连着拨几下开关不会乱。
- `MCPServer`（`OpenTodoSystem`，`#if os(macOS)`）用 `NWListener` 监听，一个连接一个请求。用 `NWConnection.send` 时每次都要 `isComplete: true`（关写方向靠 `.finalMessage`）：先发的 `100 Continue` 标成没完，后面的回应就一直排着出不去。
- “AI 助手”是设置里最长的一页，屏幕放不下时在页里滚动（`FitOrScroll`），别的页照旧有多高就多高。

### 语音（`OpenTodoUI/Assistant/Voice/`，Swift 版）

AI 助手的语音输入，设备上识别，音频不出设备。

- **`VoiceCapture`**（`@Observable`，界面用的）：`start(contextualStrings:endsBySilence:)` 返回 `AsyncStream<VoiceEvent>`：`.partial(到目前为止的全文)`、`.level(0…1)`、`.downloading(0…1)`、`.final(全文)`、`.failed(VoiceFailure)`，最后一个是 `.final` 或 `.failed`（`cancel()` 时什么也不发，流直接结束）。`stop()` 结束并返回全文（失败或取消过返回 nil；还在准备、下载时停下返回空串）。同样的状态也在对象上（`phase`、`transcript`、`level`），`VoiceCapture.downloadingText(_:)` 给出“正在下载语音模型（42%）”。上下文词传清单名和标签名。
  - 按住说话：`start()`，松开时 `await stop()`。轻按开始：`start(endsBySilence: true)`，说过话以后连续 1.5 秒电平低于阈值就自己结束；一直没说话 8 秒也结束（`SilenceRule`）。
  - 一个面板一个 `VoiceCapture.forLaunch(debug)`：平时是真的识别，调试启动带 `-OTFakeSpeech <文字>` 时换成假的。
- **`VoiceSource`** 协议是可以换掉的那一层：`start(_:send:)`（准备好、开始听以后返回，不能开始就抛 `VoiceFailure`）、`stop()`、`cancel()`。
  - `SpeechVoiceSource`：先查麦克风和语音识别权限（没决定过就问；拒绝了报 `.permissionDenied`，文案指到系统设置）；`SpeechTranscriber` 在这台设备可用且支持这个语言时用它（`progressiveTranscription`），否则用 `DictationTranscriber`（`progressiveShortDictation`），都不支持报 `.unsupportedLanguage`；模型没装时用 `AssetInventory.assetInstallationRequest` 下载，报 `.downloading`；然后 `SpeechAnalyzer`（`AnalysisContext.contextualStrings[.general]` 放上下文词），喂麦克风的音频（转成 `bestAvailableAudioFormat`）。结果一句一句来：还在猜的那句（volatile）随时被替换，定下来的接到后面（`VoiceText.join`：中文直接接，英文单词之间加空格）。2026-12 在 macOS 27 SDK 上用合成的中文语音核对过：zh-CN 走 `SpeechTranscriber`，数字会写成“下午 3:00”。
  - 采音 `AudioInput` 是 `nonisolated` 的类：`OpenTodoUI` 默认在主线程，`installTap` 的回调跑在音频线程，被推断成 `@MainActor` 会直接崩。它在音频线程里转格式、算电平（`VoiceLevel`：RMS 换成分贝，-50 dB → 0、-10 dB → 1），经 `@Sendable` 回调交出去，由 `SpeechVoiceSource` 回到主线程。权限请求（`VoicePermissions`）也是 `nonisolated`，理由一样。iOS 上开始时把 `AVAudioSession` 设成 record，结束后恢复原来的类别。
  - `FakeVoiceSource("文字")`：一个字一个字吐 `.partial`（带电平），然后安静，等 `stop()` 或静音检测结束；`finishesByItself: true` 时自己发 `.final`。测试和 `-OTFakeSpeech` 用它。
- 语言：`VoiceLocale.current()`，UserDefaults 的 `OTVoiceLocale`（本机，不同步；设置界面还没做），没有时取系统的第一语言；中文用 zh-CN（繁体 zh-TW、香港 zh-HK）。
- 权限配置在 `project.yml`（App 的 Info.plist 是它生成的）：`NSMicrophoneUsageDescription`、`NSSpeechRecognitionUsageDescription`；macOS 的 `App/OpenTodo.entitlements`（手写的）加了 `com.apple.security.device.audio-input`。
- 测试：`OpenTodoUITests/VoiceTests.swift`（电平、静音检测、语言、拼句子，`VoiceCapture` 对着假识别的各种时序）。真麦克风和真识别要在真机上说话才验证得了。

### 真机签名（第一次给 iPhone 编时，账号主人自己做）

模拟器和 macOS 调试版不用开发者后台做任何事。给真机签名时，iOS 的 App Group 要在开发者账号里有：

1. `build.sh` 默认**不**带 `-allowProvisioningUpdates`，不会改账号。要让 Xcode 自动注册时显式打开：`OT_ALLOW_PROVISIONING=1 ./scripts/build.sh …`（或在 Xcode 里打开工程，Signing & Capabilities 里勾上 App Groups，点 Fix）。
2. 它会做的事：在 developer.apple.com 注册 App Group `group.com.liaoxingyi.opentodo`（调试版 `.dev`），给 `com.liaoxingyi.opentodo(.dev)`、`….widgets`、`….share` 三个 App ID 开 App Groups 能力并选上这个组，重新生成开发用的描述文件。手动在网页上做也一样。
3. 之后正常编、装。macOS 用团队前缀的组名，不需要注册。

### Release 配置

- 只看能不能编：`OT_CONFIGURATION=Release ./scripts/build.sh macos`（或 `ios`，模拟器），产物在 `.derived/Build/Products/Release/`、`Release-iphonesimulator/`。**不要运行**：Release 是正式包名 `com.liaoxingyi.opentodo`，一跑就打开用户真实的数据库和 App Group 容器。
- 现在两个平台都编得过，不需要开发者后台做任何事：macOS 用开发证书签名（发布的用 Developer ID，见下面“发布”），组是带团队前缀的 `<团队>.group.com.liaoxingyi.opentodo`，不需要描述文件；iOS 模拟器不签真实描述文件。应用、`….widgets`、`….share` 三个包名和 `opentodo` 这个 scheme 都按正式版的出来。
- 还没做、需要账号主人做的：给 iPhone 编 Release（和调试版一样，先在开发者账号里注册 `group.com.liaoxingyi.opentodo` 并给三个 App ID 打开，见上面“真机签名”），会动账号。macOS 版发给别人见下面“发布”。

### 发布（macOS）

只发 macOS 版：GitHub Release 上放 `OpenTodo-<版本>.dmg`、`.zip`、自动更新用的 `appcast.xml` 和 `.delta`（见下面“自动更新”）、`SHA256SUMS`，Homebrew 装的是 `kadaliao/tap` 里的 `opentodo` cask（用 DMG）。iOS 版不在这里发。

1. 改动随手记进根目录 `CHANGELOG.md` 的“未发布”。发版时把它改成 `## [x.y.z] - 日期`，写给用户看的话：发布页的说明就是这一节。
2. 改 `project.yml` 的 `MARKETING_VERSION`（三个 Info.plist 都引用它，改完跑 `generate.sh`），提交并推送。
3. `cd apple && ./scripts/release.sh --publish`。它先检查：工作区干净、HEAD 就是 origin/main、标签 `v<版本>` 没被别的提交占、这个版本的 Release 还没有、更新记录里有这一节。然后编 Release、签名、公证并装订 App 和 DMG（要联网，几分钟），打出安装包和更新文件，打标签推上去，建 GitHub Release，最后触发 tap 的 `bump.yml`：它把 cask 的版本号和 sha256 改成新的（不触发也会在 6 小时内自己跑）。

- 签名用 Developer ID Application 证书，开 Hardened Runtime，不带 `get-task-allow`，不要描述文件（macOS 的 App Group 带团队前缀）。没有描述文件就没有 `application-identifier`，同步登录的令牌存在登录钥匙串里（`TokenStore`）。从开发证书签的版本换过来，第一次打开时系统可能问能不能读这一项，点“始终允许”。
- 公证用 App Store Connect 的 API key：`NOTARY_KEY`（.p8 文件）、`NOTARY_KEY_ID`、`NOTARY_ISSUER`，都没给时从 `~/.appstoreconnect/notary.env` 读（和 suck-my-disk 的发布脚本共用）；也可以用 notarytool 存在钥匙串里的配置（`NOTARY_PROFILE`，不在登录钥匙串里时再给 `NOTARY_KEYCHAIN`）。凭据在编译之前就先试一次。只想看看能不能签：`NOTARIZE=0 ./scripts/release.sh`，不公证、不能发布，产物在 `apple/build/release/`。
- 公证 DMG 时停在 “Conducting pre-submission checks … initiating connection” 不动、几分钟都拿不到 Submission ID：多半不是网络。0.7.4 发版时刚做好的 DMG 一直挂载着（`hdiutil info` 里有它，`diskimages-helper` 开着这个文件，原因不明），notarytool 卡在打开文件那一步，等了两个小时。现在脚本公证前先把它卸下来。碰到别的情况，先 `sample <notarytool 的 pid>` 看它卡在哪，再 `lsof <dmg>` 看谁开着这个文件。中途卸下来会让那一次 notarytool 报 “must be a zip archive …”，DMG 本身没坏（`hdiutil verify` 能过），重新提交就行。
- Build number 是提交数（`git rev-list --count HEAD`），只会变大。
- 编出来的 App 不留在构建目录、也从 LaunchServices 注销：它是正式包名，一打开就用真实数据库。
- cask 的 `zap` 会删掉 App Group 容器，数据库就在里面（同步过的服务器上还有）。
- 产品网站（`site/`，推到 main 由 GitHub Pages 发布）的下载按钮和版本号在页面打开时从 GitHub 取最新一版，发版不用改网站；页面里写死的版本只是取不到时的后备（Windows、Linux、Android 的下载各自找带着它文件的最新一版，用这几个系统打开时顶上的按钮换成那个平台的）。有新功能要上网站时改 `site/index.html`，截图用 `site/scripts/images.sh` 重新截（Mac 的要在屏幕没锁、有屏幕录制权限的终端里跑）。

### 自动更新（macOS，`OpenTodoUpdates/MacUpdater.swift`、`OpenTodoUI/Settings/SoftwareUpdates.swift`）

用 [Sparkle](https://sparkle-project.org)（版本钉在 `OpenTodoKit/Package.swift`，只有 macOS 链接它）。它管检查、下载、验签名、替换、重新打开和那几个窗口；我们只写了接它的一层和设置里的一节。Sparkle 要放在包的依赖里，不要写进 `project.yml`：写在那里时，`xcodebuild` 往 `OpenTodoKit/Package.resolved` 里加它，`swift build` 又删掉，工作区总是脏的。

- `MacUpdater` 启动 Sparkle（应用外壳在 macOS 上调它的 `start()`），把状态交给 `SoftwareUpdates`（`OpenTodoUI`，不依赖 Sparkle）；设置 → 关于的“软件更新”和菜单“检查更新…”都读写它。没有更新地址的构建（调试版、iOS）不启动，这两处也不出现。
- 每 24 小时查一次，默认开着，不先问（`SUEnableAutomaticChecks`）。开关和上次检查时间由 Sparkle 存在应用自己的 UserDefaults（`SU…`），不进数据库、不同步。
- 地址是 `releases/latest/download/appcast.xml`（`OT_UPDATE_FEED`）：标着 Latest 的那一版总是带 DMG 的那一版（MyGo 单独发版时用 `--latest=false`，见 [mygo.md](mygo.md) 第 9 节）。**每一版 Mac 版都要带 `appcast.xml`**，少了它，装好的应用就查不到更新；`release.sh` 会带上。
- 更新包用 ed25519 签名：公钥是 `project.yml` 的 `OT_UPDATE_KEY`，私钥在 `~/.config/opentodo/update-keys/sparkle.key`（不进仓库，要备份；`UPDATE_KEY` 可以换位置）。公钥跟着应用发出去以后不能改：签名对不上，装好的应用不装。`release.sh` 编译前先核对两半是一对。新建：`swift scripts/update-key.swift new <文件>`；看公钥：`… public <文件>`。
- 增量包：`release.sh` 拿最近三个带 `appcast.xml` 的版本的 zip 各做一个 `.delta`，从 `build/update-archives/` 取，没有就从 Release 下载。差得更远的版本下载整个 zip。`DELTAS=0` 不做。
- 沙盒应用不能自己替换自己，要经 Sparkle 的 Installer 服务：Info.plist 的 `SUEnableInstallerLauncherService`，加 entitlement 里 `-spks`、`-spki` 两个 mach-lookup 例外。
- Xcode 只给 `Sparkle.framework` 这一层签名，里面的 Installer、Updater、Autoupdate 还是 ad-hoc 签名，过不了公证。`scripts/sign-sparkle.sh` 从里到外重签一遍再签应用，`release.sh` 会调它。
- Homebrew 的 cask 标了 `auto_updates true`：`brew upgrade` 默认跳过它，`brew upgrade --cask opentodo` 点名时照样升级。
- 整条路在本机试（不碰正式版的数据）：编两个调试版，版本号一低一高，`build.sh macos` 后面加 `OT_UPDATE_FEED=http://localhost:<端口>/appcast.xml OT_UPDATE_KEY=<临时公钥> MARKETING_VERSION=… CURRENT_PROJECT_VERSION=…`，用 Developer ID 签（参数照 `release.sh`）并跑 `sign-sparkle.sh`；两个 zip 放进一个文件夹跑 Sparkle 的 `generate_appcast`（在 `.derived/SourcePackages/artifacts/sparkle/Sparkle/bin/`），起个本地服务器。启动低的那个，带 `-SUAutomaticallyUpdate YES`，它自己下载，退出时换成高的。一天只查一次：再试之前 `defaults delete com.liaoxingyi.opentodo.dev SULastCheckTime`。

### 测试和截图

- `OpenTodoSystemTests`：链接解析（包括 `assistant` 的往返和编码）、今天小组件显示哪些任务和刷新时刻、习惯 / 倒数日 / 专注的内容、专注的实时活动内容和怎么结束、按钮的规则、专注小组件的时间线和控件的值、锁屏小组件的文字（`FocusWidgetTests.swift`）、分享内容转任务、扩展写库、快捷键的显示和存储、两个快捷键重复时的判断（`HotKeyPlan`）、按住说话的判定（`PushToTalk`）、Spotlight 的内容。
- `OpenTodoUITests`：`AppLinkOpenTests`（链接打开哪个视图、日历的锚点和模式）、`VoiceTests`（语音）、`BackgroundAssistantTests`（Siri 那句在应用的服务上跑、提醒当场排上、后台时唤醒数据库再挂起、没登录存收集箱；`assistant` 链接打开面板开始听 / 放原话）。
- `OpenTodoAssistantTests/BackgroundCommandTests`：Siri 一轮的各种结果（见第 10 节）。
- Siri、控制中心控件、小组件的麦克风要在真机上试：模拟器里 Siri 不能用，控件和小组件只能手动摆上去看。
- 小组件的样子和分享扩展要在模拟器或真机上看（小组件预览截不了图）；macOS 的菜单栏小窗、快速添加面板、设置用上面的调试路由截图。

## 10. AI 助手（OpenTodoAssistant 和界面）

一句话说要做的事（“明天下午3点开会 #工作”“把工作清单里没日期的都挪到下周五”），助手在本机跑一个循环：系统提示 + 对话历史 + 此刻的上下文 + 这句话 → 模型 → 模型要调的工具在本机执行 → 结果回给模型 → …… 直到模型不再调工具，最多 8 次请求。写操作都走 `TaskRepo`，同步、提醒、小组件照常跟着变。模型走 OpenAI 兼容的 Chat Completions 流式接口：默认走自己的服务端（`/v1/ai/chat`，按账号计次数），也可以填用户自己的地址和密钥。

`OpenTodoAssistant` 这一层只有逻辑；界面在 `OpenTodoUI/Assistant/`，见本节的“界面”。

### 结构

| 位置 | 内容 |
| --- | --- |
| `OpenTodoDomain/Insights/` | 统计和计划的纯函数（下面“统计和计划”一节）：`TaskStats`、`PlanCandidates`、`ListGuess` |
| `OpenTodoData/EfficiencyRepo+Recorded.swift` | 习惯、打卡、倒数日的带记录写入，改动进同一个 `RowDiff`（`habits` / `checkins` / `countdowns`），`TaskRepo.restore` 一起撤；`readEfficiencyData()` 一次读出效率模块的数据 |
| `OpenTodoDomain/Assistant/` | 纯函数：`HabitPhrase`（“每周一三五”“每周3次”→ 习惯频率）、`WhenResolver`（`when` / `repeat` 交给快速添加解析，加上显式的 date / time / end / duration；读不完的说法报错让模型改用显式字段）、`ReminderPhrase`（“提前1天”“前一天晚上8点”→ 分钟偏移）、`TaskQuery`（`find_tasks` 的筛选和排序） |
| `OpenTodoData/TaskRepo+Recorded.swift` | 带记录的写入：每个写操作在一个事务里做完，返回 `RowDiff`（改了哪些行，前后各是什么）；`restore(_:)` 按字段撤回，返回 `RestoreReport` |
| `OpenTodoAssistant/` | 新库，依赖 Domain、Data、System，**默认不在主线程**（没有 `defaultIsolation(MainActor)`）。`OpenTodoUI` 依赖它 |

`OpenTodoAssistant` 的文件：

- `LLMClient.swift`：`LLMClient` 协议（`stream(_:) -> AsyncThrowingStream<LLMEvent, Error>`）、`OpenAICompatibleClient`（服务端 / 自定义两种 `Endpoint`）、SSE 解码（`ChatStreamDecoder`：工具调用的碎片按 index 拼起来，没收到 `[DONE]` 算网络错误）、`AssistantError`（每种错误一句中文 `message`）、`fetchAIStatus`（今天还剩几次）。
- `AIConfig.swift`：设置（`AIConfig`，存 UserDefaults，键名在 `AIPrefs`）；自定义密钥存钥匙串 `<bundleId>.ai` / `key`（`AIKeyStore`），**不和登录令牌共用，取不到钥匙串就不存，不落数据库**；`makeLLMClient` 按设置造客户端。经 OpenTodo 服务器时先看同意（`AIConsent`，UserDefaults 的 `OTAIServerConsentAt`，存同意的时间）：没同意就抛 `AssistantError.needsConsent`，客户端每次发请求前也再看一次（设置里撤回后，开着的会话也不再发）。界面接到它时把这句话挂起来（`AssistantModel.consentRequest`），弹 `AIConsentView` 说明发什么、经服务器转给 DeepSeek，同意后接着跑这一句、不同意把话放回输入框；Siri / 快捷指令没同意时回 `.needsApp`。自定义服务不问（地址是用户自己填的）。设置 → AI 助手 → 数据发送 能看到和撤回。
- `RefTable.swift`：给模型看的短号（任务 `t1`、清单 `l1`、分组 `s1`、过滤器 `f1`、子任务 `c1`、习惯 `h1`、倒数日 `d1`，收集箱固定 `inbox`），一次对话里不变。
- `ContextBuilder.swift`：把 `AssistantContext`（界面在主线程上拍的快照）写成一段文字：现在时刻、30 天内的节假日、正在看的视图、打开的和选中的任务、清单（带未完成数和分组）、常用标签、过滤器、打开的模块。有上限，同样的输入出同样的字（`@concurrent`，不在主线程上算）。
- `Prompt.swift`：系统提示，带版本号 `AssistantPrompt.version`。
- `Tools.swift`：20 个工具的固定 JSON Schema（按组：查询、任务写入、整理、界面、统计和计划、效率模块和设置）。
- `ToolExecutor.swift`：任务工具的执行；`ToolExecutor+Insights.swift`：`get_stats`、`get_schedule`、`plan_day`；`ToolExecutor+Efficiency.swift`：习惯、倒数日、专注、设置。`ToolExecutor.swift` 执行工具调用，检查参数；参数不对就把错误写成文字回给模型（它会改了再调），不抛给界面。名字按短号 → 不分大小写的全名 → 搜索（含拼音）找，多个对得上就返回候选（`candidates`）。要动界面的事（打开某个视图）走 `UIBridge`。
- `Policy.swift`：什么时候先问用户。
- `ChangeSet.swift`：一轮改了什么（结果卡片的每一行）和撤销。
- `AgentLoop.swift`：`AssistantSession`（actor）和它发出的事件。

### 公开接口（界面要用的）

```swift
// 造会话：一个窗口一个，放在界面模型里
let config = AIConfig.load()                                   // 设置页改完 config.save()
let client = try makeLLMClient(config: config, account: account, keys: AIKeyStore.default())
let session = AssistantSession(client: client, repo: repo, config: config, bridge: assistantModel)

// 发一句话：context 在主线程上拍（TaskData、现在、视图、打开 / 选中的任务、打开的模块）
let context = AssistantContext(data: data, now: now, timeZone: .current, viewName: "今天", view: .smart(.today),
                               openTaskId: openId, selectedTaskIds: selected, modules: enabledModules)
for await event in await session.send(text, context: context, tier: .fast) {   // 应用里一律 .fast
    switch event {
    case .stepStarted(let s), .stepFinished(let s): …      // 小标签：“查找 · 工作（6）”，s.isError 时标红
    case .changed(let c): …                                // 结果卡片的一行：c.title、c.marks（“日期 → 下周一”）、c.task
    case .needsConfirmation(let r): …                      // 确认卡片：r.items 每行可取消勾选
    case .question(let q): …                               // 追问：q.question、q.options（可能为空，自由输入）
    case .suggestion(let s): …                             // 建议卡片：采纳前什么都不写
    case .text(let delta): …                               // 模型的回答，一段段来
    case .remaining(let n): …                              // 今天还剩几次（只有服务端）
    case .failed(let e): …                                 // e.message 是给用户看的中文
    case .turnFinished(let r): …                           // 一定是最后一个：r.turn、r.changeSet（撤销全部用）、r.error
    }
}

await session.confirm(id: r.id, accepted: [0, 2])          // 只做勾上的；decline(id:) 一个都不做
await session.answer(id: q.id, text: "写周报")
let applied = try await session.apply(suggestion: s.id, accepted: [0], context: context)   // 当成新的一轮，可撤销
await session.cancel()                                     // 停掉请求和等待；已经写了的留着（能撤销）
let report = try await session.undo(turn: r.turn)          // 撤销这一轮的全部；report.message 有“有 1 个任务之后改过，没有撤回。”
let one = try await session.undoItem(turn: r.turn, change: c.id)
await session.reset()                                      // 新对话（闲置 10 分钟也会自动重开）
await session.setConfirmThreshold(config.confirmThreshold)
```

`UIBridge` 由界面实现（`@MainActor protocol UIBridge: AnyObject, Sendable`），每个方法做成了返回 nil，做不了返回原因（中文，模型会读）：

| 方法 | 谁调 | 界面要做的 |
|---|---|---|
| `navigate(to: NavigationTarget)` | `navigate` | 打开视图、任务、日历某天、回顾。`NavigationTarget`：`.view(ViewRef)`、`.task(id)`、`.calendar(day:mode:)`、`.review`。**必须实现** |
| `startFocus(_ request: FocusRequest)` | `focus` start | 用 `EfficiencyModel` 的计时器开始专注：`request.taskId` / `taskTitle`（可空）、`minutes`（nil 用设置里的番茄时长）、`stopwatch`（正计时）。已经在专注时改关联的任务或说明为什么不行 |
| `stopFocus()` | `focus` stop | 和“停止”按钮一样：记下这段专注 |
| `setModule(_ module: FeatureModule, on: Bool)` | `change_settings`（用户确认后） | `LocalSettings.setModule`，再做设置页改开关之后做的事（`modulesChanged()`、`ReminderController.settingsChanged()`）。专注计时没结束时拒绝关专注 |
| `setTaskDefaults(_ defaults: TaskDefaults)` | `change_settings`（用户确认后） | `LocalSettings.setDefaults`；传来的是改完的整份默认设置 |

后四个在 `OpenTodoAssistant` 里有默认实现（协议扩展），返回 `UIBridgeDefaults.unavailable`（“这里做不了：应用的这个部分还没接上助手”），所以只写了 `navigate` 的界面照样能编，工具会如实告诉模型做不了。会话只弱引用 bridge；Siri 那样没界面的地方不传，这几个工具都回“这里做不了”。

### Siri 里跑一句（`BackgroundCommand`）

“用 OpenTodo 记一下”（第 9 节“AI 助手的系统入口”）没有窗口，在 `OpenTodoAssistant/BackgroundCommand.swift` 里跑一轮完整的 `AssistantSession`：

```swift
let outcome = await BackgroundCommand.run(text, makeClient: { try makeLLMClient(config: config, account: account, keys: keys) },
                                          repo: repo, config: config, context: context, defaults: settings.defaults)
outcome.reply   // Siri 念的
```

- fast 档；没有 `UIBridge`（`navigate`、专注、改设置都回“这里做不了”，模型照样回答）；上下文只有数据快照、`now` 和打开的模块，没有视图、打开和选中的任务。应用里的 `BackgroundAssistant.run` 负责拿这些（`AppServices` 上的库、设置、账号）。
- **要确认的**（`.needsConfirmation`）和**追问**（`.question`）在这里一律不做：收到就 `cancel()` 这一轮，结果是 `.needsApp`，回答里是“‘<确认卡片的标题>’需要在应用里确认。”或者“<问题>（选项、选项）请在应用里接着说。”。这一轮在那之前已经写了的留着，回答前面加“已经新建 1 个任务。”这样的一句（`ChangeSet.summary`）。**建议卡片**也是 `.needsApp`（回答后面加“建议要在应用里采纳。”），什么都不写。
- **用不了时不丢话**：取客户端时就抛错（没开 / 没填全 → `notConfigured`，没登录 → `signedOut`），或者这一轮以 `quota`、`busy`、`disabled`、`upstream`、`network`、`badResponse`、`badRequest`、`tooLarge` 结束且一个改动都没做成，原话照快速添加的规则存进收集箱（`saveToInbox`：读出日期、时间、#标签、优先级、重复，有日期的加默认提醒；全是日期的话（“明天”）原样当标题），结果 `.savedToInbox`，念“AI 暂时用不了，已经存进收集箱”。哪些错误算用不了照 `AssistantModel.fallsBack`（`BackgroundCommand.fallsBack` 是同一张表）。超过步数、取消不存。
- **时限**：Siri 等一个 intent 大约半分钟，一轮超过 25 秒（`defaultTimeout`）就 `cancel()`；那时还什么都没写就当断网、存收集箱，写了一部分就说“已经…。AI 太慢了，剩下的没做完。”
- 念的文字（`spoken`）：去掉 Markdown 的 `**`、`#`、列表符号和空行，几行连起来，中间没有标点的补句号。模型没说话时念改了什么（“已经新建 2 个任务。”），什么都没改就“好的。”
- 测试在 `OpenTodoAssistantTests/BackgroundCommandTests.swift`（假的模型对内存数据库）：完成、没文字时念改动、导航做不了、超过阈值要确认（什么都没动、不再发请求）、确认前已经写了的、追问、建议、没登录 / 没配置 / 额度 / 断网 / 服务关了 / 上游出错存收集箱、全是日期的原话、写了一部分以后出错、超过步数、超时、空话。

和第 1 期相比界面要知道的：

- `RecordedChange.Subject` 多了 `.habit`（习惯本身或它的打卡，`marks` 写的是哪种：`✓ 打卡 今天`、`打卡 今天 3/8 杯`、`取消打卡 今天`、`+ 新建习惯`、`归档`、`删除习惯`）和 `.countdown`。**结果卡片里对 `Subject` 的 `switch` 要加这两个分支**（不是任务，点了可以打开对应模块：`.habit(id)` 的路由已有）。
- `TurnResult.focus: FocusRequest?`：这一轮开始了专注、到结束还没停，卡片上给一个“停止”（调 `stopFocus()`）。专注不进 `ChangeSet`，撤销全部不管它。
- 改设置不在结果卡片上出行，也撤不了；确认卡片（`.needsConfirmation`）照常出，`ConfirmationItem.targetId` 是 nil。
- `AgentEvent` 没有加新的 case。

一次只跑一轮：跑着的时候再 `send` 直接得到 `.failed(.inProgress)` 加 `.turnFinished`；`undo` / `undoItem` / `apply` 抛 `AssistantError.inProgress`。

`AssistantError`：`notConfigured`（没开 / 自定义没填全）、`signedOut`、`quota`（今天用完了）、`busy`、`disabled`（服务端关了）、`upstream(code)`（上游的问题：密钥、欠费、繁忙、找不到模型）、`badRequest`、`tooLarge`、`network`、`cancelled`、`badResponse`、`inProgress`、`tooManySteps`。

### 工具

| 工具 | 做什么 | 要确认吗（阈值默认 5） |
| --- | --- | --- |
| `find_tasks` | 按关键词、清单、标签、日期范围、优先级、状态、垃圾桶查；`scope` 可以是当前视图、选中的、打开的 | 不用 |
| `get_task` | 一个任务的全部：备注、子任务、提醒 | 不用 |
| `create_tasks` | 一次建多个：标题、备注、清单、分组、标签、子任务、置顶、日期字段 | 不用 |
| `update_tasks` | 改多个：上面那些，加 `add_tags` / `remove_tags`、`clear_date`、`clear_repeat` | 这一轮累计超过阈值个已有任务 |
| `complete_tasks` | 完成 / 取消完成 / 重复任务跳过此次 | 超过阈值 |
| `trash_tasks` / `restore_tasks` | 进垃圾桶 / 恢复 | 超过阈值 |
| `edit_subtasks` | 加、改（标题、勾选）、删子任务 | 不用 |
| `manage_lists` | 清单、分组、过滤器的增、改、删 | **删的一定要确认** |
| `navigate` | 打开视图、清单、标签、过滤器、任务、日历某天、回顾（`view: "review"`） | 不用 |
| `ask_user` | 追问（可带选项） | — |
| `suggest_changes` | 给建议卡片，每条是一个写工具调用（只能是任务那 6 个写工具）加一句理由，采纳了才执行 | — |
| `get_stats` | 完成统计：`period`（today、this_week、last_week、this_month、last_month、last_7_days、last_30_days）或 `from` / `to`；按天、清单、标签、钟点分；和前 N 段比；按时完成率；新增和完成的差；过期按清单数；过期 7 天以上的、收集箱放了 30 天以上的；专注、习惯开着时带专注时长、习惯完成率。只回汇总数字和前几条 | 不用 |
| `get_schedule` | 某天起 1–7 天：有时间的任务、全天任务数、工作时段（默认 9:00–18:00）里的空档 | 不用 |
| `plan_day` | 排今天的素材：平时一天完成几件、候选和分数（`why` 是理由）、今天的空档、过期任务的改期方案（`overdue_plan`：`suggest_date`，放了 30 天以上的标 `stale`，重复任务标 `repeating`）；带 `minutes` 时有放得进的 1–3 件。带 `propose: "today"` / `"overdue"` 时返回本机排好的建议卡片（和今日计划卡片的按钮同一套规则，见下面“今日计划”），模型只照 `summary` 说一两句。只读 | 不用 |
| `list_habits_countdowns` | 习惯（今天打了没有、连续几天）和倒数日（还有几天） | 不用 |
| `habit_checkin` | 打卡（计数的加 `amount` 或设成 `value`）、取消打卡；`date` 可以是今天以前。没有这个习惯而有同名任务时让模型改用 `complete_tasks` | 不用（阈值 0 时要） |
| `manage_habits_countdowns` | 习惯、倒数日的新建、修改、归档 / 取消归档（习惯）、删除。同名的习惯不重复建 | **删的一定要确认** |
| `focus` | 开始（可关联任务、分钟数、正计时）/ 停止专注，经 `UIBridge`；不能撤销 | 不用 |
| `change_settings` | 只能改：四个模块的开关，新任务的默认提醒（有时间的、全天的）和默认时长；经 `UIBridge`，不能撤销 | **一定要确认** |

效率模块的工具在模块关着时回“这个模块没开，问用户要不要打开……”，模型用 `ask_user` 问，用户同意了再用 `change_settings` 打开（照样要确认），这一轮里接着就能用（`moduleOverrides`，下一轮以上下文里的 `modules` 为准）。模块开没开看 `AssistantContext.modules`；没有上下文（直接用执行器）时读 `AppSettings`。

日期字段（建和改共用）：`when`（“明天下午3点”“下周一到周三”，交给快速添加解析）、`repeat`（“每周一三五”）、显式的 `date` / `time` / `end_date` / `end_time` / `duration_minutes` / `all_day`、`reminders`（“准时”“提前30分钟”“前一天晚上8点”或分钟数）、`priority`。`when` 读不完（比如“明天下午”没说几点）就报错，提示里让模型改用显式字段；只说了上午、下午、晚上的，提示让模型只设日期，不为这个追问（小事不打扰用户）。

阈值按**这一轮累计**算：这一轮里没经确认就已经改过（改、完成、删除、恢复）的已有任务，加上这次要动的（同一个任务只算一次），超过阈值就先确认，模型把 12 个拆成三次 4 个也绕不过去；用户确认过的那批不再计入。新的一轮从零算。阈值 0 表示每个写操作都确认。

### 撤销的规矩

- 每个写工具的每一项是结果卡片的一行（`RecordedChange`），带它的 `RowDiff`。“撤销全部”倒着撤这一轮的每一行，在一个事务里；也可以只撤一行。
- **按字段撤**：只把这次改过的字段改回去；某个字段之后又被别处（用户、同步）改过，就跳过那个字段，写进 `RestoreReport.skipped`，`message` 里说“有 N 个任务之后改过，没有撤回”。
- 这次新建的行：撤销时标删除（tombstone）；之后改过的不删。新建的清单里后来又放了别的任务，清单留着（`keptLists`）。
- 这次删掉的行（`deletedAt`）：撤销时清掉 `deletedAt`；同步后已经被物理删除的，按原样重新插回去，保留 `createdAt` 和 `serverVersion`。打卡的 ID 由习惯和日期算出，删除标记被同步清掉以后同一天再打卡，是同一个 ID 的一条新行（`createdAt` 不同）；它要是又成了删除标记（那次打卡也撤销了，或者又取消了），也算“已经删掉”，照删之前的样子放回去，不算“之后改过”。比的不能是 `deletedAt` 的时间：那是撤销那一刻新打的，和这次写的那个对不上。
- 完成重复任务（会多出一条已完成的副本、原任务挪到下一次）：只要任务还停在那个“下一次”，就用 `undoRepeatCompletion` 撤回（删副本、日期挪回）；已经又往后挪了就跳过。
- 每个撤回的行都换新的 `updatedAt` 并标 `dirty`，所以撤销本身也会同步出去。
- 习惯、打卡、倒数日同样按字段撤：这次打的卡撤销时标删除；这次取消的打卡撤销时恢复（同步删掉了就插回原来那条）；删习惯时连它的打卡一起记，撤销时一起回来。专注和设置不撤。

### 统计和计划（`OpenTodoDomain/Insights/`，今日计划卡片和回顾页也用）

都是纯函数，输入是值（`TaskData.tasks` 这样的数组、`LocalDateTime`、时区），不碰数据库，界面可以直接在 `AppModel` 的数据上算。

```swift
// 完成统计（回顾页、get_stats）
let range = StatsPeriod.thisWeek.range(today: today)          // 或 StatsRange(from:through:)；周从周一开始
let s = taskStats(tasks, range: range, now: now, timeZone: tz) // StatsOptions(previousCount: 4, overdueDays: 7, inboxDays: 30)
s.completed; s.byDay; s.byList; s.byTag; s.byHour             // 完成数和分布（按 completedAt）
s.previous                                                     // 前 4 段同样长的区间（整月按月往前）：completed、created
s.onTime                                                       // 有日期的完成里按时的：dated、onTime、rate
s.created; s.net                                               // 新增（按 createdAt）和完成的差：> 0 积压在变多
s.overdueByList; s.longOverdue; s.oldInInbox                   // 过期按清单、过期 7 天以上、收集箱 30 天以上
habitsCompletion(habits, checkins: checkins, range: range, today: today)   // (done, wanted)；单个习惯 habitCompletionRate
// 专注时长照旧用 focusSummary / focusSeries，连续打卡用 streak

// 今日计划（今日计划卡片、plan_day）
usualPace(tasks, today: today, timeZone: tz)                   // 最近 4 周有完成的日子里一天完成数的 25–75%：label “4–6 件”；数据太少 nil
let candidates = planCandidates(tasks, now: now)               // 打分排好；c.factors 是理由的素材（今天到期、过期几天、优先级、置顶、今天几点、时长）
freeSlots(tasks, on: today, now: now, hours: .standard)        // 9:00–18:00 里的空档（TimeSlot：start、end、minutes、label）
spreadOverdue(tasks, now: now, days: 5)                        // 每个过期任务的新日期，按以后几天的负荷摊开；30 天以上 stale，重复任务 repeating（都不给日期）
pickForMinutes(candidates, tasks: tasks, minutes: 30, now: now) // 放得进 30 分钟的 1–3 件（没写时长的按 30 分钟算）
let plan = planToday(tasks, now: now, pace: pace)              // 帮我排一下：DayPlan（today：采纳后今天的任务；steps：每件怎么动和理由的素材；running：进行中没动的）
tidyOverdue(tasks, now: now)                                   // 整理过期：同样的 DayPlan，过期的按以后几天的负荷摊开

// 快速添加里猜清单和标签（收集箱、本地、毫秒级）
let index = ListGuessIndex(tasks)                              // 建一次，任务变了再建
index.guess("买橙子")                                          // .list?.key / .confidence、.tags；没把握（< 0.6）、清单样本少于 5 个时不猜
```

“帮我排一下”的规则（`planToday`，0.7.2 起，不经模型）：

- 今天能放几件 = 平时一天完成数的上限（`usualPace` 的 high），没有足够记录时 5 件（`defaultDayCapacity`）。
- 今天有具体时间的、重复任务（`isLongSpan` 的跨天任务除外）当成固定的，先占名额，不挪；固定的已经超过名额时也不挪它们。
- 剩下的名额里，今天到期的（没时间的）和过期 30 天以内的非重复任务一起按 `planCandidates` 的分数排，前几件留在今天（过期的挪到今天：原来的时间还没过就保留，过了改全天），其余挪到以后 5 天里任务最少的一天（一样少取最早的）。
- 过期的重复任务建议跳过这一次（跳到今天以后的下一次），过期 30 天以上的建议去掉日期。跨天、今天还在进行的任务（比如一周的窗口）不动，回答里说一句它到哪天结束；它们按结束那天算分。
- 理由用 `PlanFactors`：过期几天、优先级、今天已经排满几件、那天有几件。

“整理过期”（`tidyOverdue`）只动过期的：非重复的按 `spreadOverdue` 从今天起摊开，重复的跳过这一次，30 天以上的去掉日期。

几个口径：重复任务每完成一次留一条已完成的副本（`TaskRepo.finishOccurrence`），所以每次完成都算一次；副本不算“新增”。跳过的不算完成。“过期”和列表里的一样（`isOverdue`：有时间的过了那个时刻，全天的过了那一天），今天时间已过的任务不进改期方案，仍算今天的。

### 模型和请求的约定

- 系统提示不变；上下文是历史后面单独一条 system 消息，**不放进系统提示**，这样服务商的前缀缓存一直能命中。
- 回答要短（系统提示的“回答：越短越好”，2026-12-06 起）：第一句就是结果；不开场、不复述用户的话、不讲调了什么工具、不收尾（“想改可以跟我说”）；改动和建议都在卡片上，文字里不再一个个列；替用户做了决定（没说日期、定在明天）用几个字点明；否定、数字、日期、任务标题照原样，没做成的一定说。参考了 caveman 这类精简输出的技能，只拿了这几条；它省略语法、写文言那套是给开发者省 token 的，普通用户读着更累，没用。本机排计划的话（`LocalPlan`）和按钮发出的原话（拆子任务每步 10 字以内，回顾最多三行、每行 30 字以内、不复述页面上的数字）照同样的标准写。评测每条都查回答的字数（见“评测”）。
- 应用里一律用 fast 档（`send(_:context:tier:)`）。计划、复盘原来用 smart 档（带思考），经服务器“帮我排一下”要 20 秒以上，fast 档 3–8 秒、建议一样好（`plan_day` 已经把数算好了），2026-12-03 起按钮也改成 fast；12-04 起“帮我排一下”和“整理过期”干脆不问模型（同一份数据模型三次给三样，有的明显不合理：把一周的窗口当今天到期、把本来排在今天的挪走），在本机按规则排（`AssistantSession.offer`），模型只管之后的追问；smart 档留给自定义服务和评测。`max_tokens` fast 档 2048，smart 档 8192（`smartMaxTokens`；思考也算在里面，排今天这种想得长，2048 会被截断、回空；服务端再按自己的上限截）。
- smart 档在服务端开着 DeepSeek 的思考模式：流里的 `reasoning_content` 拼起来存在那条 assistant 消息上，下一次请求原样带回去（不带上游回 400）。fast 档没有这个字段就不带。
- 不发 `tool_choice`（不用 `required`，也不指定工具）。
- 自定义地址那一路，每档有一个可选的“额外参数”JSON（`customFastExtra` / `customSmartExtra`，默认空），合并进请求体（不能盖掉 `messages` / `tools` / `stream`），用户可以自己开关思考、调温度。
- 历史只在一轮完整结束后才记；没完成的一轮（取消、出错、超过 8 步）只记一句“这一轮没有完成……已经做了：……”。历史超过 60 条从最早的整轮开始丢。

### 界面（`OpenTodoUI/Assistant/`）

| 文件 | 内容 |
|---|---|
| `AssistantModel.swift` | `model.assistant`。拿着一个 `AssistantSession`，把事件攒成 `AssistantTurn`（`AssistantTurn.swift`），`phase` 由最后一句推出来：在听（语音开着）→ 空闲（还没说过）→ 待确认 → 在问 → 在想（没结束）→ 出错（出错且没改到东西，取消不算）→ 结果。实现 `UIBridge`：窗口里 `switchTo` / `select` / `revealTask` / `openCalendar`；`isAccessory`（菜单栏的隐形模型，全局浮窗用它）时改成打开 `AppLink`。注入点（测试和调试路由换掉）：`makeClient`、`loadConfig`、`makeVoice`、`openLink`、`onTurnFinished`、`onRequestClose` |
| `AssistantPanel.swift` | 共用的面板（Mac 的底是 `assistantPanelBackground()`：厚材质上再盖一层窗口底色加细边，像 Spotlight，后面的列表不透出来），两种样式：`.floating`（Mac 的 ⌘K 和全局浮窗：一行大输入框，空着时下面一排“试试”例句，说过以后是对话，按内容长高，⌘K 面板最多长到窗口剩下的高度，再多就滚动；每句开始、出确认或结果时，这一句滚到顶上）、`.sheet`（iOS：对话在上，输入行贴底，空着时给几个例句）。输入行：图标、输入框（听的时候换成带高亮的实时转写和音量）、上下文标签（“正在看：工作 · 已选 3 个”，× 去掉，关掉面板恢复）、一个按钮（麦克风 / 发送 / 停止） |
| `AssistantCards.swift` | 改动卡片（每行是 `TaskRow` 加改动标记；点行打开，取消右边的勾撤回这一行，底部“撤销全部”）、确认卡片（标题和底部按钮固定，只有任务行在中间滚动，最多约 250 点；每行可勾；“执行 N 项”是默认按钮，Mac 上回车，用自己的实心强调色样式 `AssistantPrimaryButtonStyle`，面板不是 key 窗口时也是彩色的；“取消”Esc）、追问（选项按钮，Mac 上 ⌘1–9）、建议（三条以内是“接着做”的一排按钮，多了是可勾的清单）、出错卡片 |
| `AssistantParts.swift` | 步骤标签、改动标记、音量条、带快速添加高亮的指令文字、输入行末尾的按钮 |
| `AssistantHost.swift` | Mac：`.searchOverlay` 浮在窗口上（和搜索互斥）；iOS：`AssistantSheet`（`Presentation.assistant`，由 `DialogHost` 弹出；为打字打开是全高加键盘；发出一句以后键盘收起，面板降到内容的高度；其余时候高度按内容量（面板用 `onFitHeight` 报出对话加输入条的高度，做成 `.height` 档，另留 `.large`），最多到屏幕的 82%，再高的结果或确认卡片直接全高，卡片收走（“不用了”“撤销全部”）、内容又放得下时降回来，打字时和用户自己拉到全高的不降；对话比面板矮时从顶上排（`defaultScrollAnchor(.top, for: .alignment)`，新内容照样跟到底部）；右上角是中性的关闭按钮 `Button(role: .close)`，不用绿色对勾）。`AppModel.presentAssistant(typing:)`、`toggleAssistant()`（⌘K） |
| `AssistantAccessory.swift` | iOS 标签栏上方的 `tabViewBottomAccessory`：“问点什么…”加麦克风。轻点打开面板（键盘起来）；点麦克风打开面板并开始听，说完停一下就发送；按住 0.3 秒开始听（震一下），转写显示在条上，上滑超过 60 点变成“松开手指，取消”，松开发送并打开面板看结果。AI 助手关着时整条不显示 |
| `AssistantSettings.swift` | 设置 → AI 助手（Mac 一个标签页，iOS 设置里一行，面板的“打开 AI 设置”也到这里）：开关、服务（OpenTodo 服务器显示今天剩余次数 / 自定义地址、两档模型名、钥匙串里的密钥、折起来的额外参数）、确认门槛、识别语言（`OTVoiceLocale`）、“今日计划和回顾”（今日计划卡片、周日晚上的回顾提醒）、隐私说明 |
| `AssistantBridge.swift` | `AssistantModel` 实现 `UIBridge` 的后四个：`startFocus` / `stopFocus` 用 `EfficiencyModel` 的计时器（和专注页的开始、停止一样；已经在专注时只改关联的任务）；`setModule`（专注没结束不让关专注，之后做设置页做的事）；`setTaskDefaults`。结果卡片上这一轮开始的专注有“停止专注”“打开专注”（`FocusStartedCard`），习惯、倒数日、清单、过滤器的行点了能打开（`openRecord`）。菜单栏的隐形模型同样能开始和停止专注（计时器是共用的），打开东西改走链接 |
| `TodayPlanCard.swift` | “今天”顶上的今日计划卡片（和倒数日那一行同一处）：AI 总开关开着、设置里卡片开着、今天没关过（`LocalSettings.planCardClosed`，存在 key_values 的 `plan.closed`）才出现。本地算的那一行（`TodayPlanSummary`：今天到期的、今天以前过期的、`usualPace`）；“帮我排一下”和过期 ≥3 件时的“N 个过期 · 整理”：这两个不问模型，`model.assistant.plan(.today / .overdue, shown:)` 在本机排好，面板打开在建议卡片上，没登录、没配 AI 服务也能用（那时会话用 `UnavailableLLMClient`，之后的追问才说要登录或设置）。`PlanRequests` 里是面板上显示的话，拆成子任务、我有 N 分钟还有发给模型的话 |
| `../Review/` | 回顾页。`ReviewModel.swift`：`ReviewSummary`（`taskStats`、`focusSummary`、`habitsCompletion` 算出来的数字和说明，“一直拖着的”，`aiRequest` 是“让 AI 看看”发出的话：只有汇总数字和清单名，没有任务标题和工作记录）。`ReviewScreen.swift`：本周 / 上周 / 本月 / 上月，数字卡片（手机一行两张），工作记录（`WorkLogs/WorkLogViews.swift` 的 `ReviewWorkLogs`：按天列出记录和当天完成的任务，“记一条”，“复制为文字”用领域层的 `workDaysText` 拼 Markdown），Swift Charts 画每天完成、按清单（前 6 个，清单颜色）、一天里的钟点（类别轴，最多的那个钟点深色），拖着的任务每行“改到今天 / 清日期 / 删除”，最下面“让 AI 看看”；“已完成”顶上的 `ReviewEntryRow`。`ReviewDebug.swift`：调试路由的历史数据和剧本 |
| `../Tasks/QuickAddGuess.swift` | 收集箱快速添加猜清单：`AppModel.listGuess`（`ListGuessIndex`，第一个要猜的输入框出现时在后台建，之后每份新快照过 0.8 秒重建，`listGuessVersion` 加一，开着的输入框跟着重猜）；`QuickAddGuess.make` 决定猜不猜（加到收集箱的输入框才猜，包括“今天”里那个；写了 `#` 或 `~` 不猜）；行尾淡淡的“→ 购物 #家”（Mac 带 Tab 提示），Mac 按 Tab、iOS 点一下采用：清单记在输入框上，回车时当目标清单，加到别的清单后提示“已添加到“购物””；标签写进这一行 |
| `System/AssistantFloatingPanel.swift` | Mac 全局浮窗（`AssistantPanelController`）：非激活的 `NSPanel`，在鼠标所在屏幕上方，长高时顶边不动。快捷键轻按 → 指令条（再按收起）；按住 → 浮出并开始听，松开发送；菜单栏麦克风 → 听，说完自动发送。结束后鼠标移开 4 秒淡出，鼠标回来就停住；Esc 先取消正在听 / 拒绝确认，再按关掉；什么都没问就点别处，直接收起 |

几条规矩：

- **撤销**：结果卡片自己的“撤销全部”和逐行撤回；窗口里一句改完，底部提示“AI：新建 2 个任务，修改 1 个任务”带“撤销”，同一个动作注册进 `UndoManager`（⌘Z）。一句还在处理时不能撤销（提示“上一句还没处理完，稍后再撤销”）。全局浮窗没有窗口，不弹提示、不进 ⌘Z，只有卡片上的按钮。
- **用不了时不丢话**：没配置、没登录、次数用完、服务器关了、断网、服务出错这几种，而且这句一个改动都没做成，原话照快速添加的规则存进收集箱（`model.quickAdd(text, target: 收集箱)`），卡片上写明原因、显示存好的任务和“打开 AI 设置”。取消、超过步数、正忙不算。
- **在确认卡片上接着说**（“不对，只改前两个”）：先拒绝这批，这一句结束后把新的话发出去。
- 一句只是打开了某个视图或任务，面板自己收起。
- **按钮发出固定的话**用 `model.assistant.ask(要发的话, shown: 显示的话, taskId:)`：窗口里先打开面板（全局浮窗由 `AssistantPanelController.ask` 先浮出来），有一句在跑就不发，有对话先开新对话；带任务时它就是“打开的任务”、清空选择。拆成子任务、菜单栏的“下一步做什么”（15 / 30 / 60 分钟，点按钮本身是 30）、回顾的“让 AI 看看”都走它，都用 fast 档（`tier:` 默认 `.fast`，和打字一样快）。今日计划的两个按钮走 `model.assistant.plan(_:shown:)`：同样开面板、开新对话，但会话跑的是 `AssistantSession.offer`，不发请求，直接出建议卡片和一两句话；卡片的话（带短号）记进对话历史，用户接着说“照无眠留到明天”时模型看得懂。
- 回顾的打开：`model.openReview()` 切到任务模块的“已完成”、`reviewShown = true`；Mac 和 iPad 在任务区里换掉列表（工具栏左边“已完成”回去），手机是 `phonePath = [已完成, .review]`；选别的视图或返回就关掉。面板的“正在看”此时写“回顾”。
- 周日回顾提醒：`AppSettings.weeklyReview`（默认关），`weeklyReviewReminder(now:)` 排在下一个周日 20:00，和任务提醒一起交给系统（先把别的截到上限减一）；`ReminderKind.review`，点开是 `ReminderOpenRequest.review`。它不看 AI 总开关。
- 显示最近 4 句，前面的压成一行；闲置 10 分钟再说话从新对话开始；“新对话”清掉会话记忆。
- 新建任务的改动标记带时间（“明天, 下午3:00”），和修改的标记一样用 `fullDueLabel`。
- 调试剧本的回答从这一轮工具真正返回的结果拼出来（`ScriptedLLMClient.toolErrors` / `doneCount`），日期只用“明天”“后天”这种哪天截图都一样的说法；`AssistantModelTests` 检查回答、改动行和数据对得上。

调试路由 `-OTOpen assistant:<状态>`（`AssistantDebug.swift`）：`idle`、`listening`、`thinking`、`result`、`single`（只在收集箱建了一个任务，卡片很短；接着打字再建一个）、`confirm`、`question`、`error`，iOS 另有 `bar`（只看输入条）、`hold`（按住说话时的输入条），以及 `settings`（iOS：设置页铺满屏幕；Mac：打开真正的 设置 窗口、停在“AI 助手”这一页，和 `settings:assistant` 一样，截图要加 `OT_SHOT_WINDOW=settings OT_MAC_METHOD=app`）、`plan`（“今天”和今日计划卡片）、`planned`（点了“帮我排一下”的建议卡片，和应用里一样本机排的）。另有 `review`（回顾）、`review:log`（回顾上打开工作记录的编辑器）、`review:ai`（“让 AI 看看”回来的最多三行“问题：怎么做”和建议卡片）、`quickadd:guess`（收集箱里打了“买牛奶”，行尾“→ 购物”；手机上打开添加任务的弹窗）。这几个先往演示数据里加五周的完成记录、两件过期很久的、一件在收集箱放了 41 天的、五条工作记录（`DemoData.seedHistory`），剧本的话从屏幕上同一份数字拼出来。用 `ScriptedLLMClient`（按剧本回答，不连网）在窗口自己的演示数据上真跑一遍，卡片里是真的任务；在听用假的识别器。截图：

```sh
OT_TIME=10:30 apple/scripts/shot.sh macos assistant:result apple/.shots/mac-result.png
OT_TIME=10:30 apple/scripts/shot.sh ios OT-ai-ui assistant:confirm apple/.shots/ios-confirm.png
```

`OpenTodoUITests/AssistantBridgeTests.swift` 测专注、模块、默认设置和 `ask`；`ReviewAndPlanTests.swift` 测回顾的数字和发给 AI 的内容（不含任务标题）、计划卡片那一行、打开回顾（链接、助手、手机的路径、通知）、猜清单（只在收集箱、写了标签不猜、数据进来以后重建）。测试在 `OpenTodoUITests/AssistantModelTests.swift`：同一个 `ScriptedLLMClient` 对内存数据库和演示数据，覆盖事件到状态、上下文、确认（勾掉几项、Esc 拒绝、在确认上接着说）、追问、撤销接到提示和 `UndoManager`、逐行撤回、处理中不能撤销、几种错误存进收集箱、取消不存、`navigate` 打开视图 / 任务 / 日历、浮窗模型走链接、只打开东西时收起、建议、语音（假识别器）、上滑取消、新对话、每个调试剧本在演示数据上跑得通，以及快速添加认得识别器写的“下午 3:00”。

### 端到端（模拟器里连线上服务器和真模型）

`apple/UITestsIOS/Assistant/AssistantSmokeUITests.swift` 在模拟器里从头走一遍：

1. 设置 › 账号里登录。
2. 点标签栏上方的“问点什么…”，说“明天下午3点和设计组开会 #工作”，等真模型回来、出改动卡片，截图。
3. 点“撤销全部”，看到“已全部撤回”，再到搜索里确认任务没了。
4. 新对话里先建一个“冒烟测试”清单（带两个任务），再说“把冒烟测试清单删掉”。删除清单总是先确认，出确认卡片就截图再执行；模型改成追问的话，截追问再选。
5. 到“今天”用快速添加加三个任务（不用模型），截今日计划卡片；点“帮我排一下”（本机排，不经模型），等建议卡片（账号里今天不用动时是“不用调整”那句话），截图，点“不用了”，三个任务删回垃圾桶。

```sh
apple/scripts/ai-smoke.sh            # 默认用模拟器 OT-ai-ui，跑完关掉它
apple/scripts/ai-smoke.sh OT-<你的>   # 换一个自己的模拟器（同一时间只开一个）
```

- **账号**放在 `~/.config/opentodo/ai-smoke.env`（`OT_SMOKE_EMAIL`、`OT_SMOKE_PASSWORD`，文件权限 600，不进仓库）。
- **账号怎么传进测试、怎么不泄露**：
  - 脚本用 `source` 读进来，改名成 `TEST_RUNNER_OT_SMOKE_*` 交给测试进程（xcodebuild 会把 `TEST_RUNNER_` 前缀去掉）。
  - 测试里邮箱和密码不用 `typeText`，因为 XCTest 会把打的字写进日志；改成放进模拟器的剪贴板再粘贴，粘完清空。
  - 脚本把输出里的这两个值替换成 `<redacted>`；结果包放在临时目录，跑完删掉。所以账号不会出现在终端和留下的文件里。
- **跳过**：不设 `OT_AI_SMOKE=1` 和这几个变量时这个用例直接跳过，平常的 `xcodebuild test` 不会去连服务器。
- **测试数据**：应用用临时数据库（`launchOpenTodo`，不带演示数据），登录拿到的 token 存在这个库里，不进模拟器的钥匙串。
- **对账号的影响**：会用掉账号当天几次 AI 请求，并且真的写进账号再撤回。开会的任务撤销掉；冒烟测试清单删掉，它的两个任务和今日计划那一步的三个任务留在这个账号的垃圾桶里。
- **截图**：`apple/.shots/ai-ui/e2e-*.png`（结果卡片、撤回后、确认或追问、执行后、今日计划卡片、它的建议卡片）。
- 真模型每次回答不完全一样，失败时先看截图，再看是不是模型换了说法。

### 怎么测

- `swift test --filter OpenTodoAssistantTests`：
  - `LLMClientTests`：URLProtocol 返回预先写好的字节，SSE 任意切块、工具调用碎片、没有 `[DONE]`、按错误码映射、两种 endpoint 的请求体、`reasoning_content` 带回、取消。
  - `AgentLoopTests`：按剧本回答的假模型（`ScriptedClient`）对内存数据库（固定时钟 2026-12-03 周四 10:00）：建任务、口述五条、超过阈值确认三条、分三次各改 4 个到第三次要确认、完成重复任务再撤销、删除再撤销、删清单确认再撤销、清单名有歧义、`when` 读不懂改用显式字段、8 步上限、取消、`ai_quota` 等。
  - `PartsTests`：上下文文字稳定、工具定义是合法 JSON、`AIConfig` 存取、短号、确认策略。
  - `InsightsToolTests`：第 2 期的 8 个工具各一套剧本：统计的数字、日程的空档、计划不写库、建议只能是任务写工具、模块没开、打卡和撤销、取消打卡再撤销、习惯和倒数日的增改删和撤销、删除要确认、专注经 bridge（没界面、旧 bridge 的默认实现）、改设置一定确认（阈值 100 也确认）、拒绝了什么都不做、“吃药打卡”指向 `complete_tasks`。
- 领域函数的测试在 `OpenTodoDomainTests/Assistant/` 和 `OpenTodoDomainTests/Insights/`，带记录的写入和撤销在 `OpenTodoDataTests/RecordedWriteTests.swift`、`EfficiencyRecordedTests.swift`。
- 改了提示或工具描述，把 `AssistantPrompt.version` 改一下，再跑一次评测比较通过率。

### 评测

`apple/scripts/ai-eval.sh` 拿 `OpenTodoAssistantTests/Eval/cases.json` 里的 63 条中文指令跑真模型，覆盖建任务、口述、改期、批量、确认、完成和跳过、追问、上下文、删除和恢复、子任务、清单，以及（第 2 期的 15 条）统计、排今天、整理过期、我有半小时、拆子任务（建议，采纳后才有子任务：`apply_suggestions`）、习惯打卡 / 计数 / 取消 / 新建、倒数日、农历生日、开始专注、打开模块（要确认）、模块没开时先问再打开再打卡，还有回顾页“让 AI 看看”发出的原话（`review-ai`）。打字说“帮我排一下今天”“整理一下过期的”（`plan-today`、`overdue-tidy`）查的是模型调了 `plan_day` 带 `propose`、出了建议卡片；卡片里排什么由本机规则定，测在 `DayPlanTests`、`LocalPlanTests`（原来按钮原话的 `plan-button`、`tidy-button` 两条 12-04 删了，按钮不再问模型）。用例可以设 `modules`（打开哪些模块，默认只有专注）和世界里的 `habits`、`countdowns`；断言多了习惯、倒数日、建议卡片、专注、模块、确认、调了哪些工具、回答里有什么、回答多长（`reply_max`，不算空白的字数；没写的用例按 `Eval.defaultReplyMax` 40 字查，统计、查询、口述几件、回顾单独放宽到 50–120）。每条从同一份初始数据（加可选的 `setup`）开始，跑完检查数据库的最终状态（格式见 `EvalTests.swift` 开头）。确认一律全选（`"confirm": "none"` 的全拒），追问按 `answers` 回答。

```sh
OT_AI_BASE_URL=https://api.deepseek.com/v1 OT_AI_KEY=… OT_AI_MODEL=deepseek-flash apple/scripts/ai-eval.sh
apple/scripts/ai-eval.sh create-meeting,batch-move        # 只跑这几条
```

要花钱：不设 `OT_AI_EVAL=1`（脚本会设）和这三个变量时 `swift test` 自动跳过，只检查用例格式和断言检查器。可选：`OT_AI_SMART_MODEL`、`OT_AI_TIER=smart`、`OT_AI_EXTRA`（JSON，合并进请求体）、`OT_AI_EVAL_MIN`（低于这个通过率算失败）。每条打 ✓ / ✗、用时和原因，最后两行是通过率和回答的平均、总共、最长字数，详细报告写到 `apple/.derived/ai-eval.json`（每条的用时 `seconds`、步骤、改动、建议、回答和字数 `reply_chars`）。

要连带服务端一起测（应用实际走的路：会话令牌、额度、服务端的模型和额外参数），改设 `OT_AI_BASE_URL=<服务器地址> OT_AI_SERVER_TOKEN=<登录令牌>`，不用 `OT_AI_KEY` 和 `OT_AI_MODEL`；每次请求都占这个账号当天的额度。

跑 fast 档时带上 `OT_AI_EXTRA='{"thinking":{"type":"disabled"}}'`，smart 档（`OT_AI_MODEL=deepseek-v4-pro OT_AI_TIER=smart`）带 `'{"thinking":{"type":"enabled"},"reasoning_effort":"high"}'`，和服务端的默认一致。模型有随机性，同一版提示两次结果会差一两条，单条失败先重跑那一条再下结论。

| 日期 | 提示版本 | deepseek-flash | deepseek-v4-pro（smart） |
|---|---|---|---|
| 2026-12-03 | 2026-12-03.2 | 44/47 | — |
| 2026-12-03 | 2026-12-03.4 | 46/47、47/47 | 46/47（一条约 7 秒） |
| 2026-12-03 | 2026-12-03.5 | 62/62、61/62、62/62（偶发：create-daily 被当成建习惯、complete-repeating 只说没做，重跑都过） | 计划和统计 6 条：6/6、6/6（一条约 10 秒；smart 档的 `max_tokens` 加到 8192 以前，排今天偶尔想太久、回空） |
| 2026-12-03 | 2026-12-03.7（给了建议卡片时回答只说一两句结论） | 62/62 | 计划和统计 6 条：6/6 |
| 2026-12-03 | 2026-12-03.8（按钮改用 fast；排今天不建议完成、不列不用动的；加按钮原话的 plan-button、tidy-button、review-ai 三条） | 63/65（两条偶发，重跑都过）；经服务器按钮那几条 3–9 秒 | 经服务器 plan-today 20 秒（所以按钮不再用它） |
| 2026-12-04 | 2026-12-04.1（排今天、整理过期改成 `plan_day` 带 `propose`，本机出卡片；追问直接改；删 plan-button、tidy-button） | 63/63；plan-today、overdue-tidy 各约 1 秒；回答平均 38 字、共 2389 字、最长 130 字（事后按报告算的） | — |
| 2026-12-06 | 2026-12-06.3（回答越短越好；加字数检查；回顾改成最多三行） | 63/63；回答平均 21 字、共 1305 字、最长 92 字（review-ai） | — |

## 11. 踩过的坑

- 应用第一次带动态框架（Sparkle）时，编译、签名、公证都能过，一打开就崩：`Library not loaded: @rpath/Sparkle.framework`。工程同时支持 iOS 和 macOS，XcodeGen 不会给 macOS 加 `@executable_path/../Frameworks`，要自己写 `LD_RUNPATH_SEARCH_PATHS[sdk=macosx*]`。`sign-sparkle.sh` 现在会检查。
- 脚本开着 `pipefail` 时别写 `命令 | grep -q …`：`grep -q` 找到就退出，前面的命令收到 SIGPIPE，整条算失败。用 `grep … >/dev/null`。
- Xcode 第一次拉 Sparkle 时可能卡在 “Checking out” 不动：它在从 GitHub 下载二进制包，不走终端的代理，很慢。用别的办法下好那个 zip，放进 `~/Library/Caches/org.swift.swiftpm/artifacts/`，文件名是把下载地址里的符号都换成 `_`；SwiftPM 会核对校验和。

**界面**
- `List` 里一行什么都不画（`if` 不成立的 `Group`）时，它的 `onAppear` 不会触发。今日计划卡片原来在 `onAppear` 里读“今天关过没有”再决定画不画，结果永远不出来；改成 `LocalSettings` 启动时读好、存成属性。
- iOS 的 `.borderedProminent` 小按钮里，`Label` 的图标有时画不出来，只留一块空。图标和文字用 `HStack` 自己排。
- 收集箱猜清单的把握在阈值（0.6）附近时，演示数据稍有不同就猜不出来（单元测试 0.64，应用里不到 0.6）。调试路由用把握 0.75 以上的“买牛奶”，测试也查离阈值够远。

- iOS 面板按内容定高度（`.height` 档）时，凡是能把面板推到 `.large` 的状态，都要有让它降回来的路：卡片太高自动全高以后，“不用了”“撤销全部”让内容变矮，面板却留在全高；再加上 `defaultScrollAnchor(.bottom)` 连短内容也贴底排，手机上看就是一大片空白，要关掉重开才好（2026-12-04 用户报的“白屏”）。剧本模型瞬间回答时很难看出这类问题，复现用 `-OTScriptLatency` 让它像真模型一样慢，再用 `xcrun simctl io <模拟器> recordVideo` 边跑界面测试边录屏，`ffmpeg -vf "fps=3,scale=180:-1,tile=10x2"` 拼成一张张缩略图看。回归测试在 `UITestsIOS/Assistant/AssistantSheetUITests.swift`（用辅助功能的大字号让卡片超过 82%：0.7.3 把排计划的理由删短以后，XXL 已经不够；应用自己的“界面大小”在 iOS 上不改字号）。
- 0.7.2 那样修完，iPhone（iOS 26.7）上还是会出现：面板在全高，对话整个落在输入条下面、屏幕外面，上面一大片空白，关掉重开才好（2026-12-07 用户又报）。原因在 `defaultScrollAnchor(.bottom, for: .sizeChanges)`：键盘出来又收起、面板被拉高时，它按“底边不动”去改滚动位置，滚到了内容顶端以上（模拟器的 iOS 27 上没复现出来）。另外键盘弹起时面板变全高、对话却停在顶上，卡片的末尾和“接着做”压在键盘下面。现在面板不用滚动锚点，自己摆（`AssistantPanel.place`）：内容比能看到的矮就贴顶，高就露出末尾、贴在输入条上面；内容或可见高度一变就重摆，停下来时滚过了头也拉回来。可见高度用 `ScrollGeometry` 的 `bounds` 减上下 `contentInsets`（标题栏、输入条和键盘都算在 inset 里）。
- 模拟器默认接着硬件键盘，屏幕键盘缩成一条在屏幕外面，键盘相关的问题看不出来。界面测试要屏幕键盘时：`xcrun simctl spawn <模拟器> defaults write com.apple.keyboard.preferences AutomaticMinimizationEnabled -bool NO`，再关机开机；用完改回 `YES`。（这台 Xcode 里没有 Simulator.app，改 `com.apple.iphonesimulator` 的 `ConnectHardwareKeyboard` 没用。）`AssistantSheetUITests` 里要键盘的两条没有屏幕键盘时跳过。

**截图**
- `-OTSnapshot` 以前是自绘（AppKit `cacheDisplay`），画不出 Liquid Glass 等材质，也画不出系统 `List`（底下是 `NSTableView`）、`Form`、`NavigationStack` 里的竖向 `ScrollView` 和 `.inspector`，侧栏、任务列表、详情都是空白。2026-12-29 起改成截自己的窗口（应用截自己的窗口从来不要“屏幕录制”权限），这些都截得到；自绘只在截不到窗口时兜底，那时 stderr 有一行 `OTSnapshot: the window can't be captured`。
- 屏幕锁着或休眠时 `screencapture -l<窗口号>` 失败或截出黑图，权限检查照样说“有”。夜里自动跑截图时退回 `OT_MAC_METHOD=self`，或者先只看 iOS 模拟器的（`simctl io` 不受锁屏影响）。
- 演示数据经 `TaskRepo` 一条条写，机器忙的时候要几秒；路由要等第一份数据才执行，截早了是空的默认页。`-OTSnapshot` 等 `model.loaded` 再拍，拍到连续两张一样为止。
- 锁屏时 `caffeinate -u` 叫不醒屏幕，报 “Failed to create UserIsActive assertion”。
- `windowid <pid>` 取的是最大的那个普通窗口（主窗口），不是最前面的：带 `-OTQuickAdd` 时应用还有一个 500×500、普通层级、从来不画的窗口，排在藏到桌面后面的主窗口前面，`screencapture -l` 截它报 “could not create image from window”。
- `SystemSyncTests.outsideWritesReachEveryRegisteredModel` 偶尔在整个 `swift test` 里失败（单跑总是过）：它要另一个连接写的任务在发信号之前看不见，而 `ChangeSignal` 是全系统的 Darwin 通知，这 200 毫秒里别的测试进程（或者开着的 OpenTodo）发一个信号，窗口就提前读到了。重跑一次；不是改动引起的。
- 截图看不了的布局，可以直接跑 `OpenTodo.app/Contents/MacOS/OpenTodo -OTOpen …`，在视图里临时用 `onGeometryChange` / `onScrollGeometryChange` 往 stderr 打坐标和滚动位置来核对，看完删掉。
- 同时开的模拟器多了（几个 agent 各开一个、外加别人的）机器负载上到几百，CoreSimulator 卡死，连 `simctl list` 都不返回。所以并行时最多一个人开模拟器。
- Mac 上的 popover 是单独的窗口，按窗口截图（`screencapture -l`）截不到它。`-OTSnapshot` 连它一起截，但伸出主窗口的那一截玻璃底是灰的（后面没有东西可透）。要看清 popover 里的内容，做一个调试路由把那块内容直接摆在窗口里（日历的 `calendar-demo:panels`）。
- 在单元测试里用 `ImageRenderer` 把视图画成 PNG 可以在 macOS 上看自己画的组件（环、卡片、格子），深浅色都行；但 `Button`、`TextField` 画成黄底禁止符号，`ScrollView` / `List` 的内容是空的，只适合看不带控件的部分。

**SwiftUI**
- `.environment(model)` 要放在修饰器链的最外层：读 `@Environment(AppModel.self)` 的修饰器（对话框、提示条、截图）写在它外面会在启动时崩（“No Observable object of type AppModel found”）。单元测试不渲染视图，查不出来，要真启动一次。
- `OpenTodoUI` 里的类型名会挡住同名的系统类型和别的模块的类型，不报重名：时间线的 `TimelineView` 挡住了 SwiftUI 的 `TimelineView`（用系统那个要写 `SwiftUI.TimelineView`，否则编译器报“表达式太复杂”或参数对不上）；界面里的类挡住领域层的 `TaskSelection`。起名前在整个包里搜一下。
- macOS 的 `TabView` 只有放在 `Settings` 场景里才画成设置窗口那种工具栏图标标签；放在普通窗口里画成另一种标签条。调试路由要看设置的样子，只摆当前那一页的内容（`prefs:` 路由就这么做），整窗的样子要在真的设置窗口里看。
- iOS 的 `Form` 里，`TextField` 只显示占位文字、不显示标题（macOS 两个都显示），占位文字要自己写明是什么字段。macOS 的分组 `Form` 把标题放在左边、输入框在右边且没有边框，空着时那一格看起来只有一行字，没人知道能输入（“添加标签”“添加清单”就这样）；一行只有一个输入框的对话框要 `.labelsHidden()` 再给 `prompt:`，输入框才占满一行、显示占位文字。`Picker` 的标签写成两行时，选中的值会被挤到第三行，说明文字放到分组的脚注里。
- 调试路由的展示修饰器如果整个换掉内容，要挂在设置外观（`-OTAppearance` 的 `preferredColorScheme`）的那些修饰器里面，否则深色截图出来还是浅色。
- `List(selection:)` 绑 `Set` 时 ⌘ 点选、Shift 连选、⌘A 都是系统做的，但只给出结果集合，分不出“⌘ 点掉一个只剩一个”和“普通点了一下”，所以前者在 Swift 版里会变成打开那一个（Flutter 版保持多选）。
- `Text("\(year)年")` 里插的整数按本地化格式加千分位，显示成“2,026年”。插数字的文字用 `Text(verbatim:)`，或先拼成 `String` 再交给 `Text`（`navigationTitle(String)` 没这个问题）。
- `ScrollPosition.scrollTo(y:)` 在 `onAppear` 里调用时视图还没排好，不生效（时间格一直停在 0 点）。改用 `ScrollViewReader`：每个小时放一个带 `.id` 的占位，`onAppear` 里 `DispatchQueue.main.async { proxy.scrollTo(hour, anchor: .top) }`。
- 给 `Button` 加 `.disabled(true)` 会把它的标签整个变灰。只是不想让它能点（比如日视图里唯一那一天的标题）时用 `.allowsHitTesting(false)`。
- 系统拖放（`.onDrag` / `.onDrop`）没有“拖动取消了”的回调。拖的是什么记在自己的模型里，`onDrag` 开始时写入，`performDrop` 和 `dropExited` 里清掉；落点坐标是放下那个视图自己的坐标。判断“原地放下”（Flutter 版的 8 像素）可以用 `DropDelegate` 第一次看到拖动时的位置当起点。

- 放在 `.popover` 里的内容，在 iPad 上读到的 `horizontalSizeClass` 是 `.compact`（popover 本身窄）。要按“是不是宽屏弹出的 popover”定尺寸，在弹出它的那一层读 size class，再传进去（日期对话框的 `ScheduleSheetStyle(popover:)`）。popover 的高度按内容的理想高度来，里面是 `Form` 这类会滚动的内容时会偏矮，要给一个 `minHeight`。
- 挂在 `.inspector` 里的视图，它的 `.navigationTitle` 会顶掉外面那个界面的标题，面板关着也一样（iPhone 上日历的月份标题因此变成了“安排任务”）；给面板包一层自己的 `NavigationStack` 也挡不住。手机上改用 `.sheet` 弹出（sheet 里再放 `NavigationStack` 和标题），宽屏才用 inspector。
- iOS 的 `.toolbarTitleMenu` 在大标题上不显示那个小箭头，没人知道标题能点；要靠标题切换内容的界面用小标题（`.navigationBarTitleDisplayMode(.inline)`）。
- 用 `onGeometryChange` 量出一个视图的尺寸、再用这个尺寸去定它自己内容的大小，会形成回路：横向 `ScrollView` 的高度取决于内容，内容高度又取自量到的高度。再加上 `.ignoresSafeArea` 往下延伸，就会越长越高，直到整屏，把顶部顶进导航栏下面（手机上的时间线）。量尺寸要量一个只占满给定空间的空视图（`Color.clear.frame(maxWidth: .infinity, maxHeight: .infinity)`），真正的内容放在它的 `.overlay` 里。
- 多选时 iOS 列表编辑模式的选中行是系统的灰色（RGB 209,209,214，`systemGray4`），不是我们自己画的底色，不用改。
- 窄列里“星期 + 日期 + 农历”挤一行会互相盖住；用 `ViewThatFits`：放得下一行就一行，放不下就星期在上、日期在下、不显示农历。
- macOS 26 上用 `safeAreaInset` 挂在列表上下的栏（侧栏顶上的搜索、底下的账号行）没有滚动边缘效果，列表滚到它下面时文字叠在一起；改用 `safeAreaBar`。
- macOS 的工具栏：`.secondaryAction` 放在整条工具栏的中间，不是主按钮旁边（要放一起就都用 `.primaryAction`，iOS 再用 `.secondaryAction` 收进 … 菜单，见 `ToolbarItemPlacement.moreActions`）；三栏里 detail 栏的 `.primaryAction` 排在这一栏的最左边，要靠右先放 `ToolbarSpacer(.flexible)`；`.inspector` 内容里的 `.toolbar` 在 inspector 关着时照样显示，要按开没开加 `if`。
- `NavigationSplitView` 各栏的最小宽度加起来比窗口的最小宽度（`RootView` 的 760）大时，窗口缩到最窄各栏互相压住：侧栏的行被截掉左边、详情被截掉右边。各栏的 `min` 要加得起来。栏里有定宽的内容也会撑开这一栏（侧栏顶上以前有一排六个定宽的模块图标，界面大小特大时比侧栏最小宽度还宽，最窄窗口里三栏又压住了）。
- **`.inspector` 不会让**（macOS 26，2026-11-27 量过）：它旁边的内容不能比它窄（内容的最小宽度就是 inspector 当前的宽度），窗口变窄时 inspector 和侧栏都停在原来的宽度不往 `min` 收，结果 760 宽的窗口里排了 990 宽，左右都被挤出窗口。挂在 `NavigationSplitView` 外面时它有自己的一段工具栏，挂在 detail 栏里面时列表的工具栏按钮全跑到它上面。Mac 的任务详情因此不用它，自己分栏（`MacTasksSplit`）。给两栏 `NavigationSplitView` 的 detail 栏加 `navigationSplitViewColumnWidth` 也不行：1180 宽的窗口里内容照样被排宽了几十点。
- 想让工具栏按钮停在某一栏上方而不是窗口最右：在它们后面加一个空白的 `ToolbarItem`（`Color.clear.frame(width:)`），再 `.sharedBackgroundVisibility(.hidden)` 去掉它的玻璃底。
- `Divider()` 单独放在 `.overlay` 里是横的；要竖线放进 `HStack`。
- 纯 SwiftUI 的视图盖在 `List` / `Form` 的边上时点不到：它们底下是 AppKit 的滚动视图，鼠标先归它们，`zIndex` 也没用（用 `contentView.hitTest` 量过：分隔线两边用负的 padding 伸出去的 4 点落在 `NSClipView` 和表格上，只有线本身那 1 点归 SwiftUI）。要能点、能拖的东西得有自己的地方：任务列表和详情之间的分隔线自己占 9 点宽。这种“鼠标到底落在谁身上”的问题，在进程里合成事件测（第 5 节）：一个小程序把同样结构的视图放进窗口，`NSApp.postEvent` 发按下、拖动、抬起，每发一个转一下事件循环；头一次点击只是让窗口进入状态，先随便点一下再测。
- 换了模块但视图还是同一个（`EfficiencyScreen(module:)` 从习惯换到专注）时 `onAppear` 不会再跑，要跟着参数变的用 `onChange(of:initial:)`。
- macOS 上 `NSLog` 的内容用 `log show --predicate 'process == "OpenTodo"'` 查不到（模拟器里查得到）。要量窗口里的尺寸：临时在视图上 `onGeometryChange`，把数写进 `NSTemporaryDirectory()` 下的文件（沙盒里就是容器的 `Data/tmp/`），用 `open -g -n -F … -OTHiddenWindows yes` 启动后读文件；不用截图，ssh 会话里也能跑，十秒一轮。侧栏的宽度系统会记住（`-ApplePersistenceIgnoreState` 也不清），量出来不一定是 `ideal`。
- 选中的列表行（前台窗口里是强调色底、白字）里写死颜色的文字（`.tint`、红色）不会跟着变白，读 `@Environment(\.backgroundProminence)`，`.increased` 时改用 `.secondary`。
- 很宽的横向 `ScrollView`（时间线前后各十年，几十万点宽）在 Mac 窗口的分栏排版还没定下来时会被排回最开头，`ScrollPosition(x:)` 的初值也不再生效，时间线就开在十年前。`TimelineView` 现在等画布有了宽度才建滚动视图，宽窄两种排法用同一个 `AnyLayout` 不重建它，滚动位置一下子跳回开头时再放回去。这类问题用脚本截图不一定碰得上（有时对有时错），要多跑几次、往 stderr 打滚动位置看。
- `.preferredColorScheme` 只管它所在的窗口，`Settings` 场景的窗口要单独加（调试的 `-OTAppearance`）。
- macOS 26 上 `.dynamicTypeSize(.xxxLarge)` 放在窗口根上，`.body` 这些文字样式和 `@ScaledMetric` 都纹丝不动（截图逐像素一样），界面大小因此是自己的 `uiScale`（第 4 节）。
- 往环境里写一个值，哪怕和原来的一样，也会改样子：`.controlSize(.regular)` 让 `Form` 里的开关从它自己挑的小号变成普通大小、工具栏按钮变小；`.font(nil)`（或 `transformEnvironment` 原样写回）让侧栏分组标题从系统的小号粗体变成正文大小。要“标准档什么都不变”，只能在标准档干脆不加这个修饰器（`InterfaceScaleRoot`、`uiDefaultFont` 都是这样），代价是在标准和别的档之间切换时下面的视图会重建。
- 根上设了默认字体以后，`Section` 的 header / footer 和侧栏分组标题会直接用它（和行一样大、不加粗）；`NavigationLink` 的标签反而不吃根上的字体，标题要自己 `.uiFont(.body)`。表单里菜单样式 `Picker` 的当前值是系统画的弹出按钮，字号既不跟字体走，`.controlSize(.large / .extraLarge)` 也不变（只有开关变大），所以界面大小变大时它还是 13pt。

- 拖放区域里每个落点（`dropSlot`）登记在 `DragController` 里，视图消失时注销。列表重建某一行时（比如它的 `sortOrder` 变了），新的一行可能先登记、旧的一行后注销，按 id 注销就把新登记的也删了，这一行从此接不住拖放（11-28 拖“今天”时遇到）。现在每次登记带上视图自己的 `owner`，只注销自己登记的那条。
- 列表会留着显示过的行：切到别的视图再回来，同一行作为同一个视图（`@State` 都在）重新出现，`onAppear` 会再调，但位置没变的话 `onGeometryChange` 不再报（它只在值变了时报），`onChange(of:initial:)` 的那一次也不再有。0.3.2 里落点消失时注销、回来以后只有“接什么”（`kind`）变了才重新登记，登记出来的位置是空的：按住 ≡ 那一行变白（原行藏了，拖起来的那份画在空位置上看不见），旁边的行在分组里找不到它、只能挪半行，松手不换位置（11-30 用户录屏报的；发布前只验证了打开窗口后的第一次拖动）。现在每个落点自己记着上次量到的位置（`Measured`），`onAppear`、`kind` 变化、位置变化都带着位置和 `kind` 一起登记；没量过的落点不登记（`setSlot` 没有位置就不建），位置为空的行按 ≡ 不起作用。滚动区域（`setRegion`）同样在 `onAppear` 时重新登记。验证拖放要先切走再切回来、连着拖几次，不能只拖第一次。

- iOS 的 `List` 行（`UICollectionView` 的单元格）里，`proxy.frame(in: .named(…))` 找不到外面的命名坐标系，悄悄按屏幕坐标量；`List` 本身（在单元格外）量出来却是命名坐标系的。两边对不上时，列表高度以下的行都被当成“滚出去了”，接不住拖放（11-28 拖“今天”下面几行时遇到）。macOS 的 `List`（`NSTableView` 的单元格）也一样，量出来是窗口坐标：按住 ≡ 拖起来的那份画歪了侧栏的宽度和工具栏的高度（跑到列表左上角、侧栏上面，11-29 用户报的）。现在两个平台的落点都按 `.global` 量（`dragFrame`），区域自己记下在窗口 / 屏幕上的位置（`DragController.origin`），画横线、画拖起来的行、读系统拖放的位置时换算。查这类问题：在一个小程序里放真的 `RootView`（`DebugLaunch` 临时库 + `-OTSeed demo`），按第 5 节的办法合成按下、拖动、抬起，再 `cacheDisplay` 把窗口画成图片看。`postEvent` 发的 `mouseMoved` 不会让 SwiftUI 的 `onHover` 收到进出（那是窗口服务器按跟踪区域发的），要自己遍历窗口里视图的 `trackingAreas`，指针进出哪个就调它 owner 的 `mouseEntered` / `mouseExited`（拖动时只对带 `.enabledDuringMouseDrag` 的发），这样鼠标停留、把手出没也能测。
- 反过来，SwiftUI 的手势也会让滚动视图滚不动：`ScrollView` 外面包一个 `DragGesture`（日历左右划翻页，`minimumDistance` 30），从任务上往下划有时不滚；里面再给整片空白加上长按接拖动（`LongPressGesture().sequenced(before: DragGesture())`），往上划就一直不滚，长按以后往上拖也不行，单元测试和截图都看不出来（issue #39，在模拟器上用手指划才发现）。换成 UIKit 的识别器（`UIGestureRecognizerRepresentable`，`Calendar/CalendarGestures.swift`）：`UIPanGestureRecognizer` 在 `gestureRecognizerShouldBegin` 里只收横着走的，`UILongPressGestureRecognizer` 手指先动了就失败，和滚动视图自己的识别器互斥，长按以后拖动时外面也不会跟着滚，不用 `scrollDisabled`。改这里的手势要跑 `CalendarTouchUITests`。
- iOS 上 SwiftUI 的 `DragGesture` 挡不住外面滚动视图的拖动：按住把手往上拖，列表跟着手指一起滚，落点全错。拖着把手时把外面的滚动关掉（任务列表 `scrollDisabled(drag.lift != nil)`，子任务和四象限 `reorderScrollLock()`）；靠边自动滚动用的是 `scrollTo`，不受影响。另外，拖起来的行如果本来就在列表底边附近，一按下就会触发靠边自动滚动，所以只有往那个边拖过 8 点以后才滚。

**启动和数据**
- 窗口的 `AppModel` 在启动时先填种子数据、再开始观察数据库，它的第一份快照之前不算“已加载”，`-OTOpen` 路由就等在这里。但系统集成的 `SystemSync` 收到外部写入的信号时，会把读到的快照交给所有登记过的模型，包括还在填种子的窗口：窗口拿到一份空快照，就以为已经加载，路由（`task:<id>`）在空库上执行，找不到任务就丢掉了，手机上停在首页。现在 `SystemSync` 跳过已经开始但还没收到第一份快照的模型（`AppModel.awaitingFirstSnapshot`）。

**移植 Dart 代码**
- Dart 的 `RegExp` 照 JavaScript，`NSRegularExpression` 是 ICU，有两处不一样：ICU 的 `\d` 也认全角数字，`\b` 把汉字当单词字符（`3pm健身` 里 `pm` 后面就不算单词边界）。照搬 Dart 的正则时 `\d` 写成 `[0-9]`，`\b` 写成 `(?![A-Za-z0-9_])` 这样的明确写法。
- Dart 字符串的位置是 UTF-16 下标，`NSRegularExpression` 的 `NSRange` 也是，正好对得上；Swift `String` 的 `Character` 计数对不上（表情、组合字符）。需要和 Dart 一样的位置时按 UTF-16 算，要切 Swift 字符串再用 `String.Index(utf16Offset:in:)` 转。

**测试**
- 所有测试文件在同一个测试目标里：一个文件顶层的 `let now`、`func task(…)`（没写 `private`）会和另一个文件的同名 `private` 声明冲突，报“invalid redeclaration”，而且是合并别人的分支之后才冒出来。测试里共用的造数据函数起不容易重的名字，自己文件里的都写 `private`。
- `#expect(…)` 里直接写带闭包的调用（`array.allSatisfy { … }`、`try` 的函数）会报“call can throw, but it is not marked with 'try'”。先算到一个 `let` 里再 `#expect`。
- 闭包参数会被后面的可选参数带成可选：`(0..<60).map { task("t\($0)", time: $0) }` 里 `time` 是 `Int?`，`$0` 就成了 `Int?`，标题变成“tOptional(1)”。写明参数类型 `{ (i: Int) in … }`。
- Swift Testing 默认并行跑，测试里给任务编号用的全局计数器要加锁（`Synchronization` 的 `Mutex`），否则编号会重复、排序断言偶尔失败。

**数据、通知、钥匙串**
- macOS 上数据保护钥匙串（`kSecUseDataProtectionKeychain`）要 `application-identifier` 权限，只有带描述文件的构建才有；没有描述文件的调试版读得出“没有这项”，写才报 -34018。所以判断钥匙串能不能用要试写一次（`KeychainTokenStore.isUsable`）；macOS 退到登录钥匙串（沙盒应用不用额外权限），`swift test` 里两个都不行，退到存库。
- GRDB 的挂起 / 恢复只有进程级的通知（`Database.suspendNotification`），会把同一进程里所有数据库一起挂起：单元测试里不能真挂起（会卡住同时在跑的别的测试），用 `AppLifecycle.Hooks` 记下调用；真挂起在应用里用 `-OTOpen selftest:suspend` 验。
- iOS 在后台挂起了数据库，通知按钮（完成、稍后提醒）把应用从后台唤起时，要先恢复数据库、开后台任务，写完、重排完提醒再挂起；`didReceive` 返回就是告诉系统处理完了，不能先返回再写。`AppServices.launch()` 要在 App 的初始化里调，从后台唤起时可能不建窗口，挂在视图的 `.task` 上就不会跑。
- 通知中心的代理（`SystemReminderBackend`）用带完成回调的方法，不用 `async` 的。`async` 版的 `userNotificationCenter(_:didReceive:)` 由 Swift 生成的桥在协作线程池里跑，返回后在那个线程上调系统的完成回调；iOS 上这个回调要更新应用快照（`UIApplication _updateSnapshotAndStateRestorationWithAction:`），不在主线程就抛 `NSInternalInconsistencyException: Call must be made on main thread`，应用当场被杀。0.7.4 及以前，应用在后台或没运行时点通知（任务、习惯、倒数日、回顾都复现了；按代码看专注结束的和“完成”“稍后提醒”按钮也一样）就闪退，应用在前台时点没崩（iOS 27 模拟器上）；`swift test` 和自检都没走到这里（自检直接调 `ReminderController.handle`），模拟器上点真通知一次就复现。现在 `didReceive` 处理完再把完成回调派回主线程（`respond(_:then:)`），`willPresent` 当场调。测试：`OpenTodoDataTests/SystemReminderBackendTests.swift` 从后台线程经 Objective-C 入口调代理，查回调在主线程、在处理完以后；`UITestsIOS/Notifications/NotificationTapUITests.swift` 在模拟器里点真横幅（应用在前台、后台、没运行；任务、习惯、倒数日、回顾），通知由调试路由 `notify:<kind>` 排在几秒后。这组界面测试不带 `-OTDatabasePath`（那样通知放在内存里），用的是模拟器上调试版自己的库；模拟器同时被别的项目的界面测试用着时，别的应用会被拉到前台，测试在“应用在前台”那一步失败，等模拟器空了再跑。
- `xcrun simctl privacy` 没有通知这一项，授不了通知权限；`.provisional` 授权不弹窗，自检用它。iOS 27 模拟器的通知服务有时不回应（`simctl push` 也卡住，抹掉重启也一样），自检里每个系统调用都加了超时。Mac 上调试版的通知可能在系统设置里被关着，这时只能验证排进系统，验证不了送达。
- 应用的 stdout 不是终端时有缓冲，被 `timeout` 杀掉或卡住时什么也看不到。自检（`selftest:` 路由）每行同时写进应用临时目录的 `selftest.log`。
- 同一个测试目标里，两个文件各写一个顶层的 `let now` 会报重复声明（`private` 的也和别的文件的非 private 冲突）；测试文件里的顶层常量起个带前缀的名字。
- `ScrollPosition`（`.scrollPosition` + `scrollTo(y:)`）在 macOS 上滚不动 `List`，偏移不变；`ScrollViewReader` 的 `scrollTo(id)` 可以。看板的自动滚动用前者（`ScrollView`），任务列表的按行用后者。
- 三栏 `NavigationSplitView` 没法只藏详情栏（`columnVisibility` 只能藏侧栏）。iPad 上看板和时间线要宽度时换成两栏，详情放 `.inspector`；两种结构切换时视图会重建（侧栏的滚动位置和宽度都丢）。Mac 上因此整个窗口只用一个两栏的分栏。
- macOS 的任务列表里，行上挂 `.draggable` 又直接挂 `.onGeometryChange`（拖放的落点要量每行的位置）时，单击不再选中这一行：系统列表的选中从没变过，任务打不开（11-27 用户报的）。拆开单挂哪一个都没事，玩具列表里两个一起挂也没事，只在真实的行上出现。现在量位置的是行背后一个同样大小的 `Color.clear`（`DropSlotModifier`）。`-OTOpen task:` 路由和辅助功能接口选中行都不经过点击，所以截图验收时没发现。
- iOS 的 `List`（底下是 `UICollectionView`）把拖到它上面的东西都留给自己：挂在整个列表上的 `.onDrop` 一次也收不到（日志里只有拖动开始），所以列表里拖了放不下、排不了序，这在 iPhone 和模拟器上都是一直如此，不是哪次改坏的（11-27 用户报的）。iPhone 上更早一步就不行：每行自己挂的 `.contextMenu` 把长按整个拿走，行连拖都拖不起来。iOS 上排序只能交给系统列表的 `ForEach.onMove`（只在同一个 `ForEach`、也就是同一个分组里移动），行不挂 `.draggable`。
  - （以下是 2026-11-28 以前用系统 `onMove` 排序时的记录；现在任务和子任务都改用自己的 ≡ 把手，见第 7 节。）`onMove` 平时一直开着的话，长按任意位置都会托起这一行，跟长按菜单抢：菜单挂在整个列表上（`.contextMenu(forSelectionType:)`）时两个能共存，但按住不动先出菜单、动了才拖，用户觉得冲突。现在 `onMove` 只在“排序”时给（列表进编辑模式，系统画 ≡ 把手，拖把手就行），平时长按就是菜单（行自己的 `.contextMenu`），长按行的右端进“排序”（`TaskListDrag.swift` 的 `taskRowMenu`）。编辑模式下列表的选中绑定要给 nil，不然每行前面出现多选圆圈。
  - 列表行的 `.contextMenu` 不看按在行的哪一块：在行上面盖一层带 SwiftUI `onLongPressGesture` 的透明视图，长按那里照样出菜单，长按手势也照样触发；按下时把菜单内容清空也挡不住，有时还是会弹出来。能挡住的是 UIKit 的 `UILongPressGestureRecognizer`（`UIViewRepresentable`）：在它的 delegate 里，`gestureRecognizer(_:shouldBeRequiredToFailBy:)` 对除了 `UIPanGestureRecognizer` 以外的都返回 true，菜单、托起、SwiftUI 的点按都等它失败才动。单击照样能打开任务（手指一抬它就失败），滚动不受影响。
  - XCUITest 里任务行这个元素是整行宽，右端那 64 点在行内容的最右边，再往右是列表的边距；按 `dx: 0.97` 会落在边距上，要按 `dx: 0.9`。系统把手的辅助功能标签是“对<行的标签>重新排序”（`UITestsIOS/Tasks/TaskListDragUITests.swift`）。“今天”里一行上面有几行随日期和钟点变（过期的多了就往下排），排到底部标签栏下面时按右端会按到“搜索”，测试先把它滑到标签栏上面再按（11-30 遇到）。
- 拖放：`DropDelegate` 只给指针位置，拿不到被拖的东西；`.draggable` 的 payload 是自动闭包，在拖动开始时才求值，`DragController` 就在这里记下拖的是什么。`onDragSessionUpdated`、`onDropSessionUpdated`、`dragContainer` 在 iOS 上要 27（macOS 26 就有），最低 iOS 26 时要 `#available`；iOS 26 拖到窗口外取消时没有结束通知，靠离开拖放区域或下一次拖动清状态。
- `Text + Text` 在 iOS 26 上弃用（编译警告），拼不同字体的文字改用插值：`Text("\(a)\(b)")`，`a`、`b` 都是 `Text`。
- 根视图把“一开始在哪一页”放在 `@State` 的初值里时，之后再传新的起点不起作用；要让已经显示着的模块重新打开到某一页（点通知、点“今天”里的条目），换一下它的 `.id(...)` 让它重建。
- `OpenTodoUI` 默认隔离在 `MainActor`，在这里给领域结构体写的扩展方法也是 `MainActor` 的，放进 `repo.updateTask(id) { … }` 这类 `@Sendable` 闭包里会报“main actor-isolated … in a synchronous nonisolated context”。这种辅助方法标 `nonisolated`。

**并行开发**
- 几个分支各自改 `RootView.swift`、`DebugLaunch.swift` 时用 union 方式合并，结果是两段 body 拼在一起、修饰器链里插进一段重复的视图，编不过或者跑起来不对。合并后要读一遍这两个文件；各功能尽量把自己的东西做成一个修饰器，在 `RootView` 里只加一行。
- 所有界面在同一个 SwiftPM 目标（`OpenTodoUI`）里：一个人的代码编不过，所有人的 `swift build`、`swift test` 和截图都跟着停。合并进 swift-native 前要在合并后的代码上跑一遍；新加的公开名字（类型、扩展方法）先搜一下有没有人用过。
- 别人还没合进来的部分先写替身时，名字和签名照抄真的，合并时删掉整个替身文件；替身和真的同时在时，本模块的声明会悄悄挡住导入的，所以一定要删。

**系统集成（App Group、扩展、菜单栏）**
- 加了 App Group entitlement 后，`xcodebuild -allowProvisioningUpdates` 会去开发者账号注册组、改 App ID、重做描述文件。`build.sh` 因此默认不带这个参数（`OT_ALLOW_PROVISIONING=1` 才带）；模拟器和 macOS 调试版（团队前缀的组）不需要它也编得过。
- GRDB 的观察只看得到经同一个连接池提交的改动：别的进程（小组件、分享扩展、快捷指令）写的、同一进程里另开的 `AppDatabase` 写的，都不会通知。所以一个进程只开一份 `AppServices`，别的进程写完发 `ChangeSignal`，由进程级的 `SystemSync` 重读给每个 `AppModel`。测试里用同一文件上的第二个连接池模拟“别的进程”。
- macOS 沙盒里 Darwin 通知（`CFNotificationCenterGetDarwinNotifyCenter`）的名字要以 App Group 开头才收发得到。
- 跟窗口走的东西（`.task`、`.onChange` 里起的观察和防抖）在窗口全关时就没了，而 macOS 上应用还开着菜单栏和快捷键。进程一直要做的事放进程级对象里，在 App 的 `init` 启动。
- macOS 上打开自己的 `opentodo://` 链接，`WindowGroup` 默认新开一个窗口；根视图加 `.handlesExternalEvents(preferring: ["*"], allowing: ["*"])` 才交给已有的窗口。
- 小组件扩展里领域层的类型会挡住 WidgetKit 的同名类型：`Timeline` 要写成 `WidgetKit.Timeline`；扩展里自己起的名字也别和 `OpenTodoSystem` 的撞（`HabitsWidget`）。
- WidgetKit 在 macOS 上没有 `accessory…` 尺寸，`supportedFamilies` 和判断尺寸的代码要 `#if os(iOS)`。`containerBackground` 的闭包要返回 View：渐变写成 `Rectangle().fill(color.gradient)`。
- `-OTSnapshot` 只截主窗口和挂在它上面的 sheet、popover：`MenuBarExtra`、`NSPanel` 是单独的窗口，截不到。要看它们，用调试路由把同一个视图摆进主窗口（`system:`、`schedule:` 路由就是这么做的）。
- 脚本启动的调试版（带 `-OTDatabasePath`）不注册全局快捷键，否则截图时会抢走用户正在用的 ⌃⇧A。
- macOS 的 popover 里再弹 popover 会伸到窗口外面，也不像 Mac 应用；面板里的下一级改成在同一个面板里推入（带返回）。
- Swift Testing 的 `#expect(x.mutatingCall())` 编不过（宏里不能改值），先赋给变量再 `#expect`。
**状态放哪、测试**
- `AppModel` 一个窗口一份（Mac 多窗口、iPad 分屏就有好几份）。整个应用只能有一份、要自己跑的东西（专注计时器、到点记录、排通知）挂在 `AppServices` 上，窗口只显示和转发操作，否则每个窗口各算各的、重复写库。测试照样建两个 `AppModel` 共用一个 `AppServices` 来验证。
- 子模型自己默认用 `Date()` 当时钟、而服务用注入的时钟时，平时看不出来，固定时钟的测试里时刻对不上（记下的开始时间是真实的现在）。有共享的服务就用它的时钟。
- 测试文件顶层的 `private let now` 和别的测试文件里的同名 `internal` 常量冲突，报 “invalid redeclaration”（`private` 挡不住）。测试共用的造数据名字起得独特一些。
- 用 `sed` / `perl` 批量改测试里的变量名时会连字符串里的同一个词一起改（JSON 里的 `"today"` 变成了别的），改完搜一下引号里的。
- `UNUserNotificationCenter.current()` 在 `swift test`（没有应用包）里会崩。排通知的代码先看 `Bundle.main.bundleIdentifier`，或者把“排通知”做成可替换的闭包，测试里换掉。
- 模拟器刚开机或机器负载很高时，系统的通知服务可能不回话：`FocusEndNotifier.schedule` 里同步取消通知（`removePendingNotificationRequests`）就把主线程卡住，界面测试在改计时器的那一步之后报 “Timed out while evaluating UI query”（2026-11-30 专注选任务的三条测试连着这样失败过，`sample` 模拟器里的应用进程能看到主线程停在 `UNUserNotificationServiceConnection` 的同步 XPC 上）。不是应用的问题：等模拟器热了重跑就过；调试启动现在仍然用真的通知中心排专注结束的通知。
- 提醒调度（`ReminderScheduler`）用数字 ID 排通知、只管数字 ID；自己另排的通知（比如专注结束）用固定的非数字 ID，重排前先按这个 ID 取消。
- 一次操作分两次写库（先添加、再置顶 / 归档）时，观察会先收到中间状态；测试要等最终状态（`waitUntil { 置顶了 }`），不能等“多了一条”。


**数据和同步**
- 同步引擎不管登录状态：退出登录（先删令牌再清库）时正在跑的同步会把旧账号的数据和游标一页页写回清空的库，换账号时会写进新账号。每个写库的事务里都要先确认令牌和 `account.userId` 没变（`SyncEngine.ensureStillSignedIn`），Flutter 版同样有这个问题。
- 在 GRDB 的写事务里再调用 `AppDatabase` 的方法（比如 `KeyValueTokenStore.token()`）会崩在“Database methods are not reentrant”。事务里要用传进来的 `Database` 直接读。
- `TimeZone.current` 是取值那一刻的快照，存进属性以后设备换了时区也不会跟着变，“今天”和提醒时刻就错了，要等重启。默认值用 `.autoupdatingCurrent`。
- Flutter 版（flutter_local_notifications）排的通知，任务 ID 在 `userInfo["payload"]`，标识是数字 ID 的字符串。升级后系统里还留着这些通知，处理点击和按钮时只读 `taskId` 会全部失效。
- 钥匙串里的令牌可能比库里的旧：钥匙串不随应用删除，可能还留着 Flutter 版退出、再用别的账号登录之前的令牌。搬令牌时以库里的为准；库里没有 `account.server` 时不算已登录。
- 拿真实库做测试时，只复制 `.sqlite` 会丢掉还在 `-wal` 里的最新数据。用只读方式（`?mode=ro`）打开再 `backup(to:)` 到临时目录，测试只打印数量。现成的测试是 `RealDatabaseTests`，要设 `OT_REAL_DB` 才跑。
- 要和 Dart 的实际输出对照（UUID v5、通知 ID）时，`app/` 里没跑过 `pub get` 的话 `dart run` 起不来。另建一个只依赖 `uuid` 的小 pub 包，`dart pub get --offline` 后就能跑；算出来的值写成测试的对照用例。
- 服务端遇到不认识的记录类型会让整次推送返回 400，连任务也同步不上。发布用了新记录类型的客户端之前，要先部署认得它的服务端。
