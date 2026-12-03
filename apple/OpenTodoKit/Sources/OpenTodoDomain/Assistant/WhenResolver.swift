// Turns what the AI assistant says about a task's date (`when: "下周三下午3点到5点"`,
// `repeat: "每周一三五"`, or explicit fields) into the date, time, span and
// repeat rule to store. The model only lifts the words out of what the
// person said; the dates are worked out here, by the same `parseQuickAdd`
// the quick-add field uses, so 农历, 法定节假日 and time spans come out the
// way they do when typed.
//
//     let r = try resolveWhen(WhenInput(when: "明天下午3点", repeat: nil), now: now)
//     r?.date, r?.time, r?.duration, r?.repeatRule
//
// Rules (see docs/apple.md, “AI 助手”):
// - `repeat` and `when` are read together as one line (repeat first), so the
//   first date and “past the time today, start from the next one” come out
//   right.
// - `#` and `!` are taken out first, so they aren't read as tags or a
//   priority.
// - `now` comes from the caller (the app's `now`, so `-OTTime` works).
// - Words left over after parsing mean it wasn't understood: that is an
//   error naming them, and the model retries with the explicit fields.
// - Explicit fields (`date` YYYY-MM-DD, `time` HH:mm, `end_date`, `end_time`,
//   `duration_minutes`, `all_day`, `clear`) are applied over what the words
//   gave.

/// What the model gave for a task's date. Every field is optional.
public struct WhenInput: Sendable, Hashable {
    /// Natural words: 明天下午3点, 下周三, 每周一9点 (the time part).
    public var when: String?
    /// Natural words for the repeat: 每周一三五, 每月最后一天, 每年农历八月十五.
    public var `repeat`: String?
    /// `YYYY-MM-DD`.
    public var date: String?
    /// `HH:mm`, 24 hours.
    public var time: String?
    /// `YYYY-MM-DD`, inclusive: an all-day span from `date` to this day.
    public var endDate: String?
    /// `HH:mm`: a timed span from `time` to this (past midnight if earlier).
    public var endTime: String?
    /// Minutes from the start to the end.
    public var durationMinutes: Int?
    /// No time of day.
    public var allDay: Bool
    /// Take the date away (and with it the time, span, reminders, repeat).
    public var clear: Bool

    public init(when: String? = nil, repeat: String? = nil, date: String? = nil, time: String? = nil,
                endDate: String? = nil, endTime: String? = nil, durationMinutes: Int? = nil,
                allDay: Bool = false, clear: Bool = false) {
        self.when = when
        self.repeat = `repeat`
        self.date = date
        self.time = time
        self.endDate = endDate
        self.endTime = endTime
        self.durationMinutes = durationMinutes
        self.allDay = allDay
        self.clear = clear
    }

    /// Nothing said about the date at all.
    public var isEmpty: Bool {
        blank(when) && blank(`repeat`) && blank(date) && blank(time) && blank(endDate) && blank(endTime)
            && durationMinutes == nil && !allDay && !clear
    }
}

private func blank(_ s: String?) -> Bool { (s ?? "").allSatisfy(\.isWhitespace) }

/// The date a task should get.
public struct ResolvedWhen: Sendable, Hashable {
    /// Take the date away; nothing else is set.
    public var clear: Bool
    /// The day. With only a time said it is today's, and `dateGiven` is
    /// false, so an existing task can keep its own day instead.
    public var date: Day?
    /// Whether the day was said (a date, or a repeat that starts on one).
    public var dateGiven: Bool
    /// Minutes after midnight; nil is all day.
    public var time: Int?
    /// Whether the time of day was said (all-day counts as said).
    public var timeGiven: Bool
    /// Minutes from the start to the end of a span, normalized as
    /// `normalizeDuration` does; nil for none.
    public var duration: Int?
    /// Whether a span was said.
    public var durationGiven: Bool
    public var repeatRule: RepeatRule?

    public init(clear: Bool = false, date: Day? = nil, dateGiven: Bool = false, time: Int? = nil, timeGiven: Bool = false,
                duration: Int? = nil, durationGiven: Bool = false, repeatRule: RepeatRule? = nil) {
        self.clear = clear
        self.date = date
        self.dateGiven = dateGiven
        self.time = time
        self.timeGiven = timeGiven
        self.duration = duration
        self.durationGiven = durationGiven
        self.repeatRule = repeatRule
    }

    public static let cleared = ResolvedWhen(clear: true)
}

/// Why the date couldn't be worked out, in words for the model (it reads
/// them and tries again).
public enum WhenError: Error, Sendable, Hashable, CustomStringConvertible {
    /// These words were left over after parsing.
    case unparsed(String)
    case badRepeat(String)
    case badDate(String)
    case badTime(String)
    case badDuration(Int)

