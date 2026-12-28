# 架构

两个客户端（Flutter 的 `app/`、苹果平台 Swift 原生的 `apple/`）用同样的数据库结构、同样的同步格式和同样的行为规则；下面“客户端”一节按 Flutter 版的代码写，规则对两边都成立，Swift 版的分层见下一节。

## 客户端（`app/`）

本地优先：所有读写都先落到本机 SQLite，界面直接订阅数据库的变化；联网时再由同步引擎和服务器交换改动。没网、服务器挂了，应用照样能用。

| 层 | 位置 | 说明 |
|---|---|---|
| 数据 | `lib/data/db.dart` | drift 表定义：清单 `TaskLists`、任务 `Tasks`、子任务 `ChecklistItems`、过滤器 `TaskFilters`、分组 `ListSections` |
| 仓库 | `lib/data/repo.dart` | 所有写操作的唯一入口，负责打同步标记 |
| 领域 | `lib/domain/` | 纯函数，单测覆盖：日期标签、快速添加解析、视图分组 |
| 状态 | `lib/state/providers.dart` | Riverpod：数据库流、当前视图、选中任务、每分钟刷新的时钟 |
| 界面 | `lib/ui/` | 宽屏三栏（≥1000）、中屏两栏（≥640，详情另开一页）、手机单栏加抽屉 |

### 数据约定

- **ID** 用 UUID v7（按时间有序），客户端离线生成，不依赖服务器。
- **每张表都有同步字段**：`createdAt`、`updatedAt`（毫秒）、`deletedAt`（删除标记，非空即已删除，行本身保留到服务器确认）、`serverVersion`（服务器给的版本号，0 表示从未同步）、`dirty`（本地有未推送的改动）。仓库的每次写入都会更新 `updatedAt` 并置 `dirty`。
- **日期是“浮动”的日历日期**：`dueDate` 存 `YYYY-MM-DD` 字符串，`dueTime` 存当天第几分钟（为空表示全天）。出差换时区时，18 号的任务仍在 18 号。`timeZone` 字段先留着，给以后“固定时刻”的提醒用。
- **时间段**存在 `duration`：从开始（`dueDate` + `dueTime`）到结束的分钟数，结束不含。全天的时间段是整天数，`2880` 是到期那天和第二天；只占一天、或者只是一个时刻的任务为空。开始仍然是 `dueDate` / `dueTime`，所以排序、提醒（相对开始）、重复都不用改；结束靠加分钟算，和日期一样按墙上时间浮动。时间段在它覆盖的每一天都算“在那天”：“明天”列出覆盖明天的任务，“今天”“最近7天”里已经开始的放在今天这一组；过期看结束（有时间的到结束那一分钟，全天的过了最后一天）。拖动时整段一起移动；有时间和全天之间切换时，全天保留覆盖的天数，变回有时间则清掉。函数在 `lib/domain/dates.dart` 的“spans”一节。
- **提醒**存在任务行的 `reminders` 里，是一组分钟数（JSON 数组），相对任务的到期时刻：有时间的任务是那个时间，全天任务是当天 0 点；负数表示之前，和 iCalendar 的 `TRIGGER` 同义。所以 `0` 是准时、`-30` 是提前 30 分钟；全天任务的 `540` 是当天 9:00、`-900` 是前一天 9:00。提醒和日期一样跟着设备时钟浮动。清除日期会连带清掉提醒和重复。
- **重复**存在 `repeatRule`，是 iCalendar RRULE 的子集（`FREQ=WEEKLY;BYDAY=MO,WE`、`FREQ=MONTHLY;BYDAY=-1FR`、`UNTIL`、`COUNT`），规则没写的部分（周几、几号）取任务当前的日期，相当于 DTSTART。`repeatFrom` 区分按到期日期（0）还是按完成日期（1）算下一次。`COUNT` 表示“含这一次还剩几次”，每完成一次减一。另有两种中国特有的：农历用 RFC 7529 的 `RSCALE=CHINESE`（`RSCALE=CHINESE;FREQ=YEARLY;BYMONTH=8;BYMONTHDAY=15;SKIP=BACKWARD` 是农历每年八月十五），法定工作日是周一到周五加上 `X-HOLIDAYS=CN`（`FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR;X-HOLIDAYS=CN`），旧版本应用读成普通的工作日。见下面“节假日和农历”。
- **收集箱**不是一行数据，而是固定的 `listId = 'inbox'`。
- **垃圾桶和删除是两回事**：`trashedAt` 是放进垃圾桶，可以恢复；`deletedAt` 是永久删除，留作同步的删除标记。
- **标签**以 JSON 数组存在任务行里（`["工作","出行"]`），同步时跟着任务走，不需要单独的关联表。重命名标签在一个事务里改写所有未永久删除且带旧标签的任务（包括已完成和垃圾桶里的）以及受影响的过滤器（只改 `tag` 条件的 `values` 并去重，保留 `exclude`、表示无标签的 `""` 和未知条件），只给真正变了的行更新 `updatedAt` 并置 `dirty`；同时迁移本机的视图设置（`tag:<旧名>`）和四象限规则。新名字与已有标签重名（或只差大小写）时沿用已有标签的写法并去重合并，保留目标标签已有的本机视图设置，合并后无法撤销；只改自身大小写允许。
- **分组**（`ListSections`）一行一个，属于一个清单（收集箱是 `inbox`）；任务的 `sectionId` 指向它，为空、或指向的分组不在了 / 不是这个清单的，都算“未分组”。任务换清单时 `sectionId` 清空；删分组时里面的任务留在清单里、`sectionId` 清空；删清单时它的分组一起删。
- **手动顺序**存在 `sortOrder`，小的在前，同值时新建的在前。新任务是 `-创建时刻`，所以排在最上面。
- **置顶**存在 `pinnedAt`（置顶的时刻，没置顶为空），同步。所有视图里，同一组的未完成任务中置顶的在前（`pinnedFirst`）；重复任务完成时留下的副本不带置顶。
- **过滤器**一行一个，条件以 JSON 存在 `rule` 里（格式见下面“搜索和过滤器”），同步时作为对象发出去。

