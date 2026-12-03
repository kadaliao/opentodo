// Links into the app (`opentodo://…`): what widgets, Spotlight, the share
// extension and App Intents open. The release build answers to `opentodo`,
// the debug build to `opentodo-dev` (its own bundle id, so the two can be
// installed side by side); `AppLink(url)` reads either.
//
//     opentodo://task/<id>        a task's detail
//     opentodo://list/<id>        a list
//     opentodo://today            the 今天 view
//     opentodo://quickadd         the quick-add field / sheet
//     opentodo://habits           the habit check-ins
//     opentodo://countdowns       the countdowns
//     opentodo://focus            the focus timer
//     opentodo://review           回顾 (a week's or a month's numbers)
//     opentodo://view/<smart>     a smart list: today, tomorrow, next7, inbox,
//                                 completed, trash (`SmartKind`'s names)
//     opentodo://tag/<name>       a tag's tasks
//     opentodo://filter/<id>      a saved filter
//     opentodo://calendar         the calendar, as it was left
//     opentodo://calendar/<YYYY-MM-DD>?mode=<mode>
//                                 the calendar on that day, in that mode: day,
//                                 threeDays, week, month, agenda, year,
//                                 multiWeek (`CalendarMode`'s names;
//                                 `threeDay` is read as threeDays). Either part
//                                 may be left out: `calendar?mode=week`.
//     opentodo://assistant?listen=1
//                                 the AI assistant's panel, listening at once
//                                 (stops by itself after 1.5 s of quiet and
//                                 sends): the control-centre control and the
//                                 今天 widget's mic
//     opentodo://assistant?text=<words>
//                                 the panel with the words in its field, not
//                                 sent (Siri's “在应用里接着说”)
//     opentodo://assistant        the panel, ready for typing
//
// The view, tag, filter, calendar and review links are what the AI assistant's
// `navigate` opens from the Mac's floating panel, whose model has no window.
// Ids and tag names are percent-encoded. The scheme a target uses is in its Info.plist
// (`OTURLScheme`, set from the build setting `OT_URL_SCHEME`).

import Foundation
import OpenTodoDomain

public enum AppLink: Hashable, Sendable {
    case task(String)
    case list(String)
    case today
    case quickAdd
    case habits
    case countdowns
    case focus
    /// 回顾.
    case review
    /// A smart list (`opentodo://view/today`).
    case view(SmartKind)
    case tag(String)
    case filter(String)
    /// The calendar, on a day and in a mode; nil keeps what it shows.
    case calendar(Day?, CalendarMode?)
    /// The AI assistant's panel: listening (`listen`), or with `text` in
    /// the field.
    case assistant(listen: Bool = false, text: String? = nil)

    public static let releaseScheme = "opentodo"
    public static let debugScheme = "opentodo-dev"
    public static let schemes: Set<String> = [releaseScheme, debugScheme]

    /// The Info.plist key with the scheme this build answers to.
    public static let schemeInfoKey = "OTURLScheme"

    /// This build's scheme: the bundle's `OTURLScheme`, else `opentodo`.
    public static func scheme(_ bundle: Bundle = .main) -> String {
        (bundle.object(forInfoDictionaryKey: schemeInfoKey) as? String).flatMap { $0.isEmpty ? nil : $0 }
            ?? releaseScheme
    }

    /// Nil for anything that isn't one of the app's links.
    public init?(_ url: URL) {
        guard let scheme = url.scheme?.lowercased(), Self.schemes.contains(scheme),
              let host = url.host(percentEncoded: false)?.lowercased()
        else { return nil }
        let parts = url.path(percentEncoded: true).split(separator: "/", omittingEmptySubsequences: true)
        let arg = parts.first.flatMap { String($0).removingPercentEncoding }
        let query = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems ?? []
        switch (host, parts.count) {
        case ("task", 1): guard let arg, !arg.isEmpty else { return nil }; self = .task(arg)
        case ("list", 1): guard let arg, !arg.isEmpty else { return nil }; self = .list(arg)
        case ("view", 1): guard let kind = arg.flatMap(SmartKind.init(rawValue:)) else { return nil }; self = .view(kind)
        case ("tag", 1): guard let arg, !arg.isEmpty else { return nil }; self = .tag(arg)
        case ("filter", 1): guard let arg, !arg.isEmpty else { return nil }; self = .filter(arg)
        case ("calendar", 0), ("calendar", 1):
            var day: Day?
            if let arg {
                guard let d = Day(arg) else { return nil }
                day = d
            }
            var mode: CalendarMode?
            if let name = query.first(where: { $0.name == "mode" })?.value {
                guard let m = Self.calendarMode(name) else { return nil }
                mode = m
            }
            self = .calendar(day, mode)
        case ("today", 0): self = .today
        case ("quickadd", 0): self = .quickAdd
        case ("habits", 0): self = .habits
        case ("countdowns", 0): self = .countdowns
        case ("focus", 0): self = .focus
        case ("review", 0): self = .review
        case ("assistant", 0):
            let listen = query.first(where: { $0.name == "listen" })?.value.map { ["1", "true", "yes"].contains($0.lowercased()) }
            let text = query.first(where: { $0.name == "text" })?.value.flatMap { $0.isEmpty ? nil : $0 }
            self = .assistant(listen: listen ?? false, text: text)
        default: return nil
        }
    }

    public func url(scheme: String = AppLink.scheme()) -> URL {
        func encoded(_ id: String) -> String {
            id.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed.subtracting(CharacterSet(charactersIn: "/"))) ?? id
        }
        let rest = switch self {
        case .task(let id): "task/\(encoded(id))"
        case .list(let id): "list/\(encoded(id))"
        case .today: "today"
        case .quickAdd: "quickadd"
        case .habits: "habits"
        case .countdowns: "countdowns"
        case .focus: "focus"
        case .review: "review"
        case .view(let kind): "view/\(kind.rawValue)"
        case .tag(let name): "tag/\(encoded(name))"
        case .filter(let id): "filter/\(encoded(id))"
        case .calendar(let day, let mode):
            "calendar" + (day.map { "/\($0.key)" } ?? "") + (mode.map { "?mode=\($0.rawValue)" } ?? "")
        case .assistant(let listen, let text):
            "assistant" + Self.query([("listen", listen ? "1" : nil), ("text", text.flatMap { $0.isEmpty ? nil : $0 })])
        }
        return URL(string: "\(scheme)://\(rest)")!
    }

    /// `?a=1&b=…` from the pairs that have a value ("" for none); `&`, `=`,
    /// `+` in a value are encoded too.
    private static func query(_ pairs: [(String, String?)]) -> String {
        let allowed = CharacterSet.urlQueryAllowed.subtracting(CharacterSet(charactersIn: "&=+#?/"))
        let parts = pairs.compactMap { name, value in
            value.map { "\(name)=\($0.addingPercentEncoding(withAllowedCharacters: allowed) ?? $0)" }
        }
        return parts.isEmpty ? "" : "?" + parts.joined(separator: "&")
    }

    /// A calendar mode by name: `CalendarMode`'s, plus `threeDay`.
    static func calendarMode(_ name: String) -> CalendarMode? {
        name == "threeDay" ? .threeDays : CalendarMode(rawValue: name)
    }
}
