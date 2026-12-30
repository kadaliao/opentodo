# MyGo 版（`mygo/`）

Windows、Linux、Android 的客户端，用 [MyGo](https://github.com/egoist/mygo)（Go 写的跨平台框架，界面由它自己在 GPU 上画）做。苹果平台仍然是 Swift 版（`apple/`）。

这一版的行为照 Swift 版：数据库结构、同步格式、每条规则都一样，三个客户端可以同时连一个账号。**规格是 Swift 版的代码和测试**（`apple/OpenTodoKit/`），不是 Flutter 版。

开始于 2026-12-09。

## 1. 结构

```
mygo/
  main.go                入口：打开数据库、令牌存储、本机设置、同步控制器，第一次启动放欢迎清单，开主窗口；退出时先停同步再关库
  datadir.go             数据库放在哪（第 4 节）：Linux 是 $XDG_DATA_HOME/OpenTodo，旧位置的库第一次启动时搬过去
  mygo.json              应用名、包名、版本（Android 包名 com.liaoxingyi.opentodo，其余平台 com.liaoxingyi.opentodo.mygo）、各平台的打包设置
  resources/icon.png     图标（和 Swift 版同一张，scripts/make_icons.swift 生成）
  resources/linux/       Linux 包里的图标（各种尺寸）和 AppStream 元数据
  locales/               安装程序、版本信息、.desktop 的英文名字和说明（应用本身只有中文：main.go 的 SetLanguages）
  packaging/             Windows 安装程序的补充（卸载时可选删数据）、Android 自适应图标的前景、AUR 的 PKGBUILD 模板
  scripts/               release.sh（打包发布，第 9 节）、make_icons.swift
  scripts/mac/shot.sh    macOS 上和 Swift 版并排截图；wincap.swift 把窗口和它后面的窗口合起来截（第 11 节）
  window.go              主窗口的选项（大小、最小尺寸），加上平台的外框（ui.WindowChrome）
  debug_*.go             带 otdebug 标签的调试启动：临时库 + 演示数据、打开某一页、窗口藏到桌面后面、给材质垫一张彩条背景（第 11 节）；不带标签时是空的
  internal/domain/       规则，纯函数：照 OpenTodoDomain 逐个文件移植，不引用 MyGo
  internal/data/         数据库、仓库、codec、同步引擎：照 OpenTodoData 移植，不引用 MyGo
  internal/sounds/       专注的声音，全在代码里合成（正弦波和滤过的噪声，固定种子）：结束提示音 6 种（chimes.go）、背景音 10 种（ambient.go，其中和弦、琴声、雨夜在 music.go，深空在 space.go）；cmd/gensounds 导出 WAV 给 Swift 版用（apple/scripts/sounds.sh），带 -report 打印电平和亮度、-spectrograms 画频谱图
  internal/fonts/        Linux 上系统没有中文字体时注册自带的“OpenTodo Han”（思源黑体简体的子集，han.otf，OFL，见 OFL.txt；scripts/linux/han-font.sh 重新生成）
  scripts/linux/         Linux 实机验证（第 10 节）：Docker 里的桌面（Dockerfile、session.sh）、截图和操作的小脚本、装包测试（pkgtest.sh）、一次跑完（check.sh）
  internal/alarms/       Android 的提醒：Kotlin 插件（AlarmManager、开机重排、通知上的按钮）和它的 data.ReminderBackend
  internal/appupdate/    把整个安装包当更新装（.deb、.rpm、APK）：清单、签名、下载（appupdate.go），经 pkexec 交给包管理器（linux.go），apk/ 是 Android 的原生模块（PackageInstaller），cmd/manifest 在发布时写清单
  internal/mcp/          给外部 agent 的 MCP 服务（只监听 127.0.0.1），不认识任务，工具由 internal/assistant 的 ExternalTools 给（mcp.md）
  internal/app/          把数据接到界面上：库的快照、派生出侧栏和各页、所有写操作（Live）
    account.go           同步控制器的状态接到侧栏底部和“设置 › 账号”（登录、注册、立即同步、退出登录）
    assistant*.go        AI 助手：会话、回合、发送 / 停止 / 确认 / 撤销 / 采纳建议（assistant.go），一个回合的状态（_turn），给引擎的 UIBridge（_bridge：跳转、专注、模块开关），面板要画的东西（_view），“设置 › AI 助手”和密钥（_settings）
    plan_card.go         “今天”上的今日计划卡片：数字、帮我排一下和整理过期（本机算，不经模型）
    review.go            回顾：ReviewSummary 的数字、周期、一直拖着的，让 AI 看看
    work_logs.go         工作记录：和快照在同一个事务里读，任务详情和回顾要列的、增改删和撤销、复制为文字
    batch.go             多选和批量操作（SelectionModel、BatchModel）：选中的集合、批量改日期 / 优先级 / 清单 / 标签、完成、置顶、复制标题、删除
    batch_menu.go        选中多个时右键菜单（手机长按）里的标签：部分有、全加 / 全去、新标签…
    day_notes.go         日期面板月历上的农历、节日和休 / 班（domain.DayNoteOn 交给 ui.DayNotes）
    board.go             视图的样子（列表 / 看板 / 时间线，按视图存）、看板的列和卡片、往列里放卡片、加卡片、分组改名 / 移动 / 删除
    calendar.go          日历：看的那天、存起来的选项，算出每种视图要画的东西，拖动和新建写库
    efficiency*.go       效率模块：开关和路由、侧栏的字（efficiency.go），四象限（_matrix）、专注（_focus）、习惯（_habits）、倒数日（_countdowns）
    matrix_order.go      四象限按 ≡ 排序：写顺序，第一次切成自定义
    focus_sound.go       专注的声音：番茄、休息结束时各响选定的提示音（设置关着、选了“无”、手机勿扰时不响），专注时循环播放背景音
    today_countdowns.go  “今天”顶上的倒数日（标了显示在“今天”、今天到日子的）
    desktop.go           Windows、Linux：托盘、关窗口留在托盘、开机时启动、快速添加的全局快捷键（“设置 › 通用”）
    trayhost_*.go        Linux 上问会话总线有没有 StatusNotifierWatcher（经 GIO，不靠命令行工具），别的平台总当有
    drag.go              列表里拖动（哪些分组收、哪些按位置排、≡ 怎么把视图切成自定义）、拖到侧栏
    filters.go           过滤器编辑器（FilterEditorModel）：普通 / 高级、条件、预览的数，保存和新建
    recent.go            最近搜索：读写 key_values 的 search.recent
    reminders.go         提醒：ReminderController 加各平台的后端，点通知打开任务，“设置 › 通知”
    reminders_exact.go   Android 12 起的精确闹钟：没允许又有提醒要排时“设置 › 通知”里的一行和按钮；勿扰
    schedule_editor.go   日期编辑器（ScheduleEditorModel、CustomRepeatEditor、自定义提醒），不碰界面
    schedule_session.go  日期编辑器接到界面（ui.ScheduleSession），确定时经 TaskRepo.SetSchedule 写
    sections.go          清单里的分组：重命名、上移下移（planSectionShift）、删除
    settings.go          LocalSettings 接到显示选项和“设置”；外观（KeyAppearance）
    settings_spans.go    时间段默认时长
    timeline.go          时间线：泳道和任务条（PackRows）、顶上的日子、时间线选项，拖动、拖边、无日期、点空白处新建写库
    tokens.go            令牌存储：系统的凭据库（mygo.Secrets），没有时放库里，“设置 › 账号”里说明（TokensInDatabase）
    undo.go              最近一条提示的撤销，Ctrl+Z
    updates*.go          自动更新（Windows、Linux、Android）：检查、下载、安装的状态机（updates.go），从 GitHub Release 找清单（_github），按平台和装法选更新器（_system），.deb / .rpm / APK 的更新器（_package），“设置 › 关于”上显示的字（_view）
  internal/ui/           界面（MyGo 的原生 UI），只认 viewmodel.go 里的普通结构体和 Model 上的函数
    account.go           账号页（登录表单、登录后的摘要）、重新登录的对话框
    assistant_*.go       AI 助手：面板（_panel，电脑是窗口上的浮层，手机是整页）、结果卡片 / 确认 / 建议 / 错误卡片（_cards）、入口、Ctrl+K 和今日计划卡片（_host）、手机上标签栏上面的“问点什么…”（_bar）、“设置 › AI 助手”（_settings），接口（_model）
    review.go            回顾页：周期、数字块、每天完成、按清单、一天里的钟点、一直拖着的；“已完成”顶上的入口
    work_logs.go         工作记录：详情里的“进度记录”、回顾页的“工作记录”、编辑的对话框（今天 / 昨天 / 前天和选日期）
    batch*.go            批量面板（宽屏占详情的位置）、批量栏（窄窗口和手机在列表底下）、批量标签；接口在 batch_model.go
    board*.go            看板（board.go）、拖列头调整分组顺序（_columns）、手机上一次翻一列（_pager）、按样子分派和“显示为”（_layout）、看板 / 时间线 / 拖动用的结构体和 LayoutsModel（_model）
    calendar*.go         日历：工具栏和面板（calendar.go）、月和多周（_board）、滚轮翻月（_wheel）、日 / 3 天 / 周（_grid）、手指左右划翻页（_swipe）、在小时格里拖出一段时间（_slot）、日程 / 年 / 手机的月（_lists）、要画的东西（_model）
    color_dots.go        清单、习惯、倒数日选颜色：预设的圆点加一个“自定义颜色”
    efficiency.go        效率模块共用的：EfficiencyModel、手机的“效率”标签和标题菜单、工具栏、面板、统计块、圆环、编辑面板的行
    matrix*.go           四象限：四块、一个象限的页、编辑象限（条件用 filter_editor.go），≡ 和象限页的“排序”（_order）
    focus*.go            专注：圆环和按钮、选任务、专注记录、补记、专注设置（focus.go），专注统计（_stats），要显示的东西（_model）
    habits*.go           习惯：一周的条和当天的习惯、习惯的页（月历、热力图）、编辑、全部习惯
    countdowns*.go       倒数日：卡片、详情页、编辑
    drag*.go             列表里的拖动（_list：行、≡、插入线、分组收放）、手机上按住拖（_phone）、侧栏收任务（_sidebar）
    month_calendar.go    日期面板的月历（周一开头、农历和节日、休 / 班，点标题选年月）、选日期的面板、日期框（周起始照系统，弹出的月历离屏幕边留 12）
    taskmenu_picked.go   选中多个时的右键菜单（手机长按）：对所选的全部生效，“选择日期…”和“新标签…”的对话框
    today_countdowns.go  “今天”顶上那一行倒数日，点开它的页
    filter_*.go          过滤器编辑器（filter_editor.go）和它的接口（filter_model.go）
    detail_tags.go       任务详情里就地输入标签：输入框、可以点选的已有标签
    form_parts.go        编辑器共用的卡片、行、页头，和 bind（会话里的值和控件的信号互相跟着）
    keys.go              键盘：所有窗口级的快捷键和菜单上的提示
    schedule*.go         日期编辑器：桌面的弹出面板、手机的底部面板（schedule.go），接口（schedule_model.go）
    search_recent.go     搜索页还没输入时的最近搜索
    section_menu.go      分组标题上的 ⋯ 和它的对话框
    settings.go          设置：桌面是窗口上的一张表（通用、任务、通知、AI 助手、账号、关于六个标签），手机是推进来的页面；外观。桌面的表高度固定（换标签时标签栏不动），点外面不关，用“完成”或 Esc
    settings_system.go   设置里和系统有关的行：系统通知、闹钟和提醒（Android）、后台运行、快速添加的快捷键
    settings_spans.go    “设置 › 任务”的时间段默认时长
    settings_updates.go  “设置 › 关于”的软件更新，手机上单独的“设置 › 软件更新”页，自己查到新版本时的提示条
    actions.go           外面叫外壳做的事（Model.Actions）：点通知打开任务、托盘和快捷键的快速添加
    back.go              系统返回键和返回手势：只在有地方可退时由应用接（外壳、推进来的页面各自接），根上交给系统
    ime.go               输入法还在组合的字：回车、保存类按钮、手机上从任务返回之前先并进值里
    phone_system.go      手机上和系统有关的：键盘弹出时藏标签栏、系统字体大小经整体缩放跟上、菜单画在窗口里
    restore.go           Android 在后台结束应用后再打开时回到原处（标签、层级、视图、任务）
    timeline*.go         时间线：工具栏、顶上的日子、底下的格子和现在的红线（timeline.go），泳道、任务条、无日期、新建面板（_lanes）
    icons/               Lucide 图标（SVG）、`sf:<名字>` 到 Lucide 的对照、清单图标选择器的分类；Mac 上的 SF Symbols（sf*.go：系统画、转成 SVG，Lucide 名字到 SF 名字的对照在 sf_names.go）
    symbols.go           所有图标都经过 glyph：Mac 上是 SF Symbols，别处和系统没有的是 Lucide
    mac_window.go        Mac 的窗口外框：隐藏标题栏、红绿灯在侧栏顶上、显示或隐藏边栏、空白处拖窗口（第 11 节）
    mac_menu.go          Mac 的菜单栏（照 Swift 版的 AppCommands）
    mac_glass.go         Mac 侧栏卡片透出窗口的材质，卡片四周不透明（第 11 节）
    mac_search.go        Mac 的搜索浮层（照 Swift 版的 SearchPanel）
    scrollers*.go        滚动条的位置：Mac 上列表右边留出滚动条的宽度，系统设成“总是显示”时画传统滚动条
```

`domain` 和 `data` 不引用 MyGo：框架还在测试版、改动很频繁，规则和数据要能脱离它单独编、单独测。`ui` 反过来不引用 `domain` 和 `data`：它画的是 `Model`，演示数据（`demo.go`，给 `ui` 自己的测试和截图用）和真数据（`app.Live`）都给它一个 `Model`。

### 界面怎么接数据（`internal/app`）

- `app.New(db, repo, opts)` 在窗口的视图里调用（`app.Shell` 顺手把外壳也画出来），返回的 `Live` 的 `Model()` 交给 `ui.Shell`。
- **读**：`Live` 持有一份 `data.TaskData` 快照（一个信号）。库每次提交，`DB.Subscribe` 的回调在写入方的协程里被叫到，只做一件事：排一次读。连着来的几次提交合成一次（读还没开始就不再排），读完用 `Context.Post` 回到界面线程换掉快照。侧栏、数字、各页的分组（`domain.BuildSections`）、任务详情、搜索结果都是快照上的 memo（`reflect.DeepEqual` 比较，没变的部分不重画）。
- **写**：界面上的操作（打勾、快速添加、改标题……）不在界面线程上碰库，交给 `Live` 的一个工作协程按顺序做（先进先出，读也排在同一条队里，所以读到的总是写完以后的样子）。写完不用自己刷新界面，库的通知会带来新的快照；要在写完以后做的界面上的事（提示条、选中新任务）用 `Post` 回到界面线程做。写失败弹一条“没有成功：……”。
- **规矩**：界面线程上不调 `repo` 的任何方法，也不调 `DB.ReadTaskData`；工作协程里不碰信号，只 `Post`。同步、别的窗口、测试里直接写库，界面一样会跟着变。
- “今天”取自 `Options.Now`（测试里给固定的时间），每分钟重算一次，过了零点日期会跟着变。
- **设置**：`data.LocalSettings` 在 `main.go` 里开窗口之前读好（`NewLocalSettings` 同步读库），它的 `DefaultsProvider()` 同时给 `TaskRepo` 和快速添加。界面改设置时 setter 在工作协程上调（它会同步写库）；`LocalSettings.Subscribe` 的回调只 `Post` 一次（合并连着的几次），回到界面线程把设置和各视图的显示选项抄进信号。分组、排序按视图存（`data.ViewPrefsKey`），重开应用还在；“显示已完成”和 Swift 版一样只在这个窗口这次打开时有效，不存。
- **外观**（跟随系统 / 浅色 / 深色）是这一版自己加的（Swift 版只跟随系统），存在 `key_values` 的 `appearance`（`app.KeyAppearance`，跟随系统时不存）。开窗口前读（`app.LoadAppearance`），窗口一开就是那个外观；`ui.UseAppearance` 用 `SetTheme` / `SetThemes` 换主题。
- **同步**（`app/account.go`）：`app.Options.Sync` 给 `*data.SyncController`。控制器的回调可能在任何协程上，只排一次 `Post`，回到界面线程再读 `State()`；回调里绝不调控制器的方法。登录、退出要等网络和写库，各起一个协程（不占工作协程，不然 20 秒的登录会挡住别的写）；`SyncNow`、`AppDidBecomeActive` 只是排一次同步，在界面线程上直接调。`Live.Wait` 也等它们。
- **启动和退出**：`main.go` 里 `WhenReady` 开完窗口以后在另一个协程上 `ctrl.Start`（读钥匙串可能要等用户解锁）；`App.Run` 返回以后、关库以前 `ctrl.Stop()`。
- **回到前台就同步**：桌面看窗口的 `WindowActive` 从假变真（第一次是窗口刚打开，不算：`Start` 已经同步了）；Android（和 iOS）用 `App.OnDidBecomeActive`。MyGo 只在苹果平台和手机上发 `OnDidBecomeActive`，Windows、Linux 不发，所以桌面不能靠它；两样都接会在 Mac 上一次回来同步两次。
- **令牌存储**（`app/tokens.go`）：`app.OpenTokenStore(db)` 先问一次 `mygo.Secrets.Get("sync.token")`：报 `errors.ErrUnsupported`（Linux 没有 libsecret、会话总线或 Secret Service，或这个平台没有凭据库）就退回 `data.NewKeyValueTokenStore(db)`（放库里，Flutter 版就放那儿）；别的错（比如用户没解锁钥匙环）照样用系统的，不会因为一次拒绝就把令牌写进库。之后照 Swift 版调一次 `data.MoveLegacyToken`（库里旧的令牌搬进凭据库；退回库里存时它什么也不做）。各平台：Windows 是凭据管理器，Linux 是 Secret Service（GNOME 钥匙环、KWallet），Android 是用 Android Keystore 的密钥加密后存在应用的 SharedPreferences，Mac 上开发时是登录钥匙串。服务名是应用标识，`mygo dev` 下加 `.dev`，开发版和正式版的登录分开。令牌不写日志、不显示。
- **侧栏底部**：登录前“登录以同步 / 在手机和电脑之间同步任务”；登录后邮箱加 Swift 版 `SyncLine` 的那句（正在同步…（已收到 N 条）、N 分钟前同步、出错的原文标红、已登录），同步时图标换成转圈。点它打开“设置 › 账号”（手机上是齿轮打开设置）；登录后右边的“…”是 Swift 版的菜单：立即同步、（登录失效时）重新登录、账号设置…、退出登录…。和 Swift 版不同的一处：Swift 版登录后点这一行是立即同步，这里是打开账号页（立即同步在菜单里和账号页里）。
- **退出登录**：确认框的标题、按钮和两种说明照 Swift 版（有没同步的改动时说“还有 N 条改动……”）；退出以后 `data.ClearLocalData` 清掉令牌、所有同步的表和 `key_values`，界面跟着变空。和 Swift 版一样，内存里的设置这次不重置，下次启动才回到默认。
- 测试：账号相关的测试在 `server_test.go` 里编一个本地的 `server/`（临时库、随机端口，和 `data` 的集成测试一样），连不上线上服务器；令牌用 `data.NewMemoryTokenStore`。
- 测试：`data.InMemory()` 加 `mui.NewTesterWith`，每次操作以后 `Live.Wait()` 再 `Frame()`（`live_test.go` 的 `settle`）。

### 提醒、托盘、全局快捷键（`internal/app/reminders.go`、`desktop.go`、`internal/alarms/`）

- `main.go` 在开窗口前做 `app.SystemReminders(db, repo, settings)`：Android 是 `alarms` 插件（`internal/alarms`），别的平台是数据层的 `TimerReminderBackend`，`Post` 用 MyGo 的通知（Windows 是通知区域的气泡，Linux 是桌面的通知服务）。`WhenReady` 里开完窗口在另一个协程上 `reminders.Start`；`App.Run` 返回后先 `reminders.Stop()`（先控制器、再后端，等它们的协程都结束），再停同步、关库。
- **点通知**：`App.OnNotificationClick`（在 `Run` 之前登记，启动应用的那一下也收得到）→ 另起协程 `Reminders.Click(id)` → 控制器的 `OpenRequest`。窗口里 `reminderView` 订阅控制器，回调只排一次 `Post`；回到界面线程读 `State()`，取走请求并 `ClearOpenRequest`，等第一份快照到了再经 `Model.Actions.Open("task:<id>")` 打开（和点搜索结果一样：任务在当前视图里就留在当前视图，不在就去它的清单；先关掉“设置”；手机推一页）。
- **回到前台**：桌面看 `WindowActive`（和同步一样），调 `AppDidBecomeActive`，再在工作协程上 `Check()`；电脑醒来是 `Power.OnResume` → `go reminders.Check()`。Android 用 `App.OnDidBecomeActive`。设置改了（`LocalSettings.Subscribe`）调 `SettingsChanged`，Android 还把稍后提醒的分钟数再交给 Kotlin。
- **闹钟和提醒**（Android 12 起，`reminders_exact.go`）：有提醒排着（后端的 `Pending` 不空）而系统不许精确闹钟（插件的 `exact`）时，系统通知下面多一行红字“未允许，提醒可能晚几分钟才弹出”和“去开启”，按钮经插件的 `openExactSettings` 打开 `ACTION_REQUEST_SCHEDULE_EXACT_ALARM`（这个应用的“闹钟和提醒”页）；回到前台时和系统通知一起重读。Swift 没有这一行（iOS 没有这个权限）。
- **设置 › 通知**：系统通知一行照 Swift 版的 `NotificationStatus`（提醒到点时由系统弹出通知 / 已关闭，提醒不会弹出 / 第一次有提醒要排时会请你允许通知）；按钮“系统设置”/“去开启”只在能打开系统设置的平台有（Windows 的 `ms-settings:notifications`，Android 的应用通知设置；Linux 没有统一的地方，不画按钮）。计时器后端的通知没有按钮，所以 Windows、Linux 不显示“稍后提醒”，改说“OpenTodo 开着时（包括留在托盘里）才会弹出提醒……”。Swift 版没有“发一条测试通知”，这里也没有。
- **托盘**（`desktop.go`，只在桌面）：“设置 › 通用 › 后台运行”的“关闭窗口后留在托盘”（默认开）打开时有托盘图标，左键点它打开窗口（`openOnClick`），右键菜单是“打开 OpenTodo”“快速添加”“退出”；关窗口变成隐藏窗口（`OnClose` 里 `PreventDefault`，`OnBeforeQuit` 之后的关闭照常关）。“开机时启动”就是 `App.SetOpenAtLogin`，状态读系统的；开机启动时如果留在托盘就不显示窗口。单实例：`RequestSingleInstanceLock`，第二次启动把第一个的窗口叫出来。MyGo 的 `Tray.OnClick` 注释说图标没有菜单时才触发，那是 Mac：Windows 上设了菜单，左键抬起照样触发（双击就是两次，重复显示窗口没有影响），没有单独的双击事件；Linux 上是面板的 `Activate`，KDE 和多数面板单击就来，GNOME 的 AppIndicator 扩展双击才来、单击等过了双击的时间再弹菜单（issue #22）。
- **全局快捷键**：“设置 › 通用 › 快速添加”，默认关（Windows、Linux 上全局快捷键会从所有应用手里拿走这组键），默认键 Ctrl+Shift+A（Swift 版的 ⌃⇧A）。按下时窗口回到最前、光标停在添加任务的输入框（当前视图不能添加时去收集箱）；没有 Mac 那样的浮动输入条（第二个窗口要自己的 Live 和库协程，不值得）。录新键时先注销（不然系统先吃掉按键）。注册失败、Wayland 桌面拒绝或改了键，都在下面用 Swift 版 `HotKeyProblem` 的样子说出来。
- 选项存在 `key_values`：`desktop.closeToTray`（关时是 "0"）、`desktop.quickAddShortcutOn`、`desktop.quickAddShortcut`；和外观一样，退出登录时随 `key_values` 清掉。
- Linux：托盘要有 StatusNotifierWatcher（KDE、大部分面板有；GNOME 要装 AppIndicator 扩展）。MyGo 没有 watcher 时照样“建好”托盘，所以关窗口前经 GIO（`trayhost_linux.go`，purego 载入 `libgio-2.0.so.0`，GTK 本来就要它）问一次会话总线的 `NameHasOwner`；没有 watcher、没有会话总线时关窗口就退出，设置里开关变灰并说明。以前用 `gdbus`、`dbus-send` 命令，干净的系统上两个都可能没有，于是总当“问不出来、有托盘”，关窗口后窗口就找不回来了。Wayland 的全局快捷键走桌面门户（GNOME 48、KDE Plasma 6 以上，要装好应用）；没有门户时 `Register` 报 `ErrUnsupported`，设置里说明。
- Linux 没有 Secret Service（没装 GNOME 密钥环、KWallet，或会话总线上没有）时登录状态存在库里，日志写一行，“设置 › 账号”底下也说明（`account.go` 的 `storageNote`），不会悄悄存成明文；装好以后重开应用，`tokens.go` 自己把它搬进凭据库。
- 测试：`reminders_test.go` 用假时钟和假 `Post`（到点只弹一次、点击打开任务、设置改动到控制器、`Stop` 后没有剩下的协程），`desktop_test.go` 用假的系统和窗口；`go test -race ./internal/app/` 要干净。

### 日历（`internal/app/calendar.go`、`internal/ui/calendar*.go`）

- 侧栏的“日历”和手机的“日历”标签（日历模块总是开着）。七种视图：日、3天、周、多周、月、年、日程；手机上没有周和多周（存的是周就显示 3 天，多周显示月），月是小月历加选中那天的任务。
- `app/calendar.go` 持有看的那天（`anchor`）和存起来的选项（`domain.CalendarPrefs`：起头从 `Live` 的 `LocalSettings` 读，改了经 `settingsState.change` 在工作协程上写进 `calendar.prefs`），算出每种视图要画的东西（`ui.CalendarModel` 上的 `Board`、`Grid`、`Agenda`、`Year`、`PhoneMonth`、`Tray`）。memo 分层：范围跟着视图和那天，条目跟着范围、快照、过滤的那几项选项和今天，各视图的页跟着条目（不是当前视图时给零值），`reflect.DeepEqual` 比较；界面按周、按天的列用 `For` 排，勾一个任务只重做它那一周（2,000 个任务的月份，约 300 个节点）。
- `ui/calendar.go` 是工具栏、更多菜单、新建任务面板、“安排任务”和打开的任务；`calendar_board.go` 月和多周；`calendar_grid.go` 日、3 天、周；`calendar_lists.go` 日程、年、手机的月。
- 打开的任务放哪看窗口宽度（`calendarPane`）：日历还能留 560 就并排（窗口 1195 起）；放不下就从右侧盖一个抽屉，日历留在原处、蒙一层遮罩（866 起，抽屉左边至少露出 240）；再窄占日历的位置，带“返回”；手机推一页。遮罩、关闭按钮、Esc 走同一个函数：先提交输入法没上屏的字，再让输入框失焦（`leaving`，标题和描述就在这时保存），“添加子任务”里没回车的字也加上（`DetailProps.KeepDraft`），所以关闭时不用问要不要保存。日期面板开着时点遮罩只收起面板（`DetailProps.OnPutAway`，issue #28）。
- 详情里加标签在卡片里就地输入（`ui/detail_tags.go`，Swift 版还是弹窗）：回车加上、接着输，空着回车或 Esc 收起；点别处、按 Tab、关掉详情时把没回车的加上，切到别的窗口不算离开。右键菜单和多选的“新标签…”没有地方就地输入，照旧弹窗。
- 鼠标停在任务条、时间块上显示 `domain.EntryTip`：完整标题、这一次的日期时间、重复、清单和优先级、描述开头几行；用 MyGo 自带的 `Tooltip`，会换行，不接指针，拖动开始时自己收起。手机上没有。
- 任务的拖动只在电脑上有（鼠标）：任务条、时间块、“安排任务”里的任务能拖到别的日子、别的时间（15 分钟一格）、全天一栏；时间块底边拖动改结束时间。手机上手指在日历上上下移动是滚动、左右划是翻页，“安排任务”改成点一下排到选中的那天；手机上点任务不再高亮（推一页打开它，回来时也不留着）。
- 左右划翻页（`ui/calendar_swipe.go`，issue #39）：手机的日、3天、月视图，手指横着移过 50、而且比竖着的多才翻，一次划动不管多长只翻一页；划过的手指不算点击，划在任务上也不会打开它。电脑的触摸屏只有小时格能划（任务条要留给拖动）。
- 拖出一段时间新建（`ui/calendar_slot.go`，issue #39）：日、3天、周视图的空白处，鼠标按住就能拖，手指要先按住 0.3 秒（和列表里按住拖一样，震一下）；从按下的那一格（15 分钟）到离指针最近的一格，往上往下都行，至少 15 分钟，不出当天。松手打开新建面板，标题写起止时间（`calNew.Length`）；没拖开就松手算单击，还是从那个半点开始。输入的文字里写了日期或时间时以文字为准，拖出的时长不用。按住后拖到屏幕边上不会自动滚。
- 滚轮翻月（`ui/calendar_wheel.go`，电脑上的月视图，Swift 版没有）：滚轮一格翻一个月，向下是下个月；触控板滑过 50 才翻，一次滑动只翻一个月，停 0.2 秒以上或往回滑才再翻。Windows、Linux 上 MyGo 不标惯性（`ScrollEvent.Momentum` 只有 Mac 有），所以靠停顿分开两次滑动。高精度滚轮把一格拆成几份发来，也标 `Precise`，和触控板分不开，连着转只翻一个月。横着滚、按着 Ctrl 或 Shift 等键、正在拖任务时不翻。多周和别的视图不翻。
- 日期面板（`ui/month_calendar.go`）的月历照 Swift 的 `MonthCalendar`：周一开头，有农历、节日和休 / 班（`domain.DayNoteOn`，经 `app/day_notes.go` 交给 `ui.DayNotes`），日期编辑器里的日期框也是这个；别处的日期框（过滤器、补记专注）周起始照系统，和 Swift 的 `DatePicker` 一样。MyGo 的 `Calendar` / `DateInput` 周起始只照系统、弹出的月历离屏幕边只留 4，所以都换成了自己画的，弹出的离屏幕边留 12。点顶上的“2026年12月”选月份，再点“2026年”选年份（一页 20 年），箭头跟着翻一年、一页，生日这种很多年前的日期不用一个月一个月翻（issue #37；Swift 的 `MonthCalendar` 还没有）；选年、选月只翻页，点了某一天才算选中（`picked`），这两层和五周的月一样高，切换时面板不跳。

### 效率模块（`internal/app/efficiency*.go`、`internal/ui/{efficiency,matrix,focus*,habits*,countdowns*}.go`）

- **读**：习惯、打卡、专注记录、倒数日和任务在同一个读事务里读（`Live.read` 里 `data.ReadEfficiencyData`），放进快照旁边的另一个信号（`Live.effData`）；各模块的页都是它上面的 memo。**写**全部经 `data.EfficiencyRepo` 在工作协程上做（`Live.write`），不另开查询。
- **开关**：`LocalSettings` 的功能模块开关（设置 › 通用 › 功能模块）。`app.modulesWithScreens` 是有页面的模块，四个都在了。启动时和同步带来第一批记录时，已经在用的模块自动打开（`app.AdoptModules`，`main.go` 在放欢迎清单之前调）。侧栏在“日历”下面列开着的模块，带一个字（习惯“2/5”、专注不空闲时的状态、倒数日到了那天的“今天”）；手机上开着一两个模块时各占一个标签，三个以上合成一个“效率”标签，标题点开换模块。正在看的模块被关掉，回到任务。
- **路由**：`EfficiencyModel.Route` 让窗口显示某个模块的某页（`detail:<id>`、`new`、`quadrant:<n>`……），模块的页面起来时用 `takePage` 接走。
- **专注的计时器**是 `data.FocusTimerStore`：`Options.Focus` 给的，或者 `Live` 在工作协程上自己建一个（存在 `LocalSettings` 里，重开应用接着走）。它自己每秒看一次表、把跑完的番茄记下来；变了就经 `Subscribe` 排一次 `Post`，在界面线程上换掉 `efficiency.timer` 信号。界面上的操作（开始、暂停、放弃……）在工作协程上 `store.Change`，产生的记录用 `SaveFocusSession` 存。休息走完时 `Tick` 不记录什么，但计时器照样变（没开自动开始：空闲、下一个是专注，番茄数不变；开了：下一个番茄从休息结束那一刻开始），`CatchUp` 保留、存下、通知订阅者，不响提示音，也不动已排好的通知（休息结束那条正该弹出，`unbooked`）；启动时补算的也一样。以前照 Swift 把这一下丢掉，休息走完后一直显示“休息中”，2026-12-10 两边一起修了。结束时的系统通知走 `data.NewTimerFocusEndNotifier`，它的 `post` 是 `Options.PostFocusEnd`；没给就不发。`main.go` 给的是 `Reminders.PostFocusEnd`：和提醒同一个发通知的函数（MyGo 的 `NewNotification`，安卓也是它，所以只在应用开着时弹），`Reminders.Stop()`（应用退出、关库之前）以后就不再发。点这条通知和点提醒一样把窗口叫到前面。
- **专注的声音**（`app/focus_sound.go`，声音本身在 `internal/sounds`）：
  - 结束提示音：番茄跑完和休息跑完各响各的（`FocusSettings.FocusEndSound` / `BreakEndSound`，默认颂钵 / 木琴，可以选“无”），“结束提示音”关着都不响。`FocusTimerStoreOptions.OnStretchEnded(ended)` 告诉是哪一段结束（`data.stretchEnded`：番茄记下后正在休息或等着开始休息，是番茄；原来在休息，或者自动开始时一下跨过了休息，是休息）。启动时补算的不响。手机设成勿扰时不响：MyGo 的 `audio` 不管勿扰，所以经 alarms 插件的 `quiet` 问 `NotificationManager.currentInterruptionFilter`；Windows、Linux 读不到勿扰，总是响。
  - 背景音：和弦、琴声、雨夜、深空、雨声、溪流、海浪、篝火、棕噪音、时钟，音量 1–100（`AmbientSound` / `AmbientVolume`，默认 60）。只在专注（番茄的专注段、正计时）跑着时放，暂停、休息、结束时渐弱停下（`app.ambientFor`，`efficiency.syncAmbient` 在计时器或设置变化时调）。噪声类一圈 60 秒（时钟 4 秒），音乐类 48、64 或 96 秒（深空）。都直接写在一个首尾相连的环里（`circle`）：过了末尾的余音接着写到开头，滤波和混响绕两圈取第二圈，阵风、火势这类慢变化（`wander`）最后回到起点，所以接缝和别的时刻没有两样。深空一层噪声都没有（用户嫌底噪吵）：和声是“云”（`cloud`，带一点随机晃动的正弦），同一个音高只由一处发声，也不过大混响，不然会忽强忽弱。不要改回“多算一段叠到开头”的做法：没有咔哒声，但篝火的疏密会在那里断一下。第一次放时现算（32 kHz，音乐类在 Mac 上 0.6–0.9 秒），只留正在放的那一个。Android 上应用在后台被系统结束时跟着停（没有前台服务）。
  - 选背景音的地方有两处，改的是同一个设置：专注页计时器下面的图块（`focusView.ambientPanel`，照 Swift 的 `FocusAmbientPanel`），和专注设置里的菜单。专注设置里选提示音时放一遍；没在专注时选背景音试听 8 秒（计时器说“什么都不放”时不会打断试听），专注正在跑时直接换成新的。
  - 都经 `Options.Sounds`（`FocusSounds` 接口，`main.go` 给 `app.NewFocusSounds(reminders.Quiet)`；测试给一个记下放了什么的）。
  - 声音怎样才算“不刺耳”，`internal/sounds` 的测试逐个查：两头没有咔哒声，5 kHz 以上的能量提示音不到 0.5%、背景音不到 2%，峰值离满幅有余量，同类的响度一样（提示音最响的 0.3 秒 RMS 相差不到 1.5 dB；背景音按 `heardLoudness` 都是 -15 LUFS（深空有意低 4 dB，见 `softer`），取耳机和手机小喇叭（250 Hz 以下基本没有）两种听法的中间，两者相差不超过 6 dB，免得棕噪音这类低沉的在手机上听不见；时钟除外，按峰值定）；音乐类逐秒的电平起伏有上限；背景音的峰值不超过响度的 4 倍（海浪、琴声、雨夜 5 倍），超了用前瞻限幅器压下来，不削波；循环接缝处的跳变不大于循环里 99.9% 的相邻采样差。
- **每秒走的只有圆环**：计时器信号只在有事时变。圆环自己有一个 `now` 信号，只有圆环上的数字和画弧读它；计时器在走时，`After` 定到下一个整秒去改它再定下一次，停了或圆环不在了就不定。所以一秒只重画圆环，不重做整页（`ui/focus.go` 开头有说明）。
- 四象限的样子照 Swift 的 `MatrixStyle`：每块是象限色的色块（卡片色上铺浅色 10%、深色 12%，拖到上面时 18% / 22%），1pt 象限色细边（浅色 26%、深色 30%），拖到上面换 2.5pt 实色边；象限名用象限色（浅色往黑压，橙、绿压得多；深色往白提 10%）。MyGo 的 `LightDark` 颜色画的时候才定深浅，拆不开再混色，所以 `ui/matrix.go` 的 `matrixLooks` 用各色的十六进制在启动时算好每块的颜色（`mixHex`，电脑底是 `PanelFill`、手机底是 `CardFill`），改主题色要连 `matrixTintHex` 一起改。象限页：电脑上标题前一个象限色数字圆点，手机上数字圆点加象限色的名字。
- 四象限的移到别的象限：电脑上能拖到别的块，也有右键菜单“移到”（两样都有：`Tester.Drag` 测过拖动）；手机上只有菜单。**自定义顺序**（`ui/matrix_order.go`、`app/matrix_order.go`，照 Swift 的 `matrixReorder`）：电脑上指针在块里的行上时右端出现 ≡，按 ≡ 拖只在本象限里排（插入线），拖行的别处照旧是移到别的象限；象限的页上有“排序”（两个任务以上），点了每行都显示 ≡、行上别的都不接，鼠标和手指按住 ≡ 都能拖（≡ 自己用 `OnPointer` 加 `DragAxis` 跟着，不靠拖放），“完成”回来。第一次排就切成自定义（`MatrixPrefs.ManualOrder`），别的象限按看到的顺序写好顺序，先写顺序再存设置。
- “今天”的倒数日（`app/today_countdowns.go`、`ui/today_countdowns.go`）：倒数日开着时，标了显示在“今天”、今天到日子的倒数日在今日计划下面排成一行（放不下横着滚），写“7岁生日”“3周年”“今天”（`todayCountdownCaption`），点一下打开它的页。快速添加和移入都按象限的规则给优先级、清单、标签、日期（`domain.MovedIntoQuadrant`、`QuickAddHints`）。编辑象限每个象限一个名称、一行“条件”，点开是过滤器编辑器（`ui/filter_editor.go`，标题“编辑象限”，普通 / 高级都能用），照 Swift 应用传进去的 `FilterEditor`；那里的“保存”只把名称和条件交回编辑象限，按“完成”才一起存进 `LocalSettings`。`MatrixModel.EditRule` 为空时退回 Swift 的备用界面：优先级的几个按钮，别的条件原样留着、显示“自定义条件”。
- 习惯、倒数日和清单选颜色都用 `colorDots`（`ui/color_dots.go`，issue #39）：12 个预设圆点，最后一个彩色圆点打开色相、饱和度、亮度三条滑块和颜色代码（`#RRGGBB`）；用着自己调的颜色时，圈在这个圆点上。没用 MyGo 自带的 `mui.ColorPicker`，它带一条关不掉的不透明度滑块，存的颜色必须是不透明的 ARGB。
- 效率模块的页上没有任务列表和打开的任务，所以任务的键（Ctrl+Enter、Ctrl+Backspace、优先级、日期、置顶、显示已完成）在那里什么都不做（`keys.go` 的 `onModule`，日历不算，它有打开的任务）；多选在换视图时就清掉了。换视图、搜索、新建清单、撤销、设置这些窗口的键照常。
### 看板、时间线、拖动（`internal/app/board.go`、`drag.go`、`timeline.go`，`internal/ui/board*.go`、`drag*.go`、`timeline*.go`）

- **显示为**：显示选项最上面，清单（收集箱也算）有列表 / 看板 / 时间线，能分组的视图有列表 / 时间线，别的只有列表（Swift 的 `layouts(for:)`）。按视图存（`LocalSettings.SetLayout`），选了马上换（先改 `settingsState.views` 再在工作协程上存），重开还在。手机一样能选。`ui.TaskArea` 按 `TaskPage.Layout` 分派；看板和时间线不算分组（`page()` 早退），显示选项里看板去掉分组和“显示已完成”，时间线换成时间线的分组、去掉“显示已完成”。
- **看板**：列是 `domain.BoardColumns`（一个分组一列，“未分组”有任务才有），排序用视图的排序（没有就自定义）。卡片：复选框（优先级的颜色）、标题（三行）、置顶、日期（过期红、提醒、重复）、子任务进度、标签。列头的 + 打开列底下的输入框（回车加一条、框留着，Esc 关），加的任务进这一列的分组；分组的列有 ⋯：重命名、左移 / 右移、删除分组（对话框文字照 Swift）。每列的已完成折起来（“已完成 N”）。最右边“添加分组”。整条横着滚，每列自己竖着滚。拖卡片：自定义排序时在卡片之间画线、按位置写 `SortOrder`；别的排序只能拖到别的列，整列亮起来。写库都是一次 `DropInto`（计划照 Swift 的 `GroupDrop.plan`：置顶的和没置顶的分开排）。手机上一列占 82% 宽，一次只翻一列（`ui/board_pager.go`：MyGo 的吸附挡不住快速一甩跳过几列，`ScrollTo` 也停不住手指甩出去的滚动，所以列自己用 `OnPointer` 加横向 `DragAxis` 接手指，按松手时离开的距离翻一列），手机上看板不能拖卡片，空列也就不写“拖任务到这里”。**拖列头**（电脑，`ui/board_columns.go`，照 Swift 的 `ColumnDragSource`）：分组的列按列头拖，放在哪一列的左半边就排在它前面、右半边排在后面（竖线），拖着的那列变淡；放在“未分组”上排到最前；写库用 ⋯ 里左移 / 右移的那个 `ShiftSection`。
- **手机上按住拖**（`ui/drag_phone.go`）：手指在一行上按住不动 0.3 秒，行抬起来（震一下，变成卡片跟着手指），再移动就拖：放到别的分组拿到那个分组代表的东西，放回本组就排顺序（和 ≡ 一样，不是自定义的视图第一次就切成自定义），靠近列表上下边自动滚。抬起来之前手指一动就是滚动；按住到 0.5 秒不动，照旧弹出这一行的菜单，抬起来的行放回去。放下或抬起来后松手都不打开任务。用的是指针事件：MyGo 自己的长按（行的菜单）一触发，到松手为止的移动都被它吞掉、不再给应用，所以只能在它之前抬起（`liftDelay`）；抬起时给行设竖向 `DragAxis`，手指的竖向移动就归这一行、列表不滚，放下后再设回横向（行本来就接横向移动，MyGo 没有取消 `DragAxis` 的办法）。
- **列表里拖**（电脑）：行可以拖到别的分组（拿到那个分组代表的东西：分组、日子（保留时间）、清单、标签、优先级），自定义排序的分组画插入线，否则整组亮。指针在能排序的分组的行上时右端出现 ≡，按 ≡ 拖只在本组里排；视图还不是自定义排序时（今天、按时间排的清单……），第一次用 ≡ 放下就切成自定义，保持看到的顺序（`OrdersFollowing`），和这次移动在一次写里做完。整行都是拖动源（按在 ≡ 那 24 点上就算按 ≡），跟着指针的是整行（拖的时候那行显示成卡片）。Esc 取消。
- **拖到侧栏**（电脑，列表和看板都行）：照 Swift 的 `sidebarDropAction`：清单 / 收集箱移过去，今天 / 明天改日子（保留时间），标签加上，已完成完成（可撤销），垃圾桶删除（可撤销）；最近 7 天和过滤器不收。只在放下会有变化时那一行才亮。提示照 Swift（“已移到“生活””“已把 N 个任务……”）。
- **时间线**：泳道和任务条来自 `domain.BuildViewTimeline` 和 `PackRows`；日 / 周 / 月三种比例（一天 96 / 36 / 14 点），顶上是星期和日期（今天红底，1 号写月份，休息日灰；月比例是月份和每个周一的日期），休息日底色、日线或周线和月线、现在的红线。工具栏：左边那天的月份、“无日期 N”、日 / 周 / 月、‹ 今天 ›、“时间线选项”（按日 / 按周 / 按月、显示已完成）；窄了（< 640）只留今天，无日期放到下面。比例、显示已完成、无日期开没开存进 `TimelinePrefs`。
- 时间线不用横向滚动容器：自己记左边缘的内容坐标（今天从 0 起），只建屏幕附近一段的日子和任务条（屏宽加两边各一块，块的大小随比例变），所以范围没有头。滚轮横着走、Shift 加滚轮、在顶上日期那一条按住拖、手机上手指横着划都能走。打开时今天在左数第 1 / 3 / 7 天，按日子排的视图要往前看得到最早的过期任务。
- 时间线上拖（电脑）：任务条拖到别的日子、别的泳道（`PlaceOnTimeline`，拿到泳道代表的东西；没有代表的泳道只能在本道里挪），左右边拖改开始 / 结束（`RestartedSchedule` / `ResizedDuration`，拖的时候头上显示“从12月8日”“到12月10日”），无日期里的任务拖到某天，任务条拖回无日期就去掉日期。点任务条打开，点空白处在那天新建（面板标题“在周四添加任务”，下面一行是会带上的东西：“12月10日 · 工作 · 进行中”；泳道没定清单时可以选清单）。
- 2,000 个任务一个清单（时间线 1,720 条，只建 206 条）：打开时间线约 50 毫秒，往后 / 滚 10 下 / 换比例 / 回今天都在 40 毫秒以内，勾一个任务约 11 毫秒；看板没做虚拟化，打开约 240 毫秒（列表约 130 毫秒）。

### AI 助手、今日计划、回顾（`internal/app/assistant*.go`、`plan_card.go`、`review.go`，`internal/ui/assistant_*.go`、`review.go`）

- 引擎是 `internal/assistant`（照 OpenTodoAssistant 移植，不引用 MyGo）；发给模型的请求体和 Swift 版逐字节比过（39 个请求、4 段事件流，覆盖全部 20 个工具、两档、两种服务）。时区写 IANA 名字，找不到时写 GMT+0800（Windows 上总是后者）。
- 线程：回合在自己的协程上跑（`Session.Send` / `Apply` / `Offer`），事件和 `UIBridge` 的调用都 `Post` 回主线程；桥上的调用在协程里等主线程回答，10 秒没回答就答“界面已经关闭了”。主线程从不碰库。
- 面板：电脑上是 Ctrl+K 和列表标题栏上的 ✦；手机上照 Swift 的 `AssistantAccessory` 是标签栏上面的一条“问点什么…”（每个标签都有，正在处理时写“正在处理…”并转圈），点一下打开、光标在输入框里；键盘弹出、多选和关掉 AI 助手时不显示，各标签的页底下给它留出 56（`ui/assistant_bar.go`）；Swift 的话筒和按住说话没做（没有语音输入）。电脑上是窗口上的浮层（宽 640，离顶 12%），手机上是整页、输入框在底下、内容跟着滚到最后。保留最近 4 句，10 分钟没动开新对话。停止、重试（先删掉存进收集箱的那条再重发）、新对话、确认 / 取消、单条撤销和撤销全部、“接着做”的建议、“正在看：…”的上下文都有。改了东西的回合在提示条上留“AI：…”和撤销（Ctrl+Z 也行），手机上面板盖着时不出提示条（卡片上有撤销）。
- 今日计划：“今天”的列表上面，帮我排一下和“N 个过期 · 整理”都是 `domain.PlanCandidates` 在本机算，不经模型、不用登录、不联网（`Session.Offer`），结果是一张建议卡片，采纳后能撤销。× 关到当天结束（`LocalSettings.ClosePlanCard`），“设置 › AI 助手”里能关掉卡片。
- 设置：服务器（默认）或自定义的 OpenAI 兼容服务（地址、快模型、强模型、密钥、额外参数）。配置存 `key_values`（Swift 存 UserDefaults；退出登录时跟着清），密钥只放系统凭据库（`mygo.Secrets`，键 `ai.key`），不进库、不进日志、输入框里不回显（占位字写“已保存，输入新的替换”）；没有凭据库的平台不能用自定义服务。还剩几次从服务器的 `/ai/status` 拿。
- 外部 agent（MCP）：桌面上“设置 › AI 助手”的最后一节，规则、工具、协议和文件对照见 [mcp.md](mcp.md)。`app.MCP`（`mcp.go`）在 `main.go` 里、开窗口之前建，缩在托盘里也能连，关库之前 `Stop`；手机上是 nil，那一节不出现。开关和端口在 `key_values`（`mcp.on`、`mcp.canWrite`、`mcp.port`，退出登录时跟着清），令牌在凭据库（`mcp.token`）；没有凭据库时开关是灰的。调试版（`-tags otdebug`）用 `-OTMCPToken`、`-OTMCPPort`、`-OTMCPWrite yes` 打开。
- 回顾：“已完成”顶上一行“本周完成 N 件，查看回顾”，周日晚上的回顾提醒也打开它；本周 / 上周 / 本月 / 上月，数字照 Swift 的 `ReviewSummary`，图是用方块画的。中间按天列出工作记录和完成的任务，“复制为文字”用 `domain.WorkDaysText` 拼 Markdown；窄屏上日期范围换到下一行。
- 测试都用脚本化的假模型（`assistant_test.go` 的 `fakeModel`），不联网。测试里等回合做完要一帧帧跑到 `ai.idle()`，不能在主线程上等（回合要 `Post` 回主线程，等就死锁）。

### 编辑器、多选、键盘

- 编辑器（日期、过滤器）的状态和规则在 `internal/app`（照 Swift 的 `*EditorModel` 移植，不碰界面，测试直接测它），界面拿到的是 `ui` 里的会话接口（`ScheduleSession`、`FilterSession`）：`View()` 给一份普通结构体，各个 setter 改了以后界面重读。控件的信号用 `form_parts.go` 的 `bind` 和会话里的值互相跟着，一个字段改了别的跟着变（比如结束时间跟着开始走）也能对上。
- 分组折叠照 Swift 版只在这个窗口里记着，不存。分组的删除先问，上移下移不问（Swift 版也不问）。
- 多选：Ctrl 点击加减、Shift 点击按列表显示的顺序选一段（折起来的分组不算），`domain.TapTask` 决定；换视图清空，垃圾桶里不能多选。手机上任务菜单里的“多选”进入选择模式，点一下加减。
- 选中多个时，右键（手机长按）其中一个弹出的是对所选全部的菜单（`ui/taskmenu_picked.go`，照 Swift 0.7.5）：已选择 N 项、完成、今天 / 明天 / 下周一 / 选择日期… / 清除日期（各自的时间不变）、优先级、移到清单、标签（全有的打勾，部分有的显示横线，点了全加或全去）、新标签…、置顶 / 取消置顶、取消选择、复制标题（每行一个）、删除；详情里的“更多”始终是这一个任务的。单个任务的菜单里是“复制”（`domain.TaskText`）：标题，有描述时换行接上描述。Ctrl+Alt+T / M、Ctrl+D、Ctrl+Shift+P 也对所选的生效。手机上菜单画在窗口里（`SetMenuPresentation(PopoverMenus)`）：安卓的系统菜单是 `PopupMenu`，MyGo 把子菜单拍平成“分组：时间 › 按时间”。
- 多选也在看板和时间线上（`ui/batch_drag.go`）：Ctrl / Shift 点击照 Swift 的顺序选（看板一列一列、先未完成后已完成；时间线先无日期、再一条条泳道），选中的卡片和任务条显示成选中，宽窗口里批量面板占详情的位置，窄一些和手机上底下是批量栏，Ctrl+A 全选。拖动选中的任务之一就把选中的未完成任务一起拖（按显示的顺序，折起来的分组不算；`TaskDrag.IDs` 是全部，`Lead` 是指针下的那个）：放进列表的分组或看板的列按 `PlanMoveMany` 排在一起，按 ≡ 只在本组里排；拖到侧栏全部一起改；时间线上按领头那个移的天数一起移，都换到放下的泳道（Swift 的 `placeOnTimeline` 也是一次给全部用同一条泳道），拖到无日期就都去掉日期。拖边改起止只改那一个。
- 撤销：`Live.notice(文字, 撤销)` 的撤销记成“最近一条”，提示条上的“撤销”和 Ctrl+Z 是同一个，只能用一次；新的提示没有撤销时 Ctrl+Z 什么也不做。
- 键盘（`ui/keys.go`，Mac 上是 ⌘，别处 Ctrl；手机上不绑）。任务的键先作用于选中的那几个（多选），没有就作用于打开的任务；打开的任务的菜单上显示这些键（`MenuItem.Shortcut` 按平台写成 ⌘ 或 Ctrl+）：

  | 键 | 做什么 |
  |---|---|
  | Ctrl+N | 新建任务（光标放进快速添加） |
  | Ctrl+Shift+N | 新建清单… |
  | Ctrl+F | 搜索 |
  | Ctrl+Shift+1 / 2 / 3 / 4 | 今天 / 明天 / 最近7天 / 收集箱 |
  | Ctrl+Shift+H | 显示已完成 / 隐藏已完成 |
  | Ctrl+Enter | 完成 / 标记为未完成（多选时完成所选任务） |
  | Ctrl+Alt+T / Ctrl+Alt+M | 日期设为今天 / 明天 |
  | Ctrl+D | 选择日期… |
  | Ctrl+Alt+1 / 2 / 3 / 0 | 高 / 中 / 低 / 无优先级 |
  | Ctrl+Shift+P | 置顶 / 取消置顶 |
  | Ctrl+Backspace | 删除（多选时删除所选任务）；光标在输入框里时是输入框自己的 |
  | Ctrl+A | 全选列表里显示的任务（输入框里是全选文字） |
  | Ctrl+Z | 撤销最近一条提示的改动 |
  | Esc | 收起最近搜索、取消多选、返回 |
  | Ctrl+, | 设置 |

  效率模块（四象限、专注、习惯、倒数日）的页上，任务的键不起作用（见“效率模块”）。

## 2. 命令

```sh
cd mygo
go vet ./... && go test ./...                 # 改完都要跑
go tool mygo dev                              # 在这台 Mac 上开着看（改了自动重启）
go tool mygo build -platform windows/amd64,linux/amd64 -skip-installer
go tool mygo build -platform android/arm64    # 要 Android SDK 和 NDK
cd .. && mygo/scripts/release.sh --dry-run     # 打全部安装包，不发布（第 9 节）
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

- 表结构和 Swift 版的 `Schema.swift` 一字不差（schema 10，含效率模块、任务附件和工作记录），`PRAGMA user_version` 一样。附件文件按内容哈希存在数据库旁的 `attachments/` 目录，退出登录时清空。以后加表加列：两边一起加，版本加一、写迁移。
- 要同步的字段改动，三个 codec 都要改：Swift（`Codec.swift`）、Flutter（`codec.dart`）、这里（`internal/data/codec.go`），读的一侧给默认值。
- 同步引擎先应用拉回的记录，再标记推送成功，顺序不能反。
- 数据库文件是应用数据目录里的 `opentodo.sqlite`（`data.FileName`）。目录是 MyGo 的 `PathUserData`：系统给每个用户的配置目录下、以应用名（`mygo.json` 的 `name`，`OpenTodo`）命名的文件夹，Windows 是 `%AppData%\OpenTodo`，Linux 上库不放在这里，放在 `$XDG_DATA_HOME/OpenTodo`（默认 `~/.local/share/OpenTodo`，`datadir.go`），`PathUserData`（`~/.config/OpenTodo`）只留 MyGo 的窗口位置和日志；以前放在配置目录里的库（连 `-wal`、`-shm`）第一次启动时搬过去，新位置已经有库就不动。在 Mac 上开发时是 `~/Library/Application Support/OpenTodo`。Swift 版的库在沙盒容器或 App Group 里，碰不到。
- 测试用内存数据库或临时文件。

## 5. 平台上要另做的

MyGo 目前没有的，要用原生模块（Kotlin）或者换办法：

| 功能 | 现状 | 打算 |
|---|---|---|
| 定时提醒（Android） | MyGo 的通知只能立即弹 | 已做，2026-12-09 在模拟器上验证过（第 8 节）：`internal/alarms` 的 Kotlin 插件，用 AlarmManager，见下面“Android 上应用没运行时的提醒” |
| 通知上的“完成”“稍后提醒” | MyGo 的通知没有按钮 | Android 在插件里做（同上）；Windows / Linux 不做，设置里也不显示“稍后提醒” |
| 定时提醒（Windows / Linux） | 同上 | 已接：数据层的 `TimerReminderBackend`（`reminder_timer_backend.go`）：应用开着时计时器到点弹（关窗口留在托盘）；待发的存在 `key_values`，应用没开、电脑睡着时到期的，下次启动或醒来时补弹一次（只补 12 小时以内的） |
| 专注结束的通知 | 同上 | `TimerFocusEndNotifier`（`focus_end_notifier.go`），同样靠计时器 |
| Android 桌面小组件 | 已做（2026-12-26 在模拟器上验证过） | `internal/widgets/` + 原生模块 `homescreen`（Kotlin），见下面“Android 桌面小组件”；Windows 11 小组件面板要求 MSIX 打包，Linux 无统一小组件协议，这两个平台不做 |
| 系统符号图标（`sf:<名字>`） | SF Symbols 只能在苹果平台用 | 已做：Swift 版图标选择器里的每个符号都对应到 Lucide（`icons/icons.go`），对应不上的画通用的清单图标；Mac 上直接用系统的 SF Symbols（第 11 节） |

### Android 上应用没运行时的提醒（已做，2026-12-09 在模拟器上验证过）

**现状**：照下面的做法写好了（`internal/alarms/`：`mygo-plugin.json`、`android/Alarms.kt`、`alarms.go`），APK 的清单里有两个 receiver 和 `SCHEDULE_EXACT_ALARM`、`RECEIVE_BOOT_COMPLETED`，`PluginRegistry.kt` 登记了 `AlarmsPlugin`。Go 一侧交接的 JSON 有单元测试（`alarms_test.go`）。下面 8 步在模拟器上都走过（第 8 节），当时修了三处：通知的小图标是白方块（Kotlin 自己画一个打勾的框）；关掉“闹钟和提醒”后系统取消了闹钟、表里还留着，Go 当它排着，提醒就丢了（Go 每次启动交设置时 Kotlin 按表重排，重新开启时也重排）；“设置 › 通知”在没有要排的提醒时把系统里关掉的通知显示成“第一次有提醒要排时会请你允许通知”（这一行改成直接读系统的权限）。

文档没写的两件事，看 MyGo v1.0.0-beta.9 的源码有了答案：

- 插件的 `application` 能放 `<receiver>`：`cmd/mygo/android.go` 的 `androidManifest` 把 `manifestApplication()` 的每一段原样写进 `<application>`，不管是什么元素。
- Kotlin 自己弹的通知，点击也能到 `App.OnNotificationClick`：`MyGoActivity.openIntent` 读打开它的 Intent 上的 `mygo.notification`，不管通知是谁弹的。所以插件的通知点开 `MyGoActivity` 并带上这个 extra（值是 `ReminderNotificationID`），点击不用经队列。

手工验证步骤（模拟器 API 34，或真机）：

1. `go tool mygo build -platform android/arm64`，`adb install -r build/android/opentodo-*.apk`，打开应用，允许通知。
2. 建一个两分钟后有提醒的任务，切到后台，再从最近任务里划掉应用：到点应当弹出通知，带“完成”“稍后提醒”。`adb shell dumpsys alarm | grep -A3 com.liaoxingyi.opentodo` 能看到闹钟。
3. 点通知本身：应用打开并选中那个任务。
4. 再建一个，到点后点“完成”：通知收起；打开应用，任务已完成。
5. 再建一个，到点后点“稍后提醒”：设置里的分钟数以后再弹一次；其间打开应用，`dumpsys alarm` 里只剩一个那个时刻的闹钟（应用的替换了 Kotlin 自己排的）。
6. 排一个十分钟后的，`adb reboot`，开机后不打开应用：到点照样弹。关机跨过提醒时间再开机：开机时补弹（12 小时以内的）。
7. 设置 › 应用 › 闹钟和提醒里关掉精确闹钟（`adb shell appops set com.liaoxingyi.opentodo SCHEDULE_EXACT_ALARM deny`）：系统结束应用、取消它排的闹钟；再打开应用时按存的表重排成不精确的（`dumpsys alarm` 里 `window` 不再是 0），提醒仍会弹，可能晚几分钟。重新开启（`allow`）时又排回精确的。关掉以后一直不打开应用的话，提醒要等下次开机或打开应用才重排。
8. 系统设置里关掉应用通知，回到应用：“设置 › 通知”显示“已关闭，提醒不会弹出”和“去开启”，按钮打开应用的通知设置。

原来的打算（照 MyGo v1.0.0-beta.9 自带的文档核对过）：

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

和打算不同的几处：点击不经队列（见上）；“稍后提醒”时 Kotlin 用另一个 id（原 id 异或 `0x40000000`）排闹钟，Go 取走队列时按 Kotlin 记下的时刻写 `Snoozes.Put`，再叫控制器重排，控制器取消 Kotlin 那个、排自己的；队列在后端的 `Start` 里取（控制器第一遍排之前），应用开着时 Kotlin 发 `actions` 事件让 Go 马上取。

### Android 桌面小组件（已做，2026-12-26 在模拟器上验证过）

**现状**：用 MyGo 的类型化原生模块（`internal/widgets/homescreen/`：`//mygo:native` 接口 + `kotlin/` Android 库）实现。MyGo v1.0.0-beta.9 的原生模块本身就是一个完整的 Android 库工程，可以直接带 `res/layout`、`res/xml`（`appwidget-provider`）、`res/drawable`、`res/values(-night)` 和 `AndroidManifest.xml`（注册五个 `AppWidgetProvider` `<receiver>` 和倒数日的设置页），无需手写构建脚本注入资源。

五个小组件，和苹果平台的一样（行为和文案规则照 Swift 版）：

1. **今天**（`TodayWidgetProvider`，4×2 可调大小）：标题与日期、今日未完成任务列表（过期标红、优先级圆圈、重复标记、超出时显示“还有 N 项”）、每行圆圈直接勾选完成、点任务打开应用并选中、右上角 `+` 打开应用快速添加。
2. **专注**（`FocusWidgetProvider`，3×2 可调大小）：空闲时显示今日番茄数、今日专注时长和“开始专注”；运行中显示阶段、原生 `Chronometer` 实时倒计时（API 24+ 支持倒数）和“暂停”按钮；暂停时显示剩余时间与“继续”。
3. **快速添加**（`QuickAddWidgetProvider`，2×2，可缩到 1×1 只留 `+`）：点一下打开应用、光标停在快速添加里，和“今天”的 `+` 是同一个点击（`widget:add`）。不看快照，应用一次没打开过也能用。
4. **倒数日**（`CountdownWidgetProvider`，2×2 可调大小）：大数字，底色是倒数日自己的颜色，拉宽后数字在右边。默认显示倒数日页的第一个；在小组件的设置里（`CountdownPickActivity`，Android 12 起长按小组件点铅笔，更早的系统在放上去时弹出）可以选一个。选了哪个按小组件的 ID 存在 SharedPreferences（`countdown.<ID>`），移除小组件时清掉；选中的倒数日删掉后退回默认的。
5. **习惯**（`HabitsWidgetProvider`，2×2 可调大小）：小的是今天打卡完成数的圆环，拉宽后列出今天的习惯和进度，一列放不下就排两列。和 Swift 版一样不能直接打卡，点了打开习惯页。

数据流与离线操作：

- **快照时间线**（`internal/widgets/snapshot.go`、`widget_content.go`）：Go 在任务、专注记录、计时器或日期变化时算出完整快照 JSON（包含今天的时间线条目与未来几天午夜切换，以及专注倒计时结束后的下一视图 `Next` 和按钮按下后的乐观视图 `After`），经 `homescreen.Widgets.Publish` 交给 Kotlin 存入 SharedPreferences 并刷新小组件。
  习惯和“今天”一样备好之后几个零点的条目；倒数日按日期（不是时刻）分段：从哪天起、那天的天数、之后每天加一还是减一，另存从哪天起默认显示哪一个，所以很久不打开应用天数也对。快照的版本号没变：从没有这两块的旧版本升级上来，应用打开之前新小组件显示占位文字，原来的两个照常。
- **离线按钮队列**（`internal/widgets/actions.go`、`internal/app/widgets.go`）：应用被划掉不在运行时，点“完成”或专注按钮由 Kotlin 立即按快照乐观重绘小组件并记入动作队列；应用运行中通过 `Listen` 立即通知 Go 执行，应用未运行时下次启动会在创建 `FocusTimerStore` 之前先取走队列，按按下时的原始时间戳 `At` 补算并落库。
- **点击打开**：点任务、标题、`+`，或习惯、倒数日、专注的卡片，启动 `MyGoActivity` 并带上 `mygo.notification` extra（前缀 `widget:`），复用 `App.OnNotificationClick` 进入 `Widgets.Click`。模块在设置里关掉时，点它的小组件只打开应用、不换页。`+` 的点击比应用回到前台早到，那时让输入框拿焦点，系统不弹键盘，所以等 0.4 秒再放光标（`addDelay`）。
- **Windows / Linux 不做**：Windows 11 的小组件面板强制要求 MSIX 打包与 WinAppSDK 托管，Linux 各桌面环境没有统一的桌面小组件机制，因此这两个平台不实现桌面小组件。

手工验证步骤（Android 模拟器或真机）：

1. `cd mygo && go tool mygo build -platform android/arm64`，`adb install -r build/android/opentodo-*.apk`，启动一次应用生成初始快照。
2. 桌面长按 → 微件 → OpenTodo，放上五个小组件（只看“快速添加”的话，第 1 步的启动可以省掉）。
3. “今天”小组件上点圆圈完成一项任务（立即消失且数字减一），点另一项任务打开应用定位到详情页，点右上角 `+` 打开快速添加。
4. 从最近任务划掉 OpenTodo（注意不要用 `adb shell am force-stop`，系统强行停止会禁用所有小组件和广播），确认桌面上的小组件仍正常显示。
5. 应用关闭状态下在“专注”小组件点“开始专注”，确认倒计时自动走动，再点“暂停”显示已暂停与剩余时间；点卡片打开应用，确认直接切到“专注”标签且计时器状态与桌面一致。
6. 点“快速添加”，应用在前台、在后台、被划掉时都要弹出键盘；缩到 1×1 只剩 `+`。
7. 长按“倒数日”点铅笔，选一个，天数和应用里的一致；把“习惯”和“倒数日”拉宽再缩回来，看两种样子；`adb shell cmd uimode night yes` 看深色。
8. 过零点：`adb root`，`adb shell settings put global auto_time 0`，`adb shell appops set com.liaoxingyi.opentodo SCHEDULE_EXACT_ALARM allow`（不然系统可以晚几分钟才叫醒），`adb shell date` 调到 23:59:40，划掉应用，等过零点：习惯归零，倒数日的天数变一天。

## 6. 做到哪了

| 阶段 | 状态 | 内容 |
|---|---|---|
| 骨架 | 完成 | 目录、能开窗口、四个平台能编 |
| 领域：日期和模型 | 完成 | `Day`、`Dates`、`Models`、`JSONValue`、`ListIcon`、`Modules`、`TaskDefaults`，加上 `Opt`、按字素数字符的 `characters.go` |
| 领域：重复、提醒、快速添加 | 完成 | 农历、节假日、重复规则（含艾宾浩斯）、提醒、快速添加；和 Swift 版在 40 万行生成的用例上逐行比过，输出一样 |
| 领域：拼音、搜索、过滤器、排序 | 完成 | 拼音表由 `pinyin_table_test.go` 从 Swift 源文件生成并每次核对 |
| 领域：视图、日历、时间线 | 完成 | `views.go`、`timeline.go`、`calendar*.go`；各自和编译后的 Swift 代码在生成的用例上逐行比过（视图 478 万行、日历 157 万行），输出一样 |
| 领域：效率模块、统计 | 完成 | 习惯、专注、倒数日、四象限、今日计划、统计、收集箱猜清单、助手用的解析器；`OpenTodoDomain` 的每个 Swift 文件都有同名的 Go 文件。猜清单的置信度用 Go 的 `math.Log`，和 Swift 最多差 4 个最低位，选出的清单和顺序一样 |
| 数据：库 | 完成 | 建表、迁移、读写事务、`key_values` |
| 数据：codec、同步 | 完成 | 记录和表的映射、codec、账号、令牌存储（接口，系统钥匙串由应用层给）、同步引擎；集成测试对着本地编出来的服务端跑 |
| 数据：仓库（任务、效率） | 完成 | `task_repo.go`、`efficiency_repo.go`、`focus_timer_store.go`；同一个事务里做几件事用 `repo.In(ctx, tx)`；带撤销的写入（助手用）在 `task_repo_recorded.go`、`row_diff.go`、`efficiency_repo_recorded.go`（随机测试在中途同步时一半会清掉删除标记） |
| 数据：设置、同步调度 | 完成 | `settings.go`（`LocalSettings`，含功能模块开关、四象限、专注的设置和计时器）、`sync_controller.go`（时钟可注入）、`observation.go` |
| 界面：外壳 | 完成 | 主题、Lucide 图标、侧栏、任务列表、任务详情、宽屏三栏 / 中屏两栏 / 手机单栏 |
| 界面：任务接真数据 | 完成 | 打开本地库；侧栏数字、清单（图标和颜色）、过滤器、标签、已完成、垃圾桶；打勾（重复任务顺延并留一条完成的副本，可撤销）、快速添加（视图的默认值、识别出的部分标色）、任务详情的各项修改、日期弹窗（日历、时间、提醒、重复）、右键菜单、垃圾桶（删除、恢复、永久删除、清空）、清单增改删（符号 / Emoji / 自定义图标、颜色）、搜索（拼音、标黄）、显示选项。没做：拖动排序（后来在“看板、时间线、拖动”里做了）；今日计划卡片见“AI 助手” |
| 界面：编辑器、多选、键盘 | 完成 | 日期编辑器（时间段、自定义重复、自定义提醒、手机的底部面板）、过滤器编辑器（普通 / 高级、相对日期范围、且 / 或、预览的数，在过滤器里快速添加带上它的条件）、分组的重命名 / 上移下移 / 删除、多选和批量操作（批量面板、批量栏、手机的选择模式、选中多个时的右键菜单）、最近搜索、键盘、撤销（提示条和 Ctrl+Z） |
| 界面：日历、看板、时间线 | 完成 | 日历完成：七种视图、农历和节假日、重复任务以后的日期、跨天的任务条、“+N”、现在的红线、点空白处新建、打勾、右键菜单、拖动改日期和时间、拖底边改时长、安排任务、显示选项和过滤器（存进 `LocalSettings`）；2,000 个任务时打开月视图约 30 毫秒。看板、时间线、显示为、列表里拖动排序和拖到别的分组、拖列头调整分组顺序、拖到侧栏完成（见第 1 节“看板、时间线、拖动”）；手机上列表里按住拖（排序、拖到别的分组、靠边自动滚）。没做：看板的虚拟化、日历“点任务时显示卡片”的选项（存的值照样读写，点任务总是打开）；手机上看板、时间线、日历、四象限的块不能拖（有“移到清单”、“移到”和日期菜单） |
| 界面：设置、账号 | 完成 | 登录、注册（服务器地址在“服务器”里）、错误提示、立即同步、退出登录（确认、清本机数据）、重新登录；侧栏底部的同步状态和菜单；设置：外观、新任务的默认提醒、稍后提醒、关于，手机上是推进来的页面；显示选项存进 `LocalSettings`；令牌放系统凭据库。功能模块的开关、时间段默认时长（只存在这台设备上）。系统通知、后台运行、快速添加的快捷键见“提醒（应用层）” |
| 界面：效率模块 | 完成 | 四个模块都有页面，电脑和手机都有。习惯：一周的条、按时段分组、打卡 / 加数量 / 输入数量 / 放弃 / 取消（可撤销）、习惯的页（统计、月历补打卡、热力图）、编辑（目标、频率、时段、开始日期、提醒）、归档、删除。倒数日：卡片（点数字换天数 / 年月天 / 周天）、置顶、详情页（下一个生日几岁、接下来几次）、编辑（农历、重复、显示在“今天”、提醒）、删除可撤销。四象限：四块、拖动或“移到”、块里快速添加、点任务跳到它所在的视图打开、一个象限的页、编辑象限（名称和完整的条件，用过滤器编辑器）。专注：番茄和正计时、选任务（能新建）、暂停 / 继续 / 放弃 / 结束 / 休息、任务菜单里的“开始专注”、今天的专注、专注记录（补记、删除可撤销）、专注统计（柱状图、分布、时间轴）、专注设置。四象限的手动排序（≡、象限页的“排序”，手机上手指按住 ≡）、结束提示音和背景音（代码合成，番茄、休息结束各选一种，Android 勿扰时不响）、“今天”列表里的倒数日行。Swift 也没有的就没做：专注记录的修改、专注关联习惯。专注结束的系统通知只在应用开着时弹（见上） |
| AI 助手 | 完成 | 引擎（和 Swift 逐字节比过请求体）、面板（电脑浮层、手机整页、Ctrl+K）、流式输出、停止、确认、撤销、建议、重试、今日计划卡片（本机算）、“设置 › AI 助手”（服务器 / 自定义服务、密钥进系统凭据库、模型和档位、今天还剩几次）、回顾页和周回顾提醒。手机上标签栏上面的“问点什么…”。没做：语音输入（MyGo 没有语音识别） |
| 提醒：数据层 | 完成 | `ReminderBackend`（加测试用的 `MemoryReminderBackend`）、`ReminderScheduler`、`ReminderController`、`ReminderActions`（稍后提醒、完成、`RunReminderAction`）；没有定时能力的平台用 `TimerReminderBackend`，专注结束用 `TimerFocusEndNotifier`。`ReminderTests.swift` 18 条全移植，计时器另有测试（假时钟，不睡） |
| 提醒（应用层）、托盘、全局快捷键 | 完成 | 提醒接进应用（各平台）：到点弹通知、点通知打开任务、醒来补弹、“设置 › 通知”的系统通知一行；Windows、Linux：关窗口留在托盘（托盘菜单）、开机时启动、单实例、快速添加的全局快捷键（默认关）；Android：AlarmManager 插件（应用没开也弹、开机重排、“完成”“稍后提醒”），2026-12-09 在模拟器上验证过（第 8 节）；侧栏搜索的快捷键提示按平台写（⌘F / Ctrl+F / 手机不写）。专注结束的通知（应用开着时）；Android 12 起没允许精确闹钟时“设置 › 通知”里的“闹钟和提醒”一行。没做：Windows / Linux 通知上的按钮（MyGo 的通知没有按钮） |
| Android 实机 | 模拟器上走过一遍 | 2026-12-09 在模拟器上把各页走了一遍（第 8 节）：系统返回键和返回手势、输入法组合中的字（回车、保存类按钮、从任务返回）、键盘弹出时藏标签栏、深色时系统栏一圈、系统字体大小、手机上看板翻到“添加分组”、时间线在泳道下面也能横划、后台被系统结束后回到原处、同步（本地服务端）、提醒全部 8 步。没做：搜索跟着输入法组合中的字实时出结果（MyGo 读不到组合中的字）；平板只看了布局 |
| Linux 实机 | Docker 里走过一遍 | 2026-12-10 在 Debian 13、Ubuntu 24.04、Fedora 42、Arch 的容器里（第 10 节）：X11 和 Wayland 下启动、字体（只有 DejaVu 时用自带的中文字体）、HiDPI、三种布局和最小尺寸、托盘和菜单、关窗口留在托盘、没有托盘时退出、单实例、开机启动、X11 的全局快捷键、通知和点通知、Secret Service 和没有它时的说明、IBus 和 Fcitx 5 拼音、剪贴板、右键、滚轮、四种拖动、同步（本地服务端）、两个进程同一个库、四种包的装和卸。没做：真机的 GPU、GNOME 和 KDE 本身、Wayland 上的门户快捷键 |
| 打包发布 | 0.8.0 起发布 | 第 9 节：`scripts/release.sh`（2026-12-10 第一次 `--publish`，单独的 v0.8.0，不是最新：Mac 版那次没改动没发）做 Windows 安装程序和免安装版、Linux 的 tar.gz / deb / rpm / AUR、Android 每种 CPU 的 APK 和 AAB、`SHA256SUMS`、签名的更新清单；软件更新（Windows、Linux、Android，.deb / .rpm 和 APK 从 0.11.0 起）；图标由脚本生成；网站下载区写着 0.8.0 的文件，打开时换成带这个平台文件的最新一版，用这几个系统打开时顶上的按钮也换成这个平台的。Linux 的 .deb、.rpm、PKGBUILD、tar.gz + install.sh 在干净的系统里装、开、卸过（第 10 节）。没做：Windows 代码签名（要证书）、真机上的安装和升级没试过 |

## 7. 踩过的坑

- 撤销（`Restore`）比 `deletedAt` 时不能比时间：打卡的 ID 由习惯和日期算出，同步清掉删除标记以后同一天再打卡，是同一个 ID 的新行（`createdAt` 不同），它再被删（撤销那次打卡、或又取消）时的删除时间和这次写留下的对不上，以前就报“有 1 项之后改过”、打卡回不来。现在 `restoreRow` 看到“这次写删了它、现在是删除标记、`createdAt` 不同”就当成已经删掉，照写之前的样子放回去（带回 `createdAt`，`serverVersion` 用现有的）；Swift 版同时改了。任务、子任务、清单、分组、过滤器、习惯、倒数日的 ID 是新的 UUID v7，助手的写不会让它们换一行再出现（重复任务完成的副本 ID 是算出来的，但它走 `UndoRepeatCompletion`，而且删副本不是带记录的写）。

- 写 Go 源码时，字符串里的 `\uXXXX` 转义可能被写文件的工具直接换成那个字符（有一次还换错了）。要保留转义就用脚本写那几行，写完 `grep` 核对。

- Android 上输入法还在组合的词不在输入框的值里：输入 “buy milk” 后直接点按钮，只拿到 “buy”（2026-12-09 在模拟器上用 adb 输入看到的）。提交前要先结束组合：`SetTextSelection` 会先把组合并进值里（`ime.go` 的 `endComposition`）。输入框一失去焦点组合就被丢掉，在任何 `OnFocus(false)` 之前，所以“保存”类按钮要 `KeepFocus()` 不抢焦点、先结束组合再做事（`committing`）；要离开页面的按钮结束组合后再把焦点拿过来，让输入框照常在失焦时保存（`leaving`）。`OnFocus` 一个元素只留最后设的那个：要两个就用 `typedFocus` 合起来。没有读组合中的字的接口，搜索只能按整个词出结果；Gboard 对 `NO_SUGGESTIONS` 的输入框照样组合，`Autocorrect(false)` 只能挡住自动改词（“tongbu”被改成“tongue”）。
- 过滤器编辑器这类用 `bind` 把控件和会话连起来的，控件的值经 `Watch` 才交给会话：结束组合后马上保存，会话里还是旧的。保存前调 `binding.push()`。
- Android 的返回键和返回手势在 MyGo 里是 Esc：应用无条件接 Esc 的话，根上按返回不会退到后台。只在有地方可退时接（`back.go` 的 `takesBack`、`backWhile`），对话框自己接。
- `App.RestoredState()` 在 `App.Run` 之前调会 panic（桌面上也会）：在 `WhenReady` 里读；`OnSaveState` 要在 `Run` 之前登记。它只在系统在后台结束应用（`am kill`、内存不够）后有数据；用户划掉、重装后没有。
- 系统字体大小（`font_scale`）MyGo 只用在它自己的默认字号上，应用写死的字号不跟：手机上用整体缩放跟（`phone_system.go`，0.85 到 1.3 倍）。
- 深色时状态栏、导航栏后面露出的是窗口的底色：手机上根元素的底色要和页面一样（`theme.go`）。
- 横向强制吸附（`SnapMandatory`）的滚动区，最后一个元素没有吸附点就滚不到：看板最后的“添加分组”加 `SnapAlign(End)`。
- 关掉“闹钟和提醒”时系统结束应用、取消它排的精确闹钟，强行停止也会取消；表里留着的要自己重排（Kotlin 在 `configure` 时 `rearm`，重新开启时系统发 `ACTION_SCHEDULE_EXACT_ALARM_PERMISSION_STATE_CHANGED`）。
- 通知的小图标只看透明度：画满的位图就是一个白方块。
- `DialogBase` 画在视图上面，窗口根元素给的安全区管不到它：手机上铺满整屏的（AI 助手）要自己按 `Context.SafeArea()` 留出状态栏、手势条和键盘（测试里用 `Tester.SetInsets`）。
- `ReminderController` 每一遍都把 `Allowed` 设成 `scheduler.Allowed()`，没有要排的提醒时是“不知道”；设置里显示系统通知权限要自己去问后端（`reminders.go` 的 `readPermission`）。
- 模拟器用 swiftshader（不加 `-gpu host`）时一帧 300 到 500 毫秒，`adb shell input` 打的字会丢（logcat 里 “stale event”）。
- Linux 的包要求 GTK 4.14 以上（Ubuntu 22.04、Debian 12 自带的不够）。
- MyGo 更新很勤，常有破坏性改动：版本钉在 `go.mod` 里，升级单独做、升完全部重测。
- `TextInputBase(...)` 返回的 `*TextInputElement` 才有 `Placeholder`、`OnSubmit`、`OnChange`、`TextRanges`、`ReadOnly`；`.Label`、`.Style` 返回的是 `Element`，所以这些要写在 `.Label`、`.Style` 前面。
- 换视图时清掉选中的任务要在侧栏的 `OnChoose` 里做，不能放在 `Current` 的 `Watch` 里：搜索结果、新建后选中等“跳过去并打开”的操作是先改 `Current` 再改 `Selected`，放在 `Watch` 里会把刚选中的又清掉。
- 视图的 body 里不能写信号（`mygo vet` 会报）：对话框之类要按传进来的值起头的，先算好初值再 `NewSignal(初值)`。
- 界面上的 `ui.Priority` 和库里存的数一样（0 无、1 低、2 中、3 高，`domain.Priority`）；演示数据原来用的是别的数，接真数据时改过来了，`internal/app` 里直接换算类型，不再查表。
- 测试里按名字找输入框时，桌面表单左边那几个字（“邮箱”“密码”）和输入框同名，`Tester.Focus` 会先找到字、再往上找不到能拿焦点的，报“does not take the focus”。用 `AccessByRole(mui.RoleTextField, 名字)` 点输入框（`account_test.go` 的 `fill`）。“登录”既是分段控件的一段又是按钮，按钮用 `AccessByRole(mui.RoleButton, …)` 找。
- `Tester` 里没有系统外观：`SetThemes` 之后窗口保持当前主题的明暗，要看“跟随系统”有没有跟上，用 `Tester.SetDark` 模拟系统切换。
- 带 `.Menu` 的按钮在无障碍树里是 `RoleMenuButton`，不是 `RoleButton`。
- 拖动的起点要在拖动源自己身上记：`OnDragMove` 第一次来的时候指针可能已经走远了（`Tester.Drag` 一步就到终点），拿它当起点会算错“拖了几天、几分钟”。给拖动源本身加 `OnPointer`（按下时记 `ev.Window` 和 `ev.Y`）不影响它拖：找拖动源时先认 `Drag`，再看 `OnPointer`；但祖先上的 `OnPointer` 会挡住里面的元素拖不起来。按在复选框上拖时源自己收不到按下，要有个后备（日历按“从任务的开头拖起”算）。
- `OnClick` 不带坐标：点时间轴的空白处要知道点在几点，用 `OnPointer` 记下按下的位置，再 `DragAxis(s.Horizontal)`，手指上下移动照样滚动。
- 手机上滚动区里的手指移动是滚动，MyGo 没有长按拖起（`Drag` 只认鼠标）。要按住拖得自己用 `OnPointer` 做（`drag_phone.go`）：`OnPointer` 的元素按下就收到，没有延迟；手指移过一小段后，有 `OnPointer` 又设了 `DragAxis` 那个方向的元素接走手指，否则滚动区接走、元素收到 `PointerCancel`。`DragAxis` 可以随时改：抬起时设成竖向，列表就不滚了，放下后设回横向（宽的行横着本来就不接）。MyGo 自己的长按（0.5 秒，弹菜单或 `OnLongPress`）一触发，到松手为止的移动全被吞掉，应用收不到，所以抬起要早于它；手指一动它就不再计时。Android 上没有 `OnTouch`（只在 Linux、Windows、网页上有）。应用没法取消一次按下的点击：抬起过的行松手时 `OnClick` 照样来，要自己挡（`listDrag.guard`）。
- 一个元素只有一个 `DragAxis`：手指按住抬起以后要上下左右都跟，元素自己只能要竖向；移动里横着的多过竖着的那一刻，MyGo 会取消它（`PointerCancel`），改按外面第一个要横向的元素（`PointerPress`），反过来又还回来。两个元素用同一个处理函数接着拖，取消时先记下、`Post` 一次再看有没有人接手，没有才算真的取消（`calendar_slot.go` 的 `passing`）。自己收到按下的元素被横着划过以后，松手照样有 `OnClick`，要记住手指动过（`calFinger.moved`）。
- 真机的手指在 `PointerEvent.Pointer` 里标 `PointerTouch`，`Tester` 的 `FingerDown` 这一组不标：认手指时手机布局一律算手指，别的再看这个标记（`calView.byFinger`）。
- 列表在手机的标签栏下面接着画（底下留着 `TabBarSpace`）：靠边自动滚的“下边”要减掉它，不然手指到不了。
- 手机上快速一甩，横向吸附（`SnapMandatory`）的滚动区会跳过几个吸附点，`ScrollTo` 也停不住手指甩出去的滚动：一次只翻一页要自己接手指（`board_pager.go`）。`PointerPress` 可能在手指已经移动一段之后才来，按下的位置要用它带的坐标，不能拿当时的滚动位置。
- Android 的系统菜单是 `PopupMenu`，MyGo 把子菜单拍平成“分组：时间 › 按时间”：手机上用 `SetMenuPresentation(PopoverMenus)` 画在窗口里。MyGo 的 `Calendar` / `DateInput` 周起始只照系统、弹出的月历离屏幕边只留 4（手机上贴边），要周一开头和农历的就自己画（`month_calendar.go`）。
- MyGo 的 `audio` 不管勿扰（Android 上是 `USAGE_MEDIA`）：手机勿扰时不响要自己问 `NotificationManager`（alarms 插件的 `quiet`）。`audio.NewSound(...).Play()` 可以在任何协程上调。
- 拖放的目标只认指针下最里面那个接这种值的元素：测试里拖到的点要在屏幕上看得见的地方（1280 宽时看板第三列的右半边被详情盖住，放下去什么都不发生，换 1700 宽）。
- 测试里 `f.click("今天")` 会点到侧栏的“今天”而不是日历工具栏的按钮，同名的用 `AccessByRole` 按角色找；点月视图格子的正中可能点到任务条上，点空白处要点格子底部。
- `ButtonBase` 里面再放的按钮在无障碍树里看不到（整块是一个叶子），点还是点得到：测试里按位置点（倒数日卡片上的数字）。
- 分段控件的每段是 `RoleRadio`，整组是 `RoleRadioGroup`。`DateInput` 自带 `AlignSelf(Start)`，放进行里要自己 `.Style(s.AlignSelf(s.Center))`。
- `FilledIcon` 把整个形状填满：圆形的图标（circle-x、clock、timer）会变成一个色点，这些用描边的 `Icon`。
- `Draw` 里读信号不会让它重画：要在外面 `Watch`（切片用 `WatchFunc`）再 `Repaint()`；`Draw` 里读的东西包在 `Untrack` 里。
- 柱状图左边的刻度：每个字放在一个高 0 的列里居中，列用 `Justify(SpaceBetween)` 排满图的高度，字的中线正好对着网格线。负的 `Margin` 不管用。
- 没有公开的 `Batch`：连着改几个信号就依次改，界面在下一帧才画。
- MyGo 的 `KeyShortcut.Accelerator()` 把字母写成小写（“Ctrl+Shift+a”），和存的“Ctrl+Shift+A”直接比会以为变了；比快捷键要 `ParseKeyShortcut` 以后比 `KeyShortcut`。
- Linux 上没有 StatusNotifierWatcher（GNOME 没装扩展）时 `mygo.NewTray` 也不报错，图标只是不出现：靠它判断托盘在不在会把窗口藏到找不回来的地方。问会话总线也别靠 `gdbus`、`dbus-send` 这些命令，干净的系统上常没有（`trayhost_linux.go` 直接用 GIO）。
- Linux 上只有 DejaVu（精简安装、容器）时中文全是空白：Pango 找不到字，也不画方框。`internal/fonts` 用 fontconfig 数一下 `:lang=zh-cn` 的字体，一个都没有就 `ui.RegisterFont` 自带的子集（GB2312 一二级字和界面上用到的字，1.7 MB）；包的依赖再要一个中文字体，所以装包的人用的是系统的全套字体。
- MyGo 打 `.rpm` 时把依赖按“名字 运算符 版本”拆开：`font(:lang=zh-cn)` 被拆成 `font(:lang` = `zh-cn)`，dnf 报“nothing provides”。写成带括号的富依赖 `(font(:lang=zh-cn) or google-noto-sans-cjk-fonts)` 才原样传过去。
- Linux 上 Ctrl+Alt+T 在 GNOME、Ubuntu 是打开终端，按了到不了应用：把选中的任务改到今天的快捷键在那些桌面上用不了，用右键菜单里的“今天”。
- Docker 里跑 GTK：Xvfb + xfwm4（`--compositor=off`）、xfce4-panel 的状态托盘就是 StatusNotifierWatcher、dunst 是通知服务（默认 10 秒后通知自己消失，点晚了就没了）；gnome-keyring 用空密码解锁不会建“登录”钥匙串，要给个密码。sway 无屏（`WLR_BACKENDS=headless`）没有指针设备，`swaymsg seat … cursor` 和 `wlrctl` 都点不了，Wayland 上只能用键盘（`wtype`）操作。
- 电脑上（GTK 的输入法经 `TextInputClient.SetMarkedText` 进来）组合开始时 `Composing()` 不会让读它的 `Disabled` 重算：MyGo 在那里直接改 `composing`，不发 `composeSig`（`Tester.Compose` 走的是 `setComposing`，测试里看不出来）。所以 Linux 上只有组合中的字时“添加清单”的“添加”、加分组的“确定”还是灰的，选了字才亮；已经有字时组合中点按钮照样把组合的字并进去。
- `xdotool search` 找不到窗口时 `import -window ""` 会一直等人点一下：截窗口前先确认拿到了窗口号。
- 测试里的假时钟 `Advance` 先把时间拨到终点再一个个触发计时器，于是控制器的一遍排程可能在提醒时刻之后、计时器后端到点之前跑，把它当“不再是以后的”取消掉。真机上电脑醒来时也会这样，所以 `TimerReminderBackend.Cancel` 改成：时刻已到的不取消，当到期处理。
- 提醒和界面要用同一个 `LocalSettings`（`main.go` 里只建一个）；测试里各建一个的话，界面改了设置，提醒那边收不到。
- 叠在上面的元素（哪怕没有任何事件，比如时间线上那条现在的红线）会先被命中，按在它下面的任务条上就拖不起来（找拖动源是从最上面命中的元素往上找）。只是画上去的东西用 `DrawOver` 画，不要建元素。
- 跟着指针走的那份拷贝是照拖动源现在的样子画的：给源设了半透明，拷贝也半透明；源没有底色（列表的行），拷贝就只有字。所以不要淡化源，拖列表的行时给行一个卡片的底。
- `Draw` 画的东西不会被裁到元素里（时间线的休息日底色画到了左边的无日期上），自己夹在 `r` 里。
- 只有 `OnPointer` 和 `OnClick` 的元素，按下、移动一段再松开照样算点了一下（时间线手机上横着划完会弹出新建）：自己记有没有移动过。
- 在事件处理里调用那些给 memo 用、里面 `Get` 信号的函数（`TimelineDays`），`Tester.Untracked` 会报；在处理函数里用 `mui.Untrack` 包起来。
- 测试里点一个被裁掉一半的元素，点的是看得见那部分的正中：看板上露出一截的卡片，正中可能是复选框。
- 列表分组的 ID 是 `section-<分组 ID>`、`section-none`，不是分组本身的 ID。
- `.Group()` 的行把里面的元素从无障碍树里藏起来，`Tester.Click` 找不到行里的按钮。行上要有别的按钮（分组标题的 ⋯、最近搜索的 ×）就放在 `.Group()` 外面：外面套一个盒子，按钮绝对定位叠上去，或者行本身不 `.Group()`，两个按钮并排。
- `Text` 上加了 `.Label(...)` 以后，`Tester.HasText` 读到的是标签，不是文字。
- 元素建出来就在当前的父元素里，没有“先建好、以后再挂上”：要在别处用的一段界面写成函数（`build()`），在要放的地方调。
- 菜单项的 `.Shortcut(...)` 只是显示，按键要另外用 `mui.Shortcut` 绑。`Tester.Menu()` 只给菜单项的文字，看不到提示的键。
- Ctrl 点击、Shift 点击的修饰键在 `OnClick` 里用 `mui.Current().Modifiers()` 读，`mui.Cmd` 在 Mac 上是 ⌘、别处是 Ctrl；测试里用 `Tester.HoldModifiers`。
- `DynamicOn` 的键要能比较：带切片的结构体（一个回合、回顾的数字）先用 `reflect.DeepEqual` 换成版本号（`ui/assistant_panel.go` 的 `versionOf`），按版本号重建、里面 `Untrack` 读值。
- `DialogBase` 的 open 信号：点外面或 Esc 会把它设成 false；要拦住（确认还在等时先当成“取消”）就在 `Watch` 里马上设回 true，里面的内容和焦点都留着。只想挡点外面、照样让 Esc 和按钮关：对话框用自己的一个信号，跟着真正管开关的那个走，Esc 由面板的 `OverlayShortcut` 先接走，这样对话框自己变成 false 就只剩点外面一种（`settings.go` 的 `sheetDialog`，issue #18）。
- `Watch` 建立时就先跑一次，这次的 `prev` 是零值：用“和 `prev` 不一样”判断用户改了什么，一建立就会成立。日期框和批量面板的月历原来这样写，一打开就当成选了日期、自己关上，批量面板还把选中的任务都改到了今天（issue #1）。点了才做的事放在 `OnClick` 里（`drawMonth` 的 `picked`），点已经选中的那天也算数。
- 弹出面板（`Popover`）最高只有锚点上面或下面剩下的地方，放不下的直接裁掉：日期面板在默认的 1100×720 窗口里“确定”就没了。面板里可能比这高的，中间放 `ScrollView`（`MinHeight(0)`，外面包着的列也要 `MinHeight(0)` 才会缩），底下的按钮留在外面；测试里看按钮的 `Bounds`，被裁掉的是 0（`date_field_test.go`）。`ScrollView` 的滚动条平时指针移上去才显示，要让人看出下面还有就 `KeepScrollbars(true)`。
- `Popover` 不吃掉收起它的那次点击：面板收起，点击照样落到指针下面的元素上（日历抽屉的遮罩因此把抽屉也关了，issue #28）。`OnPressOutside` 在那次按下送到下面的元素之后才跑，所以下面的元素按下时清标记、面板的 `OnPressOutside` 里设标记、点击时看标记，就知道这一下是不是来收面板的。
- 按下时就让表单变高变矮（失焦收起一个输入框），松开时指针下面已经不是按下的那个元素，这次点击就丢了：等松开以后再改（`detail_tags.go` 的 `afterPress`）。
- `OnFocus(false)` 在切到别的窗口时也会来，窗口回来又有 `OnFocus(true)`：失焦时会收起、会提交半截内容的输入框，要分清是不是真的点了别处（`OnPressOutside`）。元素已经被拿掉时不会来（beta.9 的 `setFocus` 跳过它），这时要保存的放在 `OnCleanup` 里。
- `s.Padding` 里给了函数（跟着窗口高度变的）就不能再给别的值，会 panic：只把会变的那一边写成 `s.PaddingTop(func…)`。
- 安装程序的语言来自 i18n 目录：`mygo.json` 有 `"i18n"` 且 `locales/en.json` 有 `mygo.appName`、`mygo.appDescription`，安装程序才有中文和英文两种，版本信息也才有两套；但这样应用会跟着系统语言选英文目录，`main.go` 用 `App.SetLanguages("zh-Hans")` 定成中文。`locales/catalog_gen.go` 由 `go tool mygo generate` 生成，要提交。
- MyGo 的安装程序结束页只有“运行”和“桌面快捷方式”，加不了“开机时启动”的勾：开机启动用应用里的开关，卸载程序会把它删掉。
- `-platform android` 只出一个全部 CPU 的 APK（89 MB）加 AAB；每种 CPU 一个 APK 要分别 `-platform android/arm64`、`android/arm` 编。MyGo 不开 R8 / 混淆，dex 压缩后 0.6 MB，不值得自己加。
- `keytool -storepass:env` 读的变量要先 `export`；脚本里把 keytool 的输出全丢掉时，失败了也不出声，看 `set -e` 停在哪。
- `release.sh` 在 `set -o pipefail` 下，`shasum ./*.delta` 这种没匹配到文件的通配会让整个脚本静悄悄地退出：算校验和时 `shopt -s nullglob`。
- 更新清单里的说明是 `CHANGELOG.md` 那一节的原文：现在的更新记录是按 macOS 写的，发 Windows、Linux 前那一节要写成各平台都看得懂的。
- 手机布局下 `shellState.openResult` 打开 `module:*`（如点 Android 专注小组件、或习惯 / 倒数日提醒通知）必须切换到对应的底部标签（`tabCalendar` / `tabModule+i` / `tabEfficiency`），不能改 `m.Current` 并切到 `tabTasks`——否则任务页渲染 `module:focus` 会白屏。
- 验证 Android 桌面小组件在应用关闭后的表现时，要从最近任务划掉应用（或 `am kill`），不能用 `am force-stop`：`force-stop` 会给应用打上 `FLAG_STOPPED` 标记，系统会直接把小组件变成灰色占位并屏蔽广播。

## 8. Android 实机验证

2026-12-09 在模拟器上走过：Pixel XL 的 AVD，系统镜像 android-33 google_apis arm64-v8a，1440×2560，Gboard。无窗口启动：`emulator -avd <名字> -gpu host -no-window -no-audio -no-boot-anim -no-snapshot-save`，全部操作用 adb（`input tap / swipe / text / keyevent`，截图 `adb exec-out screencap -p`）。读应用的文件要 `adb root`，开机后要重新 `adb root`、`adb reverse`。

装和启动：`go tool mygo build -platform android/arm64`，`adb install -r build/android/opentodo-0.1.0.apk`，`adb shell am start -n com.liaoxingyi.opentodo/dev.mygo.MyGoActivity`。看崩溃：`adb logcat -d | grep -E "FATAL|panic:|ANR"`。

只能在设备上看的，复现步骤：

- **返回**：任务页根上按返回（`keyevent BACK`）回到桌面；打开一个任务再返回回到列表；日历里打开的任务、设置、效率模块的页、对话框、底部面板各自先关。
- **输入法**：快速添加里 `input text "buy%smilk"` 后按 ✓ 或点 +，加的是 “buy milk”；过滤器编辑器的名称、加分组、重命名同样（最后一个词还带下划线时点保存）；任务标题末尾打一个词后直接点左上角返回，标题里有这个词；AI 助手只打一个还带下划线的词，发送按钮就亮，点了发的是整句。中文、Emoji、长按选词的拖柄和剪切 / 复制 / 粘贴都正常。
- **键盘**：快速添加时底部标签栏藏起来，列表不被键盘挡住；收起键盘标签栏回来。
- **深色**：`adb shell cmd uimode night yes`，状态栏、导航栏后面是黑的，图标变白。
- **字体**：`adb shell settings put system font_scale 1.3`，回到应用后字整体变大；改回 1.0。
- **看板**：一列一屏，左右划一次翻一列，快速甩也只翻一列，最后能翻到“添加分组”（以前弹回去）。
- **时间线**：在泳道下面的空白处左右划也能滚（以前只有泳道上能）。
- **恢复**：打开一个任务，按 Home，`adb shell am kill com.liaoxingyi.opentodo`，再从最近任务打开，回到这个任务，返回到原来的视图。划掉或重装后从“今天”开始（系统不给存的状态）。
- **数据**：库在应用私有目录（`/data/data/com.liaoxingyi.opentodo/`），`install -r`、强行停止、写到一半 `am kill` 后都在。
- **同步**：本机编服务端监听 127.0.0.1，`adb reverse tcp:<端口> tcp:<端口>`，设置里服务器填 `http://127.0.0.1:<端口>`（调试版允许明文，正式版不放开），注册、登录、另一个客户端加的任务回到前台后几秒内出现；令牌经 Keystore 加密存在 `shared_prefs/mygo.secrets.xml`，强行停止后不用重新登录。登录时没动过的欢迎任务会去掉（和 Swift 版一样）。
- **提醒**：第 5 节的 8 步。看排了哪些闹钟用 `adb shell dumpsys alarm | grep -A3 opentodo`。
- **AI 助手**：手机上点标签栏上面的“问点什么…”，光标在输入框里、键盘弹起；整页的顶上不压状态栏，输入框不压手势条，键盘弹出时输入框在键盘上面；返回关掉它。（没发消息：不调模型。）
- **按住拖**（只用 Tester 的指针事件测过，要在设备上看手感）：列表里按住一行 0.3 秒，震一下、行浮起来，上下拖到别的分组或本组别的位置松手；拖到列表上下边自动滚；按住不动到 0.5 秒弹菜单、行放回去；划一下照旧滚动。`adb shell input swipe x y x y2 1500` 是按住再移，可以先试。
- **闹钟和提醒**（Android 12 起；Kotlin 只编过，没在模拟器上走过）：建一个有提醒的任务，`adb shell appops set com.liaoxingyi.opentodo SCHEDULE_EXACT_ALARM deny`，回到应用打开“设置 › 通知”，系统通知下面有“闹钟和提醒”一行和“去开启”；点了打开系统的“闹钟和提醒”页，打开开关返回，这一行消失；`appops set … allow` 还原。没有要排的提醒时不显示这一行。
- **专注的声音**（只在测试里检查过合成的声音和什么时候放，没在设备上听过）：专注设置里换提示音、背景音时能听到；专注设成 5 分钟跑完，听到“番茄结束”选的声音，休息跑完听到“休息结束”的；“结束提示音”关掉、或下拉开勿扰再跑，没有声音；选了背景音，开始专注后渐渐响起，暂停、进入休息时停下，切到后台再回来还在。
- **横屏和平板**：`settings put system user_rotation 1` 变成两栏；`wm size 1600x2560` + `wm density 240` 变成三栏，任务栏不挡内容。看完 `wm size reset`、`wm density reset`。

看到了没修的：对话框关掉后，打开它的按钮上又出现焦点框（触屏上不该有，MyGo 的）；专注结束的通知只在应用开着时弹；模拟器上的帧时间不准（`app_time_stats` 偶尔几百毫秒），卡不卡要到真机上看。

## 9. 打包和发布

`mygo/scripts/release.sh` 一次做出 Windows、Linux、Android 的安装包、校验和、自动更新用的文件，放进 `mygo/build/release/`（不进仓库）。macOS 版仍然是 `apple/scripts/release.sh`。

```sh
mygo/scripts/release.sh --dry-run   # 全部做一遍，不发布：缺的密钥临时造一个，用完删掉；工作区有改动也行
mygo/scripts/release.sh             # 正式打包：密钥都要有
mygo/scripts/release.sh --publish   # 打包后传到 GitHub Release v<版本>（和 DMG 同一个）
```

### 版本

- **版本号**是 `apple/project.yml` 的 `MARKETING_VERSION`：所有平台一个版本、一份 `CHANGELOG.md`、一个 GitHub Release。`mygo.json` 里的 `version` 只给开发时的构建用；打包在一份树的拷贝上做，拷贝里的 `mygo.json` 换成这次的版本号。
- **构建号**是提交数（`git rev-list --count HEAD`），和 Swift 版一样；它就是 Android 的 `versionCode`，只会变大。
- **同一个版本两边都发**：先跑 `apple/scripts/release.sh --publish`（它建 Release、成为“最新”、更新 Homebrew），再跑这里的 `--publish`，把文件传进同一个 Release。只发 MyGo 版时，脚本自己建 Release，但标成**不是最新**（`--latest=false`），免得 Homebrew 的 cask 去找一个没有 DMG 的“最新版”。
- 所以“最新的 Release”不一定有 Windows、Linux、Android 的文件：应用检查更新（`updates_github.go`）和网站的下载区（`site/main.js`）都是在最近 30 个 Release 里找**带着这个平台文件的最新一版**，不用 `releases/latest`。

### 产物

| 文件 | 是什么 |
|---|---|
| `opentodo-setup-<版本>-amd64.exe` | Windows 安装程序（NSIS）：装给当前用户（`%LOCALAPPDATA%\Programs\OpenTodo`，不要管理员），开始菜单、可选的桌面快捷方式、“设置 › 应用”里能卸载；中文和英文；升级直接装在原处（先关掉正在运行的），数据不动 |
| `opentodo-<版本>-windows-amd64-portable.zip` | 免安装版：解压就能用，数据照样在 `%AppData%\OpenTodo`；能自己更新（文件夹能写的话） |
| `opentodo-<版本>-windows-amd64.tar.gz`、`update-windows-amd64.json`、`install.ps1` | 自动更新用的包和清单（签了名），一行命令安装的脚本 |
| `opentodo_<版本>_amd64.deb`、`opentodo-<版本>-1.x86_64.rpm`、`update-linux-amd64-deb.json`、`update-linux-amd64-rpm.json` | 装在 `/opt/opentodo`，命令 `/usr/bin/opentodo`，依赖 GTK 4.14 以上、libsecret、一个中文字体和彩色 Emoji 字体（第 10 节）；能在应用里更新（要输管理员密码） |
| `opentodo-<版本>-linux-amd64.tar.gz`、`install.sh`、`update-linux-amd64.json` | `sh install.sh` 装在 `~/.local/opentodo.app`，命令在 `~/.local/bin`；能在应用里自己更新；`sh install.sh --uninstall` 卸载（数据留着） |
| `aur/PKGBUILD` | AUR 的 `opentodo-bin`：从 Release 下载上面的 tar.gz，校验和已经填好（模板 `packaging/linux/aur/PKGBUILD.in`） |
| `pkgbuild/` | MyGo 生成的 PKGBUILD（`makepkg` 本地装），不发 |
| `opentodo-<版本>-arm64-v8a.apk`、`-armeabi-v7a.apk`、`update-android-arm64-v8a.json`、`update-android-armeabi-v7a.json` | Android 8 起，每种 CPU 一个（约 30 MB；一个包全装的要 89 MB）；能在应用里更新。x86_64 只在 AAB 里 |
| `store/opentodo-<版本>.aab` | 给应用商店的 AAB（四种 CPU），不传到 GitHub；没有安装应用的权限，不自己更新 |
| `SHA256SUMS` | 所有发布的文件；和 DMG 同一个 Release 时合进原来那份 |

### 密钥（都不进仓库）

从环境变量读，或者放在 `~/.config/opentodo/release.env`（脚本会 `source` 它）：

| 变量 | 用途 |
|---|---|
| `MYGO_UPDATER_PRIVATE_KEY` | 给更新包签名的私钥（`go tool mygo keygen` 生成，ed25519）；公钥写进 `mygo.json` |
| `OPENTODO_ANDROID_KEYSTORE`、`OPENTODO_ANDROID_KEY_ALIAS`（默认 `upload`） | Android 的上传密钥库（路径） |
| `MYGO_ANDROID_KEYSTORE_PASSWORD`、`MYGO_ANDROID_KEY_PASSWORD` | 它的两个密码 |
| `WINDOWS_SIGN_COMMAND` 或 `WINDOWS_CERTIFICATE_FILE` + `MYGO_WINDOWS_CERTIFICATE_PASSWORD` | Windows 代码签名，可选：前者是一条签 `%1` 的命令（比如 Azure Trusted Signing 的 `signtool sign … %1`），后者是 .pfx（在 Mac 上要 `brew install osslsigncode`）。签的是 exe、卸载程序和安装程序 |

第一次正式发布前，只有维护者能做的几件事（1、2 两步 2026-12-10 做过了：公钥在 `mygo.json` 的 `updates.publicKey`，私钥、密钥库和密码在维护者机器的 `~/.config/opentodo/`，不在仓库里；换机器或重做时照这个来）：

```sh
# 1. 更新用的密钥：私钥放进 release.env（和 GitHub 的 secret），公钥提交
cd mygo && go tool mygo keygen -o ~/.config/opentodo/update-keys
#    mygo.json 加上（publicKey 填 mygo-update.pub 的内容）：
#    "updates": { "publicKey": "<公钥>", "github": "kadaliao/opentodo" }
#    有了这一块，正式构建才会检查更新；开发构建不检查（mygo dev 时 MyGo 自己关掉）

# 2. Android 上传密钥库（一辈子用这一个，丢了就换不了签名，要备份）
keytool -genkeypair -keystore ~/.config/opentodo/upload.jks -storetype PKCS12 \
  -alias upload -keyalg RSA -keysize 4096 -validity 10000 -dname "CN=OpenTodo"
```

上 Google Play 时用“Play 应用签名”：Play 保管真正的签名密钥，这把只是上传密钥。GitHub 上的 APK 也是用它签的，所以从 GitHub 装的和从 Play 装的签名不同，不能互相覆盖安装。

### 没签名的地方

- **Windows** 安装程序和 exe 暂时没有代码签名：SmartScreen 第一次会说“Windows 已保护你的电脑”，要点“更多信息 › 仍要运行”；用的人多了（同一个文件被下载的次数）才会慢慢不再提示。买证书或开 Azure Trusted Signing 后，设好上面的变量就会签。
- **Linux** 的 deb、rpm 没有 GPG 签名（不是从软件源装的，`apt install ./文件` 不验）；校验靠 `SHA256SUMS`。
- **更新包**（包括应用里下载的 deb、rpm、APK）都签了名（ed25519），签名对不上的应用不装。

### 自动更新（`internal/app/updates*.go`、`internal/appupdate/`、`internal/ui/settings_updates.go`）

都从 GitHub Release 更新：`GitHubUpdates` 在 Release 列表里找带着这个平台清单（`update-<平台>.json`）的最新一版（API 被限流时退回 `releases/latest/download/…`）。清单里有版本、说明、地址、大小和文件 SHA-256 的 ed25519 签名，公钥是编进应用的 `updates.publicKey`；签名对不上就不装。怎么装看应用是怎么装上的（`SystemUpdates`）：

| 装法 | 清单 | 怎么更新 |
|---|---|---|
| Windows（安装程序、免安装版）、Linux 的 `.tar.gz` | `update-windows-amd64.json`、`update-linux-amd64.json` | MyGo 的 `mygo.Updater`：下载压缩包（有增量包就只下增量）、替换应用的文件，重新启动后生效 |
| `.deb`、`.rpm` | `update-linux-amd64-deb.json`、`-rpm.json` | `internal/appupdate`：下载、验签名，经 `pkexec` 问管理员密码，交给 `apt-get` / `dnf` / `zypper` 装，重新启动后生效 |
| Android 的 APK | `update-android-arm64-v8a.json`、`-armeabi-v7a.json` | 下载、验签名；点“安装”经原生模块 `internal/appupdate/apk` 交给系统的 `PackageInstaller` |

- 启动 10 秒后查一次，之后每 24 小时；“设置 › 关于 › 软件更新”（手机上是“设置 › 软件更新”，单独一页）能手动查、下载并安装（有进度条）、重新启动，“自动检查更新”能关（存在 `key_values` 的 `updates.autoCheck`）。自己查到新版本时弹一次提示条，“查看”打开那一页。自己查失败了不出声，手动查才说。Android 一天要启动很多次，隔一天查一次是跨启动算的（`UpdatesOptions.Daily`，上次的时间在 `updates.lastCheck`），回到前台时按钟点重新排（`Woke`：手机睡着时计时器不走）。
- `.deb`、`.rpm` 没有软件源，不这样做就永远没有更新。root 跑的脚本（`installScript`）先把下载的文件拷成自己的、核对验过签名的那个 SHA-256，再交给包管理器：下载的文件夹普通用户能写，不能直接拿来装。关掉密码框就当没点过。没有 `pkexec` 的系统说明原因。
- Android：Android 12 起应用更新自己可以不弹确认（`UPDATE_PACKAGES_WITHOUT_USER_ACTION`），系统不肯时照样弹；第一次系统会问要不要允许 OpenTodo 安装应用。系统装的时候会结束应用，装好后也不会替人打开（没有“打开”那一页），由 `UpdatedReceiver` 发一条通知，点了重新打开。系统的窗口没回答就离开时没有任何回音，所以“安装”一直能再点。APK 必须和手机上那份是同一把签名。
- 应用商店的包（AAB）没有 `REQUEST_INSTALL_PACKAGES`（Google Play 不让应用自己更新）：权限只在 `release.sh` 编 APK 时加上，没有这个权限的应用显示“由应用商店更新”。
- 不自己更新的：开发构建、没有 `updates` 配置的构建（不显示“软件更新”）；AUR 的包、装在不能写的文件夹里的 Windows 免安装版（说明原因）。iOS 上系统不允许应用自己更新。
- 除了 MyGo 自己的两份，清单都由 `internal/appupdate/cmd/manifest` 写（`release.sh` 调），私钥和 `updates.publicKey` 对不上时不写。
- 测试对着本地的 `httptest` 服务器（`updates_github_test.go`、`updates_package_test.go`）和假的更新器、假的安装器、假的计时器（`updates_test.go`），不联网。
- 2026-12-25 走过一遍（临时密钥、本地的发布服务器）：Android 15 模拟器上从 0.10.0 更新到 0.11.0，提示条、下载、系统第一次询问（取消后能再点、允许后装上）、允许过以后不再弹窗直接装、装好的通知点开新版本、任务还在、改过一个字节的 APK 被拒；Debian 13 和 Fedora 42 的容器里用小的测试包过 `pkexec` + `apt-get` / `dnf`：不授权不装、核对后被换掉的文件不装、授权后装上。没试过：真的手机（各家系统的安装窗口不一样）、GNOME / KDE 的密码框、`zypper`。
- 在模拟器上试更新用 `-gpu host`：软件渲染时系统的安装窗口会卡到“没有响应”。

### 图标

`swift mygo/scripts/make_icons.swift` 从 Swift 版画图标的代码生成所有平台的图标：`resources/icon.png`（Windows 的 .ico 和 Android 的图标由 MyGo 从它做）、托盘的 `internal/app/tray.png`、Android 自适应图标的前景 `packaging/android/icon-foreground.png`、Linux 的 `resources/linux/share/icons/hicolor/*/apps/opentodo.png`。改了图标重跑它。

### 各平台怎么验

- Windows：`7zz l` 看安装程序里的文件；版本资源、清单、图标用任何能读 PE 资源的工具看（中文、英文两套版本信息，DPI 感知 PerMonitorV2）。真机上要试：安装、开始菜单、开机启动、升级时数据还在、卸载时勾不勾“同时删除”。
- Linux：在容器里 `desktop-file-validate`、`appstreamcli validate --no-net`，`apt install ./…deb`；Arch 上 `makepkg` 加 `namcap`（容器里要在 `pacman.conf` 写 `DisableSandbox`）。
- Android：脚本自己跑 `apksigner verify` 和 `aapt2 dump badging`，核对包名、versionCode、minSdk、权限、签名的证书。

### 以后再做

- AppImage、Flatpak（Flathub）：要单独的打包配置和沙盒权限（通知、托盘、凭据库）。
- windows/arm64、linux/arm64。
- Windows 的 winget、Scoop 清单；Linux 的软件源（apt / dnf 仓库）。
- Google Play 上架（商店图、隐私说明、内容分级）和 F-Droid。
- GitHub Actions（`.github/workflows/mygo-release.yml`）：推标签、`mygo` 分支上改了 `mygo/`、或手动运行（要这个文件已经在默认分支上）时跑，只打包、挂在那次运行上，不发布。2026-12-10 第一次跑通：Windows（windows-latest）和 Linux（ubuntu-24.04）上测试全过，Windows 上编出安装程序，打包那一步没有密钥、用临时密钥做出全部产物。
- 对照截图（`testdata/*.png`）是 macOS 上画的，别的系统字体不一样，逐像素比一定不同：Actions 上带 `MYGO_UPDATE_GOLDEN=1` 跑，界面照样画、其余断言照样查，不比像素；Windows 上画出来的图挂在运行上（`windows-screens`），改了界面可以下载来看。本机（macOS）跑测试才比像素。
- Windows 的检出会把行尾换成 CRLF：测试里读仓库中文本文件的地方要认（拼音表的测试踩过）。
- 测试通过不等于装到 Windows 上用过：安装程序、托盘、通知、全局快捷键、输入法、开机启动、凭据管理器、自动更新，还没有人在真的 Windows 桌面上点过。
- 选日期（#1）2026-12-15 在 Windows 11 虚拟机里用鼠标点过：Mac 上的 QEMU 跑 arm64 的 Windows 11，amd64 版靠系统的仿真运行，显卡没有 3D 加速（D3D 走软件渲染），1920×1080、125% 缩放、默认大小的窗口，和报告里的录屏一样。修之前能看到录屏里的两个现象（日期框点了没有月历，日期面板底下没有“确定”）；修之后任务的日期面板、时间段的开始和结束、新建纪念日的日期、自定义重复的截止日期、批量的“选择日期…”都能选上。虚拟机的区域格式是美国，所以倒数日、习惯这些日期框的月历从周日开始（`regionDayInput` 照系统的区域格式），这是对的。

## 10. Linux 实机验证

2026-12-10 在 Docker 里走过（arm64 的 Mac 上，容器是 linux/arm64；amd64 的包在仿真的 Debian 13 里也开过）。没有真机：GPU、GNOME 和 KDE 本身没看。

**一次跑完**：`scripts/linux/check.sh [截图目录]`（在 `mygo/` 下），要 Docker 和 Go。它编出本机架构的 Linux 版，建桌面镜像（`scripts/linux/Dockerfile`：Debian 13 加 Xvfb、xfwm4、xfce4-panel、dunst、gnome-keyring、sway、IBus 和 Fcitx 5 的拼音、几种字体），在 X11 和 Wayland 下各起一个容器检查启动、托盘、单实例、布局、字体、HiDPI，再在干净的 Debian 13、Ubuntu 24.04、Fedora 42 里装包（`pkgtest.sh`），一项一行地报 ok 或 FAILED，截图和装包的日志留在目录里，最后删掉容器和镜像（`KEEP=1` 留着）。国内用 `REGISTRY=docker.m.daocloud.io/ MIRROR=mirrors.ustc.edu.cn FEDORA_MIRROR=https://mirrors.aliyun.com/fedora`。

**手动看**：`KEEP=1` 跑完后容器还在，`docker exec -it opentodo-mygo-linux-x11 bash`，进去先 `. /tmp/session.env`。

- `/scripts/session.sh x11 wm panel notify keyring [ibus|fcitx5]` 起一个桌面（`wayland` 是 sway）；`/scripts/shot.sh <名字> [变量=值…]` 重开应用并截全屏和窗口；`click.sh x y [键 [次数]]` 点窗口里的位置；`win.sh` 截窗口；`close.sh` 像人一样关窗口（Alt+F4）并说进程还在不在；`fonts.sh dejavu|wqy|noto [emoji]` 给 `FONTCONFIG_FILE` 用，只让应用看到这些字体；`device2.sh` 用另一个 HOME 起第二个设备。
- 截图拷出来：`docker cp`，或者把目录挂到 `/shots`。
- 同步：容器里起本机编的 `server/`（监听 127.0.0.1），设置里服务器填 `http://127.0.0.1:<端口>`。不要连正式服务器。

**看过的**（✓ 正常，修 = 这次修好的）：

| 项目 | 结果 |
|---|---|
| 启动 | ✓ Debian 13、Ubuntu 24.04（GTK 4.14.5）、Fedora 42（4.18）、amd64 仿真；GSK 用 cairo 软件渲染，没有 GPU 也开；没有无障碍总线、没有会话总线时 GTK 打警告，不影响 |
| 字体 | 修：只有 DejaVu 时中文全空白 → 自带“OpenTodo Han”（`internal/fonts`）；文泉驿微米黑 ✓（没有真粗体）；Noto CJK ✓；没有彩色 Emoji 字体时清单的 Emoji 图标是空的（包依赖它） |
| HiDPI | ✓ `GDK_SCALE=2` 整体放大；`Xft.dpi` 只放大字，窗口布局跟着 |
| 布局 | ✓ 1200 宽三栏、820 两栏、420 手机样（底部标签栏）；最小 360×480 |
| 装饰 | ✓ 系统标题栏（xfwm4），Wayland 下 xdg-shell、app_id `opentodo` 和桌面文件的 `StartupWMClass` 一样 |
| 快捷键 | ✓ 键位表里的都试过（Ctrl+N、Ctrl+F、Ctrl+K、Ctrl+Shift+N、Ctrl+Shift+1/2/4、Ctrl+Enter、Ctrl+D、Ctrl+Backspace、Ctrl+Z、Ctrl+,…）；修：看板和时间线里 Ctrl+N 和托盘的“快速添加”不管用；Ctrl+Alt+T 在 GNOME、Ubuntu 被终端占了（第 7 节） |
| 输入法 | ✓ IBus libpinyin：预编辑和候选框在光标处，组合中点快速添加的 + 加的是汉字，对话框里已有字时组合中点“添加”加的是整个名字；只有组合中的字时“添加”是灰的（MyGo 的，第 7 节）；Fcitx 5 拼音 ✓（它的预编辑是拼音字母，组合中点 + 加的是字母） |
| 选日期 | 修：日期框的月历一打开就关上、默认窗口里日期面板没有“确定”（2026-12-15，X11 上用鼠标点过：选一天、时间段的结束，`GDK_SCALE=2` 也看了；Wayland 上没有指针，没点） |
| 剪贴板、右键、滚轮 | ✓ 中文复制进出；右键是 GTK 的弹出菜单；滚轮 |
| 拖动 | ✓ 列表拖到侧栏“明天”、日历月视图改日期、看板拖到别的列、时间线拖动改日期（时间不变） |
| 通知、提醒 | ✓ 到点经 org.freedesktop.Notifications 弹出（标题是任务，正文是时间）；点通知打开窗口和任务（dunst 10 秒后自己关掉，要在那之前点） |
| 托盘 | ✓ 图标和菜单（打开 / 快速添加 / 退出）、关窗口留在托盘、托盘里再打开；没有 watcher 时关窗口退出、开关变灰；修：没有 `gdbus`、`dbus-send` 时窗口被藏起来找不回来 |
| 单实例、开机启动 | ✓ 第二次启动退出并叫出第一个的窗口；“开机时启动”写 `~/.config/autostart/com.liaoxingyi.opentodo.mygo.desktop`（`--mygo-opened-at-login`，留在托盘时不显示窗口） |
| 全局快捷键 | ✓ X11 上窗口藏着时 Ctrl+Shift+A 叫出快速添加；Wayland（sway，没有门户）下没点开关（无屏 sway 没有指针），没看到说明 |
| 凭据 | ✓ gnome-keyring 里是 `service=com.liaoxingyi.opentodo.mygo account=sync.token`；修：没有 Secret Service 时日志一行，“设置 › 账号”里也说明（以前只有日志） |
| 数据 | 修：库从 `~/.config/OpenTodo` 搬到 `~/.local/share/OpenTodo`（XDG 数据目录）；重开、重装后都在；两个进程（各自的锁目录）同一个库写了 16 条，`integrity_check` ok，互相要等下次读库或同步才看到 |
| 同步 | ✓ 本地服务端：注册、第二台设备拉下 17 条，第二台加的回到第一台 |
| 包 | ✓ `.deb` 在 Debian 13（装 179 个包）、Ubuntu 24.04；`.rpm` 在 Fedora 42；`PKGBUILD` 在 Arch 上 makepkg、依赖都找得到；`tar.gz` + `install.sh` 装到 `~/.local`，`--uninstall` 干净；菜单项、图标、`/usr/bin/opentodo`，卸载后不留文件。修：`mygo.json` 的 linux 一节（依赖、维护者、说明、分类、命令，去掉不用的 WebKit） |

**各发行版要装的**（包都写进依赖了）：GTK 4.14 以上（带着 GLib/GIO、Pango、cairo、fontconfig、HarfBuzz、gdk-pixbuf、libX11）、libsecret、一个中文字体、彩色 Emoji 字体。

| 发行版 | 包 |
|---|---|
| Debian 13、Ubuntu 24.04 | `libgtk-4-1 (>= 4.14)`、`libsecret-1-0`、`fonts-noto-cjk \| fonts-wqy-microhei \| fonts-wqy-zenhei`、`fonts-noto-color-emoji` |
| Fedora 42 | `gtk4`、`libsecret`、`(font(:lang=zh-cn) or google-noto-sans-cjk-fonts)`、`font(notocoloremoji)` |
| Arch | `gtk4>=1:4.14`、`libsecret`、`noto-fonts-cjk`、`noto-fonts-emoji` |

不在依赖里、桌面一般都有的：Secret Service（GNOME 密钥环、KWallet；没有时登录状态存在库里并说明）、通知服务、StatusNotifierWatcher（KDE 和多数面板有，GNOME 要 AppIndicator 扩展；没有时关窗口就退出）、Wayland 上全局快捷键要的 GlobalShortcuts 门户。Debian 12、Ubuntu 22.04 的 GTK 太旧，装不上。

**看到了没修的**：没有合成器时弹出菜单四周有一圈黑边（xfwm4 关了合成，GTK 的阴影画不出来）；开机启动的桌面文件 `Exec` 是程序的绝对路径、没有 `Icon`（MyGo 写的）；没有 Secret Service 时“设置 › AI 助手”说的是“钥匙串”（Swift 版的话）；两个进程同时开同一个库时彼此看不到对方刚写的，要等下次读库或同步。

## 11. macOS 上的样子

MyGo 版不在 Mac 上发布，但在 Mac 上开发和看截图，所以 Mac 上要和 Swift 版的 Mac 应用看起来一样。和 Windows、Linux 共用的部分（间距、字号、控件的样子）直接改在共用代码里，三个平台一起变；只有 Mac 才有的放在下面这些地方，别的平台上不生效：

- **窗口**（`ui.WindowChrome`、`internal/ui/mac_window.go`）：隐藏标题栏，红绿灯放进侧栏顶上（中心离左边、上边 26pt，和 Swift 版一样）。侧栏从窗口顶部开始，顶上 35pt 高的一行放红绿灯和“显示或隐藏边栏”（⌃⌘S）。边栏藏起来时，列表的标题栏给红绿灯让出位置，按钮也移过去。侧栏顶行、各页标题栏的空白处可以拖动窗口。全屏时红绿灯不见，那一行也收起来（`TitleBar` 是零）。
- **菜单栏**（`mac_menu.go`）：OpenTodo（关于、设置… ⌘,、隐藏、退出）、文件（新建任务 ⌘N、新建清单… ⇧⌘N）、编辑（撤销到全选用系统的，加上 AI 助手 ⌘K）、显示（显示或隐藏边栏 ⌃⌘S、全屏幕）、前往（今天 / 明天 / 最近7天 / 收集箱 ⇧⌘1–4、已完成、垃圾桶）、窗口。菜单作用在最后打开的主窗口上。Mac 上列表标题栏没有 ✦，和 Swift 版一样从 编辑 › AI 助手进。
- **图标**（`symbols.go`、`icons/sf*.go`）：用 Swift 版写的那个 SF Symbol。做法是 AppKit 按 2 倍画成位图，按透明度转成 SVG（每行连续的点合成一个矩形，`currentColor` 上色），缓存起来。比格子大的符号，四边用负的外边距伸出去，排版上仍然只占格子那么大（SwiftUI 也是这样）。系统没有这个符号时画 Lucide。
- **滚动条**：Mac 上列表、侧栏右边留出 17pt（Swift 版的 List 也留了这么宽）。系统设成“总是显示滚动条”时，画系统那样的传统滚动条。
- **侧栏的毛玻璃**（`mac_glass.go`）：窗口用 `VibrancySidebar` 材质（`WindowOptions.Vibrancy`）。材质在整个窗口后面，视图不画的地方都会透出来，所以：
  - 侧栏卡片不画底色，只盖一层 60% 的窗口色（`SidebarGlass`）。这样没有东西在后面时，和 Swift 版一样亮（亮色 243 对 250，深色 30 对 30），后面的颜色还能透过来 40%。
  - 卡片四周的留白用卡片自己的阴影画：一圈不透明、不模糊、往外扩 8000 的窗口色阴影。阴影只画在盒子外面，所以卡片就是阴影上一个带卡片圆角的洞；列表和详情画在它上面，照旧不透明。
  - 窗口的根视图和 Shell 的底色只在卡片显示时才是透明的。藏起边栏、手机布局、没有材质的窗口（`Context.Vibrancy` 是假）都整窗不透明。
  - 材质跟着“外观”走（`mygo.Theme.SetSource`），不然应用设成深色时材质还是浅的。
  - 窗口不在前台时，AppKit 把材质画成不透明的灰（亮色 246），和系统的侧栏一样。
  - Windows 11 也有材质，但带材质的窗口没有菜单栏，所以只在 darwin 上开（`TestWindowChrome`、`TestNoGlassElsewhere`）。
  - 选材质的对照：`sidebar`、`under-window` 在后面没东西时最接近 Swift（224），后面有颜色时像侧栏那样糊开；`glass` 是 179，比 Swift 暗，而且是折射，条纹边缘清楚；`glass-clear` 几乎全透。
- **搜索浮层**（`mac_search.go`）：和 Swift 版一样，侧栏顶上的“搜索”看着像输入框，其实是按钮。它和 ⌘F、编辑 › 搜索一样打开窗口上的浮层：
  - 640×470，圆角 24，放在工具栏下面、窗口高度 12% 的地方；
  - 玻璃用 `plugins/glass`，透出窗口自己的内容，深色时加一层暗色；
  - 第一个结果高亮，↑↓ 移动，回车打开；
  - Esc 或点浮层外面关掉，关掉时清空输入；
  - 列表不动。

  Windows、Linux 还是在侧栏里输入，结果占列表的位置。这样两边都不用改布局骨架，那边的测试也照旧（`TestSearch`、`TestRecentSearches` 在 Mac 上用 `ui.SetMacLook(false)` 测那一种）。

**和 Swift 版对照**：`mygo/scripts/mac/shot.sh` 编一个带 `otdebug` 标签的应用，叫 `OpenTodo MyGo Shots.app`，包名是 `com.liaoxingyi.opentodo.mygo.shots`，不会和正式版、预览版搞混。它用 `open -g` 在后台启动，不抢前台，用临时库、Swift 版的演示数据（`internal/app/demo_seed.go`，同一个“今天”和时间），打开一页，用 `screencapture -l<窗口号>` 截图，然后退出；终端没有“屏幕录制”权限时，改由应用自己截自己的窗口（`-OTSnapshot`，`debug_snapshot_darwin.go`），样子一样。选项也可以写在命令最后（`mygo/scripts/mac/shot.sh today out.png OT_APPEARANCE=dark`；自动维护的命令白名单只认这种写法）。窗口放在桌面后面（`debug_hide_darwin.go`：窗口层级放到桌面以下，`occlusionState` 一直报“可见”，不然 AppKit 会停掉画面），屏幕上看不到。

```sh
mygo/scripts/mac/shot.sh today out.png                    # 一张
mygo/scripts/mac/shot.sh --pair task:report out/task      # Swift|MyGo 并排：out/task-{swift,mygo,pair}.png
OT_APPEARANCE=dark OT_WINDOW_SIZE=1180x760 mygo/scripts/mac/shot.sh --pair calendar:month out/cal
```

**截材质**：`screencapture -l` 和 Swift 版脚本用的 `desktopIndependentWindow` 都只画这个窗口本身。窗口后面的东西不在图里，材质就画成“后面什么也没有”的样子。要看透过来的效果，这样截：

```sh
OT_COMPOSITE=1 OT_BACKDROP=1 mygo/scripts/mac/shot.sh today out.png
```

- `-OTBackdrop` 在同一个进程里开一个无边框窗口，画八种已知颜色的竖条（`debug_backdrop.go`）。它放在主窗口下面一层，也在桌面以下，不拿焦点。
- `wincap.swift` 用 ScreenCaptureKit 把这个进程的窗口按屏幕上的叠放顺序合成，再裁成主窗口那块。它要“屏幕录制”权限。

Swift 版不能这样截：要它透出同一张背景，就得同时开两个应用，或者把窗口拿到前面，截图的规矩不允许。所以 Swift 版只有“窗口本身”的图可比。

另外 `OT_MATERIAL=glass` 换材质，路由 `menu:显示/显示或隐藏边栏` 点菜单项。

页面路由和 Swift 版的 `-OTOpen` 一样：`today`、`list:work`、`task:report`、`calendar:month|week|day`、`board:list:work`、`timeline:list:work`、`focus`、`habits`、`countdowns`、`matrix`、`search`、`assistant`、`review`、`review:log`（打开工作记录的编辑器）、`settings:<分页>`（`internal/app/debug_open.go`）。Swift 版那边截设置要加 `OT_SHOT_WINDOW=settings OT_MAC_METHOD=app`，因为它的设置是单独的窗口。

**对不上的**（框架或截图造成的，不是漏做）：

- 截图默认用 `-OTActive yes`（`Window.SetActiveAppearance`）把窗口画成活动窗口的样子：红绿灯是彩色的，材质也不变灰，和 Swift 版的截图一致。`OT_ACTIVE=` 截不在前台时的样子。
- 侧栏上彩色图标的颜色：Swift 版的会稍暗一点（今天的橙色 E17211，MyGo 是 FF7E2D）。这是 AppKit 给侧栏里的内容做 vibrancy 混合造成的。MyGo 的整个画面是材质视图上面的一层，按普通的透明度叠上去（`internal/darwin/window.go` 的 `SetVibrancy`：effect 视图放在页面下面），没有混合模式（`style` 包里也没有）。所以材质只能透到底色上，改变不了画在它上面的颜色。
- 侧栏卡片的透明度是按“后面没东西时一样亮”调的。Swift 版在真实桌面上透多少，没法在不抢前台、一次只开一个应用的条件下截到（见下面的截图说明）。
- 搜索浮层：结果行的高度和内边距比 Swift 版的小一点；没有输入时，提示文字比 Swift 版的小。
- 灰色要深一两级（215→209、235→232）：MyGo 的画面按 sRGB 标注，Swift 版按显示器的色彩空间画，同一个数值显示出来不一样。
- 工具栏的按钮：MyGo 画的是玻璃胶囊，样子接近 macOS 26 的工具栏，但不是系统的 NSToolbar，没有“自定工具栏”，也不会随窗口宽度收进 » 菜单。
- 设置是主窗口上的对话框，不是单独的窗口：MyGo 的第二个窗口要整套视图再开一份（账号、同步的状态都在主窗口的 `Live` 上）。分页和内容一样，Mac 上分页栏用的是 SF Symbols。
- 菜单项不会按当前状态变灰（MyGo 的菜单项没有动态的 enabled）。所以“任务”“清单”两个菜单（完成、改日期、优先级、删除…）没有加：这些要看有没有选中任务。它们的快捷键照样能用（`keys.go`）。
- 今日计划卡片：Swift 版没登录、也没有自己的服务时，按钮换成“登录后可以让 AI 帮你排”。MyGo 版照它自己的测试（`TestPlanCardOnDevice`）一直给出“帮我排一下”和“整理”，因为这两个是在本机算的。这是行为上的差别，这次没改。
- Swift 版日历打开时侧栏下面有一个小月历，MyGo 版没有（是功能上的差别，不是样式）。时间线的“无日期”托盘、日/周/月分段，也跟着 MyGo 版的时间线现有的样子走。

**Windows、Linux 上要同样的布局**：MyGo 在这两个平台上也支持 `TitleBarHidden`，`TitleBar()` 给出右上角窗口按钮占的位置。照 `mac_window.go` 的做法，把侧栏顶行换成“左边空、右边让出 `TitleBar().Right`”就行。不过 Linux 上要自己画最小化、关闭按钮（GNOME 以外的窗口管理器不一定画），窗口阴影和边框缩放也要自己处理，所以这次没做。