### 重复任务的完成

重复任务只有一行。完成它时，这一行不关闭，而是把日期挪到下一次，同时留下一份已完成的副本（没有提醒和重复）给“已完成”列表，子任务清空勾选给下一次用。

- 下一次是“晚于原日期、也晚于今天”的第一个日期：过期好几天的每日任务完成后到明天，不会再留一个过期的。按完成日期时，从今天重新起算。
- 副本的 ID 由任务 ID 和这一次的日期算出来（UUID v5），子任务副本同理。两台设备离线时都完成了同一次，同步后只有一份；撤销留下的删除标记，再完成时会被同一 ID 覆盖回来。
- 最后一次（`UNTIL` 到了或 `COUNT` 用完）完成时，任务正常关闭。“跳过此次”只挪日期、不留副本；跳过最后一次等于放弃（`status = wontDo`）。
- 列表里只显示当前这一次，不展开未来的重复；日历里会显示以后的日期（见“日历”）。

逻辑在 `lib/domain/recurrence.dart`（纯函数）和 `TaskRepo.setCompleted` / `skipOccurrence` / `undoRepeatCompletion`。

### 提醒的调度

`lib/state/reminder_providers.dart` 的 `ReminderController` 在任务变化（防抖 0.5 秒）、回到前台、每 15 分钟时，用 `upcomingReminders` 算出接下来最近的 48 个提醒（iOS / macOS 系统最多替应用保留 64 个待发通知），交给 `ReminderScheduler` 和系统里已排上的比对：只取消变了或不要了的、只新排缺的。通知 ID 由任务 ID 和触发分钟算出，同一个提醒反复调度不会重复。已经弹出的通知不动。

- iOS / macOS / Android 由系统定时（`flutter_local_notifications`），应用没开着也会弹。时间按“那一刻”交给系统（UTC），时区变了靠应用回前台时重排。
- Windows / Linux 插件没有定时能力，应用开着时用计时器到点弹出。
- 权限在第一次真有提醒要排时才申请；被拒后日期对话框里提示“去开启”，回到前台会重新检查。
- 点通知：`openTaskRequestProvider` 记下任务，首页切到能看到它的视图并选中（窄屏打开详情页）。被通知唤起时同样处理。
- 已知限制：任务在别的设备上完成后，这台设备要等应用运行、同步之后才会取消它的提醒；应用一直没开的话，到点仍会弹。

#### 通知上的按钮

通知带“完成”和“稍后提醒”两个按钮（`lib/notify/reminder_actions.dart`）。iOS / macOS 用通知分类（初始化时登记一次，通知上写分类名），Android / Linux 直接写在通知上；Windows 没加。

- 完成：任务没完成、没删时把它勾掉，重复任务照常挪到下一次（和列表里勾选一样，`TaskRepo.setCompleted`），同时去掉它的稍后提醒。
- 稍后提醒：过“设置 → 稍后提醒”的时间（出厂 15 分钟）再提醒一次。稍后提醒存在本机 `KeyValues` 的 `reminders.snoozed`（任务 ID → 时刻），不同步；`upcomingReminders` 把它们和任务自己的提醒一起排，所以调度器比对时不会把它当多余的取消。过了时间的在下一次调度时清掉。
- 谁来处理：macOS 和 Linux 总是交给应用的主 isolate（应用没开就先启动它，按钮记在启动信息里）。iOS 和 Android 上按钮不打开应用，插件另起一个后台引擎跑 `reminderActionInBackground`：应用在运行时（主 isolate 用 `IsolateNameServer` 登记了端口）只把按钮转给应用处理，界面马上跟着变；应用没在运行时自己打开数据库、执行、再按数据库重排系统通知（不申请权限，能按按钮说明已经允许）。两个连接可能同时开着同一个数据库文件，所以打开时设了 `busy_timeout`。
- 交给系统的通知样子变了（比如加了按钮），把 `reminder_providers.dart` 的 `_reminderFormat` 加一：下次调度时把系统里已排上的全部换掉，老通知也有新按钮。

### 节假日和农历

两份数据都打包在应用里，不联网。