    public var description: String {
        switch self {
        case .unparsed(let rest):
            "日期没看懂：“\(rest)”。请改用明确字段：date（YYYY-MM-DD）、time（HH:mm）、end_date / end_time 或 duration_minutes"
        case .badRepeat(let r): "重复没看懂：“\(r)”。可以用：每天、每周一三五、每个工作日、每月15号、每月最后一天、每年3月8日、每年农历八月十五"
        case .badDate(let d): "date 要写成 YYYY-MM-DD，收到的是“\(d)”"
        case .badTime(let t): "time 要写成 24 小时的 HH:mm，收到的是“\(t)”"
        case .badDuration(let m): "duration_minutes 要在 1 到 527040 之间，收到的是 \(m)"
        }
    }
}

/// Reads `input` at `now`; nil when it says nothing about the date.
public func resolveWhen(_ input: WhenInput, now: LocalDateTime) throws(WhenError) -> ResolvedWhen? {
    if input.clear { return .cleared }
    if input.isEmpty { return nil }

    var out = ResolvedWhen()
    let words = [input.repeat, input.when]
        .compactMap { $0.map(stripMarks)?.trimmingCharacters(in: .whitespacesAndNewlines) }
        .filter { !$0.isEmpty }
    if !words.isEmpty {
        let text = words.joined(separator: " ")
        let r = parseQuickAdd(text, now: now)
        let rest = r.title.trimmingCharacters(in: .whitespacesAndNewlines)
        if !rest.isEmpty { throw .unparsed(rest) }
        if let rep = input.repeat, !blank(rep), r.repeat == nil { throw .badRepeat(rep) }
        if r.date == nil && r.time == nil && r.repeat == nil { throw .unparsed(text) }
        out.date = r.date
        out.dateGiven = r.tokens.contains { $0.kind == .date } || r.repeat != nil
        out.time = r.time
        out.timeGiven = r.time != nil
        out.duration = r.duration
        out.durationGiven = r.duration != nil
        out.repeatRule = r.repeat
    }

    if let d = input.date, !blank(d) {
        guard let day = Day(d.trimmingCharacters(in: .whitespacesAndNewlines)) else { throw .badDate(d) }
        out.date = day
        out.dateGiven = true
    }
    if let t = input.time, !blank(t) {
        guard let minute = parseClock(t) else { throw .badTime(t) }
        out.time = minute
        out.timeGiven = true
    }
    if input.allDay {
        out.time = nil
        out.timeGiven = true
        if out.duration != nil && !out.durationGiven { out.duration = nil }
    }
    var endClock: Int?
    if let e = input.endTime, !blank(e) {
        guard let end = parseClock(e) else { throw .badTime(e) }
        endClock = end
    }
    if let e = input.endDate, !blank(e) {
        guard let end = Day(e.trimmingCharacters(in: .whitespacesAndNewlines)) else { throw .badDate(e) }
        let start = out.date ?? now.day
        let days = start.days(to: end)
        if days >= 0 {
            if let time = out.time {
                // From the start to the end time (or the same time) on the last day.
                let minutes = days * minutesPerDay + (endClock ?? time) - time
                out.duration = minutes > 0 ? minutes : nil
            } else {
                out.duration = (days + 1) * minutesPerDay
            }
            out.durationGiven = true
            out.date = start
        }
    } else if let end = endClock, let start = out.time {
        var minutes = end - start
        if minutes <= 0 { minutes += minutesPerDay }
        out.duration = minutes
        out.durationGiven = true
    }
    if let m = input.durationMinutes {
        guard m > 0, m <= 366 * minutesPerDay else { throw .badDuration(m) }
        out.duration = m
        out.durationGiven = true
    }
    // A time alone is today's, as typed into quick add.
    if out.date == nil && (out.timeGiven || out.durationGiven) { out.date = now.day }
    // A repeating task given a first date that has passed (the model wrote
    // 12月1日 for 每月1号 on 3 December) starts at its next occurrence from
    // today instead, as quick add would put it.
    if let rule = out.repeatRule, let d = out.date, d < now.day {
        out.date = occurrencesAfter(rule, d).first { $0 >= now.day } ?? d
    }
    out.duration = normalizeDuration(out.time, out.duration)
    return out
}

/// `15:00`, `9:30`, `15：00`, `1500` → minutes after midnight.
public func parseClock(_ text: String) -> Int? {
    let s = text.trimmingCharacters(in: .whitespacesAndNewlines).replacingOccurrences(of: "：", with: ":")
    let parts = s.split(separator: ":", omittingEmptySubsequences: false)
    let h: Int?, m: Int?
    if parts.count == 2 {
        h = Int(parts[0])
        m = Int(parts[1])
    } else if parts.count == 1, s.count == 4, let n = Int(s) {
        h = n / 100
        m = n % 100
    } else {
        return nil
    }
    guard let h, let m, (0...23).contains(h), (0...59).contains(m) else { return nil }
    return h * 60 + m
}

/// Without `#`, `!` and `！`, so they aren't read as tags or a priority.
private func stripMarks(_ s: String) -> String {
    s.replacingOccurrences(of: "#", with: " ").replacingOccurrences(of: "!", with: " ").replacingOccurrences(of: "！", with: " ")
}