- **法定节假日和调休**（`lib/domain/holidays.dart`）：照抄国务院办公厅每年的《关于××××年部分节假日安排的通知》，每个假期写放假的起止日期和调休上班的日子。现在有 2025–2027 年。`holidayOn` 说某天是“休”还是“班”，`isWorkday` 判断是不是工作日（没数据的年份按周一到周五）。每年 11 月前后新通知出来后要加一年再发版，步骤见开发文档。
- **农历**（`lib/domain/lunar.dart`）：1900–2100 年每个农历年一个整数，记正月初一离 1 月 1 日几天、闰几月、各月大小。这张表由 `app/tool/lunar_table.swift` 用 macOS 自带的中国历（ICU，北京时间）生成，测试里有一批同样从 macOS 取来的日期对照。提供公历↔农历换算、月名日名（正月、闰六月、廿三）、传统节日（春节、元宵、端午、七夕、中秋、重阳、腊八、除夕）。

用在三处：

- 重复：法定工作日跳过放假、加上调休上班的周末（`RepeatRule.chinaHolidays`）；农历每年 / 每月（`RepeatRule.lunar`），农历每月把闰月也算一个月，农历每年只落在非闰月。某个月没有三十就落在廿九（`SKIP=BACKWARD`），所以“农历每年腊月三十”总是除夕。日期对话框的重复菜单有“法定工作日”“农历每年（八月十五）”“农历每月（十五）”，自定义重复里有“按农历”和“按法定节假日调休”。
- 快速添加：“每个法定工作日”“每年农历八月十五”“农历每月初一”“每年除夕”，以及一次性的“农历八月十五”“除夕”（下一个这样的日子）。
- 日历：月视图格子和日 / 周视图的表头在日期旁边写农历日（初一写月名）或节日名，放假的标“休”、调休上班的标“班”；“更多”里可以关掉（`CalendarPrefs.showLunar`）。

### 设置和任务默认值

设置在 `lib/state/settings_providers.dart`（`AppSettings`），存在本机 `KeyValues` 的 `settings`（JSON），不同步；读不出来或字段不认识时用默认值。入口：电脑上左侧图标栏最下面的齿轮，手机上抽屉里的“设置”。

任务默认值（`lib/domain/task_defaults.dart` 的 `TaskDefaults`）：有时间的任务的默认提醒（出厂是准时）、全天任务的默认提醒（出厂是无）、时间段的默认时长（出厂 1 小时）。任务“新有了日期或时间”时用上：快速添加（含日历里的新建框）、右键菜单第一次给任务设日期（`TaskRepo.setDue`）、日期对话框给没日期的任务打开时、对话框里或日历拖动在有时间和全天之间切换时（`TaskRepo.moveTo`）。已经有提醒的任务改日期不动它的提醒。`TaskRepo` 通过构造时传入的 `defaults` 函数读当前值，测试里可以换掉。

### 快速添加

`lib/domain/quick_add_parser.dart` 把一行输入拆成标题、日期、时间、标签、优先级，并返回每段识别文字的位置，供输入框高亮。支持：今天/明天/后天/大后天、今晚/明早、周X/下周X/这周X/下下周X、周末、N天后/N周后、X月X日、X号、M/D、YYYY年M月D日；上午/下午/晚上/中午/凌晨 + X点/X点半/X点一刻/X:XX、3pm；`#标签`、`!高 !中 !低`。没写上下午时，1–6 点按下午算。一周从周一开始。

时间段：开始的时间后面跟“到 / 至 / - / ~”和结束时间，“下午3点到5点”“15:00-16:30”“3pm-5pm”；结束没写上下午时取开始之后最近的那个（“上午11点到1点”到 13:00），早于开始就算到第二天（“晚上10点到凌晨2点”）。

重复：每天/每N天、每周X（可以连写“每周一三五”“每周二、四”）/每周/每N周、每个工作日、每周末、每月N号/每月最后一天/每月/每N个月、每年M月D日/每年。一定要带“每”字，免得“工作日志”这类词被误认。没写日期时从第一次出现的那天开始；写了时间而今天那个时间已过（“每天早上8点”在 10 点输入），从下一次开始。有时间的任务自动带一个准时提醒。

### 搜索和过滤器

**过滤器**（`lib/domain/filters.dart`）是存下来的条件，把各个清单里的任务筛到一起，在侧栏“清单”下面，和清单一样能选中、计数、快速添加。条件是一组“字段 + 可选值”，用“全部满足”或“满足任一”连起来；每个条件可以反过来（“不包含”）。字段：

| 字段 | 值 | 说明 |
|---|---|---|
| `list` | 清单 ID，收集箱是 `inbox` | |
| `tag` | 标签名，`""` 表示无标签 | 有任一选中的标签就算 |
| `date` | `overdue` `today` `tomorrow` `thisWeek` `next7` `nextWeek` `thisMonth` `none` | 时间段覆盖的任何一天在范围里就算；周从周一开始；`overdue` 和列表里标红一致（`isOverdue`） |
| `priority` | `high` `medium` `low` `none` | |
| `keyword` | 一段文字 | 标题或描述里有就算，不分大小写 |

```json
{"match": "all", "conditions": [
  {"field": "list", "values": ["inbox", "<清单 ID>"]},
  {"field": "priority", "values": ["high"]},
  {"field": "tag", "values": [""], "exclude": true}
]}
```

- 没选值的条件不参与，空规则就是所有没进垃圾桶的任务。删掉的清单留在条件里不出错，编辑框里显示“已删除的清单”，可以取消勾选。
- 不认识的字段（新版本加的）读进来原样保留，匹配时跳过，保存时原样写回；编辑框里显示成一行“新版本加的条件”。
- 编辑框分“普通”和“高级”：普通是每个字段一行、全部“包含”、全部满足（`FilterRule.isSimple`）；高级能加多条、选“不包含”和“满足任一”。高级里写的条件普通表单表达不了时，“普通”按钮变灰。
- 过滤器视图按日期分组：已过期、接下来 7 天每天一组、以后、无日期，已完成的折叠在最后。在里面快速添加时，条件只指向一个清单 / 一天（今天、明天）/ 一个优先级的，新任务就用上它，标签取条件里第一个；加完不符合条件的提示一下加到哪了。

**搜索**（`lib/domain/search.dart`）在本机数据里找，不走服务器。输入按空格拆成几个词，每个词都要在任务的标题、描述、子任务或标签里出现（不分大小写，开头的 `#` 去掉）；清单、标签、过滤器按名字找。垃圾桶里的不算。任务的顺序：未完成在前，标题里全有的在前，再按最近改动；最多列 100 个。标题里没出现的词，从描述里截一段（前 12 个字、后 60 个字）、或者列出含它的子任务 / 标签，命中的词都标黄。正在用拼音输入、还没上屏的字不参与。

入口：电脑上左侧图标栏的放大镜和 ⌘F（其他系统 Ctrl+F，打开着对话框时不响应），手机上任务列表顶上的放大镜。电脑上是窗口偏上的对话框，↑↓ 选、回车打开；手机上是一整页。点任务和点通知走同一条路（`revealTask`）：切到任务模块和能看到它的视图并选中，窄屏打开详情页。

### 分组、看板和手动排序

清单和收集箱可以有分组（`lib/domain/views.dart` 的 `listGroups`）：“未分组”在最前，只在有任务或者清单还没有分组时出现；分组按 `sortOrder` 排，空的分组也显示，好往里拖。

- **列表**：有分组时每个分组一个标题（右边 ⋯：重命名、上移、下移、删除），没有分组时和以前一样没有标题。已完成的照旧在最后一节。
- **看板**（`lib/ui/board_view.dart`）：每个分组一列（`boardColumns`），列头的 + 在这一列里快速添加（`QuickAddTarget.sectionId`），已完成的折叠在列底；最右边“添加分组”。看板时顶上的输入框不显示；电脑宽屏上详情栏只在选中任务时出现（固定 400 宽，可关），好把宽度留给看板。
- 用列表还是看板、按什么排序（`ListPrefs`：自定义、时间、优先级）是**每台设备、每个清单**自己的（本机 `KeyValues` 的 `list.layouts`，第一版只存了布局名，照样读得出），手机上可以一直用列表，电脑上用看板。不是自定义时，拖动只能换分组，位置不算（悬停时整行变色，不画线）。
- **拖动**（`lib/ui/task_drag.dart`）：电脑上直接拖，手机上长按再拖；手机上长按了没动，松手出右键菜单（长按原来就是出菜单）。放在一行的上半部分就放到它前面，下半部分放到后面，有一条线提示；放到分组标题上是这一组的第一个，放到看板列的空白处是最后一个。只能在同一个清单里拖，已完成的不能拖。拖到列表或看板边上会自动滚动。
- **新的顺序**（`lib/domain/ordering.dart` 的 `planMove`）：只给拖动的那个任务一个新数，取前后两个邻居的中间，所以一次拖动只同步一行。两个邻居之间挤不下了（反复往同一个缝里插几十次之后），把这一组重新按 1024 的间隔编号。放回原处什么都不写。置顶的只在置顶的里面排，没置顶的拖到置顶的上面会落在它们下面。
- **日期视图**（今天、明天、最近7天）里也能拖：放到某一天的标题或那一天的任务上，就改到那一天，时间不变（`TaskRepo.moveTo`，和日历拖动一样，时间段整段移动）。已过期那一组可以往外拖，不能往里放。
- 分组的上移下移也用 `planMove`。

### 多选

`lib/state/selection.dart` 的 `TaskSelection` 记着选中的几个任务（换视图、换模块时清空），和单选的 `selectedTaskProvider` 分开：有多选时行的高亮看多选，没有时看单选。点任务时由 `tapTask` 决定做什么：

- 电脑：⌘（Windows / Linux 是 Ctrl）点一下加进来或拿出去，第一次时把详情里正开着的那个也带上；Shift 点选从上一次点的（或正开着的）到这一个，按屏幕上的顺序（折叠的分组不算，看板按列从左到右）；⌘A 选中这个视图里所有任务（光标在输入框里时不管，留给输入框全选文字）；Esc 取消。都在 `home_shell.dart` 的键盘处理里，打开着对话框时不响应。
- 手机：长按菜单里的“多选”进入，之后点一下是选中 / 取消，不打开。
- 垃圾桶里不能多选。

批量操作（`lib/ui/batch_actions.dart`）：宽屏右边的详情换成面板，中屏和手机在列表底部出一条操作栏（手机上这时不显示加号按钮）。改日期时保留每个任务自己的时间；改优先级、移到别的清单；标签用三态勾选框，全有是勾、部分有是横线，勾上就给全部加、去掉就从全部拿掉；完成（重复任务照常挪到下一次）和删除之后清空选择，提示里可以撤销；置顶在“有没置顶的就全置顶，否则全取消”；复制标题是每行一个放进剪贴板。都是一个一个调 `TaskRepo` 的现有方法，同步也是一行一行走。

### 日历

日历是和任务并列的模块：电脑上窗口最左边一列图标切换（`home_shell.dart` 的 `_ModuleRail`），手机上是底部导航栏。当前模块在 `moduleProvider`，切换时清掉选中的任务。

- 模式（`domain/calendar.dart` 的 `CalendarMode`）：日、3 天、周、月、日程。每个模式由“锚点日期”（`calendarAnchorProvider`）算出要显示的日子（`visibleRange`）：周和月从周一开始，月视图补齐整周；日程是锚点所在的月，当月从今天开始往后列。上一页 / 下一页按模式移动锚点，按月翻时尽量保留几号（1 月 31 日 → 2 月 28 日）。
- 显示什么（`calendarEntries`，纯函数）：有日期、没进垃圾桶、所在清单没被隐藏的任务；已完成的可以隐藏。重复任务除了它自己的日期，还会在以后的日期上显示成“预计”的条目（`projected`），用 `recurrence.dart` 的 `occurrencesAfter` 逐个算，遵守 `COUNT` 和 `UNTIL`。预计的日期都在今天以后：过期的重复任务完成时会跳过已经过去的日子（见上一节），按完成日期重复的从今天重新算。预计条目不能勾选、不能拖，点开是任务本身。
- 时间格（日、3 天、周）：每小时 48 像素。时间段按实际长度画，跨过午夜的分成每天一截；只有一个时刻的任务按 30 分钟画。时间重叠的并排分列（`layoutTimed`，每个任务放进第一个空出来的列；不到 30 分钟的也按 30 分钟占位，因为画出来不会更矮）。没有时间的任务在顶上的“全天”一栏。跨几天的任务（全天的时间段、跨午夜的）在每一天都有一个条目（`CalendarEntry.dayIndex` 区分第几天），重复的时间段也一样。
- 拖动改期：电脑上直接拖，手机上长按再拖（不和滚动抢手势）。月视图里拖到别的格子只改日期；时间格里按落点改日期和时间，吸附到 15 分钟；拖进“全天”去掉时间。时间段整段移动：拖它的第二天到周五，开始就挪到周四（`dropTarget`）。都走 `TaskRepo.moveTo`：在有时间和全天之间切换时提醒重新开始（有时间的给“准时”，全天的清空），和日期对话框一致，因为提醒是相对到期时刻存的。
- 改结束时间：时间格里拖任务的下边缘，吸附到 15 分钟（`TaskRepo.setDuration`）；没有时间段的任务这样拖就有了。
- 点空白格子新建：月视图是那天的全天任务，时间格是点到的半小时。新建框就是快速添加输入框（`QuickAddField` 的 `target`），照样识别输入里的日期，写了日期以输入的为准。
- 窄屏：手机的月视图是小月历（有任务的日子带点）加选中那天的列表；电脑宽屏有侧栏（小月历、要显示的清单、账号），点任务在右边打开详情，中屏打开详情页。
- 模式和显示选项存在本机的 `KeyValues`（`calendar.prefs`，JSON），不同步。

## Swift 客户端（`apple/`）

结构和约定的细节在 [apple.md](apple.md)。分层和 Flutter 版一一对应，同样是本地优先：

| 层 | 位置 | 对应 Flutter | 说明 |
|---|---|---|---|
| 领域 | `OpenTodoKit/Sources/OpenTodoDomain` | `lib/domain/` | 纯函数，只依赖 Foundation；模型是纯结构体，日期用不带时区的 `Day` / `LocalDateTime`；效率模块的逻辑也在这里 |
| 数据 | `OpenTodoKit/Sources/OpenTodoData` | `lib/data`、`lib/sync`、`lib/notify` | GRDB：表结构和迁移（和 drift 生成的完全一样，8 起是 Swift 版加的）、`TaskRepo` / `EfficiencyRepo`（所有写操作的入口）、本机设置、同步、提醒调度、`AppServices`（启动时把这些按顺序建好） |
| 界面 | `OpenTodoKit/Sources/OpenTodoUI` | `lib/state`、`lib/ui` | SwiftUI；每个窗口一个 `AppModel`（`@Observable`），订阅一个一次读五张表的快照（`TaskData`），各功能的状态是挂在它上面的子模型；视图不碰数据库 |
| 系统集成 | `OpenTodoKit/Sources/OpenTodoSystem`、`Widgets/`、`ShareExtension/`、`Intents/` | 无 | 应用和扩展共用的部分：小组件内容、扩展经 `TaskRepo` 写库、链接、分享转任务 |
| 外壳 | `App/` | `lib/main.dart` | `@main`、图标、entitlements，很薄 |

数据库放在 App Group 容器里，应用、小组件、分享扩展共用；扩展写完发一个 Darwin 通知，应用收到后重读。

## 同步（M2）

服务端在 `server/`：Go，SQLite（纯 Go 驱动，不用 cgo），部署时只有一个程序文件加一个数据库文件。存储层封装在 `internal/store`，用户量上来后换 PostgreSQL 只改这一层。

| 接口 | 说明 |
|---|---|
| `POST /v1/auth/register`、`/v1/auth/login` | 邮箱 + 密码（bcrypt），返回不透明的会话令牌，服务器只存它的 SHA-256 |
| `POST /v1/auth/logout`、`GET /v1/me` | 需要 `Authorization: Bearer <令牌>` |
| `DELETE /v1/me` | 需要登录。删除账号：在一个事务里删掉这个用户的同步记录、AI 用量、附件元数据、所有会话和账号本身，并删除磁盘上的附件文件，回 204；之后它的令牌一律 401，同一个邮箱可以重新注册（全新的空账号） |
| `POST /v1/sync` | 推拉合一：请求带 `cursor` 和本地改动，响应带被接受的改动、新改动、新 `cursor` 和 `hasMore` |
| `GET /v1/sync/entities` | 需要登录。返回 `{"entities": [...]}`，这个服务端接受的记录类型（按名字排序）；客户端推新加的类型之前先问它。没有这个接口的旧服务端回 404 |

- 每个用户有自己的递增版本号。服务器每存一条改动就给它一个新版本号；客户端记住看到的最大版本号（`cursor`），下次只拉更新的。一页最多 500 条，`hasMore` 为真就接着拉。
- 冲突按整行“`updatedAt` 新者胜”。推上来的改动比服务器上的旧时，服务器不存，并把服务器上的版本发回去，客户端用它覆盖本地。
- 客户端先应用拉回的记录、再把推送成功的行标记为已同步：服务器在存这次推送之前就读好了要发回的记录，所以发回的可能比刚推上去的旧；这时本地行还是脏的，会被保留（集成测试“the newer edit wins a conflict”覆盖这个情况）。
- 推送期间本地又改过的行，`updatedAt` 已经变了，不会被误标为已同步，下次再推。
- 删除靠 `deletedAt` 删除标记传播；服务器确认后，客户端把已同步的删除标记物理删掉。
- 已知限制：用设备时钟比较新旧，设备时间不准时可能误判；以后改成混合逻辑时钟（HLC）。
- 记录类型：`list`、`task`、`checklist`、`filter`、`section`，Swift 版的效率模块加了 `habit`、`checkin`、`focus`、`countdown`（schema 8），任务附件加了 `attachment`（schema 9），工作记录加了 `worklog`（schema 10）。服务端 `store.Entities` 是白名单，推上来不认识的类型整个请求被拒，所以加新类型要先部署服务端。客户端拉到不认识的类型会跳过，但 `cursor` 照样往前走，升级以后就再也拉不到那些记录了；所以加新类型的那次表结构迁移把 `sync.cursor` 归零，升级后从头拉一遍（v5 加过滤器、v6 加分组、v8 加效率模块、v9 加附件、v10 加工作记录时都这样做了）。

Swift 客户端的同步在 `apple/OpenTodoKit/Sources/OpenTodoData/`：`Codec.swift`（逐字段照 `codec.dart`）、`SyncEngine.swift`、`Account.swift`，调度是 `SyncController.swift`；登录令牌存系统钥匙串。Flutter 客户端在 `app/lib/sync/`：`codec.dart`（逐字段的网络格式，旧客户端能读新字段）、`sync_engine.dart`（一次同步）、`account.dart`（登录接口和错误文案）；调度在 `app/lib/state/sync_providers.dart`。账号、令牌和同步进度存在本地的 `KeyValues` 表里，不参与同步。

## AI 转发（Swift 版的 AI 助手用）

AI 助手的多轮对话和工具调用都在客户端跑（最新的数据在本机库里，写操作要走 `TaskRepo`），服务端只做转发：保管密钥、鉴权、管额度、定死用哪个模型、限制请求大小。上游是任意 OpenAI 兼容的 `/chat/completions`，默认 DeepSeek。代码在 `server/internal/ai`（配置、请求改写、错误映射）和 `server/internal/api/ai.go`（两个接口）。

| 接口 | 说明 |
|---|---|
| `POST /v1/ai/chat` | 需要登录。请求体最多 512 KB；只认 `tier`（`fast` / `smart`，默认 `fast`）、`max_tokens`，`messages`、`tools`、`tool_choice`、`parallel_tool_calls` 原样透传（里面厂商的额外字段，比如 `reasoning_content`，照样带过去），其他字段（包括 `model`、`temperature`）一律丢掉。成功时回 `text/event-stream`，逐行透传上游的 SSE（每个事件都 flush），响应头 `X-AI-Remaining` 是今天还剩几次 |
| `GET /v1/ai/status` | 需要登录。`{"enabled":bool,"remaining":int,"limit":int}`；服务器没配密钥时 `enabled` 为假 |

- 服务端改写请求：`model` 按 `tier` 换成配置里的模型，并入这一档的额外参数（`OPENTODO_AI_FAST_EXTRA` / `OPENTODO_AI_SMART_EXTRA`），`max_tokens` 取客户端给的和上限中较小的（没给就用上限），强制 `stream: true` 和 `stream_options.include_usage`。客户端自己传的 `thinking`、`reasoning_effort` 之类照样丢掉，思考开不开只由服务端按档位定。
- 额外参数的默认值照 DeepSeek 文档：不传 `thinking` 时默认就思考，所以 fast 显式关掉（`{"thinking":{"type":"disabled"}}`），smart 打开（`{"thinking":{"type":"enabled"},"reasoning_effort":"high"}`，`high` 是文档里的默认强度）。客户端要注意 smart 档在思考模式下的两条限制：带 `tools` 的对话，之后每次请求都要把助手消息里的 `reasoning_content` 原样传回去，否则上游回 400；`tool_choice` 不能是 `required` 或指定某个工具。思考的 token 很可能也算在 `max_tokens` 里，smart 档嫌 8192 不够就调大 `OPENTODO_AI_MAX_TOKENS`。
- 额度按次数算，**转发前就占**：一条 `INSERT … ON CONFLICT DO UPDATE … RETURNING requests` 加一，同一个短事务里再查当天所有人的总数，超了个人或全局额度就回滚、不转发（流中途断了收不到 usage，所以不能等结束再计）。上游在发出任何流数据之前就失败（返回非 2xx、连不上）时把这一次退回去（`requests` 减一，不低于 0）；客户端自己先断开的不退，上游可能已经开始算了。流结束时按最后一块的 `usage` 补记 token 数。表 `ai_usage(user_id, day, requests, input_tokens, output_tokens)`，`day` 是 `OPENTODO_AI_TZ` 时区的 `YYYY-MM-DD`，零点重置。
- 另有内存里的限流（按用户）：同时最多 2 个请求、每分钟 20 个（令牌桶），超了回 429 `ai_busy`。重启后清零。
- 存储层只有一个数据库连接，流式传输期间不开事务。全局写超时是 60 秒，转发的这一个请求单独放宽到 5 分钟；客户端断开时上游请求跟着取消。
- 请求和回答的内容不落盘、不写日志；上游出错只记状态码。
- 部署时服务只留 10 秒收尾，正在进行的流会被切断；客户端没收到 `data: [DONE]` 就按失败处理。
- Caddy 不压缩 `/v1/ai/*`（压缩会把事件攒住）；`reverse_proxy` 对 `text/event-stream` 本来就立即 flush，不用设 `flush_interval`。

错误都是 `{"error":{"code":…,"message":…}}`，在发出任何流数据之前返回：

| 状态 | `code` | 什么时候 |
|---|---|---|
| 400 / 413 | `bad_request` / `too_large` | 请求不是 JSON、`messages` 不是非空数组、`tier` 不认识；超过 512 KB |
| 429 | `ai_busy` | 每分钟或同时进行的请求超了 |
| 429 | `ai_quota` | 个人或全局的当天额度用完（不转发） |
| 502 | `ai_upstream_auth` | 上游 401 / 403（密钥有问题） |
| 502 | `ai_upstream_billing` | 上游 402（余额不足） |
| 503 | `ai_upstream_busy` | 上游 429 |
| 502 | `ai_upstream` | 上游其他错误或连不上 |
| 503 | `ai_disabled` | 服务器没配密钥 |

配置都从环境变量读（服务器上写在 `/etc/opentodo/env`，见 [development.md](development.md) 的部署一节）：

| 变量 | 默认 | 说明 |
|---|---|---|
| `OPENTODO_AI_KEY` | 空 | 上游的 API key；空 = AI 关闭 |
| `OPENTODO_AI_BASE_URL` | `https://api.deepseek.com` | 请求发到 `{它}/chat/completions` |
| `OPENTODO_AI_MODEL_FAST` | `deepseek-flash` | `tier: fast` 用的模型 |
| `OPENTODO_AI_MODEL_SMART` | `deepseek-v4-pro` | `tier: smart` 用的模型 |
| `OPENTODO_AI_DAILY_LIMIT` | 200 | 每人每天的上游请求次数 |
| `OPENTODO_AI_GLOBAL_DAILY_LIMIT` | 5000 | 所有人加起来每天的次数 |
| `OPENTODO_AI_FAST_EXTRA` | `{"thinking":{"type":"disabled"}}` | 并进 fast 档每个上游请求的顶层字段，JSON 对象；`{}` 表示不加 |
| `OPENTODO_AI_SMART_EXTRA` | `{"thinking":{"type":"enabled"},"reasoning_effort":"high"}` | 同上，smart 档 |
| `OPENTODO_AI_MAX_TOKENS` | 8192 | `max_tokens` 的上限 |
| `OPENTODO_AI_TZ` | `Asia/Shanghai` | 额度按哪个时区的“一天”算 |

两个 `EXTRA` 启动时校验：不是 JSON 对象，或者想改服务端自己管的字段（`model`、`messages`、`tools`、`tool_choice`、`parallel_tool_calls`、`max_tokens`、`stream`、`stream_options`），服务就不启动。换别的厂商时，它不认识 `thinking` 的话把两个都设成 `{}`。

每分钟和同时进行的上限可以用命令行参数 `-ai-per-minute`、`-ai-concurrent` 改。DeepSeek 的 `deepseek-chat` / `deepseek-reasoner` 两个老名字 2026-07-24 已停用，所以默认用现在的名字；换厂商时改上面的变量即可。

## 任务附件

附件元数据（`taskId`、`filename`、`mimeType`、`size`、`sha256`、`sortOrder`）作为 `attachment` 记录走现有的 `POST /v1/sync` 增量同步；文件内容单独存放在服务器磁盘（数据库旁边的 `attachments/<userId>/<sha256>`），不进 SQLite，避免每天 `VACUUM INTO` 整库备份时反复复制大文件。磁盘访问封装在 `store.BlobStore` 接口后面，日后需要可以换对象存储（S3 兼容）。

| 接口 | 说明 |
|---|---|
| `GET /v1/attachments/status` | 需要登录。返回 `{"enabled", "maxFileBytes", "accountQuotaBytes", "usedBytes", "maxPerTask"}`，客户端用来判断服务端是否支持附件、显示配额和上限 |
| `PUT /v1/attachments/{sha256}` | 需要登录。上传二进制内容，先写临时文件边收边算大小和 SHA-256，校验通过后再原子改名并记入 `blobs` 表；传输期间不占数据库连接。支持幂等重传，按用户限制并发（默认 `-upload-concurrent 3`） |
| `GET` / `HEAD /v1/attachments/{sha256}` | 需要登录，只能访问自己账号下的文件。响应头固定为 `Content-Type: application/octet-stream`、`X-Content-Type-Options: nosniff`、`Content-Disposition: attachment` |

- 上传下载单独放宽全局 60 秒读写超时至 10 分钟；Caddy 配置对 `/v1/attachments/*` 关闭压缩。
- **配额和环境变量**（`/etc/opentodo/env`）：
  - `OPENTODO_ATTACHMENTS_ENABLED`：是否启用（默认 `true`，设 `false` 可关闭）
  - `OPENTODO_ATTACHMENTS_MAX_FILE_BYTES`：单文件上限（默认 20 MB）
  - `OPENTODO_ATTACHMENTS_ACCOUNT_QUOTA_BYTES`：单账号已用上限（默认 200 MB，只计未孤立的有效文件，删除附件立即释放配额）
  - `OPENTODO_ATTACHMENTS_GLOBAL_QUOTA_BYTES`：整台服务器总上限（默认 10 GB，计磁盘上全部附件文件含待清理的孤立文件）
  - `OPENTODO_ATTACHMENTS_ORPHAN_RETENTION_DAYS`：无人引用后的保留天数（默认 15 天，略长于 14 份每日数据库备份）
  - `OPENTODO_ATTACHMENTS_MAX_PER_TASK`：每个任务最多附件数（默认 20，由客户端限制）
- **延迟清理**：附件记录被删除，或所属任务被永久删除（兼容旧客户端不顺带删附件记录的情况）时，`blobs.orphaned_at` 立即标记为当前时间；若被重新引用（例如重复任务或撤销）则清除标记。后台每 6 小时扫描一次，清理孤立满 15 天或超时未引用的文件。`DELETE /v1/me` 删除账号时立即删除该用户的 `blobs` 记录与磁盘文件。
- **客户端（Swift 版与 MyGo 版，schema 9）**：
  - 本机新增 `attachments` 表（含本地专用列 `uploaded`，不同步，拉取时恒为 `true`），迁移可重复执行并把 `sync.cursor` 归零。文件按内容哈希存于本机数据目录的 `attachments/<sha256>`（Swift 版在 App Group 容器内），退出登录时清空。
  - 上传由独立的 `AttachmentTransfer` 在后台执行，不阻塞任务同步；文件内容上传成功后才将对应行标记为 `uploaded = 1` 并推送元数据。其他设备点击预览或导出时按需下载并校验 SHA-256。
  - 兼容旧服务端：同步前探测 `/v1/attachments/status`，若返回 404/405/501 则跳过推送 `attachment` 记录，避免旧服务端拒掉整批同步，并在界面提示升级服务端。
  - 任务行为：进垃圾桶保留附件；永久删除或清空垃圾桶时给附件写删除标记；重复任务完成时用推导出的固定 ID（UUID v5）复制附件记录并指向同一 `sha256`（不重复占空间），撤销时一并撤回。
- **运维与安全说明**：
  - 附件目录（`/var/lib/opentodo/attachments/`）**不在**现有的 SQLite 每日备份（`VACUUM INTO`）内，需要单独备份。
  - 服务器上的附件文件**没有**端到端加密。

## 工作记录

一条记录是哪一天（`day`，`2026-12-28` 这样的文字）、一段纯文本（`content`）和可以没有的任务（`taskId`），一天可以有好几条。作为 `worklog` 记录走 `POST /v1/sync`，没有自己的接口。

- **客户端（Swift 版与 MyGo 版，schema 10）**：本机的 `work_logs` 表，迁移可重复执行并把 `sync.cursor` 归零。Flutter 版不认识这个类型，拉到时跳过。
- **先部署服务端，再发客户端**。万一客户端先更新了：有记录要推时先问 `GET /v1/sync/entities`，回 404/405/501 或列表里没有 `worklog`，这次就不推工作记录，别的照常同步，并在列出记录的地方提示升级服务端。“支持”问到一次就记住（重新登录或退出时忘掉）；“不支持”下次同步再问，所以服务端升级以后不用重启客户端，留在本机的记录会自己推上去。
- **和任务的关系**：任务进垃圾桶、永久删除，记录都保留（回顾要看的是那天做过什么）；永久删除以后只剩内容，任务标题没有了。重复任务完成时原任务移到下一次，记录跟着原任务，不复制到留下的那份已完成任务上。
- **回顾和“复制为文字”**：按天合起来的规则和拼 Markdown 的函数都在领域层（`WorkLogs.swift`、`work_logs.go`），只在本机算，复制到剪贴板。“让 AI 看看”照旧只发汇总数字，不带工作记录的内容。
